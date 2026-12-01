package printshop

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"
)

// M8: 60 000 empty entries: Sniff and OfficeHint refuse the archive without loading its directory.
func TestZipDirectoryBombRefused(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zw.Create("[Content_Types].xml")
	zw.Create("word/document.xml")
	for i := 0; i < 60000; i++ {
		zw.Create(fmt.Sprintf("p/%d", i))
	}
	zw.Close()
	if got := Sniff(buf.Bytes()); got != "" {
		t.Fatalf("Sniff = %q", got)
	}
	if n := OfficeHint(buf.Bytes(), "docx"); n != 0 {
		t.Fatalf("OfficeHint = %d", n)
	}
}

// a real small docx still passes
func TestOrdinaryDocxStillSniffed(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"[Content_Types].xml", "word/document.xml", "docProps/app.xml"} {
		w, _ := zw.Create(n)
		w.Write([]byte("<x/>"))
	}
	zw.Close()
	if got := Sniff(buf.Bytes()); got != "docx" {
		t.Fatalf("Sniff = %q", got)
	}
}
