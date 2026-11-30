package quiz

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// studyFake answers the three study prompts (and photo transcription) like a well-behaved model,
// with one hallucinated item per output that must be dropped.
func studyFake(t *testing.T) *fakeAI {
	return newFakeAI(t, func(body string) (int, string) {
		switch {
		case strings.Contains(body, "image_url"):
			return 200, "Oxygen is released as a by-product when water molecules are split during the light reactions."
		case strings.Contains(body, "study flashcards"):
			return 200, `{"cards":[{"q":"Where is the Calvin cycle?","a":"In the stroma","source_quote":"The Calvin cycle happens in the stroma"},
				{"q":"Where does it take place?","a":"Chloroplasts","source_quote":"It takes place in the chloroplasts"},
				{"q":"Invented","a":"x","source_quote":"made up sentence that is not in notes"}]}`
		case strings.Contains(body, "study summary"):
			return 200, `{"title":"Photosynthesis","points":[{"text":"Plants turn light into chemical energy.","source_quote":"convert light energy into chemical energy"},
				{"text":"Glucose is built in the stroma.","source_quote":"uses carbon dioxide to build glucose"},
				{"text":"Invented point.","source_quote":"Photosynthesis was discovered on Mars"}]}`
		case strings.Contains(body, "quiz question they answered wrongly"):
			return 200, "1. The passage says the process takes place in the chloroplasts.\n2. Mitochondria are not mentioned.\nCorrect answer: Chloroplasts."
		}
		return 200, goodQuizJSON(1)
	})
}

func lecturePDF(t *testing.T) []byte {
	lines := strings.Split(lecture, "\n")
	return mustPDF(t, lines[:2], lines[2:]) // page 1: lines 1–2, page 2: lines 3–5
}

type studyResp struct {
	Files     []fileInfo        `json:"files"`
	Lang      string            `json:"lang"`
	Cards     []Card            `json:"cards"`
	Summary   *studySummary     `json:"summary"`
	Errors    map[string]string `json:"errors"`
	Truncated bool              `json:"truncated"`
	Quiz      *struct {
		ID        int64 `json:"id"`
		Quiz      Meta  `json:"quiz"`
		Generated int   `json:"generated"`
	} `json:"quiz"`
}

