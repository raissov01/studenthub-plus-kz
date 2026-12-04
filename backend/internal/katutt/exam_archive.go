package katutt

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ExamFileReport is what one workbook gave (the CLI table and katu_exam_sources.stats).
type ExamFileReport struct {
	File          string            `json:"file"`
	Sheets        int               `json:"sheets"`
	SheetsSkipped int               `json:"sheets_skipped"`
	Groups        int               `json:"groups"`
	Entries       int               `json:"entries"`
	Error         string            `json:"error,omitempty"` // the workbook could not be read at all
	SheetReports  []ExamSheetReport `json:"sheet_reports"`
}

// ExamParseResult is one source (an archive, a workbook, a directory of workbooks), parsed.
type ExamParseResult struct {
	Groups  []ExamGroup      `json:"groups"` // one per code: the sheets of one code merged
	Files   []ExamFileReport `json:"files"`
	Skipped []string         `json:"skipped,omitempty"` // archive entries that are not workbooks
	Notes   []string         `json:"notes,omitempty"`
	// Partial: why some of the source could not be read (an unreadable workbook, a sheet with group codes and dates
	// but no exams, a broken archive). Writing a partial source replaces only the groups it did read.
	Partial []string `json:"partial,omitempty"`
}

// Entries counts the exams of all groups.
func (r ExamParseResult) Entries() int {
	n := 0
	for _, g := range r.Groups {
		n += len(g.Exams)
	}
	return n
}

// ParseExamWorkbook parses every sheet of one exam workbook.
func ParseExamWorkbook(f File, now time.Time) ([]ExamGroup, ExamFileReport) {
	rep := ExamFileReport{File: f.Name, SheetReports: []ExamSheetReport{}}
	sheets, err := ReadExamWorkbook(f.Name, f.Data)
	if err != nil {
		rep.Error = "unreadable workbook: " + err.Error()
		return nil, rep
	}
	o := ParseOptions{File: f.Name, AcadStart: AcadStart(now.In(Almaty))}
	var out []ExamGroup
	for _, sh := range sheets {
		gs, sr := ParseExamSheet(sh, o)
		rep.Sheets++
		if sr.Skipped != "" {
			rep.SheetsSkipped++
		}
		rep.Groups += sr.Groups
		rep.Entries += sr.Entries
		rep.SheetReports = append(rep.SheetReports, sr)
		out = append(out, gs...)
	}
	// one workbook is one course: a code of another admission year where nearly all codes share one is odd too
	years := map[string]int{}
	for _, g := range out {
		years[g.Code[7:9]]++
	}
	top, topN := "", 0
	for y, n := range years {
		if n > topN {
			top, topN = y, n
		}
	}
	if len(out) >= 5 && topN*10 >= len(out)*8 {
		for i := range out {
			if out[i].Code[7:9] != top {
				out[i].Odd = true
			}
		}
	}
	return out, rep
}

// ParseExamArchive unpacks and parses an exam archive.
func ParseExamArchive(data []byte, now time.Time) (ExamParseResult, error) {
	files, entries, err := UnzipEntries(data)
	var skipped []string
	for _, e := range entries {
		skipped = append(skipped, e.String())
	}
	if err != nil && len(files) == 0 {
		return ExamParseResult{Skipped: skipped}, err
	}
	res := ParseExamFiles(files, now)
	res.Skipped = skipped
	for _, e := range entries {
		if e.Workbook { // a workbook that is too large or unreadable; other entries (a .pdf) are no schedule
			res.Partial = append(res.Partial, "archive: "+e.String())
		}
	}
	if err != nil {
		res.Notes = append(res.Notes, err.Error())
		res.Partial = append(res.Partial, "archive: "+err.Error())
	}
	return res, nil
}

// ParseExamFiles parses workbooks that make up one source. A code found in several sheets gets the union of their
// exams (the same date, subject and lesson once); two sheets that disagree about one exam keep both and say so.
func ParseExamFiles(files []File, now time.Time) ExamParseResult {
	var res ExamParseResult
	var all []ExamGroup
	for _, f := range files {
		gs, rep := ParseExamWorkbook(f, now)
		res.Files = append(res.Files, rep)
		all = append(all, gs...)
		if rep.Error != "" {
			res.Partial = append(res.Partial, f.Name+": "+rep.Error)
		}
		for _, sr := range rep.SheetReports {
			if brokenSheet(sr.Skipped) {
				res.Partial = append(res.Partial, f.Name+" / "+sr.Sheet+": "+sr.Skipped)
			}
		}
	}
	res.Groups, res.Notes = mergeExamGroups(all)
	return res
}

// brokenSheet: a sheet skipped although it has group codes and dates, or group codes and exam cells (its groups'
// exams were lost), unlike an empty sheet or one that is no exam schedule.
// A sheet whose dates are all outside the academic year (last year's sheet left in the archive) is stale, not broken.
func brokenSheet(reason string) bool {
	return strings.HasPrefix(reason, reasonBadDates) || strings.HasPrefix(reason, reasonNoExams) || strings.HasPrefix(reason, reasonCodesNoDates)
}

func mergeExamGroups(all []ExamGroup) ([]ExamGroup, []string) {
	by := map[string]*ExamGroup{}
	var order []string
	var notes []string
	for _, g := range all {
		cur, ok := by[g.Code]
		if ok && cur.Odd != g.Odd {
			// one sheet has the code among its own cohort, the other most likely by a typo: the first one wins
			if cur.Odd {
				notes = append(notes, fmt.Sprintf("group %s: sheet «%s» kept, «%s» (an odd admission year there) dropped", g.Code, g.Sheet, cur.Sheet))
				x := g
				x.Exams = append([]Exam(nil), g.Exams...)
				by[g.Code] = &x
			} else {
				notes = append(notes, fmt.Sprintf("group %s: sheet «%s» kept, «%s» (an odd admission year there) dropped", g.Code, cur.Sheet, g.Sheet))
			}
			continue
		}
		if !ok {
			x := g
			x.Exams = append([]Exam(nil), g.Exams...)
			by[g.Code] = &x
			order = append(order, g.Code)
			continue
		}
		have := map[string]bool{}
		subjDay := map[string]string{}
		for _, e := range cur.Exams {
			have[examKey(e)] = true
			subjDay[e.Date.Format("2006-01-02")+"|"+e.Subject] = e.Slot
		}
		added := 0
		for _, e := range g.Exams {
			if have[examKey(e)] {
				continue
			}
			if slot, clash := subjDay[e.Date.Format("2006-01-02")+"|"+e.Subject]; clash {
				notes = append(notes, fmt.Sprintf("group %s: «%s» on %s has lessons %s in «%s» and %s in «%s»; both kept",
					g.Code, e.Subject, e.Date.Format("02.01.2006"), slot, cur.Sheet, e.Slot, g.Sheet))
			}
			cur.Exams = append(cur.Exams, e)
			added++
		}
		if added > 0 {
			notes = append(notes, fmt.Sprintf("group %s is in sheets «%s» and «%s»: %d exams added from the second", g.Code, cur.Sheet, g.Sheet, added))
		}
		if g.From != nil && (cur.From == nil || g.From.Before(*cur.From)) {
			cur.From = g.From
		}
		if g.To != nil && (cur.To == nil || g.To.After(*cur.To)) {
			cur.To = g.To
		}
		sortExams(cur.Exams)
	}
	sort.Strings(order)
	out := make([]ExamGroup, 0, len(order))
	for _, c := range order {
		out = append(out, *by[c])
	}
	return out, notes
}
