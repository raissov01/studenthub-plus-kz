package wabot

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Manual what-if calculation, using the same 60/40 rule as frontend/src/lib/scores.ts.
// No journal reads or account requirement. Only hashed chat keys and typed numbers live in RAM for 15 minutes.
type examCalcState struct {
	goal              float64
	label             string
	r1, r2, admission *float64
	updated           time.Time
}
type examCalcMemory struct {
	sync.Mutex
	chats map[string]examCalcState
}

var examCalculations = examCalcMemory{chats: map[string]examCalcState{}}
var examGoal = regexp.MustCompile(`(?:^|[^0-9])([345])(?:[^0-9]|$)`)
var examRating = regexp.MustCompile(`(?i)(?:р|r)\s*([12])\s*[:=—-]?\s*([0-9]{1,3}(?:[.,][0-9]+)?)`)
var examAdmission = regexp.MustCompile(`(?i)(?:рд|rd|допуск|рейтинг(?: допуска)?)\s*[:=]\s*([0-9]{1,3}(?:[.,][0-9]+)?)`)
var examPair = regexp.MustCompile(`^\s*([0-9]{1,3}(?:[.,][0-9]+)?)\s*[/;\s]\s*([0-9]{1,3}(?:[.,][0-9]+)?)\s*$`)

