package katutt

// The import run: page -> links -> archives (only the changed ones) -> groups -> group timetable rows.
//
// Idempotent by construction: a class's key in its group is weekday|start (one row of the sheet is one hour, so
// one group has at most one class starting at a given time); a group whose classes hash the same as last time is
// not written at all; a changed group gets version + 1, and only the changed rows are inserted / updated / deleted,
// so one-day changes of unchanged classes survive. Nothing a starosta wrote is ever read or written here: the
// importer only touches study_groups / group_timetable_entries rows with source = 'katu_official'.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/subgroup"
)

// University is the university name of the official groups (the frontend's SEIFULLIN).
const University = "Сейфуллин университеті"

// MaxEntries mirrors groups.MaxEntries (a group's weekly classes).
const MaxEntries = 120

// Importer holds what a run needs; tests replace the client, the page URL and the clock.
type Importer struct {
	Client  *http.Client
	PageURL string
	Now     func() time.Time
}

// Default is the production importer.
var Default = &Importer{Client: NewClient(), PageURL: PageURL, Now: time.Now}

// ErrBusy: another run is in progress.
var ErrBusy = errors.New("an import is already running")

// RunStats is what a run reports (also stored in katu_tt_runs.stats).
type RunStats struct {
	RunID      int64 `json:"run_id"`
	Links      int   `json:"links"`
	Institutes int   `json:"institutes"` // lesson archives on the page
	Downloaded int   `json:"downloaded"`
	Skipped    int   `json:"skipped"` // same link and date as the last good run
	Unchanged  int   `json:"unchanged"`
	Failed     int   `json:"failed"`
	Files      int   `json:"files"`
	Sheets     int   `json:"sheets"`
	Groups     int   `json:"groups"`
	Entries    int   `json:"entries"`
	NewGroups  int   `json:"new_groups"`
	Changed    int   `json:"changed_groups"`
	Stale      int   `json:"stale_groups"`
	Problems   int   `json:"problems"`
	Notified   int   `json:"notified"`
	// exam archives («Расписание экзаменов»): their failures (a link to a host that does not resolve) are kept in
	// katu_tt_sources and here, never in the run's problems, so the lesson import's status does not depend on them
	ExamArchives   int `json:"exam_archives"`
	ExamDownloaded int `json:"exam_downloaded"`
	ExamFailed     int `json:"exam_failed"`
	ExamGroups     int `json:"exam_groups"`
	ExamEntries    int `json:"exam_entries"`
}

// change is one official group whose classes changed: who to tell after the commit.
type change struct {
	groupID  int64
	code     string
	baseCode string
	version  int
	lines    []diffLine
}

type diffLine struct {
	op     string // add | del | edit
	before Lesson
	after  Lesson
}

