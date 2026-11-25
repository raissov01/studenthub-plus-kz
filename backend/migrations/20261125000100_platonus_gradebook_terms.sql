-- The gradebook of another term (GET /api/me/platonus/gradebook?year=&term=, the picker of «Бағалар»): one cached
-- snapshot per student and term, kind 'gradebook:<start year>:<term>' (term 1, 2, -1, -2), beside the current
-- term's 'gradebook'. Same row rules (RLS own select, cascade from platonus_links).
-- 'names': subject names in the three Platonus languages by subject code (the transcript fetched in kz, ru and en),
-- plus the Russian name -> code map of the JSP pages (gradebook, IUP stay Russian: their parsers read Russian headers).
alter table platonus_snapshots drop constraint platonus_snapshots_kind_check;
alter table platonus_snapshots add constraint platonus_snapshots_kind_check check (
  kind in ('card', 'transcript', 'exams', 'gradebook', 'iup', 'calendar', 'applications', 'names')
  or kind ~ '^gradebook:[0-9]{4}:-?[12]$');
