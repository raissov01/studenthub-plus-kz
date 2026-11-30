package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/katutt"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m, "katu_programme_cas"))
}

func TestArchiveRejectsUnknownChecksum(t *testing.T) {
	file := filepath.Join(t.TempDir(), "archive.zip")
	if err := os.WriteFile(file, []byte("unreviewed archive"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := archivePlan(file); err == nil || !strings.Contains(err.Error(), "pinned university SHA-256") {
		t.Fatalf("expected pinned archive rejection, got %v", err)
	}
}

func TestProgrammeOnlyCompareAndSwap(t *testing.T) {
	testdb.Need(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	group := katutt.GroupTT{
		File: "Жоспар.xls", Sheet: "Сабақ", Lessons: []katutt.Lesson{
			{Weekday: 1, Starts: "09:00", Ends: "09:50", Subject: "Пән: 1", Kind: "lecture", Room: "3", Parity: "every"},
			{Starts: "08:00", Ends: "08:50", Subject: "Пән: 2", Kind: "lab", Room: "5", Parity: "every", Subgroup: "A", Raw: "Пән: 2 (A)"},
		},
	}
	p := plan{
		GroupID: groupID, Version: version, LessonCount: len(group.Lessons), Code: code, Institute: institute,
		OldLabel: oldLabel, NewLabel: newLabel, SourceURL: sourceURL, SourceFile: group.File,
		SourceSheet: group.Sheet, ArchiveHash: archiveHash, ContentHash: contentHash, EntryHash: entryHash(group, version),
	}
	exec(`INSERT INTO public.study_groups (id, university, name, join_code, source) OVERRIDING SYSTEM VALUE
	      VALUES (70, 'KazATU', $1, 'ABCDEF23', 'katu_official'), (71, 'KazATU', '01-077-26-25', 'ABCDEFG3', 'katu_official')`, code)
	exec(`INSERT INTO public.katu_tt_sources (url, kind, institute, label_date, sha256, status)
	      VALUES ($1, 'lessons', $2, '2026-10-29', $3, 'skipped')`, sourceURL, institute, archiveHash)
	exec(`INSERT INTO public.katu_tt_groups
	      (group_id, code, base_code, institute, course, programme, lang, valid_from, valid_to, source_url, source_file, source_sheet, content_hash, version)
	      VALUES (70, $1, $1, $2, 1, $3, 'kk', '2026-09-01', '2026-12-11', $4, $5, $6, $7, 1),
	             (71, '01-077-26-25', '01-077-26-25', $2, 1, $3, 'kk', '2026-09-01', '2026-12-11', $4, $5, $6, $7, 1)`,
		code, institute, oldLabel, sourceURL, group.File, group.Sheet, contentHash)
	ref := group.File + " / " + group.Sheet
	exec(`INSERT INTO public.group_timetable_entries
	      (group_id, weekday, starts, ends, subject, kind, room, parity, subgroup, subject_raw, source, source_key, source_version, source_ref)
	      VALUES (70, 1, '09:00', '09:50', 'Пән: 1', 'lecture', '3', 'every', '', '', 'katu_official', '1|09:00', 1, $1),
	             (70, 0, '08:00', '08:50', 'Пән: 2', 'lab', '5', 'every', 'A', 'Пән: 2 (A)', 'katu_official', '0|08:00|A', 1, $1)`, ref)

	render := func(write bool) string {
		t.Helper()
		var buf bytes.Buffer
		p.Update = write
		if err := query.Execute(&buf, p); err != nil {
			t.Fatal(err)
		}
		return strings.TrimPrefix(buf.String(), "\\set ON_ERROR_STOP on\n")
	}
	dryRun, update := render(false), render(true)
	if !strings.HasPrefix(dryRun, "BEGIN READ ONLY;") || strings.Contains(dryRun, "\n    UPDATE public.") ||
		strings.Contains(dryRun, "\nLOCK TABLE") || strings.Contains(dryRun, "FOR SHARE") {
		t.Fatal("the default output must use a read-only transaction without row locks or writes")
	}

	snapshot := func() string {
		t.Helper()
		var result string
		err := conn.QueryRow(ctx, `
			SELECT jsonb_build_array(
				(SELECT jsonb_agg(CASE WHEN group_id = 70 THEN to_jsonb(g) - 'programme' ELSE to_jsonb(g) END ORDER BY group_id)
				 FROM katu_tt_groups AS g),
				(SELECT jsonb_agg(to_jsonb(s) ORDER BY url) FROM katu_tt_sources AS s),
				(SELECT jsonb_agg(to_jsonb(sg) ORDER BY id) FROM study_groups AS sg),
				(SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM group_timetable_entries AS e)
			)::text`).Scan(&result)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	assertProgramme := func(want string) {
		t.Helper()
		var got string
		if err := conn.QueryRow(ctx, "SELECT programme FROM public.katu_tt_groups WHERE group_id = 70").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("got programme %q, want %q", got, want)
		}
	}
	expectRejected := func(sql, reason string) {
		t.Helper()
		_, err := conn.Exec(ctx, sql)
		exec("ROLLBACK")
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("expected %s rejection, got %v", reason, err)
		}
	}

	before := snapshot()
	exec(dryRun)
	assertProgramme(oldLabel)
	if got := snapshot(); got != before {
		t.Fatal("dry run changed state")
	}

	for _, tc := range []struct{ label, mutate, restore string }{
		{"source checksum", "UPDATE public.katu_tt_sources SET sha256 = 'different'", "UPDATE public.katu_tt_sources SET sha256 = '" + archiveHash + "'"},
		{"lesson content hash", "UPDATE public.katu_tt_groups SET content_hash = 'different' WHERE group_id = 70", "UPDATE public.katu_tt_groups SET content_hash = '" + contentHash + "' WHERE group_id = 70"},
		{"group version", "UPDATE public.katu_tt_groups SET version = 2 WHERE group_id = 70", "UPDATE public.katu_tt_groups SET version = 1 WHERE group_id = 70"},
		{"lesson values with unchanged count", "UPDATE public.group_timetable_entries SET room = '4' WHERE source_key = '1|09:00'", "UPDATE public.group_timetable_entries SET room = '3' WHERE source_key = '1|09:00'"},
		{"lesson version", "UPDATE public.group_timetable_entries SET source_version = 2 WHERE source_key = '1|09:00'", "UPDATE public.group_timetable_entries SET source_version = 1 WHERE source_key = '1|09:00'"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			exec(tc.mutate)
			defer exec(tc.restore)
			expectRejected(dryRun, "preconditions failed")
			expectRejected(update, "preconditions failed")
			assertProgramme(oldLabel)
		})
	}

	exec(`CREATE FUNCTION public.touch_programme_check() RETURNS trigger LANGUAGE plpgsql AS $$
	      BEGIN
	          UPDATE public.study_groups SET updated_at = updated_at + interval '1 second' WHERE id = NEW.group_id;
	          UPDATE public.group_timetable_entries SET updated_at = updated_at + interval '1 second' WHERE group_id = NEW.group_id;
	          RETURN NEW;
	      END $$;
	      CREATE TRIGGER touch_programme_check BEFORE UPDATE OF programme ON public.katu_tt_groups
	      FOR EACH ROW EXECUTE FUNCTION public.touch_programme_check()`)
	expectRejected(update, "enabled UPDATE trigger or rule")
	expectRejected(dryRun, "enabled UPDATE trigger or rule")
	assertProgramme(oldLabel)
	exec("ALTER TABLE public.katu_tt_groups ENABLE REPLICA TRIGGER touch_programme_check")
	expectRejected(update, "enabled UPDATE trigger or rule")
	exec("ALTER TABLE public.katu_tt_groups DISABLE TRIGGER touch_programme_check")
	exec(`CREATE RULE touch_programme_rule AS ON UPDATE TO public.katu_tt_groups DO ALSO
	      UPDATE public.study_groups SET updated_at = updated_at + interval '1 second' WHERE id = NEW.group_id`)
	expectRejected(update, "enabled UPDATE trigger or rule")
	expectRejected(dryRun, "enabled UPDATE trigger or rule")
	assertProgramme(oldLabel)
	exec("ALTER TABLE public.katu_tt_groups DISABLE RULE touch_programme_rule")
	exec("SET session_replication_role = replica")
	expectRejected(dryRun, "session_replication_role = origin")
	expectRejected(update, "session_replication_role = origin")
	exec("SET session_replication_role = origin")

	peer, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close(ctx)
	withPeerTransaction := func(statement string, check func()) {
		t.Helper()
		tx, err := peer.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
		check()
	}
	withPeerTransaction("ALTER TABLE public.katu_tt_groups ENABLE TRIGGER touch_programme_check", func() {
		shortTimeout := strings.Replace(update, "lock_timeout = '2s'", "lock_timeout = '50ms'", 1)
		expectRejected(shortTimeout, "lock timeout")
	})
	if got := snapshot(); got != before {
		t.Fatal("a rejected write changed state")
	}

	// Both disabled hooks can remain installed because PostgreSQL will not
	// execute them in any replication role.
	exec(dryRun)
	withPeerTransaction("UPDATE public.katu_tt_groups SET programme = 'uncommitted' WHERE group_id = 71", func() {
		exec(update)
	})
	assertProgramme(newLabel)
	if got := snapshot(); got != before {
		t.Fatal("the CAS changed another group, source, lesson or group field")
	}
	expectRejected(update, "preconditions failed")
	assertProgramme(newLabel)
}
