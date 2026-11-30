-- Checkpoint each SSC write before it is sent. A crash leaves a preflight, a
-- possibly created draft, a known draft, or a possibly submitted application.
-- Keyed digests bind unfinished requests to the provider account and the form
-- without retaining the provider login, organisation, or reason.
alter table platonus_cert_requests
  add column provider_owner bytea,
  add column request_fingerprint bytea;

alter table platonus_cert_requests drop constraint platonus_cert_requests_state_check;
alter table platonus_cert_requests add constraint platonus_cert_requests_state_check
  check (state in ('reserved', 'preflight', 'creating', 'draft', 'submitting',
                   'ready', 'pending', 'unknown', 'failed', 'rejected'));
