package quiz

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// hwGroup makes a study group with star as starosta and the members.
func hwGroup(t *testing.T, star int64, members ...int64) int64 {
	t.Helper()
	var gid int64
	err := db.Tx(ctxb(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctxb(), `insert into study_groups (university, name, join_code) values ('TEST', 'ВТ-21-1', $1) returning id`,
			randomCode(8, "ABCDEFGHJKLMNPQRSTUVWXYZ23456789")).Scan(&gid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctxb(), `insert into study_group_members (group_id, user_id, role) values ($1, $2, 'starosta')`, gid, star); err != nil {
			return err
		}
		for _, m := range members {
			if _, err := tx.Exec(ctxb(), `insert into study_group_members (group_id, user_id) values ($1, $2)`, gid, m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return gid
}

type hwResp struct {
	Homework  Homework       `json:"homework"`
	URL       string         `json:"url"`
	Questions []PlayQuestion `json:"questions"`
}

func hwAnswers(qs []PlayQuestion, right bool) string {
	parts := []string{}
	for _, q := range qs {
		var a string
		switch q.Type {
		case "mcq":
			a = map[bool]string{true: "1", false: "0"}[right]
		case "true_false":
			a = map[bool]string{true: "true", false: "false"}[right]
		case "fill_blank":
			a = map[bool]string{true: `"су"`, false: `"мұз"`}[right]
		case "mcq_multi":
			a = map[bool]string{true: "[0, 2]", false: "[1]"}[right]
		default:
			a = "0"
		}
		parts = append(parts, fmt.Sprintf(`{"questionId": %d, "answer": %s}`, q.ID, a))
	}
	return `{"answers": [` + strings.Join(parts, ",") + `]}`
}

func setHWClock(t *testing.T, at time.Time) {
	t.Helper()
	old := HWNow
	HWNow = func() time.Time { return at }
	t.Cleanup(func() { HWNow = old })
}

func TestHomeworkGroupFlowAndPermissions(t *testing.T) {
	star, m1, m2, m3, outsider := newUser(t), newUser(t), newUser(t), newUser(t), newUser(t)
	gid := hwGroup(t, star, m1, m2, m3)
	qid, _ := createQuizT(t, star, sampleQuiz("public"))
	// the real notify (inbox rows; BOT_TOKEN is empty in tests), synchronously
	oldAsync := HWAsync
	HWAsync = func(fn func()) { fn() }
	t.Cleanup(func() { HWAsync = oldAsync })

	now := time.Now()
	due := now.Add(48 * time.Hour).UTC().Truncate(time.Second)
	path := fmt.Sprintf("/api/quiz/quizzes/%d/homework", qid)
	body := map[string]any{"groupId": gid, "dueAt": due.Format(time.RFC3339), "maxAttempts": 2, "subject": "Биология"}

	// auth missing, bad input, wrong owner, non-starosta, non-member
	if w := do(t, "POST", path, 0, body); w.Code != 401 {
		t.Fatalf("anon create: %d", w.Code)
	}
	for _, bad := range []any{`not json`, `{"dueAt": 5}`, `{"dueAt":"2020-01-01T00:00:00Z"}`,
		map[string]any{"dueAt": now.Add(time.Minute).Format(time.RFC3339)},
		map[string]any{"dueAt": now.Add(200 * 24 * time.Hour).Format(time.RFC3339)},
		map[string]any{"dueAt": due.Format(time.RFC3339), "maxAttempts": 11},
		map[string]any{"dueAt": due.Format(time.RFC3339), "maxAttempts": -1},
		map[string]any{"dueAt": due.Format(time.RFC3339), "groupId": -3},
		map[string]any{"dueAt": due.Format(time.RFC3339), "subject": strings.Repeat("я", 81)},
		map[string]any{"dueAt": due.Format(time.RFC3339), "note": strings.Repeat("я", 9000)},
		map[string]any{"dueAt": "tomorrow"},
		`{"dueAt":"` + due.Format(time.RFC3339) + `","note":"a\u0000b"}`} {
		if w := do(t, "POST", path, star, bad); w.Code != 400 {
			t.Fatalf("bad input %v: %d %s", bad, w.Code, w.Body)
		}
	}
	if w := do(t, "POST", path, m1, body); w.Code != 404 {
		t.Fatalf("someone else's quiz: %d", w.Code)
	}
	ownQuiz, _ := createQuizT(t, m1, sampleQuiz("private"))
	if w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/homework", ownQuiz), m1, body); w.Code != 403 || errCode(w) != "hw_not_starosta" {
		t.Fatalf("non-starosta member: %d %s", w.Code, w.Body)
	}
	outQuiz, _ := createQuizT(t, outsider, sampleQuiz("private"))
	if w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/homework", outQuiz), outsider, body); w.Code != 404 {
		t.Fatalf("non-member: %d", w.Code)
	}
	draft := sampleQuiz("private")
	draft["isDraft"] = true
	draftID, _ := createQuizT(t, star, draft)
	if w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/homework", draftID), star, body); w.Code != 400 || errCode(w) != "hw_quiz" {
		t.Fatalf("draft quiz: %d %s", w.Code, w.Body)
	}

	w := do(t, "POST", path, star, body)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	hw := decode[hwResp](t, w)
	code := hw.Homework.Code
	if hwCode(code) != code || !strings.HasSuffix(hw.URL, "/quiz/hw/"+code) || hw.Homework.Subject != "Биология" || hw.Homework.GroupName != "ВТ-21-1" {
		t.Fatalf("created: %s", w.Body)
	}

	// notify: every member except the owner, once; a retry with the same key sends nothing new
	inbox := func(uid int64) int {
		return count(t, `select count(*) from notifications where user_id = $1 and category = 'groups' and link = $2`, uid, "/quiz/hw/"+code)
	}
	for _, uid := range []int64{m1, m2, m3} {
		if n := inbox(uid); n != 1 {
			t.Fatalf("member %d inbox: %d", uid, n)
		}
	}
	NotifyHomework(ctxb(), hw.Homework.ID)
	NotifyHomework(ctxb(), hw.Homework.ID)
	for _, uid := range []int64{m1, m2, m3} {
		if n := inbox(uid); n != 1 {
			t.Fatalf("dedup member %d: %d", uid, n)
		}
	}
	if inbox(star) != 0 || inbox(outsider) != 0 {
		t.Fatal("owner or outsider notified")
	}

	// the regular routes are closed to non-owners while the homework is open (keys stay hidden)
	if w := do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", qid), m1, nil); w.Code != 404 {
		t.Fatalf("regular play during homework: %d", w.Code)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/clone", qid), m1, nil); w.Code != 404 {
		t.Fatalf("clone during homework: %d", w.Code)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/attempts", qid), m1, `{"answers":[]}`); w.Code != 404 {
		t.Fatalf("practice submit during homework: %d", w.Code)
	}
	if w := do(t, "POST", "/api/quiz/live/sessions", m1, map[string]any{"quizId": qid}); w.Code != 404 {
		t.Fatalf("live host during homework: %d", w.Code)
	}
	if w := do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", qid), star, nil); w.Code != 200 {
		t.Fatalf("owner play: %d", w.Code)
	}
	if strings.Contains(do(t, "GET", "/api/quiz/quizzes", 0, nil).Body.String(), fmt.Sprintf(`"id":%d,`, qid)) {
		t.Fatal("quiz with an open homework is listed")
	}

	// who may open it
	if w := do(t, "GET", "/api/quiz/hw/"+code, 0, nil); w.Code != 401 {
		t.Fatalf("anon open: %d", w.Code)
	}
	if w := do(t, "GET", "/api/quiz/hw/"+code, outsider, nil); w.Code != 404 {
		t.Fatalf("outsider open: %d", w.Code)
	}
	if w := do(t, "POST", "/api/quiz/hw/"+code+"/attempts", outsider, `{"answers":[]}`); w.Code != 404 {
		t.Fatalf("outsider submit: %d", w.Code)
	}
	if w := do(t, "GET", "/api/quiz/hw/abc", m1, nil); w.Code != 404 {
		t.Fatalf("bad code: %d", w.Code)
	}
	w = do(t, "GET", "/api/quiz/hw/"+strings.ToLower(code), m1, nil)
	open := decode[hwResp](t, w)
	if w.Code != 200 || len(open.Questions) != 5 || open.Homework.IsOwner || open.Homework.QuizID != 0 {
		t.Fatalf("member open: %d %s", w.Code, w.Body)
	}
	for _, leak := range []string{"correctIndex", "correctBool", "correctIndexes", `"answers"`, "explanation", "shareCode", "Арифметика"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Fatalf("play view leaks %s: %s", leak, w.Body)
		}
	}
	if w := do(t, "GET", "/api/quiz/hw/"+code, star, nil); w.Code != 200 || len(decode[hwResp](t, w).Questions) != 0 || !decode[hwResp](t, w).Homework.IsOwner {
		t.Fatalf("owner open: %d %s", w.Code, w.Body)
	}
	if w := do(t, "POST", "/api/quiz/hw/"+code+"/attempts", star, `{"answers":[]}`); w.Code != 403 {
		t.Fatalf("owner submit: %d", w.Code)
	}

	// submit: graded, right / wrong only
	for _, bad := range []string{`nope`, `{"answers": 5}`, `{"answers":[{"questionId":1,"answer":"\u0000"}]}`,
		`{"answers":[{"questionId":1,"answer":"` + strings.Repeat("я", 600<<10) + `"}]}`} {
		if w := do(t, "POST", "/api/quiz/hw/"+code+"/attempts", m1, bad); w.Code != 400 {
			t.Fatalf("bad submit %s: %d", bad, w.Code)
		}
	}
	w = do(t, "POST", "/api/quiz/hw/"+code+"/attempts", m1, hwAnswers(open.Questions, false))
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	for _, leak := range []string{`"correct"`, "correctIndex", "explanation", "sourceQuote", "Арифметика", `"given"`} {
		if strings.Contains(w.Body.String(), leak) {
			t.Fatalf("result leaks %s: %s", leak, w.Body)
		}
	}
	r1 := decode[HWResult](t, w)
	if r1.Percentage != 0 || r1.MaxScore != 4 || r1.Total != 5 || r1.AttemptsLeft != 1 || len(r1.Answers) != 5 {
		t.Fatalf("wrong attempt: %+v", r1)
	}
	if count(t, `select count(*) from quiz_attempts where user_id = $1`, m1) != 0 {
		t.Fatal("homework attempt landed in quiz_attempts (key snapshot)")
	}
	r2 := decode[HWResult](t, do(t, "POST", "/api/quiz/hw/"+code+"/attempts", m1, hwAnswers(open.Questions, true)))
	if r2.Percentage != 100 || r2.AttemptsLeft != 0 {
		t.Fatalf("right attempt: %+v", r2)
	}
	if w := do(t, "POST", "/api/quiz/hw/"+code+"/attempts", m1, hwAnswers(open.Questions, true)); w.Code != 409 || errCode(w) != "hw_no_attempts" {
		t.Fatalf("over the limit: %d %s", w.Code, w.Body)
	}
	if w := do(t, "GET", "/api/quiz/hw/"+code, m1, nil); len(decode[hwResp](t, w).Questions) != 0 || decode[hwResp](t, w).Homework.AttemptsUsed != 2 {
		t.Fatalf("no attempts left still shows questions: %s", w.Body)
	}

	// parallel submissions cannot both use the last attempt
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = do(t, "POST", "/api/quiz/hw/"+code+"/attempts", m2, hwAnswers(open.Questions, true)).Code
		}(i)
	}
	wg.Wait()
	if n := count(t, `select count(*) from quiz_homework_attempts where user_id = $1`, m2); n != 2 {
		t.Fatalf("parallel: %d attempts stored, codes %v", n, codes)
	}

	// the deadline: one second before is fine, at the due moment it is closed
	setHWClock(t, due.Add(-time.Second))
	if w := do(t, "POST", "/api/quiz/hw/"+code+"/attempts", m3, hwAnswers(open.Questions, false)); w.Code != 201 {
		t.Fatalf("just before the deadline: %d %s", w.Code, w.Body)
	}
	setHWClock(t, due)
	if w := do(t, "POST", "/api/quiz/hw/"+code+"/attempts", m3, hwAnswers(open.Questions, true)); w.Code != 409 || errCode(w) != "hw_closed" {
		t.Fatalf("at the deadline: %d %s", w.Code, w.Body)
	}
	if o := decode[hwResp](t, do(t, "GET", "/api/quiz/hw/"+code, m3, nil)); !o.Homework.Closed || len(o.Questions) != 0 {
		t.Fatalf("closed homework still playable: %+v", o.Homework)
	}

	// lists
	mine := decode[struct {
		Assigned []Homework `json:"assigned"`
		Created  []Homework `json:"created"`
	}](t, do(t, "GET", "/api/quiz/homework/mine", m1, nil))
	if len(mine.Assigned) != 1 || mine.Assigned[0].AttemptsUsed != 2 || *mine.Assigned[0].BestPercentage != 100 || len(mine.Created) != 0 {
		t.Fatalf("member mine: %+v", mine)
	}
	if out := decode[struct {
		Assigned []Homework `json:"assigned"`
	}](t, do(t, "GET", "/api/quiz/homework/mine", outsider, nil)); len(out.Assigned) != 0 {
		t.Fatalf("outsider sees homework: %+v", out)
	}
	mineStar := decode[struct {
		Created []Homework `json:"created"`
	}](t, do(t, "GET", "/api/quiz/homework/mine", star, nil))
	if len(mineStar.Created) != 1 || mineStar.Created[0].Completed != 3 || mineStar.Created[0].Assigned != 3 {
		t.Fatalf("owner mine: %+v", mineStar)
	}

	// report: the owner only; aggregation over each student's best attempt
	rp := fmt.Sprintf("/api/quiz/homework/%d/report", hw.Homework.ID)
	if w := do(t, "GET", rp, m1, nil); w.Code != 404 {
		t.Fatalf("member report: %d", w.Code)
	}
	if w := do(t, "GET", rp, 0, nil); w.Code != 401 {
		t.Fatalf("anon report: %d", w.Code)
	}
	w = do(t, "GET", rp, star, nil)
	rep := decode[Report](t, w)
	// m1 best 100, m2 best 100 (one right, one wrong), m3 0
	if w.Code != 200 || rep.Assigned != 3 || rep.Completed != 3 || rep.Distribution[0] != 1 || rep.Distribution[4] != 2 || rep.Average == nil || *rep.Average != 66 {
		t.Fatalf("report: %s", w.Body)
	}
	if len(rep.Hardest) != 4 || rep.Hardest[0].Answered != 3 || rep.Hardest[0].Correct != 2 || rep.Hardest[0].Rate != 66 || rep.Hardest[0].Position != 1 {
		t.Fatalf("hardest: %+v", rep.Hardest)
	}
	for _, leak := range []string{`"given"`, "correctIndex", `"answers"`} {
		if strings.Contains(w.Body.String(), leak) {
			t.Fatalf("report leaks %s", leak)
		}
	}

	// after the deadline the quiz is the owner's to share again
	if w := do(t, "DELETE", fmt.Sprintf("/api/quiz/homework/%d", hw.Homework.ID), m1, nil); w.Code != 404 {
		t.Fatalf("member delete: %d", w.Code)
	}
	if w := do(t, "DELETE", fmt.Sprintf("/api/quiz/homework/%d", hw.Homework.ID), star, nil); w.Code != 200 {
		t.Fatalf("owner delete: %d", w.Code)
	}
	if count(t, `select count(*) from quiz_homework_attempts where homework_id = $1`, hw.Homework.ID) != 0 {
		t.Fatal("attempts survive the homework")
	}
	if w := do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", qid), m1, nil); w.Code != 200 {
		t.Fatalf("play after the homework: %d", w.Code)
	}
}

