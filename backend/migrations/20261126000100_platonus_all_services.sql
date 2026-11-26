-- All allowlisted student service centre services (internal/platonus/live/services.go, docs/PLATONUS_SERVICES.md):
-- * platonus_cert_requests.service_id is any allowlisted ЦОО service now (ids are negative for some Platonus
--   services, e.g. -5 «Сличительная ведомость»), not only 72-78; the allowlist itself is code.
-- * platonus_service_success: the first real successful submit of each service through SIVA. A service whose form
--   only the recon read (create/read/delete, never submit) shows «бета» until a row exists here; no user id.
alter table platonus_cert_requests drop constraint platonus_cert_requests_service_id_check;
alter table platonus_cert_requests add constraint platonus_cert_requests_service_id_check check (service_id between -100 and 1000 and service_id <> 0);

create table platonus_service_success (
  service_id int primary key check (service_id between -100 and 1000 and service_id <> 0),
  first_at   timestamptz not null default now(),
  last_at    timestamptz not null default now(),
  successes  int not null default 1 check (successes > 0)
);
alter table platonus_service_success enable row level security;
revoke all on platonus_service_success from app_user;
