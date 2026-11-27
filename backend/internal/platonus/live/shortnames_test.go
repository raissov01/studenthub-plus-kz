package live

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestShortenRule(t *testing.T) {
	for _, c := range []struct{ name, lang, want string }{
		{"Машинно-ориентированное программирование на Си/С++", "ru", "Си/С++"},
		{"Программирование на языке Python", "ru", "Python"},
		{"  Вероятность и   статистика в компьютерных науках ", "ru", "Вероятность и статистика"},
		{"Физическая культура", "ru", "Физическая культура"},
		{"Python тілінде бағдарламалау", "kk", "Python"},
		{"Programming in C++", "en", "C++"},
		{"Probability and Statistics in Computer Science", "en", "Probability and Statistics"},
		{"", "ru", ""},
	} {
		if got := shortenRule(c.name, c.lang); got != c.want {
			t.Errorf("%q (%s): got %q want %q", c.name, c.lang, got, c.want)
		}
	}
}

func TestShortOK(t *testing.T) {
	full := "Машинно-ориентированное программирование на Си/С++"
	for short, want := range map[string]bool{
		"Си/С++": true,
		"Машинно-ориентированное":        true, // 23 ≤ shortLimit (26)
		"Программирование":               true,
		"Программирование на Си/С++":     true,  // exactly 26 = shortLimit
		"Программирование Java":          false, // invented word
		"":                               false,
		"ПРОГРАММИРОВАНИЕ":               true, // case does not matter
		"Машинно-ориентированное прогр.": false,
	} {
		if got := shortOK(full, short); got != want {
			t.Errorf("%q: got %v want %v", short, got, want)
		}
	}
	// Kazakh: long words and inflected forms (the stem appears in the full name)
	if !shortOK("Компьютерлік ғылымдарындағы ықтималдық пен статистика", "Ықтималдық пен статистика") {
		t.Error("kk 25 characters")
	}
	if !shortOK("Экономика, право и финансы в предпринимательстве", "Экономика, право и финансы") {
		t.Error("ru 26 characters with commas")
	}
	if shortOK("Экономика, право и финансы в предпринимательстве", "Экономика и маркетинг") {
		t.Error("invented word accepted")
	}
	if !shortOK("Ёлки и палки", "елки") {
		t.Error("ё must match е")
	}
}

func names() Names {
	return Names{ByCode: map[string]SubjectName{
		"MOP 1": {RU: "Машинно-ориентированное программирование на Си/С++", KK: "Си/С++ тілінде машинаға бағытталған бағдарламалау", EN: "Machine-oriented programming in C/C++"},
		"PHY 2": {RU: "Физическая культура"},
	}}
}

func TestApplyShortNamesCacheReuse(t *testing.T) {
	testdb.Need(t)
	t.Setenv("OPENAI_API_KEY", "test-key")
	var calls, sent atomic.Int32
	old := shortenLLM
	defer func() { shortenLLM = old }()
	shortenLLM = func(_ context.Context, items []shortReq) (map[string]map[string]string, error) {
		calls.Add(1)
		sent.Add(int32(len(items)))
		out := map[string]map[string]string{}
		for _, it := range items {
			out[it.Code] = map[string]string{"ru": "Си/С++", "kk": "Си/С++", "en": "C/C++"}
		}
		return out, nil
	}
	n1 := names()
	applyShortNames(context.Background(), &n1)
	if calls.Load() != 1 || sent.Load() != 2 {
		t.Fatalf("first student: %d calls, %d subjects", calls.Load(), sent.Load())
	}
	v := n1.ByCode["MOP 1"]
	if v.ShortRU != "Си/С++" || v.ShortKK != "Си/С++" || v.ShortEN != "C/C++" {
		t.Fatalf("model names: %+v", v)
	}
	// «Физическая культура»: the model answer «Си/С++» invents words → rule-based (same as the full name → empty)
	if p := n1.ByCode["PHY 2"]; p.ShortRU != "" {
		t.Fatalf("invented answer accepted: %+v", p)
	}
	// another student with the same subjects: no model call for the cached ones; the rejected one was not cached
	n2 := names()
	applyShortNames(context.Background(), &n2)
	if calls.Load() != 2 || sent.Load() != 3 {
		t.Fatalf("second student should ask only for the uncached subject: %d calls, %d subjects", calls.Load(), sent.Load())
	}
	if n2.ByCode["MOP 1"].ShortRU != "Си/С++" {
		t.Fatalf("cache not used: %+v", n2.ByCode["MOP 1"])
	}
	// a renamed subject is made again
	n3 := names()
	m := n3.ByCode["MOP 1"]
	m.RU = "Машинно-ориентированное программирование"
	n3.ByCode["MOP 1"] = m
	applyShortNames(context.Background(), &n3)
	if calls.Load() != 3 || sent.Load() != 5 { // the renamed subject and the still uncached one: one more call, two subjects
		t.Fatalf("renamed subject should be asked again: %d calls, %d subjects", calls.Load(), sent.Load())
	}
}

