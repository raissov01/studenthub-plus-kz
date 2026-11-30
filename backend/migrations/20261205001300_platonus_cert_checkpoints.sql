-- Checkpoint each SSC write before it is sent. A crash leaves a preflight, a
-- possibly created draft, a known draft, or a possibly submitted application.
-- The list baseline stores only application IDs for this service. The keyed
-- fingerprint binds a retry without retaining the form's organisation or reason.
alter table platonus_cert_requests
  add column create_started_at timestamptz,
  add column create_owner bytea,
  add column prior_application_ids int[],
  add column request_fingerprint bytea;

alter table platonus_cert_requests drop constraint platonus_cert_requests_state_check;
alter table platonus_cert_requests add constraint platonus_cert_requests_state_check
  check (state in ('reserved', 'preflight', 'creating', 'draft', 'submitting',
                   'ready', 'pending', 'unknown', 'failed', 'rejected'));
