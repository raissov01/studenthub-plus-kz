-- «Справка по месту требования» requests sent through SIVA (internal/platonus/live/cert.go). One row per accepted
-- POST /api/me/platonus/certificates, written BEFORE Platonus is called, so:
--   * the daily cap (3 per 24 hours) counts attempts, also the ones Platonus failed;
--   * a request still 'reserved' (Platonus not answered yet) blocks another one for 2 minutes (double click, two tabs,
--     a retry after a dropped connection) on top of the per-student session lock;
--   * the client's Idempotency-Key (unique per student) replays the first answer instead of creating a second
--     application.
-- The organisation name is never stored here (audit_log gets the fact without it too). Keyed to users (not to
-- platonus_links), so disconnecting and connecting Platonus again does not reset the cap; deleted with the account.

create table platonus_cert_requests (
  id              bigint generated always as identity primary key,
  user_id         bigint not null references users(id) on delete cascade,
  idempotency_key text check (idempotency_key is null or idempotency_key ~ '^[A-Za-z0-9_-]{8,64}$'),
  service_id      int not null check (service_id between 72 and 78),
  languages       int[] not null check (cardinality(languages) between 1 and 3 and languages <@ array[1, 2, 3]),
  state           text not null default 'reserved' check (state in ('reserved', 'ready', 'pending', 'unknown', 'failed', 'rejected')),
  application_id  int check (application_id is null or application_id > 0),
  response        jsonb,
  created_at      timestamptz not null default now(),
  resolved_at     timestamptz
);
create unique index platonus_cert_requests_idem on platonus_cert_requests (user_id, idempotency_key) where idempotency_key is not null;
create index platonus_cert_requests_user on platonus_cert_requests (user_id, created_at desc);

alter table platonus_cert_requests enable row level security;
revoke all on platonus_cert_requests from app_user;
grant select on platonus_cert_requests to app_user;
create policy platonus_cert_requests_own on platonus_cert_requests for select to app_user using (user_id = app_user_id());
