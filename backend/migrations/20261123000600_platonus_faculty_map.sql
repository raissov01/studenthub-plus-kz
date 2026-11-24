-- Platonus ids that the student card leaves at 0 at KATU (facultyID / cafedraID / professionID) come from the student
-- service centre application wrapper ({student: {facultyID, cafedraID, professionID, specializationID, course,
-- groupName, ...}}, verified live 2026-11-23). internal/platonus/live reads it once per daily sync for a student who
-- has any application.
--
-- * platonus_faculty_institutes: which KATU institute a Platonus facultyID is, learned from students who have both
--   the facultyID and a «справка по месту требования» application (services 72-78 are one per institute). Then a
--   student with the same facultyID and no certificate yet gets the institute too. Not personal data (no user id);
--   the server alone reads and writes it. When two students disagree the latest one wins (students counts how many
--   confirmed the current value).
-- * platonus_profile_fill may now also record 'speciality' (the programme code, e.g. B057, from professionID through
--   the KATU programme list).

create table platonus_faculty_institutes (
  host        text not null check (host ~ '^[a-z0-9.-]{3,120}(:[0-9]{1,5})?$'),
  faculty_id  int not null check (faculty_id > 0),
  institute   text not null check (institute ~ '^[a-z]{1,40}$'),
  students    int not null default 1 check (students > 0),
  updated_at  timestamptz not null default now(),
  primary key (host, faculty_id)
);
alter table platonus_faculty_institutes enable row level security;
revoke all on platonus_faculty_institutes from app_user;

alter table platonus_profile_fill drop constraint platonus_profile_fill_field_check;
alter table platonus_profile_fill add constraint platonus_profile_fill_field_check
  check (field in ('course', 'faculty', 'study_group', 'speciality'));
