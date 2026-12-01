package quiz

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// «Менің әлсіз жерлерім» (FEATURE_WEAKSPOTS, off by default; docs/WEAKSPOTS.md).
//
// GET /api/quiz/me/weak?days=60 reads only the signed-in student's own practice attempts of the last `days` days
// (7..180, otherwise 400): the subjects (quiz.subject) they miss most and the questions they got wrong in at least two
// different attempts. Every query filters on app_user_id() and runs under row-level security (db.WithUser), so
// nobody else's results can appear. No migration: it only selects from quiz_attempts, quiz_attempt_answers and quizzes.
// `retry` attempts are left out so a re-run of the wrong ones does not inflate the accuracy. The answer key is never
// returned; the student's own attempt (GET /api/quiz/attempts/{id}) already shows it.

const (
	WeakFeature     = "weakspots"
	weakDefaultDays = 60
	weakMinDays     = 7
	weakMaxDays     = 180
	// a subject's percentage is shown only from this many graded answers («әзірге аз дерек» below)
	weakMinAnswers  = 8
	weakMaxSubjects = 5
	weakMaxQuestion = 15
)

func weakOn(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !features.Enabled(WeakFeature) {
			httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
			return
		}
		fn(w, r)
	}
}

func weakPerMinute() int { return config.Int("QUIZ_WEAK_PER_MIN", 30) }

// WeakSubject is one subject. Percent is nil while there are fewer than weakMinAnswers answers.
type WeakSubject struct {
	Subject  string    `json:"subject"`
	Answered int       `json:"answered"`
	Correct  int       `json:"correct"`
	Percent  *int      `json:"percent"`
	LastAt   time.Time `json:"lastAt"`
}

// WeakQuestion is a question answered wrongly in two or more attempts. LastAttemptID and Position point at the
// latest wrong answer inside the student's own attempt.
type WeakQuestion struct {
	QuizID        int64     `json:"quizId"`
	QuizTitle     string    `json:"quizTitle"`
	Prompt        string    `json:"prompt"`
	WrongCount    int       `json:"wrongCount"`
	LastAttemptID int64     `json:"lastAttemptId"`
	Position      int       `json:"position"`
	LastAt        time.Time `json:"lastAt"`
}

func weakSpots(w http.ResponseWriter, r *http.Request, u *auth.User) {
	days := weakDefaultDays
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < weakMinDays || n > weakMaxDays {
			fail(w, r, "bad_days", http.StatusBadRequest)
			return
		}
		days = n
	}
	if ok, retry := ratelimit.Allow(r.Context(), "quiz:weak:"+itoa(u.ID), weakPerMinute(), time.Minute); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		fail(w, r, "ai_minute", http.StatusTooManyRequests)
		return
	}
	ctx := r.Context()
	subjects, questions := []WeakSubject{}, []WeakQuestion{}
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		// subjects with enough data first, the least accurate first; thin ones after them, shown without a percentage
		rows, err := tx.Query(ctx, `select q.subject, count(*)::int, (count(*) filter (where a.is_correct))::int, max(t.created_at)
			from quiz_attempt_answers a
			join quiz_attempts t on t.id = a.attempt_id
			join quizzes q on q.id = t.quiz_id
			where t.user_id = app_user_id() and t.mode = 'practice'
			  and t.created_at > now() - make_interval(days => $1)
			  and a.graded and a.given is not null and q.subject <> ''
			group by q.subject
			order by (count(*) >= $2) desc,
			  case when count(*) >= $2 then (count(*) filter (where a.is_correct))::float / count(*) end asc nulls last,
			  max(t.created_at) desc
			limit $3`, days, weakMinAnswers, weakMaxSubjects)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s WeakSubject
			if err := rows.Scan(&s.Subject, &s.Answered, &s.Correct, &s.LastAt); err != nil {
				rows.Close()
				return err
			}
			if s.Answered >= weakMinAnswers {
				p := s.Correct * 100 / s.Answered
				s.Percent = &p
			}
			subjects = append(subjects, s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `with wrong as (
				select t.quiz_id, a.prompt, t.id as attempt_id, a.position, t.created_at
				from quiz_attempt_answers a join quiz_attempts t on t.id = a.attempt_id
				where t.user_id = app_user_id() and t.mode = 'practice'
				  and t.created_at > now() - make_interval(days => $1)
				  and a.graded and a.given is not null and not a.is_correct
			), grp as (
				select quiz_id, prompt, count(distinct attempt_id)::int as wrong_count,
				  (array_agg(attempt_id order by created_at desc, attempt_id desc))[1] as last_attempt,
				  (array_agg(position order by created_at desc, attempt_id desc))[1] as pos,
				  max(created_at) as last_at
				from wrong group by quiz_id, prompt
				having count(distinct attempt_id) >= 2
			)
			select g.quiz_id, coalesce(q.title, ''), left(g.prompt, 300), g.wrong_count, g.last_attempt, g.pos, g.last_at
			from grp g left join quizzes q on q.id = g.quiz_id
			order by g.wrong_count desc, g.last_at desc, g.last_attempt desc
			limit $2`, days, weakMaxQuestion)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x WeakQuestion
			if err := rows.Scan(&x.QuizID, &x.QuizTitle, &x.Prompt, &x.WrongCount, &x.LastAttemptID, &x.Position, &x.LastAt); err != nil {
				return err
			}
			questions = append(questions, x)
		}
		return rows.Err()
	})
	if err != nil {
		internal(w, r, "weak spots", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"days": days, "subjects": subjects, "questions": questions})
}
