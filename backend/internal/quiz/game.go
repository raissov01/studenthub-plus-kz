package quiz

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Game points and powers never change answer accuracy or university grades.
func gamePoints(credit float64, elapsed, limit time.Duration, streak int, doubled bool) int {
	if credit <= 0 || limit <= 0 {
		return 0
	}
	speed := 1 - math.Min(1, math.Max(0, float64(elapsed)/float64(limit)))/2
	points := int(math.Round(1000 * credit * speed))
	if credit == 1 && streak >= 3 {
		points += 100 * min(streak-2, 5)
	}
	if credit == 1 && doubled {
		points *= 2
	}
	return points
}
func eliminatedChoices(q Question) []int {
	if q.Type != TMCQ || q.CorrectIndex == nil || len(q.Options) < 3 {
		return []int{}
	}
	wrong := []int{}
	for i := range q.Options {
		if i != *q.CorrectIndex {
			wrong = append(wrong, i)
		}
	}
	rand.Shuffle(len(wrong), func(i, j int) { wrong[i], wrong[j] = wrong[j], wrong[i] })
	return wrong[:len(q.Options)-2]
}

// Practice feedback reveals only a chosen playable question. It creates no attempt or XP.
func gameFeedback(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	var in struct {
		QuestionID int64           `json:"questionId"`
		Answer     json.RawMessage `json:"answer"`
		Share      string          `json:"share"`
		Hint       bool            `json:"hint"`
	}
	if httpx.Decode(r, &in, 32<<10) != nil || in.QuestionID <= 0 {
		bad(w, r)
		return
	}
	m, err := loadMeta(r.Context(), id, viewerID(r))
	if err != nil || !canPlay(m, viewerID(r), normCode(in.Share)) {
		notFound(w, r)
		return
	}
	if liveLocked(m, viewerID(r)) {
		fail(w, r, "live_running", http.StatusConflict)
		return
	}
	var result *Result
	var eliminated []int
	found := false
	err = db.Tx(r.Context(), func(tx pgx.Tx) error {
		qs, err := loadFull(r.Context(), tx, id)
		if err != nil {
			return err
		}
		for _, q := range qs {
			if q.ID != in.QuestionID {
				continue
			}
			found = true
			if in.Hint {
				eliminated = eliminatedChoices(q)
				return nil
			}
			views, err := loadViews(r.Context(), tx, id)
			if err != nil {
				return err
			}
			result, err = gradeAll([]Question{q}, views, []AnswerIn{{QuestionID: q.ID, Answer: in.Answer}})
			return err
		}
		return nil
	})
	if err != nil {
		internal(w, r, "practice feedback", err)
		return
	}
	if !found {
		notFound(w, r)
		return
	}
	if in.Hint {
		httpx.JSON(w, 200, map[string]any{"eliminated": eliminated})
		return
	}
	if blankAnswer(in.Answer) {
		// a skip or a time-out (the game sends null) scores 0 without the key: a blank answer must not be a way to
		// read the key without trying (audit 2026-12-04 M4)
		redact(result)
	}
	httpx.JSON(w, 200, map[string]any{"answer": result.Answers[0]})
}

func (p *player) powerState() map[string]any {
	used := []string{}
	for _, key := range []string{"fifty_fifty", "plus_time", "double_score", "skip", "streak_shield"} {
		if p.powers[key] {
			used = append(used, key)
		}
	}
	return map[string]any{"used": used, "hidden": p.hidden, "double": p.doubled, "shield": p.shield, "streak": p.streak, "score": p.score}
}
func (rm *room) power(p *player, index int, key string) {
	reject := func() { p.conn.push(out("error", map[string]string{"code": "power_unavailable"})) }
	if rm.status != "question" || index != rm.current || p.answered || time.Now().After(rm.deadline) || p.powers[key] {
		reject()
		return
	}
	switch key {
	case "fifty_fifty":
		hidden := eliminatedChoices(rm.questions[rm.current])
		if len(hidden) == 0 {
			reject()
			return
		}
		p.hidden = hidden
	case "double_score":
		p.doubled = true
	case "streak_shield":
		p.shield = true
	case "plus_time":
		if rm.extraTime >= 30*liveUnit {
			reject()
			return
		}
		rm.extraTime += 10 * liveUnit
		rm.deadline = rm.deadline.Add(10 * liveUnit)
		if rm.timer != nil {
			rm.timer.Reset(time.Until(rm.deadline) + lateGrace)
		}
		rm.broadcast(out("time_added", map[string]any{"deadline": rm.deadline.UnixMilli(), "serverTime": time.Now().UnixMilli()}))
	case "skip":
	default:
		reject()
		return
	}
	if p.powers == nil {
		p.powers = map[string]bool{}
	}
	p.powers[key] = true
	if key == "skip" {
		p.skipping = true
		rm.answer(p, index, json.RawMessage("null"))
		p.skipping = false
	}
	p.conn.push(out("power_state", p.powerState()))
}
