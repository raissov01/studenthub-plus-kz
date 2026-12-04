package katutt

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Limits of one archive (the real ones: 2–8 workbooks, 0.1–1 MB each).
const (
	maxZipBytes   = 20 << 20
	maxFileBytes  = 5 << 20
	maxTotalBytes = 40 << 20
	maxFiles      = 60
)

// File is one workbook out of an archive.
type File struct {
	Name string // decoded base name («ИСиЛХ 1 курс___1793080957.1337116.xls»)
	Data []byte
}

// zipName decodes an entry name: UTF-8 when the archive says so, else the DOS Cyrillic code page 866 that the
// university's Windows archiver writes.
func zipName(f *zip.File) string {
	n := f.Name
	if f.NonUTF8 || !utf8.ValidString(n) {
		if d, err := charmap.CodePage866.NewDecoder().String(n); err == nil {
			n = d
		}
	}
	return n
}

// Unzip returns the Excel workbooks of an archive (other entries are skipped and named in skipped).
func Unzip(data []byte) (files []File, skipped []string, err error) {
	files, entries, err := UnzipEntries(data)
	for _, e := range entries {
		skipped = append(skipped, e.String())
	}
	return files, skipped, err
}

// SkippedEntry is an archive entry that gave no workbook. Workbook: it is a workbook that could not be read (too large,
// damaged), so a schedule may be missing; otherwise it is some other file (a .pdf, an Excel lock file).
type SkippedEntry struct {
	Name     string
	Reason   string // "" for a file that is not a workbook
	Workbook bool
}

func (e SkippedEntry) String() string {
	if e.Reason == "" {
		return e.Name
	}
	return e.Name + " (" + e.Reason + ")"
}

// UnzipEntries is Unzip with the skipped entries as data.
func UnzipEntries(data []byte) (files []File, skipped []SkippedEntry, err error) {
	if len(data) > maxZipBytes {
		return nil, nil, fmt.Errorf("archive larger than %d MB", maxZipBytes>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("not a ZIP archive: %w", err)
	}
	total := int64(0)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Base(strings.ReplaceAll(zipName(f), `\`, "/"))
		ext := strings.ToLower(path.Ext(name))
		if strings.HasPrefix(name, "~$") || (ext != ".xls" && ext != ".xlsx") {
			skipped = append(skipped, SkippedEntry{Name: name})
			continue
		}
		if len(files) >= maxFiles {
			return files, skipped, fmt.Errorf("more than %d workbooks", maxFiles)
		}
		if f.UncompressedSize64 > maxFileBytes {
			skipped = append(skipped, SkippedEntry{Name: name, Reason: "too large", Workbook: true})
			continue
		}
		rc, err := f.Open()
		if err != nil {
			skipped = append(skipped, SkippedEntry{Name: name, Reason: err.Error(), Workbook: true})
			continue
		}
		// the header's size can lie: read at most the limit + 1 byte
		b, err := io.ReadAll(io.LimitReader(rc, maxFileBytes+1))
		rc.Close()
		if err != nil || len(b) > maxFileBytes {
			skipped = append(skipped, SkippedEntry{Name: name, Reason: "unreadable or too large", Workbook: true})
			continue
		}
		total += int64(len(b))
		if total > maxTotalBytes {
			return files, skipped, fmt.Errorf("archive unpacks to more than %d MB", maxTotalBytes>>20)
		}
		files = append(files, File{Name: name, Data: b})
	}
	return files, skipped, nil
}
