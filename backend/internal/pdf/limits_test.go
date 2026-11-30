package pdf

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPDFMetadataLimits(t *testing.T) {
	limits := documentLimits()
	limits.xrefEntries = 4
	rows := []byte{0, 0, 0, 1, 0xEE, 0, 1, 0xEE, 0, 0, 0, 0}
	for _, c := range []struct {
		name string
		data []byte
	}{
		{"classic subsection", classic("", "null", "null", "null", "null")},
		{"classic trailer", classic("/Size 5", "null")},
		{"xref stream Size", xrefStream(rows, "/Size 5", "")},
		{"xref stream Index", xrefStream(rows, "/Index [3 2]", "")},
		{"xref stream width", xrefStream(rows, "/W [1 9 1]", "")},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := parseDocument(context.Background(), bytes.NewReader(c.data), int64(len(c.data)), limits, func(*Reader) error {
				t.Fatal("accepted metadata above resource limits")
				return nil
			})
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("got %v, want resource-limit error", err)
			}
		})
	}
}

func TestPDFObjectStreamCountLimit(t *testing.T) {
	fixture := func(count int) []byte {
		const content = "1 0 <</Type/Catalog>>"
		stream := fmt.Sprintf("3 0 obj\n<</Type/ObjStm/N %d/First 4/Length %d>>\nstream\n%s\nendstream\nendobj\n", count, len(content), content)
		rows := []byte{0, 0, 0, 2, 3, 0, 1, 0xEE, 0, 1, byte(len("%PDF-1.5\n")), 0}
		return xrefStream(rows, "/Root 1 0 R", stream)
	}
	read := func(r *Reader) error {
		if root := r.Trailer().Key("Root").Key("Type").Name(); root != "Catalog" {
			t.Fatalf("unexpected root object type: %q", root)
		}
		return nil
	}
	limits := documentLimits()
	limits.xrefEntries = 4
	valid := fixture(1)
	if err := parseDocument(context.Background(), bytes.NewReader(valid), int64(len(valid)), limits, read); err != nil {
		t.Fatalf("ordinary object stream: %v", err)
	}
	data := fixture(5)
	if err := parseDocument(context.Background(), bytes.NewReader(data), int64(len(data)), limits, read); !errors.Is(err, ErrLimit) {
		t.Fatalf("got %v, want resource-limit error", err)
	}
}

func TestPDFParseSlotCancellation(t *testing.T) {
	data := classic("/Root 1 0 R", "<</Type/Catalog>>")
	parse := func(ctx context.Context, use func(*Reader) error) error {
		return Parse(ctx, bytes.NewReader(data), int64(len(data)), use)
	}
	use := func(*Reader) error { return nil }
	err := parse(t.Context(), func(*Reader) error {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		return parse(ctx, use)
	})
	if !errors.Is(err, ErrDeadline) {
		t.Fatalf("got %v, want deadline error while waiting for the slot", err)
	}
	if err := parse(t.Context(), use); err != nil {
		t.Fatalf("could not reuse parser slot: %v", err)
	}
}

func TestPDFSequentialPageOrder(t *testing.T) {
	data := classic("/Root 1 0 R",
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Count 3/Kids[3 0 R 6 0 R]>>",
		"<</Type/Pages/Count 2/Kids[4 0 R 5 0 R]>>",
		"<</Type/Page/Label(First)>>",
		"<</Type/Page/Label(Second)>>",
		"<</Type/Page/Label(Third)>>",
	)
	err := Parse(t.Context(), bytes.NewReader(data), int64(len(data)), func(r *Reader) error {
		for _, limit := range []int{2, 3} {
			var labels []string
			for i, page := range r.Pages(limit) {
				if i != len(labels)+1 {
					t.Fatalf("page index %d, want %d", i, len(labels)+1)
				}
				labels = append(labels, page.V.Key("Label").RawString())
			}
			want := []string{"First", "Second", "Third"}[:limit]
			if !slices.Equal(labels, want) {
				t.Fatalf("got %v, want %v", labels, want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPDFDecodedBudget(t *testing.T) {
	content := strings.Repeat(" ", 64) + "BT (Class notes) Tj ET"
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	if _, err := z.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	data := classic("/Root 1 0 R", "<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Count 1/Kids[3 0 R]>>",
		"<</Type/Page/Contents[4 0 R 4 0 R]>>",
		fmt.Sprintf("<</Filter/FlateDecode/Length %d>>\nstream\n%s\nendstream", compressed.Len(), compressed.Bytes()),
	)
	read := func(r *Reader) error {
		text, err := r.Page(1).GetPlainText(nil)
		if err == nil && strings.Count(text, "Class notes") != 2 {
			t.Fatalf("unexpected PDF text: %q", text)
		}
		return err
	}
	limits := documentLimits()
	if err := parseDocument(context.Background(), bytes.NewReader(data), int64(len(data)), limits, read); err != nil {
		t.Fatalf("ordinary PDF: %v", err)
	}
	limits.decodedBytes = int64(len(content) + len(content)/2)
	if err := parseDocument(context.Background(), bytes.NewReader(data), int64(len(data)), limits, read); !errors.Is(err, ErrLimit) {
		t.Fatalf("got %v, want resource-limit error for cumulative decoding", err)
	}
}

func TestPDFPredictorAllocationLimit(t *testing.T) {
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	if _, err := z.Write([]byte{2, ' ', ' ', ' ', ' '}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	data := classic("/Root 1 0 R", "<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Count 1/Kids[3 0 R]>>",
		"<</Type/Page/Contents 4 0 R>>",
		fmt.Sprintf("<</Filter/FlateDecode/DecodeParms<</Predictor 12/Columns 4>>/Length %d>>\nstream\n%s\nendstream", compressed.Len(), compressed.Bytes()),
	)
	read := func(r *Reader) error {
		_, err := r.Page(1).GetPlainText(nil)
		return err
	}
	limits := documentLimits()
	if err := parseDocument(context.Background(), bytes.NewReader(data), int64(len(data)), limits, read); err != nil {
		t.Fatalf("ordinary predictor: %v", err)
	}
	limits.predictorColumns = 3
	if err := parseDocument(context.Background(), bytes.NewReader(data), int64(len(data)), limits, read); !errors.Is(err, ErrLimit) {
		t.Fatalf("got %v, want resource-limit error for predictor columns", err)
	}
}