func TestApplyShortNamesModelDown(t *testing.T) {
	testdb.Need(t)
	t.Setenv("OPENAI_API_KEY", "test-key")
	old := shortenLLM
	defer func() { shortenLLM = old }()
	var calls atomic.Int32
	shortenLLM = func(context.Context, []shortReq) (map[string]map[string]string, error) {
		calls.Add(1)
		return nil, errors.New("boom")
	}
	n := names()
	applyShortNames(context.Background(), &n) // must not panic or fail
	if got := n.ByCode["MOP 1"].ShortRU; got != "Си/С++" {
		t.Fatalf("rule-based fallback: %q", got)
	}
	if n.ByCode["PHY 2"].ShortRU != "" {
		t.Fatal("a name that cannot be shortened stays empty")
	}
	// failures are not cached: the next sync asks again
	n2 := names()
	applyShortNames(context.Background(), &n2)
	if calls.Load() != 2 {
		t.Fatalf("calls: %d", calls.Load())
	}
	// no key: no model call at all
	t.Setenv("OPENAI_API_KEY", "")
	n3 := names()
	applyShortNames(context.Background(), &n3)
	if calls.Load() != 2 || n3.ByCode["MOP 1"].ShortRU != "Си/С++" {
		t.Fatalf("without a key: %d calls, %+v", calls.Load(), n3.ByCode["MOP 1"])
	}
}

func TestShortenWithLLMRequest(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		content, _ := json.Marshal(map[string]any{"items": []map[string]string{{"code": "A 1", "kk": "", "ru": "Си/С++", "en": ""}}})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": string(content)}}}})
	}))
	defer srv.Close()
	t.Setenv("OPENAI_API_KEY", "k1")
	t.Setenv("OPENAI_BASE_URL", srv.URL)
	t.Setenv("OPENAI_MODEL", "m1")
	out, err := shortenWithLLM(context.Background(), []shortReq{{Code: "A 1", Names: map[string]string{"ru": "Программирование на Си/С++"}}})
	if err != nil || out["A 1"]["ru"] != "Си/С++" {
		t.Fatalf("%v %v", out, err)
	}
	if auth != "Bearer k1" || got["model"] != "m1" {
		t.Fatalf("auth %q model %v", auth, got["model"])
	}
	rf, _ := got["response_format"].(map[string]any)
	if rf["type"] != "json_schema" || !strings.Contains(string(mustJSON(rf)), `"strict":true`) {
		t.Fatalf("structured output not requested: %v", rf)
	}
	if !strings.Contains(string(mustJSON(got["messages"])), "Программирование на Си/С++") {
		t.Fatal("the names are not in the request")
	}
	// a non-2xx answer is an error, not a panic
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	t.Setenv("OPENAI_BASE_URL", bad.URL)
	if _, err := shortenWithLLM(context.Background(), []shortReq{{Code: "A 1", Names: map[string]string{"ru": "x"}}}); err == nil {
		t.Fatal("500 must be an error")
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

var _ = db.Tx // the cache tests use the package's test database
