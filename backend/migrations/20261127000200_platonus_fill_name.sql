-- platonus_profile_fill may now also record "name": the student's own name from the Platonus student card, written to
-- users.name only while that is empty (or still the value SIVA wrote), like the other fields.
alter table platonus_profile_fill drop constraint platonus_profile_fill_field_check;
alter table platonus_profile_fill add constraint platonus_profile_fill_field_check
  check (field in ('course', 'faculty', 'study_group', 'speciality', 'name'));
