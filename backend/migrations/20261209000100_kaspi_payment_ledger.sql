-- Kaspi payment ledger (audit 2026-12-04 M5, docs/cafe.md «Төлем журналы»).
--
-- One row per Kaspi QR a student opened, for cafés and print shops alike. Until now the only trace of an
-- operation was the order row and its events: when the shop's cashier session broke while the student was
-- paying, the poller could not read the status, timed the payment out and cancelled the order as unpaid —
-- the money stayed with the shop and nothing recorded it.
--
-- The row outlives its order on purpose: order_id and shop_id are plain values, not foreign keys, and the row
-- carries a snapshot of what was ordered. Rows are never deleted (trigger below). Account deletion anonymizes
-- the row exactly like cafe_orders / print_jobs (user_id → null); the payment record itself stays.
--
-- status: what SIVA knows about the operation from Kaspi
--   pending    — the QR is open, no final answer yet
--   unverified — the payment timeout passed but Kaspi could not be read (broken session, sidecar down, a status
--                we do not know): neither paid nor failed, re-checked when the session works again
--   timed_out  — the payment timeout (or the QR's own lifetime, by the sidecar's clock) passed while Kaspi still
--                said «waiting»; re-checked for 24 hours with a growing pause
--   paid       — Kaspi confirmed the payment
--   failed     — an explicit refusal from Kaspi
--   expired    — Kaspi says the QR ran out unpaid
-- outcome: what the answer did to the order (paid, restored, paid_no_order, amount_mismatch, paid_after_cancel,
--   double_payment, …); unverified_closed — nobody could ask Kaspi for 24 hours, the order was closed and a
--   person has to look. A paid row keeps its status; its outcome still follows what happened to the order later.
-- Money never moves because of this table: there is no refund here, an admin resolves a row by hand. A resolved
-- row that later turns out paid is opened again; the earlier note moves to history.

create table kaspi_payments (
  id              bigint generated always as identity primary key,
  shop_kind       text not null check (shop_kind in ('cafe', 'print')),
  shop_id         bigint not null,                                  -- cafes.id / print_shops.id, by value
  order_id        bigint not null,                                  -- cafe_orders.id / print_jobs.id, by value
  user_id         bigint references users(id) on delete set null,   -- account deletion anonymizes the record
  operation_id    text not null unique check (operation_id ~ '^[0-9A-Za-z_-]{1,64}$'),
  amount          integer not null check (amount > 0),              -- tiyn, the order total the QR was made for
  summary         jsonb not null default '{}' check (jsonb_typeof(summary) = 'object'),  -- what was ordered
  status          text not null default 'pending'
                    check (status in ('pending', 'unverified', 'timed_out', 'paid', 'failed', 'expired')),
  status_raw      text check (char_length(status_raw) <= 60),       -- Kaspi's own status word
  status_source   text not null default 'created'                   -- how the status was learned
                    check (status_source in ('created', 'webhook', 'poller', 'status_read', 'recheck', 'backfill')),
  outcome         text check (char_length(outcome) <= 40),
  last_checked_at timestamptz,                                      -- the last time Kaspi was asked or reported
  recheck_count   integer not null default 0 check (recheck_count >= 0),  -- re-checks so far: the pause grows with it
  paid_at         timestamptz,
  resolved_at     timestamptz,                                      -- an admin dealt with it by hand
  resolved_by     bigint references users(id) on delete set null,
  resolve_note    text check (char_length(resolve_note) <= 500),
  history         jsonb not null default '[]' check (jsonb_typeof(history) = 'array'),  -- earlier «resolved» marks
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now(),
  check ((resolved_at is null) = (resolve_note is null))
);
create index kaspi_payments_recheck on kaspi_payments (shop_kind, shop_id, created_at)
  where status in ('unverified', 'timed_out') or (status = 'expired' and status_source = 'webhook' and recheck_count < 2);
create index kaspi_payments_attention on kaspi_payments (created_at desc)
  where resolved_at is null and (status = 'unverified' or outcome in ('paid_no_order', 'amount_mismatch'));
create index kaspi_payments_user on kaspi_payments (user_id, id);
create index kaspi_payments_order on kaspi_payments (shop_kind, order_id);

create function kaspi_payments_no_delete() returns trigger language plpgsql as $$
begin
  raise exception 'kaspi_payments rows are never deleted';