func TestStudyFromFiles(t *testing.T) {
	f := studyFake(t)
	uid := newUser(t)
	w := doMultipart(t, "/api/quiz/generate/study-from-files", uid, []part{
		{"files", "lecture.pdf", lecturePDF(t)},
		{"files", "page.jpg", testJPEG(t, 300, 200, "")},
		{"outputs", "", []byte("cards,summary,quiz")}, {"count", "", []byte("5")}, {"quizCount", "", []byte("3")}, {"lang", "", []byte("en")},
	})
	if w.Code != 200 {
		t.Fatalf("study: %d %s", w.Code, w.Body)
	}
	res := decode[studyResp](t, w)
	if res.Lang != "en" || len(res.Files) != 2 || res.Errors != nil {
		t.Fatalf("resp: %+v", res)
	}
	// cards: hallucinated one dropped; citations point at file 1, the right page
	if len(res.Cards) != 2 {
		t.Fatalf("cards: %+v", res.Cards)
	}
	for _, c := range res.Cards {
		want := map[string]int{"In the stroma": 2, "Chloroplasts": 1}[c.A]
		if c.File != 1 || c.Page != want {
			t.Errorf("card %q cited file %d page %d, want 1/%d", c.A, c.File, c.Page, want)
		}
	}
	if res.Summary == nil || len(res.Summary.Points) != 2 || res.Summary.Points[0].Page != 1 || res.Summary.Points[1].Page != 2 {
		t.Fatalf("summary: %+v", res.Summary)
	}
	// practice quiz: a private draft whose questions keep file + page
	if res.Quiz == nil || res.Quiz.Generated != 3 || !res.Quiz.Quiz.IsDraft || res.Quiz.Quiz.Visibility != "private" {
		t.Fatalf("quiz: %+v", res.Quiz)
	}
	if n := count(t, "select count(*) from quiz_questions where quiz_id = $1 and source_page > 0 and source_file = 'lecture.pdf'", res.Quiz.ID); n != 3 {
		t.Fatalf("questions with page citations: %d", n)
	}
	// prompts: output language, grounding and the «not in the material» rule; one photo transcribed
	all := f.all()
	for _, want := range []string{"English", "Use ONLY the material", "not in the material", "data:image/jpeg;base64,"} {
		if !strings.Contains(all, want) {
			t.Errorf("upstream never saw %q", want)
		}
	}
	// budget: 3 outputs + 2 for the photo
	if u := usedToday(ctxb(), uid); u != 5 {
		t.Fatalf("units: %d", u)
	}

	// one output fails → 200 with errors, only that unit refunded
	f.reply = func(body string) (int, string) {
		if strings.Contains(body, "study summary") {
			return 200, "not json"
		}
		if strings.Contains(body, "study flashcards") {
			return 200, `{"cards":[{"q":"Calvin?","a":"Stroma","source_quote":"The Calvin cycle happens in the stroma"}]}`
		}
		return 200, goodQuizJSON(0)
	}
	before := usedToday(ctxb(), uid)
	w = doMultipart(t, "/api/quiz/generate/study-from-files", uid, []part{{"files", "n.txt", []byte(lecture)}, {"outputs", "", []byte("cards,summary")}})
	res = decode[studyResp](t, w)
	if w.Code != 200 || res.Errors["summary"] != "ai_upstream" || len(res.Cards) != 1 || res.Summary != nil || res.Quiz != nil {
		t.Fatalf("partial: %d %s", w.Code, w.Body)
	}
	// a .txt file has no pages: the card names the file, page 0
	if res.Cards[0].File != 1 || res.Cards[0].Page != 0 {
		t.Fatalf("txt citation: %+v", res.Cards[0])
	}
	if got := usedToday(ctxb(), uid) - before; got != 1 {
		t.Fatalf("partial charged %d units, want 1", got)
	}
	// everything fails → 502, nothing charged
	f.reply = func(string) (int, string) { return 500, "" }
	before = usedToday(ctxb(), uid)
	w = doMultipart(t, "/api/quiz/generate/study-from-files", uid, []part{{"files", "n.txt", []byte(lecture)}})
	if w.Code != 502 || errCode(w) != "ai_upstream" || usedToday(ctxb(), uid) != before {
		t.Fatalf("all failed: %d %s used %d→%d", w.Code, w.Body, before, usedToday(ctxb(), uid))
	}
}

func TestStudySummaryNotInMaterial(t *testing.T) {
	newFakeAI(t, func(body string) (int, string) {
		return 200, `{"title":"","points":[{"text":"Материалда жоқ.","source_quote":""}]}`
	})
	uid := newUser(t)
	w := doMultipart(t, "/api/quiz/generate/study-from-files", uid, []part{{"files", "n.txt", []byte(lecture)}, {"outputs", "", []byte("summary")}, {"lang", "", []byte("kk")}})
	res := decode[studyResp](t, w)
	if w.Code != 200 || res.Summary == nil || len(res.Summary.Points) != 1 || !res.Summary.Points[0].Missing || res.Summary.Points[0].Text != "материалда жоқ" {
		t.Fatalf("not in material: %d %s", w.Code, w.Body)
	}
}

