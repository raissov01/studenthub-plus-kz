package safemedia

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

func pngBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSixteenBitPNGBombIsRefusedByBytesNotPixels(t *testing.T) {
	// 4000x4000 = 16 MP: passes the old 12/16-million-pixel checks, decodes to 128 MB
	bomb := pngBytes(t, image.NewRGBA64(image.Rect(0, 0, 4000, 4000)))
	if len(bomb) > 600<<10 {
		t.Fatalf("bomb is %d bytes, the point is that it is small", len(bomb))
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(bomb))
	if err != nil {
		t.Fatal(err)
	}
	if got := DecodeBytes(cfg); got != 4000*4000*8 {
		t.Fatalf("estimate %d", got)
	}
	if err := CheckDecode(cfg); err != ErrTooBig {
		t.Fatalf("16-bit 4000x4000 PNG: %v", err)
	}
}

func TestRealPhotosPass(t *testing.T) {
	// a 16 MP colour phone photo (4608x3456) as JPEG: YCbCr, at most 3 bytes a pixel = 48 MB, inside the default budget
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4608, 3456)), nil); err != nil {
		t.Fatal(err)
	}
	cfg, _ := jpeg.DecodeConfig(bytes.NewReader(buf.Bytes()))
	if err := CheckDecode(cfg); err != nil {
		t.Fatalf("12 MP phone photo refused: %v", err)
	}
	// 8-bit PNG screenshot 3000x3000 (36 MB)
	img := image.NewNRGBA(image.Rect(0, 0, 3000, 3000))
	img.Set(1, 1, color.NRGBA{1, 2, 3, 255})
	p := pngBytes(t, img)
	cfg, _ = png.DecodeConfig(bytes.NewReader(p))
	if err := CheckDecode(cfg); err != nil {
		t.Fatalf("8-bit PNG refused: %v", err)
	}
	// 25 MP RGBA is over the budget (the callers also keep their pixel limits)
	if err := CheckDecode(image.Config{Width: 5000, Height: 5000, ColorModel: color.RGBAModel}); err != ErrTooBig {
		t.Fatalf("25 MP RGBA: %v", err)
	}
}

func TestAcquireIsSharedAndContextAware(t *testing.T) {
	rel, err := Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := Acquire(ctx); err == nil {
		t.Fatal("second decode took the slot while the first held it")
	}
	rel()
	rel2, err := Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rel2()
}

func zipOf(t *testing.T, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCheckZipAcceptsOrdinaryArchives(t *testing.T) {
	z := zipOf(t, "[Content_Types].xml", "word/document.xml", "docProps/app.xml")
	if err := CheckZip(z, 2000, 1<<20); err != nil {
		t.Fatal(err)
	}
	// archive comment is allowed
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zw.SetComment("made by Word")
	zw.Create("a")
	zw.Close()
	if err := CheckZip(buf.Bytes(), 2000, 1<<20); err != nil {
		t.Fatalf("comment: %v", err)
	}
	if err := CheckZip(zipOf(t, "a", "b", "c"), 2, 1<<20); err != ErrZip {
		t.Fatalf("over the entry cap: %v", err)
	}
}

// 450 000 empty entries (the audit case): the check refuses it from the EOCD record alone, before zip.NewReader.
func TestCheckZipRefusesDirectoryBomb(t *testing.T) {
	var names []string
	for i := 0; i < 70000; i++ { // 65535 is the classic limit; ZIP64 for more
		names = append(names, fmt.Sprintf("%x", i))
	}
	big := zipOf(t, names...)
	if err := CheckZip(big, 2000, 1<<20); err != ErrZip {
		t.Fatalf("70 000 entries: %v", err)
	}
	// a ZIP64 archive of 450 000 entries has 0xFFFF in the EOCD count and a ZIP64 locator: refused too
	z := zipOf(t, "a")
	e := len(z) - 22
	binary.LittleEndian.PutUint16(z[e+8:], 0xFFFF)
	binary.LittleEndian.PutUint16(z[e+10:], 0xFFFF)
	if err := CheckZip(z, 2000, 1<<20); err != ErrZip {
		t.Fatalf("zip64 marker: %v", err)
	}
	// EOCD that understates the directory (the loop in zip.NewReader would walk further): size/offset mismatch
	z = zipOf(t, "a", "b", "c")
	e = len(z) - 22
	binary.LittleEndian.PutUint32(z[e+12:], binary.LittleEndian.Uint32(z[e+12:])-10)
	if err := CheckZip(z, 2000, 1<<20); err != ErrZip {
		t.Fatalf("lying directory size: %v", err)
	}
	for _, junk := range [][]byte{nil, []byte("PK\x03\x04"), bytes.Repeat([]byte{0}, 100)} {
		if err := CheckZip(junk, 2000, 1<<20); err != ErrZip {
			t.Fatalf("junk %q: %v", junk, err)
		}
	}
}
