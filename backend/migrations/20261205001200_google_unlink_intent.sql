-- An explicit unlink disables email-based Google linking until the owner reconnects.
alter table users add column google_unlinked boolean not null default false;
alter table users add constraint users_google_unlinked_check check (not google_unlinked or google_sub is null);

-- The previous API can still serve requests while this migration runs. Its unlink
-- clears only google_sub, so supply the marker and revocation on that transition.
create function record_legacy_google_unlink() returns trigger language plpgsql as $$
begin
  new.google_unlinked := true;
  new.session_version := greatest(new.session_version, old.session_version + 1);
  return new;
end;
$$;

create trigger users_record_legacy_google_unlink before update of google_sub on users
for each row when (old.google_sub is not null and new.google_sub is null and not new.google_unlinked)
execute function record_legacy_google_unlink();

-- Old sessions did not record a sign-in provider. End them for accounts still unlinked
-- after a recorded unlink, so reconnecting requires signing in with a remaining method.
update users u set google_unlinked = true, session_version = session_version + 1
where u.google_sub is null and exists (
  select 1 from audit_log a where a.target_id = u.id and a.action = 'google_unlink'
);
