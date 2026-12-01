package portfolio

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"
)

func TestSixteenBitPNGBombRefused(t *testing.T) {
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, image.NewRGBA64(image.Rect(0, 0, 3400, 3400))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := ProcessCert(context.Background(), buf.Bytes()); err != errCertPixels {
		t.Fatalf("got %v, want errCertPixels", err)
	}
}
