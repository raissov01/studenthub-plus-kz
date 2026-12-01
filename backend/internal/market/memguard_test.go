package market

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"
)

// M8: 3400x3400 16-bit PNG is under the 12 MP limit but decodes to ~92 MB.
func TestSixteenBitPNGBombRefused(t *testing.T) {
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, image.NewRGBA64(image.Rect(0, 0, 3400, 3400))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Process(context.Background(), buf.Bytes()); err != errPixels && err != errTooLarge {
		t.Fatalf("got %v", err)
	}
	if buf.Len() < int(maxUpload()) {
		if _, _, _, err := Process(context.Background(), buf.Bytes()); err != errPixels {
			t.Fatalf("got %v, want errPixels", err)
		}
	}
}