// Run imports once. trigger: timer | admin | cli; by: the admin who pressed «import now»; force: download and
// parse every archive even when its link, date and content are the same as last time.
func (im *Importer) Run(ctx context.Context, trigger string, by *int64, force bool) (st RunStats, err error) {
	var runID int64
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		// a run that died without finishing (a restart) does not block the next one forever
		if _, err := tx.Exec(ctx, `update katu_tt_runs set status = 'failed', finished_at = now(),
			problems = problems || '[{"reason":"interrupted"}]'::jsonb where status = 'running' and started_at < now() - interval '30 minutes'`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `insert into katu_tt_runs (trigger, by_user) select $1, $2
			where not exists (select 1 from katu_tt_runs where status = 'running') returning id`, trigger, by).Scan(&runID)
	})
	if errors.Is(err, pgx.ErrNoRows) || isUnique(err) {
		return st, ErrBusy
	}
	if err != nil {
		return st, err
	}
	st.RunID = runID
	var problems []Problem
	var changes []change
	status := "ok"
	// a bug in the parser on some new layout is a failed run in the report, never a crashed server
	defer func() {
		if r := recover(); r != nil {
			log.Printf("katutt: run %d panic: %v", runID, r)
			problems = append(problems, Problem{Reason: fmt.Sprintf("import stopped by an internal error: %v", r)})
			st.Problems = len(problems)
			im.finish(context.WithoutCancel(ctx), runID, "failed", st, problems)
			err = fmt.Errorf("import panic: %v", r)
		}
	}()
	page, err := get(ctx, im.Client, im.PageURL, maxPageBytes)
	if err != nil {
		problems = append(problems, Problem{Reason: "the university page: " + err.Error()})
		st.Problems = len(problems)
		im.finish(ctx, runID, "failed", st, problems)
		return st, nil
	}
	links := Discover(page, im.PageURL)
	st.Links = len(links)
	// the state of the last run, read before this run records the page's dates
	prev, err := loadSources(ctx)
	if err != nil {
		problems = append(problems, Problem{Reason: "read sources: " + err.Error()})
		st.Problems = len(problems)
		im.finish(context.WithoutCancel(ctx), runID, "failed", st, problems)
		return st, err
	}
	if err := im.recordLinks(ctx, links); err != nil {
		problems = append(problems, Problem{Reason: "save links: " + err.Error()})
	}
	var exams []Link
	for _, l := range links {
		if l.Kind == "exams" {
			exams = append(exams, l) // after the class timetables: they come first within the run's time budget
			continue
		}
		if l.Kind != "lessons" {
			im.setSource(ctx, l.URL, "skipped", nil, "", nil) // distance archives: listed in the report, not imported
			continue
		}
		st.Institutes++
		ch, ps, err := im.importLink(ctx, l, prev[l.URL], force, &st)
		problems = append(problems, ps...)
		changes = append(changes, ch...)
		if err != nil {
			st.Failed++
			problems = append(problems, Problem{Institute: l.Institute, Reason: err.Error()})
		}
	}
	for _, l := range exams {
		st.ExamArchives++
		if err := im.importExamLink(ctx, l, prev[l.URL], force, &st); err != nil {
			st.ExamFailed++
			log.Printf("katutt: exams %s: %v", l.URL, err)
		}
	}
	if st.Institutes == 0 {
		problems = append(problems, Problem{Reason: "no lesson timetable links found on the page (the page layout changed?)"})
	}
	st.Problems = len(problems)
	switch {
	case st.Institutes == 0 || st.Failed == st.Institutes:
		status = "failed"
	case len(problems) > 0:
		status = "partial"
	}
	im.finish(ctx, runID, status, st, problems)
	st.Notified = notifyChanges(context.WithoutCancel(ctx), changes)
	if st.Notified > 0 {
		_ = db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `update katu_tt_runs set stats = stats || jsonb_build_object('notified', $2::int) where id = $1`, runID, st.Notified)
			return err
		})
	}
	return st, nil
}

func isUnique(err error) bool { return err != nil && strings.Contains(err.Error(), "23505") }

func (im *Importer) finish(ctx context.Context, runID int64, status string, st RunStats, problems []Problem) {
	ctx = context.WithoutCancel(ctx) // a run past its timeout must still close its row
	if problems == nil {
		problems = []Problem{}
	}
	if len(problems) > 500 {
		problems = append(problems[:500], Problem{Reason: fmt.Sprintf("… and %d more", len(problems)-500)})
	}
	sj, _ := json.Marshal(st)
	pj, _ := json.Marshal(problems)
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update katu_tt_runs set status = $2, finished_at = now(), stats = $3::jsonb, problems = $4::jsonb where id = $1`,
			runID, status, string(sj), string(pj))
		return err
	})
	if err != nil {
		log.Printf("katutt: finish run %d: %v", runID, err)
	}
	// keep the report of the last 60 runs
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from katu_tt_runs where id < (select min(id) from (select id from katu_tt_runs order by id desc limit 60) x)`)
		return err
	})
}