func TestHomeworkByLink(t *testing.T) {
	owner, a, b := newUser(t), newUser(t), newUser(t)
	qid, _ := createQuizT(t, owner, sampleQuiz("private"))
	due := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	w := do(t, "POST", fmt.Sprintf("/api/quiz/quizzes/%d/homework", qid), owner, map[string]any{"dueAt": due})
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	hw := decode[hwResp](t, w).Homework
	if hw.GroupID != nil || hw.MaxAttempts != 1 {
		t.Fatalf("link homework: %+v", hw)
	}
	// any signed-in student with the link; joining is idempotent and puts it in their list
	if w := do(t, "POST", "/api/quiz/hw/"+hw.Code+"/join", 0, nil); w.Code != 401 {
		t.Fatalf("anon join: %d", w.Code)
	}
	if w := do(t, "POST", "/api/quiz/hw/"+hw.Code+"/join", owner, nil); w.Code != 403 {
		t.Fatalf("owner join: %d", w.Code)
	}
	for range 2 {
		if w := do(t, "POST", "/api/quiz/hw/"+hw.Code+"/join", a, nil); w.Code != 200 {
			t.Fatalf("join: %d %s", w.Code, w.Body)
		}
	}
	if n := count(t, `select count(*) from quiz_homework_takers where homework_id = $1`, hw.ID); n != 1 {
		t.Fatalf("takers: %d", n)
	}
	mine := decode[struct {
		Assigned []Homework `json:"assigned"`
	}](t, do(t, "GET", "/api/quiz/homework/mine", a, nil))
	if len(mine.Assigned) != 1 || mine.Assigned[0].QuestionCount != 5 {
		t.Fatalf("taker mine: %+v", mine)
	}
	if mb := decode[struct {
		Assigned []Homework `json:"assigned"`
	}](t, do(t, "GET", "/api/quiz/homework/mine", b, nil)); len(mb.Assigned) != 0 {
		t.Fatal("homework visible before opening the link")
	}
	// b submits straight away (also becomes a taker)
	qs := decode[hwResp](t, do(t, "GET", "/api/quiz/hw/"+hw.Code, b, nil)).Questions
	if w := do(t, "POST", "/api/quiz/hw/"+hw.Code+"/attempts", b, hwAnswers(qs, true)); w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	rep := decode[Report](t, do(t, "GET", fmt.Sprintf("/api/quiz/homework/%d/report", hw.ID), owner, nil))
	if rep.Assigned != 2 || rep.Completed != 1 || len(rep.Students) != 2 || rep.Students[0].Best == nil || rep.Students[1].Best != nil {
		t.Fatalf("link report: %+v", rep)
	}
	// homework attempts are part of the student's data export
	var raw []byte
	if err := db.WithUser(ctxb(), b, func(tx pgx.Tx) error {
		return tx.QueryRow(ctxb(), `select coalesce(jsonb_agg(a), '[]') from quiz_homework_attempts a`).Scan(&raw)
	}); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	_ = json.Unmarshal(raw, &rows)
	if len(rows) != 1 {
		t.Fatalf("RLS: a student sees %d homework attempts", len(rows))
	}
}

func TestHomeworkBucket(t *testing.T) {
	for p, want := range map[int]int{0: 0, 19: 0, 20: 1, 59: 2, 79: 3, 80: 4, 100: 4, -5: 0, 140: 4} {
		if Bucket(p) != want {
			t.Errorf("Bucket(%d) = %d, want %d", p, Bucket(p), want)
		}
	}
	for in, want := range map[string]string{"abcdefghjk": "ABCDEFGHJK", " ABCDEFGHJK ": "ABCDEFGHJK", "ABCDEFGHJI": "", "short": "", "ABCDEFGHJ0": ""} {
		if hwCode(in) != want {
			t.Errorf("hwCode(%q) = %q", in, hwCode(in))
		}
	}
}