end $$;
create trigger kaspi_payments_no_delete before delete on kaspi_payments
  for each row execute function kaspi_payments_no_delete();
-- No «before truncate» trigger: the test suites reset their database with «truncate … users … cascade», which
-- reaches this table through user_id; a statement trigger here would break them. Nothing in the application
-- truncates.

alter table kaspi_payments enable row level security;
-- every write goes through the server; a student reads only their own rows (GET /api/me/export)
grant select on kaspi_payments to app_user;
create policy kaspi_payments_own on kaspi_payments for select to app_user using (user_id = app_user_id());

-- «Payment is being verified»: the payment timeout passed and Kaspi could not be read. The order stays
-- payment_status = 'pending' (so the previous API version still understands the row) and is neither timed out
-- nor cancelled as unpaid while this is set. An order closed while it is set (by the student, the counter, or
-- after 24 hours without an answer) keeps it: a payment that turns up later is never refunded automatically.
alter table cafe_orders add column pay_unverified_at timestamptz;
alter table print_jobs add column pay_unverified_at timestamptz;

-- The last 24 hours of operations opened before the ledger existed, so the first re-check after this release
-- covers them too. An operation that is not the order's current paid or pending one is entered as timed_out:
-- the re-check asks Kaspi and corrects it (expired, failed or paid).
insert into kaspi_payments (shop_kind, shop_id, order_id, user_id, operation_id, amount, summary, status, status_source, outcome, paid_at, created_at)
select 'cafe', o.cafe_id, o.id, o.user_id, e.detail->>'operationId', o.total,
       jsonb_build_object('items', o.items, 'pickupAt', o.pickup_at, 'pickupCode', o.pickup_code, 'note', o.note),
       case when o.kaspi_operation_id = e.detail->>'operationId' and o.payment_status in ('paid', 'refunded') then 'paid'
            when o.kaspi_operation_id = e.detail->>'operationId' and o.payment_status = 'pending' then 'pending'
            else 'timed_out' end,
       'backfill',
       case when o.kaspi_operation_id = e.detail->>'operationId' and o.payment_status in ('paid', 'refunded') then 'paid' end,
       case when o.kaspi_operation_id = e.detail->>'operationId' and o.payment_status in ('paid', 'refunded') then coalesce(o.paid_at, o.updated_at) end,
       e.created_at
  from cafe_order_events e join cafe_orders o on o.id = e.order_id
 where e.kind = 'pay_started' and e.created_at >= now() - interval '24 hours'
   and e.detail->>'operationId' ~ '^[0-9A-Za-z_-]{1,64}$'
 order by e.id
on conflict (operation_id) do nothing;

insert into kaspi_payments (shop_kind, shop_id, order_id, user_id, operation_id, amount, summary, status, status_source, outcome, paid_at, created_at)
select 'print', j.shop_id, j.id, j.user_id, e.detail->>'operationId', j.total,
       jsonb_build_object('lines', j.lines, 'pickupCode', j.pickup_code, 'note', j.note),
       case when j.kaspi_operation_id = e.detail->>'operationId' and j.payment_status in ('paid', 'refunded') then 'paid'
            when j.kaspi_operation_id = e.detail->>'operationId' and j.payment_status = 'pending' then 'pending'
            else 'timed_out' end,
       'backfill',
       case when j.kaspi_operation_id = e.detail->>'operationId' and j.payment_status in ('paid', 'refunded') then 'paid' end,
       case when j.kaspi_operation_id = e.detail->>'operationId' and j.payment_status in ('paid', 'refunded') then coalesce(j.paid_at, j.updated_at) end,
       e.created_at
  from print_job_events e join print_jobs j on j.id = e.job_id
 where e.kind = 'pay_started' and e.created_at >= now() - interval '24 hours'
   and e.detail->>'operationId' ~ '^[0-9A-Za-z_-]{1,64}$'
 order by e.id
on conflict (operation_id) do nothing;

-- Rollback (by hand; the previous API version works with this schema as it is, so a rollback of the binary
-- does not need it):
--   alter table print_jobs drop column pay_unverified_at;
--   alter table cafe_orders drop column pay_unverified_at;
--   drop table kaspi_payments;
--   drop function kaspi_payments_no_delete();
