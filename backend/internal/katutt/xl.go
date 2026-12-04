package katutt

// Reading the workbooks: github.com/pbnjay/grate (MIT, pure Go, no dependencies) reads both the old BIFF .xls and
// .xlsx. It opens files by name, so the bytes go to a private temporary file first. Numbers are taken raw (grate's
// formatted text turns a room 2608 into «2,608»); merged cells come as markers and are resolved here: a vertical
// continuation repeats the cell above (a weekday or a two-hour class spanning rows), a horizontal one stays empty.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pbnjay/grate"
	"github.com/pbnjay/grate/commonxl"
	_ "github.com/pbnjay/grate/xls"  // BIFF8 .xls
	_ "github.com/pbnjay/grate/xlsx" // .xlsx
)

const (
	mergedRight    = "→"
	mergedRightEnd = "⇥"
	mergedDown     = "↓"
	mergedDownEnd  = "⤓"
)

// limits of one sheet (checked before reading, xlcheck.go): a timetable is ~100 rows × ~50 columns of data, but the
// real .xls files declare formatted ranges up to ~1900 rows and 253 columns. 5000 × 256 cells (the BIFF8 column
// maximum) stay around 30 MB in grate's grid.
const (
	maxRows = 5000
	maxCols = 256
)

type rawRows interface{ Raw() []commonxl.Cell }

// ReadWorkbook returns every sheet of an .xls / .xlsx file as text. name only picks the extension.
func ReadWorkbook(name string, data []byte) ([]Sheet, error) {
	sheets, err := readSheets(name, data)
	for i := range sheets {
		sheets[i].programmeHeadings = resolveMerged(sheets[i].Rows)
	}
	return sheets, err
}

// readSheets reads every sheet with grate's merge markers still in place (the callers resolve them).
func readSheets(name string, data []byte) (sheets []Sheet, err error) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".xls" && ext != ".xlsx" {
		return nil, fmt.Errorf("not an Excel file (%s)", ext)
	}
	// grate is a third-party parser of untrusted files: a panic is one unreadable file, not a crashed import
	defer func() {
		if r := recover(); r != nil {
			sheets, err = nil, fmt.Errorf("reader panic: %v", r)
		}
	}()
	f, err := os.CreateTemp("", "katutt-*"+ext)
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	// before grate allocates rows × columns: refuse a workbook that reaches beyond the limits (xlcheck.go)
	if err := checkSize(ext, f.Name(), data); err != nil {
		return nil, err
	}
	wb, err := grate.Open(f.Name())
	if err != nil {
		if errors.Is(err, grate.ErrNotInFormat) {
			return nil, fmt.Errorf("not a readable %s workbook", ext)
		}
		return nil, err
	}
	defer wb.Close()
	names, err := wb.List()
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		col, err := wb.Get(n)
		if err != nil {
			return nil, fmt.Errorf("sheet %q: %w", n, err)
		}
		sh := Sheet{Name: n}
		for col.Next() && len(sh.Rows) < maxRows {
			sh.Rows = append(sh.Rows, rowText(col))
		}
		sheets = append(sheets, sh)
	}
	return sheets, nil
}

func rowText(col grate.Collection) []string {
	txt := col.Strings()
	if len(txt) > maxCols {
		txt = txt[:maxCols]
	}
	if rr, ok := col.(rawRows); ok {
		raw := rr.Raw()
		for i := range txt {
			if i >= len(raw) {
				break
			}
			switch v := raw[i].Value().(type) {
			case float64:
				if d, ok := excelSerialDate(v, txt[i]); ok {
					txt[i] = d
				} else {
					txt[i] = strconv.FormatFloat(v, 'f', -1, 64)
				}
			case int64:
				txt[i] = strconv.FormatInt(v, 10)
			case time.Time:
				if v.Year() >= 1950 {
					// a date typed as an Excel date (an exam day cell): «14.12.2026», not «00:00»
					txt[i] = v.Format("02.01.2006")
					break
				}
				// a time typed as an Excel time («8:00»): keep HH:MM
				txt[i] = v.Format("15:04")
			case string:
				// text in a cell with a number or date format: grate formats it as an error message («MUST BE
				// time.Time OR numeric TO FORMAT CORRECTLY»); Excel shows the text itself
				if v != "" {
					txt[i] = v
				}
			}
		}
	}
	return txt
}

// reDateFormat: grate's text of a number cell whose date format it did not apply («DD46370.000MM.YYYY» for an .xls
// «DD.MM.YYYY» cell): the format's year letters are still in it.
var reDateFormat = regexp.MustCompile(`(?i)yy`)

// excelSerialDate reads an Excel date serial (days since 1899-12-30) in a cell with a date format grate left unapplied.
func excelSerialDate(v float64, formatted string) (string, bool) {
	if v < 18264 || v > 73051 || !reDateFormat.MatchString(formatted) { // 1950…2099
		return "", false
	}
	return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(v)).Format("02.01.2006"), true
}

func resolveMerged(rows [][]string) []programmeHeading {
	var headings []programmeHeading
	for r, row := range rows {
		for c, v := range row {
			switch v {
			case mergedDown, mergedDownEnd:
				if r > 0 && c < len(rows[r-1]) {
					row[c] = rows[r-1][c]
				} else {
					row[c] = ""
				}
			case mergedRight, mergedRightEnd:
				row[c] = ""
			default:
				if heading, ok := readProgrammeHeading(row, r, c); ok {
					headings = append(headings, heading)
				}
			}
		}
	}
	return headings
}

// Keep the range of numbered horizontal heading cells before clearing the
// continuation markers used by grate for both Excel formats.
func readProgrammeHeading(row []string, r, c int) (programmeHeading, bool) {
	if c+1 >= len(row) || (row[c+1] != mergedRight && row[c+1] != mergedRightEnd) {
		return programmeHeading{}, false
	}
	last := c + 1
	for last < len(row) && row[last] == mergedRight {
		last++
	}
	if last == len(row) || row[last] != mergedRightEnd {
		return programmeHeading{}, false
	}
	label := strings.Join(strings.Fields(row[c]), " ")
	match := reProgHead.FindStringSubmatch(label)
	if match == nil || len(reProgCode.FindAllString(label, 2)) > 1 || reSecret.MatchString(label) {
		return programmeHeading{}, false
	}
	return programmeHeading{row: r, firstCol: c, lastCol: last, number: match[1], label: label}, true
}