func TestStudyFromFilesRejects(t *testing.T) {
	studyFake(t)
	uid := newUser(t)
	// unauthenticated
	if w := doMultipart(t, "/api/quiz/generate/study-from-files", 0, []part{{"files", "n.txt", []byte(lecture)}}); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	cases := []struct {
		name  string
		parts []part
		code  int
		err   string
	}{
		{"unknown output", []part{{"files", "n.txt", []byte(lecture)}, {"outputs", "", []byte("cards,essay")}}, 400, "bad_options"},
		{"empty outputs", []part{{"files", "n.txt", []byte(lecture)}, {"outputs", "", []byte(" , ")}}, 400, "bad_options"},
		{"quiz count", []part{{"files", "n.txt", []byte(lecture)}, {"quizCount", "", []byte("50")}}, 400, "bad_options"},
		{"quiz count type", []part{{"files", "n.txt", []byte(lecture)}, {"quizCount", "", []byte("ten")}}, 400, "bad_options"},
		{"language", []part{{"files", "n.txt", []byte(lecture)}, {"lang", "", []byte("de")}}, 400, "bad_options"},
		{"too many pages", []part{{"files", "big.pptx", mustPptx(t, strings.Split(strings.Repeat("slide\n", 31), "\n")[:31]...)}}, 400, "too_many_pages"},
		{"oversized", []part{{"files", "big.txt", bytes.Repeat([]byte("a "), 5<<20+1)}}, 413, "file_too_large"},
		{"scanned pdf", []part{{"files", "scan.pdf", mustPDF(t, []string{}, []string{})}}, 422, "pdf_scanned"},
		{"exe", []part{{"files", "x.pdf", append([]byte("MZ\x90\x00"), make([]byte, 500)...)}}, 415, "file_type"},
	}
	for name, data := range hostilePDFs(t) {
		cases = append(cases, struct {
			name  string
			parts []part
			code  int
			err   string
		}{"hostile pdf: " + name, []part{{"files", "evil.pdf", data}}, 400, "file_invalid"})
	}
	for _, c := range cases {
		used := usedToday(ctxb(), uid)
		w := doMultipart(t, "/api/quiz/generate/study-from-files", uid, c.parts)
		hostile := strings.HasPrefix(c.name, "hostile")
		if hostile && (w.Code < 400 || w.Code >= 500) || !hostile && (w.Code != c.code || errCode(w) != c.err) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
		if usedToday(ctxb(), uid) != used {
			t.Errorf("%s: charged", c.name)
		}
	}
	// not multipart at all: JSON, NUL bytes, garbage → 400, never 500
	for _, body := range []string{`{"files": "x"}`, "\x00\x00\x00", strings.Repeat("A", 2<<20)} {
		if w := do(t, "POST", "/api/quiz/generate/study-from-files", uid, body); w.Code != 400 || errCode(w) != "no_files" {
			t.Errorf("non-multipart %.10q: %d %s", body, w.Code, w.Body)
		}
	}
	// daily budget: three outputs cost three units
	t.Setenv("QUIZ_AI_DAILY_UNITS", "2")
	if w := doMultipart(t, "/api/quiz/generate/study-from-files", newUser(t), []part{{"files", "n.txt", []byte(lecture)}}); w.Code != 429 || errCode(w) != "ai_daily" {
		t.Fatalf("budget: %d %s", w.Code, w.Body)
	}
	// the switch: off → 404 like an unknown route
	t.Setenv("FEATURE_STUDYAI", "false")
	if w := doMultipart(t, "/api/quiz/generate/study-from-files", uid, []part{{"files", "n.txt", []byte(lecture)}}); w.Code != 404 {
		t.Fatalf("feature off: %d", w.Code)
	}
}

