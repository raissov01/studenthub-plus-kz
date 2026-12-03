package quiz

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestGamePointsKeepAccuracySeparate(t *testing.T) {
	if gamePoints(1, 0, 30*time.Second, 1, false) != 1000 || gamePoints(1, 30*time.Second, 30*time.Second, 3, true) != 1200 || gamePoints(0, 0, time.Second, 10, true) != 0 {
		t.Fatal("incorrect speed/streak/double formula")
	}
	if gamePoints(.5, 0, time.Second, 8, true) != 500 {
		t.Fatal("partial credit gained a full-correct bonus")
	}
}
func TestFeedbackChecksAccessAndDoesNotCreateAttempts(t *testing.T) {
	owner, other := newUser(t), newUser(t)
	id, _ := createQuizT(t, owner, sampleQuiz("private"))
	play := decode[playResp](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", id), owner, nil))
	qid := play.Questions[0].ID
	path := fmt.Sprintf("/api/quiz/quizzes/%d/feedback", id)
	for _, uid := range []int64{0, other} {
		if w := do(t, "POST", path, uid, map[string]any{"questionId": qid, "answer": 1}); w.Code != 404 {
			t.Fatal("private key exposed", w.Code)
		}
	}
	w := do(t, "POST", path, owner, map[string]any{"questionId": qid, "answer": 1})
	v := decode[struct {
		Answer AnswerOut `json:"answer"`
	}](t, w)
	if w.Code != 200 || !v.Answer.IsCorrect || v.Answer.Credit != 1 {
		t.Fatal(w.Code, w.Body)
	}
	hint := decode[struct {
		Eliminated []int `json:"eliminated"`
	}](t, do(t, "POST", path, owner, map[string]any{"questionId": qid, "hint": true}))
	if len(hint.Eliminated) != 1 || hint.Eliminated[0] == 1 {
		t.Fatal("hint hid correct option", hint)
	}
	if w := do(t, "POST", path, owner, map[string]any{"questionId": qid + 99999, "answer": 1}); w.Code != 404 {
		t.Fatal("foreign question accepted")
	}
	if count(t, "select count(*) from quiz_attempts where quiz_id=$1", id) != 0 {
		t.Fatal("feedback created attempt or XP")
	}
}
func TestLivePowersAreServerOwnedAndSingleUse(t *testing.T) {
	key := 1
	q := Question{Type: TMCQ, Options: []string{"a", "b", "c", "d", "e"}, CorrectIndex: &key}
	makePlayer := func(id string) *player {
		return &player{ID: id, conn: &conn{send: make(chan []byte, 64), done: make(chan struct{})}}
	}
	p, dummy := makePlayer("p"), makePlayer("dummy")
	rm := &room{status: "question", questions: []Question{q}, qStart: time.Now(), deadline: time.Now().Add(time.Minute), players: map[string]*player{"p": p, "dummy": dummy}}
	rm.power(p, 0, "fifty_fifty")
	if len(p.hidden) != 3 || !p.powers["fifty_fifty"] {
		t.Fatal("missing hint")
	}
	for _, i := range p.hidden {
		if i == key {
			t.Fatal("correct choice removed")
		}
	}
	rm.power(p, 0, "double_score")
	rm.answer(p, 0, json.RawMessage("1"))
	if p.score < 1900 || p.score > 2000 || p.correct != 1 || p.doubled {
		t.Fatal("double score/accuracy wrong", p.score, p.correct)
	}
	score := p.score
	rm.power(p, 0, "skip")
	if p.score != score || p.powers["skip"] {
		t.Fatal("answered question accepted power")
	}
	p.answered = false
	p.streak = 3
	rm.power(p, 0, "streak_shield")
	rm.answer(p, 0, json.RawMessage("0"))
	if p.streak != 3 || p.shield || p.correct != 1 {
		t.Fatal("shield changed accuracy or lost streak")
	}
	p.answered = false
	rm.power(p, 0, "skip")
	if !p.answered || p.streak != 0 || p.correct != 1 {
		t.Fatal("skip marked correct")
	}
}
func TestLiveExtraTimeIsBoundedAndBenefitsEntireRoom(t *testing.T) {
	rm := &room{status: "question", deadline: time.Now().Add(time.Minute), players: map[string]*player{}}
	before := rm.deadline
	for i := 0; i < 4; i++ {
		id := fmt.Sprint(i)
		p := &player{ID: id, conn: &conn{send: make(chan []byte, 64), done: make(chan struct{})}}
		rm.players[id] = p
		rm.power(p, 0, "plus_time")
		if i == 3 && p.powers["plus_time"] {
			t.Fatal("extra-time cap bypassed")
		}
	}
	if rm.deadline.Sub(before) != 30*liveUnit {
		t.Fatal("unbounded extra time", rm.deadline.Sub(before))
	}
}

// Audit 2026-12-04 M4: no answer key for an empty submission or a blank feedback answer, none at all while a live
// game of the quiz is open (except to its owner), and the normal post-finish review still shows the keys.
func TestAnswerKeysNotLeaked(t *testing.T) {
	owner, gamer := newUser(t), newUser(t)
	id, _ := createQuizT(t, owner, sampleQuiz("public"))
	play := decode[playResp](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", id), gamer, nil))
	q0 := play.Questions[0].ID
	submit := fmt.Sprintf("/api/quiz/quizzes/%d/attempts", id)
	feedback := fmt.Sprintf("/api/quiz/quizzes/%d/feedback", id)
	plays := func() int { return count(t, "select plays from quizzes where id=$1", id) }

	// empty submissions (guest and signed-in, also with blank answers): a score of 0, no keys, nothing stored or counted
	for _, uid := range []int64{0, gamer} {
		for _, body := range []string{`{"answers":[]}`, fmt.Sprintf(`{"answers":[{"questionId":%d,"answer":null},{"questionId":%d,"answer":[]}]}`, q0, q0)} {
			w := do(t, "POST", submit, uid, body)
			res := decode[Result](t, w)
			if w.Code != 201 || res.Score != 0 || res.AttemptID != nil {
				t.Fatalf("empty submission uid=%d: %d %s", uid, w.Code, w.Body)
			}
			for _, a := range res.Answers {
				if (len(a.Correct) != 0 && string(a.Correct) != "null") || a.Explanation != "" {
					t.Fatalf("empty submission revealed a key: %s", w.Body)
				}
			}
		}
	}
	if plays() != 0 || count(t, "select count(*) from quiz_attempts where quiz_id=$1", id) != 0 {
		t.Fatal("empty submissions were stored or counted")
	}
	// a blank feedback answer (the game's skip / time-out) scores 0 without the key; a real one still gets its feedback
	for _, body := range []map[string]any{{"questionId": q0}, {"questionId": q0, "answer": nil}, {"questionId": q0, "answer": ""}} {
		w := do(t, "POST", feedback, gamer, body)
		v := decode[struct {
			Answer AnswerOut `json:"answer"`
		}](t, w)
		if w.Code != 200 || v.Answer.Credit != 0 || (len(v.Answer.Correct) != 0 && string(v.Answer.Correct) != "null") || v.Answer.Explanation != "" {
			t.Fatalf("blank feedback %v: %d %s", body, w.Code, w.Body)
		}
	}
	if w := do(t, "POST", feedback, gamer, map[string]any{"questionId": q0, "answer": 0}); w.Code != 200 || !strings.Contains(w.Body.String(), `"correct":1`) {
		t.Fatalf("real feedback: %d %s", w.Code, w.Body)
	}

	// a live game of the quiz is open: submit, feedback and copy are refused to everyone but the owner
	rm := &room{code: "LEAK01", quizID: id, hostID: gamer, status: "lobby", players: map[string]*player{}}
	theHub.mu.Lock()
	theHub.rooms[rm.code] = rm
	theHub.mu.Unlock()
	t.Cleanup(func() { theHub.mu.Lock(); delete(theHub.rooms, rm.code); theHub.mu.Unlock() })
	answered := fmt.Sprintf(`{"answers":[{"questionId":%d,"answer":0}]}`, q0)
	for _, c := range []struct {
		path string
		body any
	}{{submit, answered}, {feedback, map[string]any{"questionId": q0, "answer": 0}}, {fmt.Sprintf("/api/quiz/quizzes/%d/clone", id), nil}} {
		if w := do(t, "POST", c.path, gamer, c.body); w.Code != 409 || errCode(w) != "live_running" {
			t.Fatalf("%s during a live game: %d %s", c.path, w.Code, w.Body)
		}
		if c.path != submit && c.path != feedback {
			continue
		}
		if w := do(t, "POST", c.path, 0, c.body); w.Code != 409 {
			t.Fatalf("guest %s during a live game: %d", c.path, w.Code)
		}
	}
	if w := do(t, "POST", feedback, owner, map[string]any{"questionId": q0, "answer": 0}); w.Code != 200 {
		t.Fatalf("owner during own live game: %d %s", w.Code, w.Body)
	}
	// finished game: the legit review shows the keys again, and a real attempt is stored and counted once a day
	rm.mu.Lock()
	rm.status = "finished"
	rm.mu.Unlock()
	for i := 0; i < 2; i++ {
		w := do(t, "POST", submit, gamer, answered)
		res := decode[Result](t, w)
		if w.Code != 201 || res.AttemptID == nil || len(res.Answers) == 0 || len(res.Answers[0].Correct) == 0 {
			t.Fatalf("post-finish review: %d %s", w.Code, w.Body)
		}
		review := do(t, "GET", fmt.Sprintf("/api/quiz/attempts/%d", *res.AttemptID), gamer, nil)
		if review.Code != 200 || !strings.Contains(review.Body.String(), `"correct":1`) {
			t.Fatalf("stored review: %d %s", review.Code, review.Body)
		}
	}
	if plays() != 1 {
		t.Fatalf("plays = %d, want 1 (once per player a day)", plays())
	}
	if w := do(t, "POST", submit, 0, answered); w.Code != 201 || plays() != 1 {
		t.Fatalf("guest play counted: %d plays=%d", w.Code, plays())
	}
}
