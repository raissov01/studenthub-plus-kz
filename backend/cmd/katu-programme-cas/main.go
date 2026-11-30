// Command katu-programme-cas reads the pinned public workbook and prints psql
// input for checking the one cached programme repair. It has no DB connection.
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/katutt"
)

const (
	code        = "01-077-26-24"
	sourceURL   = "https://kazatu.edu.kz/webroot/js/kcfinder/upload/files/%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%D0%B8%D0%B0%D1%82/29%2010%202026%20%D1%80%D0%B0%D1%81%D0%BF%D0%B8%D1%81%D0%B0%D0%BD%D0%B8%D0%B5%20%D0%B7%D0%B0%D0%BD%D1%8F%D1%82%D0%B8%D0%B9%20%D0%B1%D0%B0%D0%BA.%20%D0%98%D0%A1%D0%B8%D0%9B%D0%A5%201-4%20%D0%BA%D1%83%D1%80%D1%81.zip"
	archiveHash = "a056a133e7f374891259f904d9529308d2eb03be633fccba7fd0bfe59cdd7e42"
	contentHash = "54c8e72b6b181387954f050f17abda17"
	institute   = "Институт сельского и лесного хозяйства"
	oldLabel    = `"Бекітемін"`
	newLabel    = "В077 “Өсімдік қорғау және карантин”"
	groupID     = 70
	version     = 1
	lessonCount = 15
)

//go:embed check.sql
var sqlSource string

var query = template.Must(template.New("check").Funcs(template.FuncMap{
	"literal": func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" },
}).Parse(sqlSource))

type plan struct {
	Update                                                       bool
	GroupID, Version, LessonCount                                int
	Code, Institute, OldLabel, NewLabel                          string
	SourceURL, SourceFile, SourceSheet, ArchiveHash, ContentHash string
	EntryHash                                                    string
}

func main() {
	printUpdate := flag.Bool("print-update", false, "print the guarded UPDATE transaction for separate review")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: katu-programme-cas [-print-update] AGRICULTURE.zip")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	p, err := archivePlan(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	p.Update = *printUpdate
	var sql bytes.Buffer
	if err := query.Execute(&sql, p); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := sql.WriteTo(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func archivePlan(path string) (plan, error) {
	f, err := os.Open(path)
	if err != nil {
		return plan{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (20<<20)+1))
	if err != nil {
		return plan{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != archiveHash {
		return plan{}, fmt.Errorf("the archive does not match the pinned university SHA-256")
	}
	schedule, err := katutt.ParseArchive(institute, data, time.Date(2026, 12, 1, 12, 0, 0, 0, katutt.Almaty))
	if err != nil {
		return plan{}, err
	}
	for _, group := range schedule.Groups {
		if group.Code != code {
			continue
		}
		if group.Programme != newLabel || group.Course != 1 || group.Lang != "kk" || len(group.Lessons) != lessonCount {
			return plan{}, fmt.Errorf("the parsed group does not match the reviewed programme and schedule")
		}
		// This pinned group has unique lesson keys. The stored importer hash
		// uses the same lesson order and Go JSON serialization.
		canonical, err := json.Marshal(group.Lessons)
		if err != nil {
			return plan{}, err
		}
		sum := sha256.Sum256(canonical)
		if fmt.Sprintf("%x", sum[:16]) != contentHash {
			return plan{}, fmt.Errorf("the parsed lesson content hash differs from the imported hash")
		}
		return plan{
			GroupID: groupID, Version: version, LessonCount: lessonCount, Code: code, Institute: institute,
			OldLabel: oldLabel, NewLabel: group.Programme, SourceURL: sourceURL, SourceFile: group.File,
			SourceSheet: group.Sheet, ArchiveHash: archiveHash, ContentHash: contentHash,
			EntryHash: entryHash(group, version),
		}, nil
	}
	return plan{}, fmt.Errorf("group %s is missing from the pinned source", code)
}

// check.sql uses the same UTF-8 byte-length framing and C order of source
// keys so it can compare the live rows without returning any lesson fields.
func entryHash(group katutt.GroupTT, version int) string {
	type row struct {
		key string
		ls  katutt.Lesson
	}
	rows := make([]row, 0, len(group.Lessons))
	for _, ls := range group.Lessons {
		key := strconv.Itoa(ls.Weekday) + "|" + ls.Starts
		if ls.Subgroup != "" {
			key += "|" + ls.Subgroup
		}
		rows = append(rows, row{key, ls})
	}
	slices.SortFunc(rows, func(a, b row) int { return strings.Compare(a.key, b.key) })
	digest := sha256.New()
	ref := group.File + " / " + group.Sheet
	for _, r := range rows {
		ls := r.ls
		fields := []string{"katu_official", r.key, strconv.Itoa(version), ref, strconv.Itoa(ls.Weekday),
			ls.Starts + ":00", ls.Ends + ":00", ls.Subject, ls.Kind, ls.Teacher, ls.Room,
			ls.Parity, ls.Subgroup, ls.Raw}
		for _, field := range fields {
			fmt.Fprintf(digest, "%d:%s", len(field), field)
		}
	}
	return fmt.Sprintf("%x", digest.Sum(nil))
}
