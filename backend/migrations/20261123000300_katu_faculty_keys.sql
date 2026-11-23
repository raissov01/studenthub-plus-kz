-- KATU now has 7 institutes (frontend/src/lib/data/katu-structure.json). The profile saves the institute KEY
-- ('business', 'agro', 'vet', 'energy', 'land', 'humanities', 'eng') to users.faculty: it is language independent and fits the
-- 40 character limit of survey_responses.faculty. Mentors, Q&A, survey audiences and the dashboards compare that column
-- as text, so the labels the old picker saved (static.ts SPECS in kk/ru/en) are rewritten where the institute is certain.
-- 'Құрылыс және инженерия' / 'Строительство и инженерия' / 'Civil Engineering' (SPECS.eng) is split between the land and the
-- engineering institutes and 'other' says nothing: both stay as they are, like any free text. The institute mapping of the
-- programmes was filled by hand (not from Platonus), so this is the same unverified assumption as the frontend's.
update users set faculty = case
  when faculty in ('Экономика', 'Economics', 'Есеп және аудит', 'Учёт и аудит', 'Accounting and Audit',
                   'Ақпараттық жүйелер', 'Информационные системы', 'Information Systems') then 'business'
  when faculty in ('Агрономия', 'Agronomy') then 'agro'
  when faculty in ('Ветеринария', 'Veterinary Medicine') then 'vet'
  when faculty in ('Энергетика', 'Power Engineering') then 'energy'
end
where faculty in ('Экономика', 'Economics', 'Есеп және аудит', 'Учёт и аудит', 'Accounting and Audit',
                  'Ақпараттық жүйелер', 'Информационные системы', 'Information Systems',
                  'Агрономия', 'Agronomy', 'Ветеринария', 'Veterinary Medicine', 'Энергетика', 'Power Engineering');

update mentors set faculty = case
  when faculty in ('Экономика', 'Economics', 'Есеп және аудит', 'Учёт и аудит', 'Accounting and Audit',
                   'Ақпараттық жүйелер', 'Информационные системы', 'Information Systems') then 'business'
  when faculty in ('Агрономия', 'Agronomy') then 'agro'
  when faculty in ('Ветеринария', 'Veterinary Medicine') then 'vet'
  when faculty in ('Энергетика', 'Power Engineering') then 'energy'
end
where faculty in ('Экономика', 'Economics', 'Есеп және аудит', 'Учёт и аудит', 'Accounting and Audit',
                  'Ақпараттық жүйелер', 'Информационные системы', 'Information Systems',
                  'Агрономия', 'Agronomy', 'Ветеринария', 'Veterinary Medicine', 'Энергетика', 'Power Engineering');

-- faculty-only Q&A questions are keyed by the normalised users.faculty (community.NormKey: lower case, ё→е, single spaces);
-- re-key the old labels the same way, so the asker's faculty still finds them.
update qa_questions set faculty_key = case
  when faculty_key in ('экономика', 'economics', 'есеп және аудит', 'учет и аудит', 'accounting and audit',
                       'ақпараттық жүйелер', 'информационные системы', 'information systems') then 'business'
  when faculty_key in ('агрономия', 'agronomy') then 'agro'
  when faculty_key in ('ветеринария', 'veterinary medicine') then 'vet'
  when faculty_key in ('энергетика', 'power engineering') then 'energy'
end
where faculty_key in ('экономика', 'economics', 'есеп және аудит', 'учет и аудит', 'accounting and audit',
                      'ақпараттық жүйелер', 'информационные системы', 'information systems',
                      'агрономия', 'agronomy', 'ветеринария', 'veterinary medicine', 'энергетика', 'power engineering');
