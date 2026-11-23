-- KATU now has 7 institutes (frontend/src/lib/data/katu-structure.json). The profile saves the institute KEY
-- ('business', 'agro', 'vet', 'energy', 'land', 'humanities', 'eng') to users.faculty: it is language independent and fits the
-- 40 character limit of survey_responses.faculty. Mentors, Q&A, survey audiences and the dashboards compare that column
-- as text, so the labels the old picker saved (static.ts SPECS in kk/ru/en) are rewritten where the institute is certain.
-- 'Құрылыс және инженерия' / 'Строительство и инженерия' / 'Civil Engineering' (SPECS.eng) is split between the land and the
-- engineering institutes and 'other' says nothing: both stay as they are, like any free text. The institute mapping of the
-- programmes was filled by hand (not from Platonus), so this is the same unverified assumption as the frontend's.
--
-- Only KATU rows change: users whose university is empty or KATU's name as the app saves it ('Сейфуллин университеті',
-- frontend/src/lib/universities.ts SEIFULLIN), and mentors / Q&A questions / surveys of that university. Another
-- university's «Экономика» is not a KATU institute.
--
-- surveys.audience->'faculties' (the audience a survey targets, compared with users.faculty) is rewritten with the same
-- mapping, keeping the list's order and dropping duplicates; only surveys whose audience has the key.
--
-- survey_responses.faculty is history (the faculty a respondent had when they answered, for aggregates) and stays as it
-- was: old answers keep the old label, new ones carry the key; the dashboards show both.
--
-- Idempotent: a key maps to nothing, so running it again changes no row.

create function pg_temp.katu_key(v text) returns text language sql immutable as $$
  select case lower(replace(btrim(v), 'ё', 'е'))
    when 'экономика' then 'business' when 'economics' then 'business'
    when 'есеп және аудит' then 'business' when 'учет и аудит' then 'business' when 'accounting and audit' then 'business'
    when 'ақпараттық жүйелер' then 'business' when 'информационные системы' then 'business' when 'information systems' then 'business'
    when 'агрономия' then 'agro' when 'agronomy' then 'agro'
    when 'ветеринария' then 'vet' when 'veterinary medicine' then 'vet'
    when 'энергетика' then 'energy' when 'power engineering' then 'energy'
  end
$$;

update users set faculty = pg_temp.katu_key(faculty)
where pg_temp.katu_key(faculty) is not null
  and (university is null or btrim(university) = '' or university = 'Сейфуллин университеті');

update mentors set faculty = pg_temp.katu_key(faculty)
where pg_temp.katu_key(faculty) is not null and university = 'Сейфуллин университеті';

-- faculty-only Q&A questions are keyed by the normalised users.faculty (community.NormKey: lower case, ё→е, single spaces);
-- re-key the old labels the same way, so the asker's faculty still finds them.
update qa_questions set faculty_key = pg_temp.katu_key(faculty_key)
where pg_temp.katu_key(faculty_key) is not null and university = 'Сейфуллин университеті';

update surveys s set audience = jsonb_set(s.audience, '{faculties}', (
    select coalesce(jsonb_agg(to_jsonb(x.v) order by x.first), '[]'::jsonb)
    from (select coalesce(pg_temp.katu_key(e.v), e.v) as v, min(e.n) as first
          from jsonb_array_elements_text(s.audience->'faculties') with ordinality as e(v, n)
          group by 1) x))
where s.university = 'Сейфуллин университеті'
  and s.audience ? 'faculties'
  and jsonb_typeof(s.audience->'faculties') = 'array'
  and exists (select 1 from jsonb_array_elements_text(s.audience->'faculties') as e(v) where pg_temp.katu_key(e.v) is not null);

drop function pg_temp.katu_key(text);
