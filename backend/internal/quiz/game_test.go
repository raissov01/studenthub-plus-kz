package quiz

import (
	"encoding/json"
	"fmt"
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
	if w := do(t, "POST", path, owner, map[string]any{"questionId": qid + 99999}); w.Code != 404 {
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
