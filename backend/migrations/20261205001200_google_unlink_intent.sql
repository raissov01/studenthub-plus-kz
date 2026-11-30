-- An explicit unlink disables email-based Google linking until the owner reconnects.
alter table users add column google_unlinked boolean not null default false;
alter table users add constraint users_google_unlinked_check check (not google_unlinked or google_sub is null);

-- Old sessions did not record a sign-in provider. End them for accounts still unlinked
-- after a recorded unlink, so reconnecting requires signing in with a remaining method.
update users u set google_unlinked = true, session_version = session_version + 1
where u.google_sub is null and exists (
  select 1 from audit_log a where a.target_id = u.id and a.action = 'google_unlink'
);
