// katu-tt parses KATU timetable archives or workbooks on disk and prints what the importer would see: counts,
// problems, and with -json every group's classes. Nothing is written anywhere.
//
//	go run ./cmd/katu-tt [-json] [-date 2026-11-27] archive.zip|workbook.xls ...
//
// With -import it runs one real import instead (the university page -> DATABASE_URL), like the daily timer:
//
//	DATABASE_URL=postgres://… go run ./cmd/katu-tt -import [-force]
//
// import-exams writes exam schedule workbooks that are not on the university page (sent by an institute) into
// DATABASE_URL; every file (.xls, .xlsx, or a .zip of them) is one source, a directory is read file by file. With
// -dry-run nothing is written. Per file it prints sheets read / skipped (with the reason), groups and entries. A
// source is keyed by its file name and -institute; the newest import of a group wins, so a later changed archive on
// the university page replaces a hand import of the same groups:
//
//	DATABASE_URL=postgres://… go run ./cmd/katu-tt import-exams [-dry-run] [-json] [-institute name] file-or-dir ...
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/katutt"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "import-exams" {
		os.Exit(importExams(os.Args[2:]))
	}
	asJSON := flag.Bool("json", false, "print the parsed groups as JSON")
	date := flag.String("date", "", "the import date (YYYY-MM-DD, default today)")
	doImport := flag.Bool("import", false, "run one import from the university page into DATABASE_URL")
	force := flag.Bool("force", false, "with -import: download and parse every archive even if unchanged")
	flag.Parse()
	if *doImport {
		ctx, cancel := context.WithTimeout(context.Background(), katutt.RunTimeout)
		defer cancel()
		st, err := katutt.Default.Run(ctx, "cli", nil, *force)
		out, _ := json.MarshalIndent(st, "", " ")
		fmt.Println(string(out))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	now := time.Now()
	if *date != "" {
		t, err := time.ParseInLocation("2006-01-02", *date, katutt.Almaty)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bad -date")
			os.Exit(2)
		}
		now = t.Add(12 * time.Hour)
	}
	var groups []katutt.GroupTT
	files, sheets, lessons, problems := 0, 0, 0, 0
	for _, p := range flag.Args() {
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var res katutt.ArchiveResult
		if strings.EqualFold(filepath.Ext(p), ".zip") {
			res, err = katutt.ParseArchive(filepath.Base(p), data, now)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", p, err)
				continue
			}
		} else {
			gs, ps, st, n := katutt.ParseWorkbook(katutt.File{Name: filepath.Base(p), Data: data}, now)
			res.Groups, _ = katutt.Choose(gs, now)
			res.Problems, res.Stats, res.Files, res.Sheets = ps, st, 1, n
		}
		files += res.Files
		sheets += res.Sheets
		problems += len(res.Problems)
		for _, g := range res.Groups {
			lessons += len(g.Lessons)
		}
		groups = append(groups, res.Groups...)
		if !*asJSON {
			n := 0
			for _, g := range res.Groups {
				n += len(g.Lessons)
			}
			fmt.Printf("%s: files %d, sheets %d, blocks %d, groups %d, classes %d, unknown kinds %d, problems %d\n",
				filepath.Base(p), res.Files, res.Sheets, res.Stats.Blocks, len(res.Groups), n, res.Stats.UnknownKinds, len(res.Problems))
			for _, pr := range res.Problems {
				fmt.Printf("  ! %s / %s: %s\n", pr.File, pr.Sheet, pr.Reason)
			}
		}
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", " ")
		_ = enc.Encode(groups)
		return
	}
	fmt.Printf("TOTAL: files %d, sheets %d, groups %d, classes %d, problems %d\n", files, sheets, len(groups), lessons, problems)
}
