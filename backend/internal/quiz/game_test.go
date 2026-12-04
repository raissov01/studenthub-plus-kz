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

// Audit 2026-12-04 M4 (as revised): a blank submission is worth nothing (score 0, not stored, not counted), a blank
// feedback answer (the game's skip / time-out) still shows the correct answer and explanation, and the answer key is
// held back only while a live game of the quiz runs: from its signed-in players on a public quiz, from everyone but
// the owner on a private / share-code quiz. The lobby never locks.
func TestAnswerKeysNotLeaked(t *testing.T) {
	owner, gamer, other := newUser(t), newUser(t), newUser(t)
	id, _ := createQuizT(t, owner, sampleQuiz("public"))
	play := decode[playResp](t, do(t, "GET", fmt.Sprintf("/api/quiz/quizzes/%d/play", id), gamer, nil))
	q0 := play.Questions[0].ID
	submit := fmt.Sprintf("/api/quiz/quizzes/%d/attempts", id)
	feedback := fmt.Sprintf("/api/quiz/quizzes/%d/feedback", id)
	clone := fmt.Sprintf("/api/quiz/quizzes/%d/clone", id)
	plays := func() int { return count(t, "select plays from quizzes where id=$1", id) }

	// empty submissions (guest and signed-in, also with blank answers): a score of 0, nothing stored or counted
	for _, uid := range []int64{0, gamer} {
		for _, body := range []string{`{"answers":[]}`, fmt.Sprintf(`{"answers":[{"questionId":%d,"answer":null},{"questionId":%d,"answer":[]}]}`, q0, q0)} {
			w := do(t, "POST", submit, uid, body)
			res := decode[Result](t, w)
			if w.Code != 201 || res.Score != 0 || res.AttemptID != nil {
				t.Fatalf("empty submission uid=%d: %d %s", uid, w.Code, w.Body)
			}
		}
	}
	if plays() != 0 || count(t, "select count(*) from quiz_attempts where quiz_id=$1", id) != 0 {
		t.Fatal("empty submissions were stored or counted")
	}
	// a blank feedback answer scores 0 but shows the correct answer and explanation, like a wrong one
	for _, body := range []map[string]any{{"questionId": q0}, {"questionId": q0, "answer": nil}, {"questionId": q0, "answer": ""}} {
		w := do(t, "POST", feedback, gamer, body)
		v := decode[struct {
			Answer AnswerOut `json:"answer"`
		}](t, w)
		if w.Code != 200 || v.Answer.Credit != 0 || string(v.Answer.Correct) != "1" || v.Answer.Explanation != "Арифметика" {
			t.Fatalf("blank feedback %v: %d %s", body, w.Code, w.Body)
		}
	}

	answered := fmt.Sprintf(`{"answers":[{"questionId":%d,"answer":0}]}`, q0)
	fb := map[string]any{"questionId": q0, "answer": 0}
	addRoom := func(code string, quizID int64, status string, players ...int64) *room {
		rm := &room{code: code, quizID: quizID, hostID: owner, status: status, players: map[string]*player{}}
		for i, uid := range players {
			uid := uid
			rm.players[fmt.Sprint(i)] = &player{ID: fmt.Sprint(i), UserID: &uid}
		}
		theHub.mu.Lock()
		theHub.rooms[code] = rm
		theHub.mu.Unlock()
		t.Cleanup(func() { theHub.mu.Lock(); delete(theHub.rooms, code); theHub.mu.Unlock() })
		return rm
	}
	setStatus := func(rm *room, st string) { rm.mu.Lock(); rm.status = st; rm.mu.Unlock() }
	type call struct {
		path string
		body any
	}
	public := []call{{submit, answered}, {feedback, fb}, {clone, nil}}

	// public quiz, lobby: nobody is locked, not even its players
	rm := addRoom("LEAK01", id, "lobby", gamer)
	for _, c := range public {
		if w := do(t, "POST", c.path, gamer, c.body); w.Code == 409 {
			t.Fatalf("%s locked in the lobby: %s", c.path, w.Body)
		}
	}
	// public quiz, running: only the room's signed-in players are locked; other students, guests and the owner are not
	for _, st := range []string{"question", "reveal"} {
		setStatus(rm, st)
		for _, c := range public {
			if w := do(t, "POST", c.path, gamer, c.body); w.Code != 409 || errCode(w) != "live_running" {
				t.Fatalf("player %s during %s: %d %s", c.path, st, w.Code, w.Body)
			}
			if w := do(t, "POST", c.path, other, c.body); w.Code == 409 {
				t.Fatalf("non-player %s locked during %s: %s", c.path, st, w.Body)
			}
		}
		if w := do(t, "POST", feedback, 0, fb); w.Code != 200 {
			t.Fatalf("guest feedback locked during %s: %d", st, w.Code)
		}
		if w := do(t, "POST", feedback, owner, fb); w.Code != 200 {
			t.Fatalf("owner during own live game: %d %s", w.Code, w.Body)
		}
	}

	// share-code quiz, running: everyone but the owner is locked (players or not, guests too); not in the lobby
	uid, uq := createQuizT(t, owner, sampleQuiz("unlisted"))
	code := uq["shareCode"].(string)
	uplay := decode[playResp](t, do(t, "GET", "/api/quiz/s/"+code, other, nil))
	u0 := uplay.Questions[0].ID
	usubmit := fmt.Sprintf("/api/quiz/quizzes/%d/attempts", uid)
	ufeedback := fmt.Sprintf("/api/quiz/quizzes/%d/feedback", uid)
	unlisted := []call{
		{usubmit, map[string]any{"share": code, "answers": []map[string]any{{"questionId": u0, "answer": 0}}}},
		{ufeedback, map[string]any{"share": code, "questionId": u0, "answer": 0}},
		{"/api/quiz/s/" + code + "/clone", nil},
	}
	urm := addRoom("LEAK02", uid, "lobby", gamer)
	for _, c := range unlisted {
		if w := do(t, "POST", c.path, other, c.body); w.Code == 409 {
			t.Fatalf("share-code %s locked in the lobby: %s", c.path, w.Body)
		}
	}
	setStatus(urm, "question")
	for _, c := range unlisted {
		for _, who := range []int64{gamer, other} {
			if w := do(t, "POST", c.path, who, c.body); w.Code != 409 || errCode(w) != "live_running" {
				t.Fatalf("share-code %s uid=%d during a live game: %d %s", c.path, who, w.Code, w.Body)
			}
		}
	}
	if w := do(t, "POST", ufeedback, 0, unlisted[1].body); w.Code != 409 {
		t.Fatalf("guest share-code feedback during a live game: %d", w.Code)
	}
	if w := do(t, "POST", ufeedback, owner, unlisted[1].body); w.Code != 200 {
		t.Fatalf("owner during own share-code live game: %d %s", w.Code, w.Body)
	}

	// finished game: the player's review shows the keys again, and a real attempt is stored; plays count once per
	// player a day (gamer's and other's earlier real submits already counted today)
	setStatus(rm, "finished")
	before := plays()
	if before != 2 {
		t.Fatalf("plays = %d, want 2", before)
	}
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
	if plays() != before {
		t.Fatalf("plays = %d, want %d (once per player a day)", plays(), before)
	}
	if w := do(t, "POST", submit, 0, answered); w.Code != 201 || plays() != before {
		t.Fatalf("guest play counted: %d plays=%d", w.Code, plays())
	}
}
