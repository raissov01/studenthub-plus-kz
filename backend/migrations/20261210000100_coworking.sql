-- Coworking seat booking (internal/coworking, docs/COWORKING.md, FEATURE_COWORKING).
--
-- A student books one seat of a university coworking for 1 or 2 whole hours (Asia/Almaty), today or one of the next
-- 6 days. Each seat has a QR sticker (qr_token, 128 random bits, url-safe); the booker scans it to confirm arrival.
-- A booking not confirmed by checkin_deadline is a no-show and stops blocking the seat.
--
-- Overlap is impossible at the database level: a partial exclusion constraint on (seat, time range) over the rows
-- that block a seat (booked, checked_in). It needs no extension: the seat is compared as a one-point int8range with
-- && (range types have built-in GiST operator classes), so btree_gist is not required. Ranges are [start, end), so
-- 10:00–11:00 and 11:00–12:00 do not conflict. One blocking booking per student per Almaty day: a partial unique index.
--
-- Access model: the server (the connection owner) reads availability and writes bookings. app_user reads the space
-- and seat columns except qr_token, and only its own booking rows (export, «my bookings», cancel, check-in). No seed
-- data: real spaces and seats are entered through the admin API.
--
-- Additive only: three new tables.

create table coworking_spaces (
  id          bigint generated always as identity primary key,
  slug        text not null unique check (slug ~ '^[a-z0-9][a-z0-9-]{1,47}$'),
  name_kk     text not null check (length(name_kk) between 2 and 120),
  name_ru     text not null check (length(name_ru) between 2 and 120),
  name_en     text check (name_en is null or length(name_en) between 2 and 120),
  location    text not null default '' check (length(location) <= 200),
  open_hour   smallint not null check (open_hour between 0 and 23),
  close_hour  smallint not null check (close_hour between 1 and 24),
  layout_w    integer not null default 1000 check (layout_w between 100 and 5000),
  layout_h    integer not null default 600 check (layout_h between 100 and 5000),
  active      boolean not null default true,
  created_at  timestamptz not null default now(),
  check (open_hour < close_hour)
);

create table coworking_seats (
  id          bigint generated always as identity primary key,
  space_id    bigint not null references coworking_spaces(id) on delete cascade,
  label       text not null check (length(label) between 1 and 20),
  capacity    smallint not null check (capacity in (1, 2)),
  x           integer not null check (x between 0 and 5000),
  y           integer not null check (y between 0 and 5000),
  w           integer not null check (w between 1 and 5000),
  h           integer not null check (h between 1 and 5000),
  has_socket  boolean not null default false,
  qr_token    text not null unique check (qr_token ~ '^[A-Za-z0-9_-]{22,64}$'),
  active      boolean not null default true,
  unique (space_id, label)
);

create table coworking_bookings (
  id                bigint generated always as identity primary key,
  seat_id           bigint not null references coworking_seats(id) on delete cascade,
  user_id           bigint not null references users(id) on delete cascade,
  starts_at         timestamptz not null,
  ends_at           timestamptz not null,
  booking_date      date not null,  -- the Asia/Almaty date of starts_at (set by the server)
  party_size        smallint not null check (party_size in (1, 2)),
  status            text not null default 'booked' check (status in ('booked', 'checked_in', 'cancelled', 'no_show')),
  checkin_deadline  timestamptz not null,
  checked_in_at     timestamptz,
  cancelled_at      timestamptz,
  cancelled_by_admin boolean not null default false,  -- an admin cancelled it: not counted in the student's 3 a day
  created_at        timestamptz not null default now(),
  check (ends_at > starts_at and ends_at - starts_at <= interval '2 hours'),
  check ((status = 'checked_in') = (checked_in_at is not null) or status = 'cancelled'),
  check (not cancelled_by_admin or status = 'cancelled'),
  constraint coworking_bookings_no_overlap exclude using gist (
    int8range(seat_id, seat_id, '[]') with &&,
    tstzrange(starts_at, ends_at, '[)') with &&
  ) where (status in ('booked', 'checked_in'))
);
create unique index coworking_bookings_one_per_day on coworking_bookings (user_id, booking_date)
  where status in ('booked', 'checked_in');
create index coworking_bookings_seat_day on coworking_bookings (seat_id, booking_date);
create index coworking_bookings_user on coworking_bookings (user_id, starts_at desc);
create index coworking_bookings_stale on coworking_bookings (checkin_deadline) where status = 'booked';

-- ---------- RLS ----------

alter table coworking_spaces enable row level security;
alter table coworking_seats enable row level security;
alter table coworking_bookings enable row level security;
revoke all on coworking_spaces, coworking_seats, coworking_bookings from app_user;

grant select on coworking_spaces to app_user;
create policy coworking_spaces_read on coworking_spaces for select to app_user using (true);

-- qr_token is the sticker's secret: no column grant
grant select (id, space_id, label, capacity, x, y, w, h, has_socket, active) on coworking_seats to app_user;
create policy coworking_seats_read on coworking_seats for select to app_user using (true);

grant select on coworking_bookings to app_user;
grant update (status, checked_in_at, cancelled_at) on coworking_bookings to app_user;
create policy coworking_bookings_own_read on coworking_bookings for select to app_user using (user_id = app_user_id());
create policy coworking_bookings_own_update on coworking_bookings for update to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
