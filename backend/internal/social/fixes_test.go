package social

import (
	"strings"
	"testing"
)

// A kk.wikipedia URL of Қ letters is under 500 raw bytes but ~3x longer once u.String() percent-encodes it;
// the DB check is on the stored form, so it must be refused (400) instead of failing the insert (500).
func TestCleanLinkLengthIsOfNormalizedForm(t *testing.T) {
	long := "https://kk.wikipedia.org/wiki/" + strings.Repeat("Қ", 100) // ~230 raw bytes, ~630 encoded
	if len(long) > 500 {
		t.Fatalf("test URL too long raw: %d", len(long))
	}
	if _, ok := cleanLink(long); ok {
		t.Fatal("link whose encoded form exceeds 500 bytes must be rejected")
	}
	short := "https://kk.wikipedia.org/wiki/" + strings.Repeat("Қ", 20)
	got, ok := cleanLink(short)
	if !ok || len(got) > 500 {
		t.Fatalf("short Cyrillic link must pass, got %q %v", got, ok)
	}
}

func TestDecodeCursorRejectsOutOfInt32Score(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	for name, c := range map[string]cursor{
		"score high": {Sort: "top", cursorPos: cursorPos{ID: id, Score: 1 << 40}},
		"score low":  {Sort: "top", cursorPos: cursorPos{ID: id, Score: -(1 << 40)}},
		"mixed L":    {Sort: "top", Mix: true, cursorPos: cursorPos{ID: id}, L: &cursorPos{ID: id, Score: 1 << 33}},
	} {
		if _, ok := decodeCursor(encodeCursor(c), "top"); ok {
			t.Errorf("%s: want rejected", name)
		}
	}
	ok := cursor{Sort: "top", cursorPos: cursorPos{ID: id, Score: 2147483647}}
	if _, good := decodeCursor(encodeCursor(ok), "top"); !good {
		t.Error("int32 max score must pass")
	}
}