// recordLinks upserts every link of the page; links that disappeared become «gone».
func (im *Importer) recordLinks(ctx context.Context, links []Link) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		urls := make([]string, 0, len(links))
		for _, l := range links {
			urls = append(urls, l.URL)
			if _, err := tx.Exec(ctx, `insert into katu_tt_sources (url, kind, institute, label_date, seen_at) values ($1, $2, $3, $4, now())
				on conflict (url) do update set kind = excluded.kind, institute = excluded.institute, label_date = excluded.label_date, seen_at = now(),
				status = case when katu_tt_sources.status = 'gone' then 'new' else katu_tt_sources.status end`,
				l.URL, l.Kind, l.Institute, l.Date); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `update katu_tt_sources set status = 'gone' where not (url = any($1))`, urls)
		return err
	})
}

type source struct {
	status  string
	sha     *string
	date    *time.Time
	recheck *time.Time
}

// importLink downloads (when needed), parses and applies one institute's archive.
func loadSources(ctx context.Context) (map[string]source, error) {
	out := map[string]source{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select url, status, sha256, label_date, recheck_on from katu_tt_sources`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u string
			var s source
			if err := rows.Scan(&u, &s.status, &s.sha, &s.date, &s.recheck); err != nil {
				return err
			}
			out[u] = s
		}
		return rows.Err()
	})
	return out, err
}

func (im *Importer) importLink(ctx context.Context, l Link, prev source, force bool, st *RunStats) ([]change, []Problem, error) {
	sameDate := (prev.date == nil && l.Date == nil) || (prev.date != nil && l.Date != nil && prev.date.Equal(*l.Date))
	// a period sheet takes over today: parse again although nothing changed on the page
	nl := im.Now().In(Almaty)
	today := time.Date(nl.Year(), nl.Month(), nl.Day(), 0, 0, 0, 0, time.UTC)
	if prev.recheck != nil && !today.Before(*prev.recheck) {
		force = true
	}
	// «downloads only when the link or the date changed»: the link is the key; the date is the label next to it
	if !force && sameDate && prev.sha != nil && (prev.status == "ok" || prev.status == "unchanged" || prev.status == "skipped") {
		st.Skipped++
		im.setSource(ctx, l.URL, "skipped", nil, "", nil)
		return nil, nil, nil
	}
	data, err := get(ctx, im.Client, l.URL, maxZipBytes)
	if err != nil {
		im.setSource(ctx, l.URL, "failed", nil, "download: "+err.Error(), nil)
		return nil, nil, fmt.Errorf("download: %v", err)
	}
	st.Downloaded++
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if !force && prev.sha != nil && *prev.sha == sha {
		st.Unchanged++
		im.setSource(ctx, l.URL, "unchanged", &sha, "", nil)
		return nil, nil, nil
	}
	res, err := ParseArchive(l.Institute, data, im.Now())
	if err != nil {
		im.setSource(ctx, l.URL, "failed", nil, "archive: "+err.Error(), nil) // no hash: the next run tries again
		return nil, nil, fmt.Errorf("archive: %v", err)
	}
	st.Files += res.Files
	st.Sheets += res.Sheets
	if len(res.Groups) == 0 {
		im.setSource(ctx, l.URL, "failed", nil, "no group timetables in the archive", nil)
		return nil, res.Problems, errors.New("no group timetables in the archive")
	}
	var changes []change
	var aps []Problem
	var local RunStats // counted only when the transaction commits
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		local = RunStats{}
		changes, aps, e = applyInstitute(ctx, tx, l, res.Groups, im.Now(), &local)
		return e
	})
	if err != nil {
		im.setSource(ctx, l.URL, "failed", nil, "save: "+err.Error(), nil)
		return nil, res.Problems, fmt.Errorf("save: %v", err)
	}
	st.Groups += local.Groups
	st.Entries += local.Entries
	st.NewGroups += local.NewGroups
	st.Changed += local.Changed
	st.Stale += local.Stale
	stats := map[string]any{"files": res.Files, "sheets": res.Sheets, "groups": len(res.Groups), "problems": len(res.Problems) + len(aps)}
	im.setSource(ctx, l.URL, "ok", &sha, "", stats)
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update katu_tt_sources set recheck_on = $2 where url = $1`, l.URL, dateOrNil(res.Recheck))
		return err
	}); err != nil {
		log.Printf("katutt: recheck %s: %v", l.URL, err)
	}
	return changes, append(res.Problems, aps...), nil
}

