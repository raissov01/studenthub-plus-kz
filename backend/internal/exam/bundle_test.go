package exam

import (
	"encoding/json"
	"strings"
	"testing"
)

func hasErr(errs []BundleError, path, code string) bool {
	for _, e := range errs {
		if strings.HasSuffix(e.Path, path) && e.Code == code {
			return true
		}
	}
	return false
}

func TestValidateBundleFixtureIsClean(t *testing.T) {
	if errs := ValidateBundle(fixture("ok-form", 3)); len(errs) != 0 {
		t.Fatalf("fixture: %v", errs)
	}
	// round trip through the strict parser
	raw, _ := json.Marshal(fixture("ok-form", 2))
	b, err := ParseBundle(raw)
	if err != nil || len(ValidateBundle(b)) != 0 {
		t.Fatalf("round trip: %v %v", err, ValidateBundle(b))
	}
}

func TestValidateBundleRejects(t *testing.T) {
	cases := []struct {
		name       string
		mut        func(b *Bundle)
		path, code string
	}{
		{"rights note required for every form", func(b *Bundle) { b.Form.RightsNote = "  " }, "form.rights_note", "rights_note_required"},
		{"format", func(b *Bundle) { b.Format = "exam-bundle/2" }, "format", "unsupported_format"},
		{"slug", func(b *Bundle) { b.Form.Slug = "Bad Slug" }, "form.slug", "bad_slug"},
		{"section kind of another exam", func(b *Bundle) { b.Sections[0].Kind = "reading" }, "sections[0].kind", "bad_section_kind"},
		{"answer not an option", func(b *Bundle) {
			b.Sections[0].Modules[0].Groups[0].Items[0].Key = json.RawMessage(`{"answer":"Z"}`)
		}, "items[0].key.answer", "answer_not_an_option"},
		{"key in player data", func(b *Bundle) {
			b.Sections[0].Modules[0].Groups[0].Items[1].Data = json.RawMessage(`{"options":[{"id":"A","text":"1"},{"id":"B","text":"2"}],"answer":"A"}`)
		}, "items[1].data.answer", "key_in_data"},
		{"numbers contiguous", func(b *Bundle) { b.Sections[1].Modules[0].Groups[0].Items[2].Number = 7 }, "items[2].number", "not_contiguous"},
		{"duration", func(b *Bundle) { d := 30; b.Sections[0].Modules[0].DurationSec = &d }, "duration_sec", "out_of_range"},
		{"tfng key", func(b *Bundle) {
			it := &b.Sections[0].Modules[0].Groups[0].Items[0]
			it.Type, it.Data, it.Key = "tfng", nil, json.RawMessage(`{"answer":"True"}`)
		}, "items[0].key.answer", "bad_tfng"},
		{"unknown qa flag", func(b *Bundle) { b.Sections[0].Modules[0].Groups[0].Items[0].QAFlags = []string{"looks_odd"} }, "qa_flags", "bad_flag"},
		{"assets need the zip path", func(b *Bundle) { b.Assets = []BundleAsset{{Ref: "f1", File: "f1.png"}} }, "assets", "assets_unsupported"},
		{"duplicate option id", func(b *Bundle) {
			b.Sections[0].Modules[0].Groups[0].Items[0].Data = json.RawMessage(`{"options":[{"id":"A","text":"1"},{"id":"A","text":"2"}]}`)
		}, "options[1].id", "bad_option_id"},
	}
	for _, c := range cases {
		b := fixture("bad-form", 3)
		c.mut(b)
		if errs := ValidateBundle(b); !hasErr(errs, c.path, c.code) {
			t.Errorf("%s: want %s %s, got %v", c.name, c.path, c.code, errs)
		}
	}
	if _, err := ParseBundle([]byte(`{"format":"exam-bundle/1","exam":"nuet","form":{"slug":"x1","titel":"typo"}}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestGrade(t *testing.T) {
	k := Key{Answer: "B"}
	if c, ok := Grade("mcq", 1, k, json.RawMessage(`"B"`)); !ok || c != 1 {
		t.Fatal("mcq right")
	}
	if c, _ := Grade("mcq", 1, k, json.RawMessage(`"A"`)); c != 0 {
		t.Fatal("mcq wrong")
	}
	if c, ok := Grade("mcq", 1, k, nil); !ok || c != 0 {
		t.Fatal("mcq blank")
	}
	if c, _ := Grade("mcq_multi", 2, Key{Answers: []string{"A", "D"}}, json.RawMessage(`["A","C"]`)); c != 1 {
		t.Fatalf("mcq_multi partial: %v", c)
	}
	if c, _ := Grade("spr", 1, Key{Accept: []string{"3/4"}}, json.RawMessage(`"0.75"`)); c != 1 {
		t.Fatal("spr rational")
	}
	if _, ok := Grade("essay", 0, Key{}, json.RawMessage(`{"text":"x"}`)); ok {
		t.Fatal("essay is not auto-graded")
	}
}
