-- «Platonus арқылы кіру» (internal/auth/platonus.go, docs/PLATONUS.md).
--
-- * users.platonus_subject = hex HMAC-SHA256(server key, "platonus-subject-v1:<platonus host>:<lower-cased login>"):
--   the Platonus account linked to the row. Neither the login nor the password is stored; the keyed hash is the
--   only trace (a plain sha256 of a student email would be trivially enumerable). One row per Platonus account
--   (unique), NULL while none is linked.
-- * university_verified_id / _via / _at: the university that confirmed the student (today only 'kazatu' through
--   'platonus'). Set together or not at all. users.university stays the student's own free-text field: the badge
--   is drawn from these columns, so editing the profile cannot fake (or lose) a verification.
-- * study_group / speciality / profile_source / profile_imported_at: reserved for the upcoming profile import
--   (FEATURE_PLATONUS_IMPORT, student's tick); nothing writes them yet. Timetable, grades and the transcript are
--   never to be stored server-side: they go to the device (docs/PLATONUS.md).
-- * Only the server writes any of these: app_user keeps its column grants from 20261028000002 (no update on the
--   new columns) and reads them only on its own row through users_self_read, like google_sub. The data export
--   (select * from users) carries them; DELETE /api/me deletes the row, so nothing else to clean up.
-- * users_has_identity: a Platonus-only account has no email and no Telegram; the Platonus link counts now.

alter table users add column platonus_subject text;
alter table users add constraint users_platonus_subject_shape
  check (platonus_subject is null or platonus_subject ~ '^[0-9a-f]{64}$');
create unique index users_platonus_subject_key on users (platonus_subject) where platonus_subject is not null;

alter table users add column university_verified_id text;
alter table users add column university_verified_via text;
alter table users add column university_verified_at timestamptz;
alter table users add constraint users_university_verified_shape check (
  (university_verified_id is null and university_verified_via is null and university_verified_at is null)
  or (university_verified_id ~ '^[a-z0-9_-]{1,32}$' and university_verified_via in ('platonus') and university_verified_at is not null));

alter table users add column study_group text;
alter table users add column speciality text;
alter table users add column profile_source text;
alter table users add column profile_imported_at timestamptz;
alter table users add constraint users_profile_import_shape check (
  (study_group is null or length(study_group) <= 80)
  and (speciality is null or length(speciality) <= 160)
  and (profile_source is null or profile_source in ('platonus'))
  and ((profile_source is null) = (profile_imported_at is null)));

alter table users drop constraint users_has_identity;
alter table users add constraint users_has_identity
  check (telegram_id is not null or email is not null or google_sub is not null or platonus_subject is not null);