// setSource records a link's state. sha nil keeps the stored hash; a pointer to "" clears it (the next run reads the
// archive again, whatever its bytes).
func (im *Importer) setSource(ctx context.Context, url, status string, sha *string, errText string, stats map[string]any) {
	ctx = context.WithoutCancel(ctx)
	var sj any
	if stats != nil {
		b, _ := json.Marshal(stats)
		sj = string(b)
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update katu_tt_sources set status = $2,
			fetched_at = case when $2 in ('ok', 'unchanged', 'failed') then now() else fetched_at end,
			changed_at = case when $2 = 'ok' and sha256 is distinct from $3 then now() else changed_at end,
			sha256 = case when $3 = '' then null else coalesce($3, sha256) end, error = nullif($4, ''), stats = coalesce($5::jsonb, stats) where url = $1`,
			url, status, sha, clip(errText, 500), sj)
		return err
	})
	if err != nil {
		log.Printf("katutt: source %s: %v", url, err)
	}
}

// lessonKey is a class's key within its group.
// lessonKey: weekday|start; a class of one subgroup adds its letter («2|11:00|A»), because two subgroups of a group
// can have different classes at the same hour. Classes without a marker keep the key they always had.
func lessonKey(l Lesson) string {
	if l.Subgroup != "" {
		return fmt.Sprintf("%d|%s|%s", l.Weekday, l.Starts, l.Subgroup)
	}
	return fmt.Sprintf("%d|%s", l.Weekday, l.Starts)
}

func lessonsHash(ls []Lesson) string {
	b, _ := json.Marshal(ls)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:16])
}

const joinAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// a join code nobody is ever told (official groups cannot be joined; the column is required)
func officialJoinCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = joinAlphabet[int(b[i])%len(joinAlphabet)]
	}
	return string(b)
}

// applyInstitute writes one institute's groups. Groups of the institute missing from the archive are marked stale.
func applyInstitute(ctx context.Context, tx pgx.Tx, l Link, groups []GroupTT, now time.Time, st *RunStats) ([]change, []Problem, error) {
	var changes []change
	var problems []Problem
	seen := make([]string, 0, len(groups))
	for _, g := range groups {
		lessons := uniqueLessons(g.Lessons)
		if len(lessons) > MaxEntries {
			problems = append(problems, Problem{Institute: l.Institute, File: g.File, Sheet: g.Sheet,
				Reason: fmt.Sprintf("group %s: %d classes, only the first %d kept", g.Code, len(lessons), MaxEntries)})
			lessons = lessons[:MaxEntries]
		}
		if len(lessons) < len(g.Lessons) && len(g.Lessons) <= MaxEntries {
			problems = append(problems, Problem{Institute: l.Institute, File: g.File, Sheet: g.Sheet,
				Reason: fmt.Sprintf("group %s: two classes start at the same time, one kept", g.Code)})
		}
		seen = append(seen, g.Code)
		st.Groups++
		st.Entries += len(lessons)
		ch, isNew, err := applyGroup(ctx, tx, l, g, lessons)
		if err != nil {
			return nil, nil, fmt.Errorf("group %s: %w", g.Code, err)
		}
		if isNew {
			st.NewGroups++
		}
		if ch != nil {
			st.Changed++
			changes = append(changes, *ch)
		}
	}
	tag, err := tx.Exec(ctx, `update katu_tt_groups set stale = true where institute = $1 and not (code = any($2)) and not stale`, l.Institute, seen)
	if err != nil {
		return nil, nil, err
	}
	st.Stale += int(tag.RowsAffected())
	return changes, problems, nil
}

func uniqueLessons(ls []Lesson) []Lesson {
	seen := map[string]bool{}
	out := make([]Lesson, 0, len(ls))
	for _, l := range ls {
		k := lessonKey(l)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, l)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Weekday != out[j].Weekday {
			return out[i].Weekday < out[j].Weekday
		}
		return out[i].Starts < out[j].Starts
	})
	return out
}

func dateOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format("2006-01-02")
}

// applyGroup upserts one official group. It returns the change for the alerts (nil when the classes are the same
// or the group is new) and whether the group was created.
func applyGroup(ctx context.Context, tx pgx.Tx, l Link, g GroupTT, lessons []Lesson) (*change, bool, error) {
	hash := lessonsHash(lessons)
	var gid int64
	var oldHash string
	var version int
	err := tx.QueryRow(ctx, `select group_id, content_hash, version from katu_tt_groups where code = $1 for update`, g.Code).Scan(&gid, &oldHash, &version)
	isNew := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !isNew {
		return nil, false, err
	}
	var course any
	if g.Course >= 1 && g.Course <= 6 {
		course = g.Course
	}
	meta := []any{g.Code, BaseCode(g.Code), clip(l.Institute, 160), course, clip(g.Programme, 160), g.Lang, dateOrNil(g.From), dateOrNil(g.To),
		l.URL, clip(g.File, 300), clip(g.Sheet, 120)}
	if isNew {
		if err := tx.QueryRow(ctx, `insert into study_groups (university, name, join_code, source) values ($1, $2, $3, 'katu_official') returning id`,
			University, g.Code, officialJoinCode()).Scan(&gid); err != nil {
			return nil, false, err
		}
		if _, err := tx.Exec(ctx, `insert into katu_tt_groups (group_id, code, base_code, institute, course, programme, lang, valid_from, valid_to,
			source_url, source_file, source_sheet, content_hash) values ($12, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $13)`,
			append(meta, gid, hash)...); err != nil {
			return nil, false, err
		}
		version = 1
	} else {
		if _, err := tx.Exec(ctx, `update katu_tt_groups set base_code = $2, institute = $3, course = $4, programme = $5, lang = $6, valid_from = $7,
			valid_to = $8, source_url = $9, source_file = $10, source_sheet = $11, checked_at = now(), stale = false where code = $1`, meta...); err != nil {
			return nil, false, err
		}
		if oldHash == hash {
			return nil, false, nil
		}
		version++
		if _, err := tx.Exec(ctx, `update katu_tt_groups set content_hash = $2, version = $3, changed_at = now() where group_id = $1`, gid, hash, version); err != nil {
			return nil, false, err
		}
		if _, err := tx.Exec(ctx, `update study_groups set updated_at = now() where id = $1`, gid); err != nil {
			return nil, false, err
		}
	}
	// the rows as they are
	rows, err := tx.Query(ctx, `select id, source_key, weekday, to_char(starts, 'HH24:MI'), to_char(ends, 'HH24:MI'), subject, room, teacher, kind, parity, subgroup, subject_raw
		from group_timetable_entries where group_id = $1 and source = 'katu_official'`, gid)
	if err != nil {
		return nil, false, err
	}
	type row struct {
		id int64
		l  Lesson
	}
	have := map[string]row{}
	for rows.Next() {
		var r row
		var key string
		if err := rows.Scan(&r.id, &key, &r.l.Weekday, &r.l.Starts, &r.l.Ends, &r.l.Subject, &r.l.Room, &r.l.Teacher, &r.l.Kind, &r.l.Parity, &r.l.Subgroup, &r.l.Raw); err != nil {
			rows.Close()
			return nil, false, err
		}
		have[key] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	ref := clip(g.File+" / "+g.Sheet, 300)
	var lines []diffLine
	want := map[string]bool{}
	for _, ls := range lessons {
		want[lessonKey(ls)] = true
	}
	// Before subgroups a cell with a marker («Python (А)», or both subgroups' subjects) was one class keyed weekday|start.
	// Its rows are moved to the new keys in place, with no diff line: nothing changed for the student, so the first
	// import after this change must not alert anyone.
	legacySubject := map[string]string{} // old key -> the old row's subject key, while its split parts are still arriving
	for _, ls := range lessons {
		k := lessonKey(ls)
		old, ok := have[k]
		if !ok && ls.Subgroup != "" {
			lk := fmt.Sprintf("%d|%s", ls.Weekday, ls.Starts)
			raw := subgroup.SubjectKey(ls.Raw)
			if leg, lok := have[lk]; lok && !want[lk] && leg.l.Subgroup == "" && raw != "" && strings.Contains(subgroup.SubjectKey(leg.l.Subject), raw) {
				if _, err := tx.Exec(ctx, `update group_timetable_entries set source_key = $2, ends = $3, subject = $4, room = $5, teacher = $6, kind = $7,
					parity = $8, source_version = $9, source_ref = $10, subgroup = $11, subject_raw = $12, updated_at = now() where id = $1`,
					leg.id, k, ls.Ends, ls.Subject, ls.Room, ls.Teacher, ls.Kind, ls.Parity, version, ref, ls.Subgroup, ls.Raw); err != nil {
					return nil, false, err
				}
				legacySubject[lk] = subgroup.SubjectKey(leg.l.Subject)
				delete(have, lk)
				continue
			}
			if ls2, seen := legacySubject[lk]; seen && strings.Contains(ls2, raw) && raw != "" {
				// the other half of a split cell whose old row was moved above: it was part of the old text
				if _, err := tx.Exec(ctx, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, room, teacher, kind, parity,
					source, source_key, source_version, source_ref, subgroup, subject_raw) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'katu_official', $10, $11, $12, $13, $14)`,
					gid, ls.Weekday, ls.Starts, ls.Ends, ls.Subject, ls.Room, ls.Teacher, ls.Kind, ls.Parity, k, version, ref, ls.Subgroup, ls.Raw); err != nil {
					return nil, false, err
				}
				continue
			}
		}
		switch {
		case !ok:
			if _, err := tx.Exec(ctx, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, room, teacher, kind, parity,
				source, source_key, source_version, source_ref, subgroup, subject_raw) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'katu_official', $10, $11, $12, $13, $14)`,
				gid, ls.Weekday, ls.Starts, ls.Ends, ls.Subject, ls.Room, ls.Teacher, ls.Kind, ls.Parity, k, version, ref, ls.Subgroup, ls.Raw); err != nil {
				return nil, false, err
			}
			lines = append(lines, diffLine{op: "add", after: ls})
		case old.l != ls:
			if _, err := tx.Exec(ctx, `update group_timetable_entries set ends = $2, subject = $3, room = $4, teacher = $5, kind = $6, parity = $7,
				source_version = $8, source_ref = $9, subgroup = $10, subject_raw = $11, updated_at = now() where id = $1`,
				old.id, ls.Ends, ls.Subject, ls.Room, ls.Teacher, ls.Kind, ls.Parity, version, ref, ls.Subgroup, ls.Raw); err != nil {
				return nil, false, err
			}
			lines = append(lines, diffLine{op: "edit", before: old.l, after: ls})
		}
	}
	var gone []int64
	for k, r := range have {
		if !want[k] {
			gone = append(gone, r.id)
			lines = append(lines, diffLine{op: "del", before: r.l})
		}
	}
	if len(gone) > 0 {
		if _, err := tx.Exec(ctx, `delete from group_timetable_entries where id = any($1) and source = 'katu_official'`, gone); err != nil {
			return nil, false, err
		}
	}
	if isNew || len(lines) == 0 {
		return nil, isNew, nil
	}
	sort.SliceStable(lines, func(i, j int) bool {
		a, b := lines[i].after, lines[j].after
		if lines[i].op == "del" {
			a = lines[i].before
		}
		if lines[j].op == "del" {
			b = lines[j].before
		}
		if a.Weekday != b.Weekday {
			return a.Weekday < b.Weekday
		}
		return a.Starts < b.Starts
	})
	return &change{groupID: gid, code: g.Code, baseCode: BaseCode(g.Code), version: version, lines: lines}, false, nil
}
