package katutt

// Writing the exam schedules (migrations/20261208000200_katu_exams.sql). One source (an archive URL of the university
// page, or a file imported by hand) is written in one transaction: its old rows go, and so do the rows of the same
// groups and academic periods from every other source, then its rows are inserted. Re-importing a source is therefore
// idempotent, and the most recently imported schedule of a group wins (ApplyExams: a partial source, an unchanged one).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// Exam source kinds.
const (
	ExamSourceSite = "site"
	ExamSourceFile = "file"
)

// ExamApplyStats is what one write did.
type ExamApplyStats struct {
	SourceID int64 `json:"source_id"`
	Groups   int   `json:"groups"`
	Entries  int   `json:"entries"`
	Replaced int   `json:"replaced"`       // rows of other sources that this one replaced
	Kept     int   `json:"kept,omitempty"` // a partial source: its old rows of the groups it could not read
	// an unchanged source read again: the groups (and periods) a source imported after it has taken over stay there
	Superseded int `json:"superseded,omitempty"`
}

// ExamPeriod is the academic period of an exam date: the academic year's first calendar year and the term (the winter
// session, August…February, is term 1; March…July is term 2).
func ExamPeriod(d time.Time) (year, term int) {
	year = AcadStart(d)
	if d.Month() >= time.March && d.Month() <= time.July {
		return year, 2
	}
	return year, 1
}