func calcContains(q string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(q, word) {
			return true
		}
	}
	return false
}
func examCalcQuestion(q string) bool {
	if generalGradeExplanation(q) || publicExamSchedule(q) {
		return false
	}
	q = commandLetters.Replace(strings.ToLower(q))
	if calcContains(q, "gpa", "гпа", "жпа") && !calcContains(q, "емес", "не gpa", "не гпа", "not gpa") {
		return false
	}
	return calcContains(q, "сесси", "емтихан", "экзамен", "exam", "session") && calcContains(q, "балл", "канша", "неше", "сколько", "need", "калькулятор", "calculator", "алу", "алгым", "жету", "жетк", "оценк", "багак")
}
func calcScore(s string) *float64 {
	n, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	if err != nil || n < 0 || n > 100 {
		return nil
	}
	return &n
}
func setExamGoal(state *examCalcState, q string) bool {
	m := examGoal.FindStringSubmatch(q)
	if m == nil {
		return false
	}
	state.label = m[1]
	state.goal = map[string]float64{"3": 50, "4": 70, "5": 90}[m[1]]
	return true
}
func examCalcPrompt(lang string, s examCalcState) string {
	if s.goal == 0 {
		return tr(lang, "Қандай қорытынды баға керек: 3, 4 немесе 5?", "Какая итоговая оценка нужна: 3, 4 или 5?", "Which final grade do you want: 3, 4 or 5?")
	}
	return tr(lang, "Есептеп беремін. Platonus-тағы *Р1 және Р2 рейтингтерін* жіберіңіз: *Р1=80, Р2=85*. Немесе дайын рұқсат рейтингі болса: *РД=82.5*. Бұл — РК бақылауының жеке балы емес, кезеңнің қорытынды рейтингі. Сайтқа тіркелу қажет емес.", "Посчитаю. Пришлите *рейтинги Р1 и Р2* из Platonus: *Р1=80, Р2=85*. Или готовый рейтинг допуска: *РД=82.5*. Это итоговые рейтинги периодов, а не отдельные баллы РК. Регистрация на сайте не нужна.", "Send your period ratings: *R1=80, R2=85*, or admission rating: *RD=82.5*. Use the period ratings, not individual test marks. No site account is needed.")
}
func examCalcAnswer(lang string, s examCalcState) string {
	r := 0.0
	if s.admission != nil {
		r = *s.admission
	} else {
		r = (*s.r1 + *s.r2) / 2
	}
	note := tr(lang, "\nБолжам: қорытынды = 0,6 × рейтинг + 0,4 × емтихан. Емтиханның ең төменгі балы — 50. Нақты қорытындыны Platonus көрсетеді.", "\nРасчёт: итог = 0,6 × рейтинг + 0,4 × экзамен. Минимум на экзамене — 50. Официальный итог смотрите в Platonus.", "\nEstimate: final = 0.6 × rating + 0.4 × exam. Minimum exam score: 50. Platonus shows the official result.")
	if r < 50 {
		return tr(lang, fmt.Sprintf("Рұқсат рейтингі: %.1f/100. Ол 50-ден төмен: алдымен рейтингті көтеру қажет.", r), fmt.Sprintf("Рейтинг допуска: %.1f/100. Он ниже 50: сначала нужно повысить рейтинг.", r), fmt.Sprintf("Admission rating: %.1f/100. Raise it to at least 50 first.", r)) + note
	}
	need := math.Max(50, math.Ceil((s.goal-.6*r)/.4-1e-9))
	if need > 100 {
		return tr(lang, fmt.Sprintf("Рейтинг: %.1f/100. «%s» үшін қазір 100-ден артық емтихан балы қажет. Емтиханнан 100 алғанда қорытынды %.1f болады. Рейтингті көтеру керек.", r, s.label, .6*r+40), fmt.Sprintf("Рейтинг: %.1f/100. Для «%s» сейчас нужно больше 100 на экзамене. При 100 итог будет %.1f. Нужно повысить рейтинг.", r, s.label, .6*r+40), fmt.Sprintf("Rating: %.1f/100. Grade %s needs more than 100 on the exam. An exam score of 100 gives %.1f. Raise the rating first.", r, s.label, .6*r+40)) + note
	}
	return tr(lang, fmt.Sprintf("Рейтинг: %.1f/100.\n«%s» алу үшін емтиханнан *кемінде %.0f/100* қажет.\nҚорытынды: 0,6 × %.1f + 0,4 × %.0f = %.1f (мақсат — %.0f).", r, s.label, need, r, need, .6*r+.4*need, s.goal), fmt.Sprintf("Рейтинг: %.1f/100.\nДля «%s» нужно *не меньше %.0f/100* на экзамене.\nИтог: 0,6 × %.1f + 0,4 × %.0f = %.1f (цель — %.0f).", r, s.label, need, r, need, .6*r+.4*need, s.goal), fmt.Sprintf("Rating: %.1f/100.\nGrade %s needs *at least %.0f/100* on the exam.\nFinal: 0.6 × %.1f + 0.4 × %.0f = %.1f (target: %.0f).", r, s.label, need, r, need, .6*r+.4*need, s.goal)) + note
}
func examCalcReply(ctx context.Context, key, msg, lang string) ([]Reply, bool) {
	if explicitVoice(msg) || Injection(msg) || OthersData(msg) || AsksContact(msg) || ForeignLinks(msg) || Abusive(msg) {
		return nil, false
	}
	initial := examCalcQuestion(msg)
	examCalculations.Lock()
	defer examCalculations.Unlock()
	now := time.Now()
	for k, v := range examCalculations.chats {
		if now.Sub(v.updated) >= 15*time.Minute {
			delete(examCalculations.chats, k)
		}
	}
	state, pending := examCalculations.chats[key]
	if !initial && !pending {
		return nil, false
	}
	if initial {
		state = examCalcState{}
		setExamGoal(&state, msg)
	}
	ratings := examRating.FindAllStringSubmatch(msg, -1)
	adm := examAdmission.FindStringSubmatch(msg)
	pair := examPair.FindStringSubmatch(msg)
	goalOnly := pending && state.goal == 0 && len(strings.TrimSpace(msg)) == 1 && setExamGoal(&state, msg)
	if !initial && !goalOnly && len(ratings) == 0 && adm == nil && pair == nil {
		delete(examCalculations.chats, key)
		return nil, false
	}
	if ok, _ := allow(ctx, "wa:calc:"+key, 20, time.Minute); !ok {
		return nil, true
	}
	invalid := false
	for _, m := range ratings {
		v := calcScore(m[2])
		if v == nil {
			invalid = true
		}
		if m[1] == "1" {
			state.r1 = v
		} else {
			state.r2 = v
		}
	}
	if adm != nil {
		state.admission = calcScore(adm[1])
		invalid = invalid || state.admission == nil
	}
	if pair != nil && pending {
		state.r1 = calcScore(pair[1])
		state.r2 = calcScore(pair[2])
		invalid = invalid || state.r1 == nil || state.r2 == nil
	}
	if len(examCalculations.chats) >= 256 && !pending {
		for k := range examCalculations.chats {
			delete(examCalculations.chats, k)
			break
		}
	}
	state.updated = now
	examCalculations.chats[key] = state
	if invalid {
		return text(tr(lang, "Рейтинг 0–100 аралығында болсын. Мысалы: Р1=80, Р2=85.", "Рейтинги должны быть от 0 до 100. Например: Р1=80, Р2=85.", "Ratings must be between 0 and 100. For example: R1=80, R2=85.")), true
	}
	if state.goal == 0 || (state.admission == nil && (state.r1 == nil || state.r2 == nil)) {
		return text(examCalcPrompt(lang, state)), true
	}
	delete(examCalculations.chats, key)
	return text(examCalcAnswer(lang, state)), true
}
