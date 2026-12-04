package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/katutt"
)

// examFileResult is one source of import-exams: what was parsed and what was written.
type examFileResult struct {
	Path    string                 `json:"path"`
	Parse   katutt.ExamParseResult `json:"parse"`
	Written *katutt.ExamApplyStats `json:"written,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

func importExams(args []string) int {
	fs := flag.NewFlagSet("import-exams", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "parse and report only, write nothing")
	asJSON := fs.Bool("json", false, "print the parse result (every group's exams) as JSON")
	institute := fs.String("institute", "", "the institute's name, kept with the source")
	date := fs.String("date", "", "the import date (YYYY-MM-DD, default today): the academic year of dates written without one")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: katu-tt import-exams [-dry-run] [-json] [-institute name] file-or-dir ...")
		fmt.Fprintln(os.Stderr, "Each workbook or archive is one source, keyed by its file name and -institute (without it: name + content hash).")
		fmt.Fprintln(os.Stderr, "The newest import of a group wins: a later changed archive on the university page replaces a hand import of the same groups.")
		fs.PrintDefaults()
	}
	_ = fs.Parse(args)
	if fs.NArg() == 0 {
		fs.Usage()
		return 2
	}
	now := time.Now()
	if *date != "" {
		t, err := time.ParseInLocation("2006-01-02", *date, katutt.Almaty)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bad -date")
			return 2
		}
		now = t.Add(12 * time.Hour)
	}
	var paths []string
	for _, a := range fs.Args() {
		fi, err := os.Stat(a)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if !fi.IsDir() {
			paths = append(paths, a)
			continue
		}
		_ = filepath.WalkDir(a, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && examFile(p) {
				paths = append(paths, p)
			}
			return nil
		})
	}
	sort.Strings(paths)
	ctx := context.Background()
	failed := 0
	var results []examFileResult
	for _, p := range paths {
		r := examFileResult{Path: p}
		if !examFile(p) {
			r.Error = "not an .xls, .xlsx or .zip file"
			failed++
			results = append(results, r)
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			r.Error = err.Error()
			failed++
			results = append(results, r)
			continue
		}
		name := filepath.Base(p)
		if strings.EqualFold(filepath.Ext(p), ".zip") {
			r.Parse, err = katutt.ParseExamArchive(data, now)
		} else {
			r.Parse = katutt.ParseExamFiles([]katutt.File{{Name: name, Data: data}}, now)
		}
		switch {
		case err != nil:
			r.Error = err.Error()
		case len(r.Parse.Groups) == 0:
			r.Error = "no exam schedules found"
		case !*dry:
			sum := sha256.Sum256(data)
			sha := hex.EncodeToString(sum[:])
			ap, err := katutt.ApplyExams(ctx, katutt.ExamSourceFile, examSourceRef(name, *institute, sha), *institute, sha, r.Parse)
			if err != nil {
				r.Error = "save: " + err.Error()
			} else {
				r.Written = &ap
			}
		}
		if r.Error != "" {
			failed++
		}
		results = append(results, r)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", " ")
		_ = enc.Encode(results)
	} else {
		printExamResults(results, *dry)
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// examSourceRef is a hand-imported source's key: the file name and the institute, so that a corrected file of the
// same name replaces its predecessor; without an institute the content's hash takes its place (the same file again
// replaces itself, another file of the same name is another source).
func examSourceRef(name, institute, sha string) string {
	if institute = strings.TrimSpace(institute); institute != "" {
		return name + " (" + institute + ")"
	}
	return name + " #" + sha[:min(12, len(sha))]
}

func examFile(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".xls", ".xlsx", ".zip":
		return !strings.HasPrefix(filepath.Base(p), "~$")
	}
	return false
}

func printExamResults(results []examFileResult, dry bool) {
	tg, te := 0, 0
	for _, r := range results {
		fmt.Printf("%s\n", r.Path)
		for _, f := range r.Parse.Files {
			fmt.Printf("  %s: sheets %d (skipped %d), groups %d, entries %d\n", f.File, f.Sheets, f.SheetsSkipped, f.Groups, f.Entries)
			if f.Error != "" {
				fmt.Printf("    ! %s\n", f.Error)
			}
			for _, s := range f.SheetReports {
				if s.Skipped != "" {
					fmt.Printf("    - sheet «%s» skipped: %s\n", s.Sheet, s.Skipped)
				}
				for _, n := range s.Notes {
					fmt.Printf("    · sheet «%s»: %s\n", s.Sheet, n)
				}
			}
		}
		for _, n := range r.Parse.Notes {
			fmt.Printf("  · %s\n", n)
		}
		for _, n := range r.Parse.Partial {
			fmt.Printf("  ! partly unreadable (only the groups read are replaced): %s\n", n)
		}
		g, e := len(r.Parse.Groups), r.Parse.Entries()
		tg += g
		te += e
		switch {
		case r.Error != "":
			fmt.Printf("  FAILED: %s\n", r.Error)
		case r.Written != nil:
			fmt.Printf("  written: groups %d, entries %d (replaced %d rows of other sources), source #%d\n", r.Written.Groups, r.Written.Entries, r.Written.Replaced, r.Written.SourceID)
			if r.Written.Kept > 0 {
				fmt.Printf("  kept %d old rows of the groups that could not be read\n", r.Written.Kept)
			}
			if r.Written.Superseded > 0 {
				fmt.Printf("  unchanged file: %d groups stay with the newer source that replaced them\n", r.Written.Superseded)
			}
		default:
			fmt.Printf("  parsed: groups %d, entries %d (dry run, nothing written)\n", g, e)
		}
	}
	mode := ""
	if dry {
		mode = " (dry run)"
	}
	fmt.Printf("TOTAL%s: files %d, groups %d, entries %d\n", mode, len(results), tg, te)
}
