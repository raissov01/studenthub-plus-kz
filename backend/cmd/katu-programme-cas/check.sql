{{define "snapshot" -}}
SELECT jsonb_build_object('group', to_jsonb(g), 'source', to_jsonb(s))
FROM public.katu_tt_groups AS g
JOIN public.study_groups AS sg ON sg.id = g.group_id
JOIN public.katu_tt_sources AS s ON s.url = g.source_url
CROSS JOIN LATERAL (
    SELECT count(*) AS row_count,
           bool_and(e.source_key IS NOT NULL AND e.source_version IS NOT NULL AND e.source_ref IS NOT NULL) AS complete,
           encode(sha256(convert_to(string_agg(framed.value, '' ORDER BY e.source_key COLLATE "C"), 'UTF8')), 'hex') AS digest
    FROM public.group_timetable_entries AS e
    CROSS JOIN LATERAL (
        SELECT string_agg(octet_length(convert_to(f.value, 'UTF8'))::text || ':' || f.value, '' ORDER BY f.ord) AS value
        FROM unnest(ARRAY[e.source, e.source_key, e.source_version::text, e.source_ref, e.weekday::text,
                          e.starts::text, e.ends::text, e.subject, e.kind, e.teacher, e.room,
                          e.parity, e.subgroup, e.subject_raw]) WITH ORDINALITY AS f(value, ord)
    ) AS framed
    WHERE e.group_id = g.group_id
) AS entries
WHERE g.group_id = {{.GroupID}}
  AND g.code = {{literal .Code}} AND g.base_code = {{literal .Code}}
  AND sg.source = 'katu_official' AND sg.name = {{literal .Code}}
  AND g.institute = {{literal .Institute}} AND g.course = 1 AND g.lang = 'kk' AND NOT g.stale
  AND g.valid_from = DATE '2026-09-01' AND g.valid_to = DATE '2026-12-11'
  AND g.content_hash = {{literal .ContentHash}} AND g.version = {{.Version}}
  AND g.source_url = {{literal .SourceURL}} AND g.source_file = {{literal .SourceFile}} AND g.source_sheet = {{literal .SourceSheet}}
  AND s.institute = g.institute AND s.kind = 'lessons' AND s.label_date = DATE '2026-10-29'
  AND s.sha256 = {{literal .ArchiveHash}} AND s.status IN ('ok', 'unchanged', 'skipped')
  AND entries.row_count = {{.LessonCount}} AND entries.complete AND entries.digest = {{literal .EntryHash}}
{{- end -}}
\set ON_ERROR_STOP on
{{- if .Update}}
BEGIN ISOLATION LEVEL READ COMMITTED;
{{- else}}
BEGIN READ ONLY;
{{- end}}
SET LOCAL search_path = pg_catalog;
SET LOCAL standard_conforming_strings = on;
SET LOCAL statement_timeout = '5s';
SET LOCAL lock_timeout = '2s';

DO $repair$
DECLARE
    before_state jsonb;
{{- if .Update}}
    after_state jsonb;
    changed_rows integer;
{{- end}}
BEGIN
{{- if .Update}}
    -- Freeze the source, group and child rows during comparison and repair.
    PERFORM 1 FROM public.katu_tt_sources WHERE url = {{literal .SourceURL}} FOR SHARE;
    PERFORM 1 FROM public.katu_tt_groups WHERE group_id = {{.GroupID}} FOR UPDATE;
    PERFORM 1 FROM public.study_groups WHERE id = {{.GroupID}} FOR UPDATE;
    PERFORM 1 FROM public.group_timetable_entries WHERE group_id = {{.GroupID}} FOR SHARE;
{{- end}}
    before_state := ({{template "snapshot" .}});
    IF before_state #>> '{group,programme}' IS DISTINCT FROM {{literal .OldLabel}} THEN
        RAISE EXCEPTION 'KazATU programme repair preconditions failed for %', {{literal .Code}};
    END IF;
{{- if .Update}}
    UPDATE public.katu_tt_groups
    SET programme = {{literal .NewLabel}}
    WHERE group_id = {{.GroupID}} AND code = {{literal .Code}}
      AND programme = {{literal .OldLabel}}
      AND content_hash = {{literal .ContentHash}} AND version = {{.Version}};
    GET DIAGNOSTICS changed_rows = ROW_COUNT;

    after_state := ({{template "snapshot" .}});
    IF changed_rows <> 1
       OR after_state #>> '{group,programme}' IS DISTINCT FROM {{literal .NewLabel}}
       OR after_state #- '{group,programme}' IS DISTINCT FROM before_state #- '{group,programme}' THEN
        RAISE EXCEPTION 'KazATU programme repair postconditions failed for %', {{literal .Code}};
    END IF;
{{- end}}
END
$repair$;
{{- if .Update}}
COMMIT;
SELECT 'updated' AS result, {{literal .Code}} AS code, {{literal .NewLabel}} AS programme;
{{- else}}
SELECT 'ready' AS result, {{literal .Code}} AS code, {{.LessonCount}} AS lessons,
       {{.Version}} AS version, {{literal .ContentHash}} AS content_hash, {{literal .ArchiveHash}} AS source_sha256,
       {{literal .EntryHash}} AS entry_sha256, {{literal .OldLabel}} AS current_programme,
       {{literal .NewLabel}} AS proposed_programme;
ROLLBACK;
{{- end}}