// ApplyExams writes one parsed source. A source with no groups is refused (a parser that read nothing must not wipe
// the previous schedule). A partial source (res.Partial) replaces only the groups it read: its old rows of the other
// groups stay. A source read again with unchanged bytes (sha) does not take back the groups a source imported after
// it has replaced; changed bytes do: the newer file wins, a hand-imported one included.
func ApplyExams(ctx context.Context, kind, ref, institute, sha string, res ExamParseResult) (ExamApplyStats, error) {
	var st ExamApplyStats
	if len(res.Groups) == 0 {
		return st, errors.New("no exam schedules in the source")
	}
	stats, _ := json.Marshal(examStats(res))
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		st = ExamApplyStats{}
		// one writer at a time (the daily run and a hand import)
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('katu_exam_import'))`); err != nil {
			return err
		}
		var prevSHA string
		if err := tx.QueryRow(ctx, `select sha256 from katu_exam_sources where kind = $1 and ref = $2`, kind, clip(ref, 600)).Scan(&prevSHA); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		unchanged := prevSHA == sha
		if err := tx.QueryRow(ctx, `insert into katu_exam_sources (kind, ref, institute, sha256, stats) values ($1, $2, $3, $4, $5::jsonb)
			on conflict (kind, ref) do update set institute = excluded.institute, sha256 = excluded.sha256, stats = excluded.stats, imported_at = now()
			returning id`, kind, clip(ref, 600), clip(institute, 160), sha, string(stats)).Scan(&st.SourceID); err != nil {
			return err
		}
		var read []string
		for _, g := range res.Groups {
			read = append(read, g.Code)
		}
		if _, err := tx.Exec(ctx, `delete from katu_exam_entries where source_id = $1 and ($2 or code = any($3))`, st.SourceID, len(res.Partial) == 0, read); err != nil {
			return err
		}
		if len(res.Partial) > 0 {
			if err := tx.QueryRow(ctx, `select count(*) from katu_exam_entries where source_id = $1`, st.SourceID).Scan(&st.Kept); err != nil {
				return err
			}
		}
		// the groups and periods this source brings replace what other sources said about them
		type gp struct {
			code       string
			year, term int
		}
		seen := map[gp]bool{}
		var codes []string
		var years, terms []int
		for _, g := range res.Groups {
			for _, e := range g.Exams {
				y, t := ExamPeriod(e.Date)
				k := gp{g.Code, y, t}
				if !seen[k] {
					seen[k] = true
					codes, years, terms = append(codes, g.Code), append(years, y), append(terms, t)
				}
			}
		}
		held := map[gp]bool{}
		if unchanged {
			// the same bytes read again (a forced run): what a later source took over stays with it
			rows, err := tx.Query(ctx, `select distinct e.code, e.acad_year, e.term from katu_exam_entries e
				join unnest($1::text[], $2::int[], $3::int[]) as p(code, y, t) on e.code = p.code and e.acad_year = p.y and e.term = p.t
				where e.source_id <> $4`, codes, years, terms, st.SourceID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var k gp
				if err := rows.Scan(&k.code, &k.year, &k.term); err != nil {
					rows.Close()
					return err
				}
				held[k] = true
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			st.Superseded = len(held)
		} else {
			tag, err := tx.Exec(ctx, `delete from katu_exam_entries e using unnest($1::text[], $2::int[], $3::int[]) as p(code, y, t)
				where e.code = p.code and e.acad_year = p.y and e.term = p.t`, codes, years, terms)
			if err != nil {
				return err
			}
			st.Replaced = int(tag.RowsAffected())
		}
		var rows [][]any
		for _, g := range res.Groups {
			wrote := false
			for _, e := range g.Exams {
				if y, t := ExamPeriod(e.Date); held[gp{g.Code, y, t}] {
					continue
				}
				wrote = true
			}
			if !wrote {
				continue
			}
			st.Groups++
			var course any
			if g.Course >= 1 && g.Course <= 6 {
				course = g.Course
			}
			for _, e := range g.Exams {
				y, t := ExamPeriod(e.Date)
				if held[gp{g.Code, y, t}] {
					continue
				}
				var lf, lt any
				if e.LessonFrom > 0 {
					lf, lt = e.LessonFrom, e.LessonTo
				}
				rows = append(rows, []any{st.SourceID, g.Code, BaseCode(g.Code), y, t, e.Date, clip(e.Subject, maxSubject),
					lf, lt, clip(e.Slot, 40), clip(e.Room, maxExamRoom), clip(e.Teacher, maxExamTeacher), clip(e.Format, maxExamFormat),
					clip(e.Raw, maxExamRaw), e.ShowRaw, g.Lang, clip(g.Programme, maxProgramme), course, clip(g.File, 300), clip(g.Sheet, 120)})
			}
		}
		n, err := tx.CopyFrom(ctx, pgx.Identifier{"katu_exam_entries"}, []string{"source_id", "code", "base_code", "acad_year", "term",
			"exam_date", "subject", "lesson_from", "lesson_to", "slot", "room", "teacher", "format", "raw", "show_raw", "lang", "programme", "course",
			"source_file", "source_sheet"}, pgx.CopyFromRows(rows))
		st.Entries = int(n)
		return err
	})
	if err != nil {
		return ExamApplyStats{}, err
	}
	return st, nil
}

// examStats is the summary kept in katu_exam_sources.stats and katu_tt_sources.stats.
func examStats(res ExamParseResult) map[string]any {
	sheets, skipped := 0, 0
	var reasons []string
	for _, f := range res.Files {
		sheets += f.Sheets
		skipped += f.SheetsSkipped
		if f.Error != "" {
			reasons = append(reasons, f.File+": "+f.Error)
		}
		for _, s := range f.SheetReports {
			if s.Skipped != "" {
				reasons = append(reasons, f.File+" / "+s.Sheet+": "+s.Skipped)
			}
		}
	}
	if len(reasons) > 50 {
		reasons = reasons[:50]
	}
	return map[string]any{"files": len(res.Files), "sheets": sheets, "sheets_skipped": skipped, "groups": len(res.Groups),
		"entries": res.Entries(), "skipped": reasons, "notes": len(res.Notes), "partial": clipList(res.Partial, 50)}
}

func clipList(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// importExamLink downloads (when its link, date or bytes changed), parses and writes one exam archive of the page.
// Every outcome is recorded in katu_tt_sources; an error is returned for the run's counters only.
func (im *Importer) importExamLink(ctx context.Context, l Link, prev source, force bool, st *RunStats) error {
	sameDate := (prev.date == nil && l.Date == nil) || (prev.date != nil && l.Date != nil && prev.date.Equal(*l.Date))
	if !force && sameDate && prev.sha != nil && (prev.status == "ok" || prev.status == "unchanged" || prev.status == "skipped") {
		im.setSource(ctx, l.URL, "skipped", nil, "", nil)
		return nil
	}
	data, err := get(ctx, im.Client, l.URL, maxZipBytes)
	if err != nil {
		im.setSource(ctx, l.URL, "failed", nil, "download: "+err.Error(), nil)
		return fmt.Errorf("download: %v", err)
	}
	st.ExamDownloaded++
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if !force && prev.sha != nil && *prev.sha == sha {
		im.setSource(ctx, l.URL, "unchanged", &sha, "", nil)
		return nil
	}
	res, err := ParseExamArchive(data, im.Now())
	if err != nil {
		im.setSource(ctx, l.URL, "failed", nil, "archive: "+err.Error(), nil) // no hash: the next run tries again
		return fmt.Errorf("archive: %v", err)
	}
	stats := examStats(res)
	if len(res.Groups) == 0 {
		im.setSource(ctx, l.URL, "failed", nil, "no exam schedules in the archive", stats)
		return errors.New("no exam schedules in the archive")
	}
	ap, err := ApplyExams(ctx, ExamSourceSite, l.URL, l.Institute, sha, res)
	if err != nil {
		im.setSource(ctx, l.URL, "failed", nil, "save: "+err.Error(), stats)
		return fmt.Errorf("save: %v", err)
	}
	st.ExamGroups += ap.Groups
	st.ExamEntries += ap.Entries
	if len(res.Partial) > 0 {
		// written, but not ok: the admin sees why, the groups that were not read keep their rows, and with the hash
		// cleared the next run reads the archive again
		why := fmt.Sprintf("partial: %d groups imported, %d old rows kept; %s", ap.Groups, ap.Kept, strings.Join(res.Partial, "; "))
		none := "" // the stored hash goes: the archive that was ok before must not count as unchanged when it returns
		im.setSource(ctx, l.URL, "failed", &none, why, stats)
		return errors.New(clip(why, 300))
	}
	im.setSource(ctx, l.URL, "ok", &sha, "", stats)
	return nil
}