// hostilePDFs are the parser's fuzz/hostile cases (internal/pdf/hostile_test.go, TestPDFTextHostile).
func hostilePDFs(t *testing.T) map[string][]byte {
	truncated := mustPDF(t, []string{"Photosynthesis is the process"})
	classic := func(trailer string, objs ...string) []byte {
		var b bytes.Buffer
		b.WriteString("%PDF-1.4\n")
		offs := []int{}
		for i, o := range objs {
			offs = append(offs, b.Len())
			fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
		}
		x := b.Len()
		fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
		for _, o := range offs {
			fmt.Fprintf(&b, "%010d 00000 n \n", o)
		}
		trailer = strings.ReplaceAll(trailer, "XREF", fmt.Sprint(x))
		fmt.Fprintf(&b, "trailer\n<</Size %d %s>>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, trailer, x)
		return b.Bytes()
	}
	return map[string][]byte{
		"prev loop": []byte("%PDF-1.4\nxref\n0 1\n0000000000 65535 f \ntrailer\n<</Size 1/Prev 9>>\nstartxref\n9\n%%EOF\n"),
		"self-nested object stream": append(append([]byte("%PDF-1.5\n2 0 obj\n<</Type/XRef/Size 3/W[1 1 1]/Root 1 0 R/Length 9>>\nstream\n"),
			0, 0, 0, 2, 1, 0, 1, 9, 0), "\nendstream\nendobj\nstartxref\n9\n%%EOF\n"...),
		"xref table Prev loop": classic("/Root 1 0 R/Prev XREF", "<</Type/Catalog>>"),
		"page tree loop":       classic("/Root 1 0 R", "<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Count 5/Kids[2 0 R]>>"),
		"header only":          []byte("%PDF-1.7\n"),
		"truncated":            truncated[:len(truncated)/2],
	}
}

func TestCiteFormat(t *testing.T) {
	lines := strings.Split(lecture, "\n")
	n := &notes{
		texts: []string{lines[0] + "\n\n" + lines[1], lines[2], lines[3] + "\n" + lines[4]},
		paged: [][]string{{lines[0], lines[1]}, nil, {lines[3], lines[4]}},
		files: []fileInfo{{Name: "a.pdf"}, {Name: "b.docx"}, {Name: "c.pptx"}},
	}
	for _, c := range []struct {
		quote      string
		file, page int
	}{
		{"which contain the green pigment chlorophyll", 1, 2},
		{"«THE LIGHT-DEPENDENT reactions»", 2, 0}, // docx: no pages; case / quote marks folded
		{"Oxygen is released as a by-product", 3, 2},
		{"chemical energy. It takes place", 1, 0}, // spans pages 1–2
		{"not in any file at all", 0, 0},
		{"", 0, 0},
	} {
		if f, p := n.cite(c.quote); f != c.file || p != c.page {
			t.Errorf("cite(%q) = %d/%d, want %d/%d", c.quote, f, p, c.file, c.page)
		}
	}
	if n.fileName(3) != "c.pptx" || n.fileName(0) != "" || n.fileName(9) != "" {
		t.Fatal("fileName")
	}
	// page texts of a real PDF
	ps, pages, err := pdfPages(t.Context(), lecturePDF(t))
	if err != nil || pages != 2 || len(ps) != 2 || !strings.Contains(ps[1], "Calvin") || strings.Contains(ps[0], "Calvin") {
		t.Fatalf("pdfPages: %v %d %q", err, pages, ps)
	}
}

// --- «Неге қате?» -----------------------------------------------------------------------------

// wrongAttempt generates a practice quiz from a PDF and submits it with every answer wrong.
func wrongAttempt(t *testing.T, uid int64) (attemptID int64, res Result) {
	t.Helper()
	w := doMultipart(t, "/api/quiz/generate/study-from-files", uid, []part{{"files", "lecture.pdf", lecturePDF(t)}, {"outputs", "", []byte("quiz")}, {"quizCount", "", []byte("3")}})
	sr := decode[studyResp](t, w)
	if w.Code != 200 || sr.Quiz == nil {
		t.Fatalf("practice quiz: %d %s", w.Code, w.Body)
	}
	pr := decode[playResp](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", sr.Quiz.ID), uid, nil))
	var answers []map[string]any
	for _, q := range pr.Questions {
		switch q.Type {
		case TMCQ:
			answers = append(answers, map[string]any{"questionId": q.ID, "answer": 0}) // correct is 1
		case TTrueFalse:
			answers = append(answers, map[string]any{"questionId": q.ID, "answer": false})
		case TMulti:
			answers = append(answers, map[string]any{"questionId": q.ID, "answer": []int{2}})
		}
	}
	w = do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/attempts", sr.Quiz.ID), uid, map[string]any{"answers": answers})
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	res = decode[Result](t, w)
	if res.WrongCount != 3 || res.AttemptID == nil {
		t.Fatalf("attempt: %+v", res)
	}
	for _, a := range res.Answers {
		if a.SourcePage == 0 || a.SourceFile != "lecture.pdf" {
			t.Fatalf("result lost the citation: %+v", a)
		}
	}
	return *res.AttemptID, res
}

func TestExplainWrong(t *testing.T) {
	f := studyFake(t)
	uid := newUser(t)
	aid, res := wrongAttempt(t, uid)
	path := fmt.Sprintf("/api/quiz/attempts/%d/explain", aid)
	pos := res.Answers[0].Position
	calls := func() int { return strings.Count(f.all(), "quiz question they answered wrongly") }

	before, used := calls(), usedToday(ctxb(), uid)
	w := do(t, "POST", path, uid, map[string]any{"position": pos, "lang": "ru"})
	out := decode[struct {
		Text       string `json:"text"`
		Cached     bool   `json:"cached"`
		SourcePage int    `json:"sourcePage"`
		SourceFile string `json:"sourceFile"`
	}](t, w)
	if w.Code != 200 || out.Cached || !strings.Contains(out.Text, "chloroplasts") || out.SourcePage != res.Answers[0].SourcePage || out.SourceFile != "lecture.pdf" {
		t.Fatalf("explain: %d %s", w.Code, w.Body)
	}
	if calls() != before+1 || usedToday(ctxb(), uid) != used+1 {
		t.Fatalf("first explain: calls %d→%d units %d→%d", before, calls(), used, usedToday(ctxb(), uid))
	}
	// grounded prompt: the source passage with its page, the «not in the material» rule, Russian
	all := f.all()
	for _, want := range []string{"Source passage (page ", "в материале нет", "Russian", "Correct answer: "} {
		if !strings.Contains(all, want) {
			t.Errorf("explain prompt lacks %q", want)
		}
	}
	// cache hit: same answer, no AI call, no unit — also for another student with the same question
	for i := range 3 {
		w = do(t, "POST", path, uid, map[string]any{"position": pos, "lang": "ru"})
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"cached":true`) {
			t.Fatalf("repeat %d: %d %s", i, w.Code, w.Body)
		}
	}
	if calls() != before+1 || usedToday(ctxb(), uid) != used+1 {
		t.Fatal("cache hit cost an AI call or a unit")
	}
	// another language is a separate entry
	if w := do(t, "POST", path, uid, map[string]any{"position": pos, "lang": "kk"}); w.Code != 200 || strings.Contains(w.Body.String(), `"cached":true`) {
		t.Fatalf("kk: %d %s", w.Code, w.Body)
	}
	// even with the budget gone and the AI off, a cached explanation is served
	t.Setenv("QUIZ_AI_DAILY_UNITS", "0")
	t.Setenv("OPENAI_API_KEY", "")
	if w := do(t, "POST", path, uid, map[string]any{"position": pos, "lang": "ru"}); w.Code != 200 {
		t.Fatalf("cached with AI off: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", path, uid, map[string]any{"position": res.Answers[1].Position, "lang": "ru"}); w.Code != 503 {
		t.Fatalf("miss with AI off: %d %s", w.Code, w.Body)
	}
	t.Setenv("OPENAI_API_KEY", "test-key")
	if w := do(t, "POST", path, uid, map[string]any{"position": res.Answers[1].Position, "lang": "ru"}); w.Code != 429 || errCode(w) != "ai_daily" {
		t.Fatalf("miss over budget: %d %s", w.Code, w.Body)
	}
}

func TestExplainPermissionsAndInput(t *testing.T) {
	studyFake(t)
	owner, stranger := newUser(t), newUser(t)
	aid, _ := wrongAttempt(t, owner)
	path := fmt.Sprintf("/api/quiz/attempts/%d/explain", aid)
	body := map[string]any{"position": 1}
	if w := do(t, "POST", path, 0, body); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
	// someone else's attempt reads as not found — and costs them nothing
	if w := do(t, "POST", path, stranger, body); w.Code != 404 || errCode(w) != "attempt_not_found" || usedToday(ctxb(), stranger) != 0 {
		t.Fatalf("stranger: %d %s", w.Code, w.Body)
	}
	for name, c := range map[string]struct {
		path string
		body any
		code int
	}{
		"bad id":          {"/api/quiz/attempts/abc/explain", body, 404},
		"missing attempt": {"/api/quiz/attempts/999999999/explain", body, 404},
		"no position":     {path, map[string]any{}, 400},
		"position 0":      {path, map[string]any{"position": 0}, 400},
		"position huge":   {path, map[string]any{"position": 1 << 30}, 400},
		"position type":   {path, `{"position": "1"}`, 400},
		"bad json":        {path, `{"position": `, 400},
		"NUL lang":        {path, "{\"position\": 1, \"lang\": \"k\\u0000k\"}", 400},
		"unknown lang":    {path, map[string]any{"position": 1, "lang": "de"}, 400},
		"no such answer":  {path, map[string]any{"position": 99}, 404},
		"huge body":       {path, `{"position": 1, "lang": "` + strings.Repeat("x", 1<<20) + `"}`, 400},
	} {
		if w := do(t, "POST", c.path, owner, c.body); w.Code != c.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// a correct answer has nothing to explain
	right := newUser(t)
	id, _ := createQuizT(t, right, sampleQuiz("private"))
	pr := decode[playResp](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", id), right, nil))
	w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/attempts", id), right, map[string]any{"answers": []map[string]any{
		{"questionId": pr.Questions[0].ID, "answer": 1}}})
	r := decode[Result](t, w)
	ok := fmt.Sprintf("/api/quiz/attempts/%d/explain", *r.AttemptID)
	if w := do(t, "POST", ok, right, map[string]any{"position": 1}); w.Code != 409 || errCode(w) != "not_wrong" {
		t.Fatalf("correct answer: %d %s", w.Code, w.Body)
	}
	// an ungraded poll has nothing to explain either
	if w := do(t, "POST", ok, right, map[string]any{"position": 5}); w.Code != 409 {
		t.Fatalf("poll: %d %s", w.Code, w.Body)
	}
	// a hand-made question without a source is explained from the question alone (not «grounded»)
	if w := do(t, "POST", ok, right, map[string]any{"position": 2}); w.Code != 200 {
		t.Fatalf("hand-made: %d %s", w.Code, w.Body)
	}
	// the switch
	t.Setenv("FEATURE_STUDYAI", "false")
	if w := do(t, "POST", path, owner, body); w.Code != 404 || errCode(w) != "not_found" {
		t.Fatalf("feature off: %d %s", w.Code, w.Body)
	}
}

// The explanation is built from the attempt's own snapshot: if the owner later changes the key,
// the explanation (and its cache entry) still matches what the student was shown.
func TestExplainUsesAttemptSnapshot(t *testing.T) {
	var mu sync.Mutex
	var prompts []string
	newFakeAI(t, func(body string) (int, string) {
		mu.Lock()
		prompts = append(prompts, body)
		mu.Unlock()
		return 200, "1. Step.\nCorrect answer: 4"
	})
	owner, player := newUser(t), newUser(t)
	id, meta := createQuizT(t, owner, sampleQuiz("public"))
	pr := decode[playResp](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", id), player, nil))
	w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/attempts", id), player, map[string]any{"answers": []map[string]any{{"questionId": pr.Questions[0].ID, "answer": 0}}})
	r := decode[Result](t, w)
	// the owner edits the question afterwards
	q := sampleQuiz("public")
	q["questions"].([]map[string]any)[0]["options"] = []string{"7", "8", "9"}
	q["version"] = meta["version"]
	if w := do(t, "PUT", fmt.Sprintf("/api/quiz/quizzes/%d", id), owner, q); w.Code != 200 {
		t.Fatalf("edit: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/quiz/attempts/%d/explain", *r.AttemptID), player, map[string]any{"position": 1, "lang": "kk"}); w.Code != 200 {
		t.Fatalf("explain: %d %s", w.Code, w.Body)
	}
	last := prompts[len(prompts)-1]
	var req struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.Unmarshal([]byte(last), &req)
	if len(req.Messages) != 2 || !strings.Contains(req.Messages[1].Content, "Correct answer: 4") || strings.Contains(req.Messages[1].Content, "8") {
		t.Fatalf("explained from the live quiz, not the attempt: %q", last)
	}
	if strings.Contains(last, userName(t, player)) {
		t.Fatal("student's name sent upstream")
	}
}

// Owner edits keep a question's citation; a bad one is a 400, not a 500.
func TestSourcePageRoundTrip(t *testing.T) {
	uid := newUser(t)
	q := sampleQuiz("private")
	q["questions"].([]map[string]any)[0]["sourceQuote"] = "2+2"
	q["questions"].([]map[string]any)[0]["sourcePage"] = 3
	q["questions"].([]map[string]any)[0]["sourceFile"] = "math.pdf"
	id, _ := createQuizT(t, uid, q)
	e := decode[struct {
		Questions []Question `json:"questions"`
	}](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d", id), uid, nil))
	if e.Questions[0].SourcePage != 3 || e.Questions[0].SourceFile != "math.pdf" {
		t.Fatalf("round trip: %+v", e.Questions[0])
	}
	for _, bad := range []any{-1, 10001, "3"} {
		q["questions"].([]map[string]any)[0]["sourcePage"] = bad
		if w := do(t, "POST", "/api/quiz/quizzes", uid, q); w.Code != 400 {
			t.Errorf("sourcePage %v: %d %s", bad, w.Code, w.Body)
		}
	}
	q["questions"].([]map[string]any)[0]["sourcePage"] = 1
	q["questions"].([]map[string]any)[0]["sourceFile"] = strings.Repeat("ф", 121)
	if w := do(t, "POST", "/api/quiz/quizzes", uid, q); w.Code != 400 {
		t.Errorf("long sourceFile: %d", w.Code)
	}
}
