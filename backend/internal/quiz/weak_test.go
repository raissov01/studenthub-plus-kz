package quiz

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

type weakResp struct {
	Days     int `json:"days"`
	Subjects []struct {
		Subject  string `json:"subject"`
		Answered int    `json:"answered"`
		Correct  int    `json:"correct"`
		Percent  *int   `json:"percent"`
	} `json:"subjects"`
	Questions []struct {
		QuizID        int64  `json:"quizId"`
		QuizTitle     string `json:"quizTitle"`
		Prompt        string `json:"prompt"`
		WrongCount    int    `json:"wrongCount"`
		LastAttemptID int64  `json:"lastAttemptId"`
		Position      int    `json:"position"`
	} `json:"questions"`
}

func weakQuiz(t *testing.T, uid int64, subject string, prompts ...string) int64 {
	t.Helper()
	qs := []map[string]any{}
	for _, p := range prompts {
		qs = append(qs, map[string]any{"type": "mcq", "prompt": p, "options": []string{"a", "b", "c"}, "correctIndex": 1})
	}
	id, _ := createQuizT(t, uid, map[string]any{"title": "Тест " + subject, "subject": subject, "visibility": "public", "timePerQuestion": 20, "questions": qs})
	return id
}

// answerQuiz plays quiz `id` as uid: every mcq answered wrongly (0) or rightly (1), polls untouched.
func answerQuiz(t *testing.T, uid, id int64, right bool, retryOf int64) Result {
	t.Helper()
	pr := decode[playResp](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", id), uid, nil))
	var answers []map[string]any
	var ids []int64
	for _, q := range pr.Questions {
		ids = append(ids, q.ID)
		switch q.Type {
		case TMCQ:
			a := 0
			if right {
				a = 1
			}
			answers = append(answers, map[string]any{"questionId": q.ID, "answer": a})
		case TTrueFalse:
			answers = append(answers, map[string]any{"questionId": q.ID, "answer": right})
		case TFill:
			answers = append(answers, map[string]any{"questionId": q.ID, "answer": map[bool]string{true: "су", false: "zzz"}[right]})
		case TMulti:
			a := []int{1}
			if right {
				a = []int{0, 2}
			}
			answers = append(answers, map[string]any{"questionId": q.ID, "answer": a})
		}
	}
	body := map[string]any{"answers": answers, "questionIds": ids}
	if retryOf != 0 {
		body["retryOf"] = retryOf
	}
	w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/attempts", id), uid, body)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	return decode[Result](t, w)
}

func getWeak(t *testing.T, uid int64, query string) (*weakRespHolder, int) {
	t.Helper()
	w := do(t, "GET", "/api/quiz/me/weak"+query, uid, nil)
	h := &weakRespHolder{code: errCode(w), body: w.Body.String()}
	if w.Code == 200 {
		h.weakResp = decode[weakResp](t, w)
	}
	return h, w.Code
}

type weakRespHolder struct {
	weakResp
	code, body string
}

func TestWeakSpots(t *testing.T) {
	t.Setenv("FEATURE_WEAKSPOTS", "true")
	a := newUser(t)
	bio := weakQuiz(t, a, "Биология", "Жасуша ядросы?", "Хлоропласт?", "Рибосома?", "Митохондрия?")
	chem := weakQuiz(t, a, "Химия", "Су формуласы?")
	none := weakQuiz(t, a, "", "Тақырыпсыз сұрақ?")
	var lastBio Result
	for range 3 { // 3 attempts x 4 wrong = 12 answers
		lastBio = answerQuiz(t, a, bio, false, 0)
	}
	answerQuiz(t, a, chem, false, 0) // one attempt: thin data
	answerQuiz(t, a, none, false, 0)
	answerQuiz(t, a, none, false, 0)
	// a retry of the wrong ones must not change the numbers
	if r := answerQuiz(t, a, bio, false, *lastBio.AttemptID); r.Mode != "retry" {
		t.Fatalf("retry mode: %+v", r)
	}

	got, code := getWeak(t, a, "")
	if code != 200 || got.Days != 60 {
		t.Fatalf("weak: %d %s", code, got.body)
	}
	if len(got.Subjects) != 2 || got.Subjects[0].Subject != "Биология" || got.Subjects[0].Answered != 12 || got.Subjects[0].Correct != 0 ||
		got.Subjects[0].Percent == nil || *got.Subjects[0].Percent != 0 {
		t.Fatalf("subjects: %+v", got.Subjects)
	}
	// fewer than 8 answers: listed, no percentage («әзірге аз дерек»)
	if got.Subjects[1].Subject != "Химия" || got.Subjects[1].Answered != 1 || got.Subjects[1].Percent != nil {
		t.Fatalf("thin subject: %+v", got.Subjects[1])
	}
	// a quiz without a subject never makes a subject row, but its question (wrong in 2 attempts) is listed
	if len(got.Questions) != 5 {
		t.Fatalf("questions: %+v", got.Questions)
	}
	for _, q := range got.Questions {
		if q.WrongCount != 3 && q.Prompt != "Тақырыпсыз сұрақ?" {
			t.Errorf("wrongCount of %q = %d, want 3 (retry excluded)", q.Prompt, q.WrongCount)
		}
		if q.Prompt == "Тақырыпсыз сұрақ?" && q.WrongCount != 2 {
			t.Errorf("no-subject question wrongCount = %d", q.WrongCount)
		}
		if q.Prompt == "Су формуласы?" {
			t.Errorf("a question wrong in a single attempt is listed")
		}
		if q.LastAttemptID == 0 || q.Position == 0 || q.QuizTitle == "" {
			t.Errorf("incomplete row: %+v", q)
		}
	}
	// the key is never in the response
	if strings.Contains(got.body, "correctKey") || strings.Contains(got.body, "correct_key") || strings.Contains(got.body, `"answer"`) {
		t.Errorf("response mentions the key: %s", got.body)
	}
	// the last attempt id points at a real own attempt of that question
	if got.Questions[0].LastAttemptID != *lastBio.AttemptID && got.Questions[0].QuizID == bio {
		// the retry (mode retry) is skipped, so the latest practice attempt is lastBio
		t.Errorf("lastAttemptId = %d, want %d", got.Questions[0].LastAttemptID, *lastBio.AttemptID)
	}
}

// IDOR: another student's results never appear, whatever the query says.
func TestWeakSpotsOnlyOwnData(t *testing.T) {
	t.Setenv("FEATURE_WEAKSPOTS", "true")
	a, b, c := newUser(t), newUser(t), newUser(t)
	phys := weakQuiz(t, a, "Физика-A", "Ньютон заңы?", "Масса?")
	for range 4 {
		answerQuiz(t, a, phys, false, 0)
	}
	// b plays a's public quiz rightly, and has its own weak subject
	answerQuiz(t, b, phys, true, 0)
	mine := weakQuiz(t, b, "Тарих-B", "Жылы?", "Хан?")
	for range 2 {
		answerQuiz(t, b, mine, false, 0)
	}
	for _, q := range []string{"", "?days=60", "?days=180", fmt.Sprintf("?userId=%d", a), fmt.Sprintf("?user_id=%d&days=60", a), fmt.Sprintf("?uid=%d", a)} {
		got, code := getWeak(t, b, q)
		if code != 200 {
			t.Fatalf("%q: %d %s", q, code, got.body)
		}
		if strings.Contains(got.body, "Ньютон") || strings.Contains(got.body, "Масса") {
			t.Fatalf("%q leaked A's questions to B: %s", q, got.body)
		}
		for _, s := range got.Subjects {
			switch s.Subject {
			case "Тарих-B":
			case "Физика-A": // B's own single attempt on A's public quiz, not A's four
				if s.Answered != 2 || s.Correct != 2 {
					t.Fatalf("%q: B sees A's numbers: %+v", q, s)
				}
			default:
				t.Fatalf("%q: unexpected subject %+v", q, s)
			}
		}
		for _, x := range got.Questions {
			if x.QuizID == phys {
				t.Fatalf("%q: B has no wrong answers on A's quiz, got %+v", q, x)
			}
		}
	}
	// A sees A's own, with every attempt, but nothing of B's
	got, _ := getWeak(t, a, "")
	if strings.Contains(got.body, "Тарих-B") || len(got.Subjects) != 1 || got.Subjects[0].Subject != "Физика-A" || got.Subjects[0].Answered != 8 {
		t.Fatalf("A: %s", got.body)
	}
	// B's answer rows are not readable through A's session at row level either
	if n := userRows(t, a, b); n != 0 {
		t.Fatalf("RLS: A reads %d of B's attempts", n)
	}
	// no quizzes at all: empty lists, not null
	got, code := getWeak(t, c, "")
	if code != 200 || !strings.Contains(got.body, `"subjects":[]`) || !strings.Contains(got.body, `"questions":[]`) {
		t.Fatalf("empty: %d %s", code, got.body)
	}
	// signed out
	if w := do(t, "GET", "/api/quiz/me/weak", 0, nil); w.Code != 401 {
		t.Fatalf("anonymous: %d", w.Code)
	}
}

func userRows(t *testing.T, as, of int64) int {
	t.Helper()
	var n int
	err := db.WithUser(ctxb(), as, func(tx pgx.Tx) error {
		return tx.QueryRow(ctxb(), `select count(*) from quiz_attempts where user_id = $1`, of).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWeakSpotsDaysAndFlag(t *testing.T) {
	t.Setenv("FEATURE_WEAKSPOTS", "true")
	a := newUser(t)
	id := weakQuiz(t, a, "Дерек", "Бір?", "Екі?")
	for range 2 {
		answerQuiz(t, a, id, false, 0)
	}
	for _, q := range []string{"?days=6", "?days=181", "?days=0", "?days=-5", "?days=abc", "?days=60.5", "?days=99999999999999999999"} {
		if got, code := getWeak(t, a, q); code != 400 || got.code != "bad_days" {
			t.Errorf("%q: %d %s", q, code, got.body)
		}
	}
	for _, q := range []string{"?days=7", "?days=180", ""} {
		if _, code := getWeak(t, a, q); code != 200 {
			t.Errorf("%q: %d", q, code)
		}
	}
	// old attempts fall out of a short window and stay in a long one
	if err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxb(), `update quiz_attempts set created_at = now() - interval '100 days' where user_id = $1`, a)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := getWeak(t, a, "?days=60"); len(got.Subjects) != 0 || len(got.Questions) != 0 {
		t.Errorf("60 days still shows 100-day-old attempts: %s", got.body)
	}
	if got, _ := getWeak(t, a, "?days=180"); len(got.Subjects) != 1 || len(got.Questions) != 2 {
		t.Errorf("180 days: %s", got.body)
	}
	// switched off: indistinguishable from a missing route
	t.Setenv("FEATURE_WEAKSPOTS", "false")
	if w := do(t, "GET", "/api/quiz/me/weak", a, nil); w.Code != 404 {
		t.Errorf("flag off: %d", w.Code)
	}
}

func TestWeakSpotsBounded(t *testing.T) {
	t.Setenv("FEATURE_WEAKSPOTS", "true")
	a := newUser(t)
	for i := range 8 { // 8 subjects, 2 questions each, each answered wrongly twice
		id := weakQuiz(t, a, fmt.Sprintf("Пән %d", i), fmt.Sprintf("Сұрақ %d-1?", i), fmt.Sprintf("Сұрақ %d-2?", i))
		answerQuiz(t, a, id, false, 0)
		answerQuiz(t, a, id, false, 0)
	}
	got, code := getWeak(t, a, "")
	if code != 200 {
		t.Fatalf("%d %s", code, got.body)
	}
	if len(got.Subjects) > 5 || len(got.Questions) > 15 || len(got.Subjects)+len(got.Questions) > 20 {
		t.Fatalf("response too large: %d subjects, %d questions", len(got.Subjects), len(got.Questions))
	}
}

// the per-user filter and the time window are served by quiz_attempts_user (user_id, created_at desc)
func TestWeakSpotsUsesIndex(t *testing.T) {
	a := newUser(t)
	var plan []string
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctxb(), `set local enable_seqscan = off`); err != nil {
			return err
		}
		rows, err := tx.Query(ctxb(), `explain select t.id from quiz_attempts t where t.user_id = $1 and t.mode = 'practice'
			and t.created_at > now() - make_interval(days => 60)`, a)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				return err
			}
			plan = append(plan, l)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("explain:\n" + strings.Join(plan, "\n"))
	if !strings.Contains(strings.Join(plan, "\n"), "quiz_attempts_user") {
		t.Fatalf("index not used:\n%s", strings.Join(plan, "\n"))
	}
}
