-- A recipient grant belongs to the current staff appointment. Retire old grants
-- before a transfer or reappointment could make them valid again.
-- Self-service account deletion can cascade to university_staff as app_user.
create function retire_feedback_binding_grants() returns trigger
language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
declare
  staff_id bigint;
begin
  if tg_op = 'DELETE' then
    staff_id := old.user_id;
  else
    if tg_op = 'UPDATE' and old.university is not distinct from new.university then
      return null;
    end if;
    staff_id := new.user_id;
  end if;
  delete from public.feedback_recipient_staff s using public.users u
    where s.user_id = staff_id and u.id = s.user_id and u.role <> 'admin';
  return null;
end;
$$;
revoke execute on function retire_feedback_binding_grants() from public;

create trigger university_staff_retire_feedback_grants
after insert or update of university or delete on university_staff
for each row execute function retire_feedback_binding_grants();

-- The general role editor can demote staff or administrators directly.
create function retire_feedback_role_grants() returns trigger
language plpgsql set search_path = public, pg_temp as $$
begin
  delete from feedback_recipient_staff where user_id = new.id;
  return null;
end;
$$;

create trigger users_retire_feedback_grants
after update of role on users for each row
when (old.role is distinct from new.role
  and (old.role in ('university_staff', 'admin') or new.role in ('university_staff', 'admin')))
execute function retire_feedback_role_grants();

-- Remove grants whose assignees are already deleted, ineligible or out of scope.
delete from feedback_recipient_staff s using feedback_recipients r, users u
  where r.id = s.recipient_id and u.id = s.user_id
    and (u.deleted_at is not null or (u.role <> 'admin' and (u.role <> 'university_staff' or not exists (
      select 1 from university_staff b where b.user_id = u.id and b.university = r.university
    ))));
