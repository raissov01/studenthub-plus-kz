package quiz

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/png"
	"testing"
)

// M8: a small 16-bit PNG that passes the pixel limit but would decode to ~128 MB is refused before the decode.
func TestSixteenBitPNGBombRefused(t *testing.T) {
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, image.NewRGBA64(image.Rect(0, 0, 4000, 4000))); err != nil {
		t.Fatal(err)
	}
	if buf.Len() > 600<<10 {
		t.Fatalf("the bomb is %d bytes", buf.Len())
	}
	if _, _, _, err := processImage(ctxb(), buf.Bytes(), 1<<20, 1280, 1<<20); err != errPixels {
		t.Fatalf("16-bit 16 MP PNG: %v", err)
	}
}

// M8: an archive with a huge central directory never reaches zip.NewReader.
func TestOOXMLDirectoryBombRefused(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < 60000; i++ {
		zw.Create(fmt.Sprintf("p/%d", i))
	}
	zw.Close()
	if _, err := openOOXML(buf.Bytes()); err != errZip {
		t.Fatalf("60 000 entries: %v", err)
	}
}
