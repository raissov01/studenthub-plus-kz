-- A deliberate link starts a new generation. Routine session refresh keeps it.
alter table platonus_links add column link_generation uuid not null default gen_random_uuid();

-- Pending PDFs track one confirmed provider application. Outbox rows bind the
-- bytes already fetched to the exact link generation checked by the reader.
alter table wa_cert_pending
  add column id uuid not null default gen_random_uuid(),
  add column tracking_ref text check (tracking_ref is null or tracking_ref ~ '^[0-9a-f]{64}$'),
  drop constraint wa_cert_pending_pkey,
  add primary key (id);
create unique index wa_cert_pending_provider_application on wa_cert_pending (user_id, application_id, tracking_ref);

alter table wa_outbox add column certificate_link_generation uuid;
