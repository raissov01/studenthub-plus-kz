package quiz

// Quiz homework (FEATURE_QUIZHW, on by default): the owner of a quiz (a lecturer, a starosta) assigns it to a study
// group they are starosta of, or by a link, with a deadline and an attempts limit. Group members get it in their
// inbox (notify, category groups) and in their assignments list; link takers add it by opening the link. Students
// play alone before the deadline; the owner sees a report: who completed, the score distribution, the hardest
// questions. Nobody sees another student's answers.
//
// Security review #11 (answer keys): a homework attempt is graded on the server and answers only right / wrong per
// question — never the key, the explanation or the source quote — and it is stored in quiz_homework_attempts, not
// quiz_attempts, so the attempt view and «retry wrong» cannot reveal keys either. While a homework is open, the
// quiz is not playable, submittable or clonable by anyone but its owner through the regular routes (canPlay), so a
// public quiz cannot be practised for its keys first. The homework play view carries no share code.

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

// HomeworkFeature is the switch (FEATURE_QUIZHW); FEATURE_QUIZ must be on as well.
const HomeworkFeature = "quizhw"

// Limits (variables for tests).
var (
	HWMaxAttempts = 10                   // the most attempts an owner may allow
	HWMaxAhead    = 180 * 24 * time.Hour // the latest deadline
	HWMinAhead    = 5 * time.Minute      // the earliest deadline
	HWPerDay      = 20                   // homework one owner creates per day
)

// HWNow is the homework clock (tests move it).
var HWNow = time.Now

// HWSend delivers the «new homework» message; tests replace it. HWAsync runs the fan-out after the response.
var (
	HWSend = func(ctx context.Context, userID int64, text string, opts notify.Opts) error {
		_, err := notify.Send(ctx, userID, notify.CatGroups, text, opts)
		return err
	}
	HWAsync = func(fn func()) { safego.Go("quiz: homework fan-out", fn) }
)

var hwMsgs = map[string]httpx.Msg{
	"hw_not_found":    {KK: "Тапсырма табылмады.", RU: "Задание не найдено."},
	"hw_closed":       {KK: "Тапсырманың мерзімі өтіп кетті.", RU: "Срок задания истёк."},
	"hw_no_attempts":  {KK: "Барлық әрекет жұмсалды.", RU: "Все попытки использованы."},
	"hw_own":          {KK: "Бұл — өз тапсырмаңыз: нәтижелерін есептен көріңіз.", RU: "Это ваше задание: результаты смотрите в отчёте."},
	"hw_bad":          {KK: "Мерзімді (5 минуттан 180 күнге дейін) және әрекет санын (1–10) тексеріңіз.", RU: "Проверьте срок (от 5 минут до 180 дней) и число попыток (1–10)."},
	"hw_quiz":         {KK: "Тест жариялануы және кемінде бір сұрағы болуы керек.", RU: "Тест должен быть опубликован и иметь хотя бы один вопрос."},
	"hw_not_starosta": {KK: "Топқа тек старостасы тапсырма бере алады.", RU: "Задание группе может дать только её староста."},
	"hw_rate":         {KK: "Бүгін тым көп тапсырма берілді. Ертең қайталаңыз.", RU: "Сегодня выдано слишком много заданий. Повторите завтра."},
}

func hwFail(w http.ResponseWriter, r *http.Request, code string, status int) {
	m, ok := hwMsgs[code]
	if !ok {
		m = httpx.MsgBad
	}
	httpx.Error(w, r, status, code, m)
}

func init() {
	me.RegisterExport("quizHomeworkCreated", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select id, quiz_id, group_id, title, subject, note, due_at, max_attempts, created_at
			from quiz_homework where owner_id = app_user_id() order by id`)
	})
	me.RegisterExport("quizHomeworkAttempts", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select a.id, a.homework_id, a.score, a.max_score, a.percentage, a.correct_count, a.total,
			a.time_spent, a.created_at, coalesce((select jsonb_agg(jsonb_build_object('position', x.position, 'correct', x.is_correct)
			order by x.position) from quiz_homework_answers x where x.attempt_id = a.id), '[]') as answers
			from quiz_homework_attempts a where a.user_id = app_user_id() order by a.id`)
	})
}

func homeworkRoutes(h func(string, http.HandlerFunc)) {
	on := func(fn http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !features.Enabled(HomeworkFeature) {
				httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
				return
			}
			fn(w, r)
		}
	}
	w := func(fn auth.Handler) http.HandlerFunc { return on(auth.Write(auth.Need(fn))) }
	h("POST /api/quiz/quizzes/{id}/homework", w(hwCreate))
	h("GET /api/quiz/homework/mine", on(auth.Need(hwMine)))
	h("GET /api/quiz/homework/{id}/report", on(auth.Need(hwReport)))
	h("DELETE /api/quiz/homework/{id}", w(hwDelete))
	h("GET /api/quiz/hw/{code}", on(auth.Need(hwOpen)))
	h("POST /api/quiz/hw/{code}/join", w(hwJoin))
	h("POST /api/quiz/hw/{code}/attempts", w(hwSubmit))
}

// Homework is the API shape (owner and students alike; the counts are the viewer's own).
type Homework struct {
	ID              int64     `json:"id"`
	Code            string    `json:"code"`
	QuizID          int64     `json:"quizId,omitempty"` // owner only
	Title           string    `json:"title"`
	Subject         string    `json:"subject"`
	Note            string    `json:"note"`
	DueAt           time.Time `json:"dueAt"`
	MaxAttempts     int       `json:"maxAttempts"`
	GroupID         *int64    `json:"groupId"`
	GroupName       string    `json:"groupName,omitempty"`
	QuestionCount   int       `json:"questionCount"`
	TimePerQuestion int       `json:"timePerQuestion"`
	Shuffle         bool      `json:"shuffle"`
	Closed          bool      `json:"closed"`
	IsOwner         bool      `json:"isOwner"`
	AttemptsUsed    int       `json:"attemptsUsed"`
	BestPercentage  *int      `json:"bestPercentage"`
	Completed       int       `json:"completed,omitempty"` // owner: students with at least one attempt
	Assigned        int       `json:"assigned,omitempty"`  // owner: group members (without the owner) or link takers
	CreatedAt       time.Time `json:"createdAt"`
	ownerID         int64
}

const hwCols = `h.id, h.code, h.quiz_id, h.title, h.subject, h.note, h.due_at, h.max_attempts, h.group_id,
	coalesce(g.name, ''), q.question_count, q.time_per_question, q.shuffle, h.created_at, h.owner_id`

const hwFrom = ` from quiz_homework h join quizzes q on q.id = h.quiz_id left join study_groups g on g.id = h.group_id `

func scanHW(row pgx.Row, viewer int64, now time.Time) (*Homework, error) {
	var x Homework
	if err := row.Scan(&x.ID, &x.Code, &x.QuizID, &x.Title, &x.Subject, &x.Note, &x.DueAt, &x.MaxAttempts, &x.GroupID,
		&x.GroupName, &x.QuestionCount, &x.TimePerQuestion, &x.Shuffle, &x.CreatedAt, &x.ownerID); err != nil {
		return nil, err
	}
	x.IsOwner = x.ownerID == viewer
	x.Closed = !now.Before(x.DueAt)
	if !x.IsOwner {
		x.QuizID = 0
	}
	return &x, nil
}

const hwAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func hwCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 10 {
		return ""
	}
	for _, c := range s {
		if !strings.ContainsRune(hwAlphabet, c) {
			return ""
		}
	}
	return s
}

// ---------- create ----------

type hwIn struct {
	GroupID     *int64 `json:"groupId"`
	DueAt       string `json:"dueAt"` // RFC 3339
	MaxAttempts int    `json:"maxAttempts"`
	Subject     string `json:"subject"`
	Note        string `json:"note"`
}

// hwCreate: POST /api/quiz/quizzes/{id}/homework — the quiz owner; for a group, its starosta.
func hwCreate(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !needConsent(w, r, u) {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	var in hwIn
	if err := httpx.Decode(r, &in, 8<<10); err != nil {
		hwFail(w, r, "hw_bad", http.StatusBadRequest)
		return
	}
	now := HWNow()
	due, err := time.Parse(time.RFC3339, strings.TrimSpace(in.DueAt))
	if in.MaxAttempts == 0 {
		in.MaxAttempts = 1
	}
	subject, okS := hwText(in.Subject, 80, false)
	note, okN := hwText(in.Note, 500, true)
	if err != nil || due.Before(now.Add(HWMinAhead)) || due.After(now.Add(HWMaxAhead)) ||
		in.MaxAttempts < 1 || in.MaxAttempts > HWMaxAttempts || !okS || !okN || (in.GroupID != nil && *in.GroupID <= 0) {
		hwFail(w, r, "hw_bad", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var hw *Homework
	var code string
	err = db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		var title, quizSubject string
		var draft bool
		var count int
		err := tx.QueryRow(ctx, `select title, subject, is_draft, question_count from quizzes where id = $1 and user_id = app_user_id()`, id).
			Scan(&title, &quizSubject, &draft, &count)
		if errors.Is(err, pgx.ErrNoRows) {
			return errHWNotFound
		}
		if err != nil {
			return err
		}
		if draft || count == 0 {
			return errHWQuiz
		}
		if in.GroupID != nil {
			var role string
			err := tx.QueryRow(ctx, `select role from study_group_members where group_id = $1 and user_id = app_user_id()`, *in.GroupID).Scan(&role)
			if errors.Is(err, pgx.ErrNoRows) {
				return errHWNotFound
			}
			if err != nil {
				return err
			}
			if role != "starosta" {
				return errHWNotStarosta
			}
		}
		if ok, _ := ratelimit.Allow(ctx, "quiz:hw:"+itoa(u.ID), config.Int("QUIZ_HOMEWORK_PER_DAY", HWPerDay), 24*time.Hour); !ok {
			return errHWRate
		}
		if subject == "" {
			subject = clip(quizSubject, 80)
		}
		code = randomCode(10, hwAlphabet)
		var hid int64
		if err := tx.QueryRow(ctx, `insert into quiz_homework (quiz_id, owner_id, group_id, code, title, subject, note, due_at, max_attempts, created_at)
			values ($1, app_user_id(), $2, $3, $4, $5, $6, $7, $8, $9) returning id`,
			id, in.GroupID, code, clip(title, 200), subject, note, due, in.MaxAttempts, now).Scan(&hid); err != nil {
			return err
		}
		hw, err = scanHW(tx.QueryRow(ctx, `select `+hwCols+hwFrom+`where h.id = $1`, hid), u.ID, now)
		return err
	})
	switch {
	case errors.Is(err, errHWNotFound):
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	case errors.Is(err, errHWQuiz):
		hwFail(w, r, "hw_quiz", http.StatusBadRequest)
		return
	case errors.Is(err, errHWNotStarosta):
		hwFail(w, r, "hw_not_starosta", http.StatusForbidden)
		return
	case errors.Is(err, errHWRate):
		hwFail(w, r, "hw_rate", http.StatusTooManyRequests)
		return
	case err != nil:
		internal(w, r, "homework create", err)
		return
	}
	if hw.GroupID != nil {
		ctx := context.WithoutCancel(ctx)
		hid := hw.ID
		HWAsync(func() { NotifyHomework(ctx, hid) })
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"homework": hw, "url": config.SiteURL() + "/quiz/hw/" + code})
}

const (
	errHWNotFound    = sentinel("hw_not_found")
	errHWQuiz        = sentinel("hw_quiz")
	errHWNotStarosta = sentinel("hw_not_starosta")
	errHWRate        = sentinel("hw_rate")
	errHWClosed      = sentinel("hw_closed")
	errHWNoAttempts  = sentinel("hw_no_attempts")
	errHWOwn         = sentinel("hw_own")
)

// hwText trims and checks a one-line (or multi-line) text; "" is fine.
func hwText(s string, max int, multiline bool) (string, bool) {
	s = strings.TrimSpace(s)
	if !multiline {
		s = strings.Join(strings.Fields(s), " ")
	}
	for _, c := range s {
		if c == 0 || (c < 0x20 && c != '\n' && c != '\t') {
			return "", false
		}
	}
	return s, runes(s) <= max
}

// NotifyHomework tells every member of the homework's group (except the owner) about it, each in their language.
// The notify key names the homework, so running it twice (a retry) sends one message per member.
func NotifyHomework(ctx context.Context, hwID int64) {
	type rcpt struct {
		id   int64
		lang string
	}
	var group, title, code string
	var due time.Time
	var list []rcpt
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var owner int64
		var gid *int64
		if err := tx.QueryRow(ctx, `select h.owner_id, h.group_id, coalesce(g.name, ''), h.title, h.code, h.due_at
			from quiz_homework h left join study_groups g on g.id = h.group_id where h.id = $1`, hwID).
			Scan(&owner, &gid, &group, &title, &code, &due); err != nil {
			return err
		}
		if gid == nil {
			return nil
		}
		rows, err := tx.Query(ctx, `select m.user_id, u.lang from study_group_members m join users u on u.id = m.user_id
			where m.group_id = $1 and m.user_id <> $2 and u.deleted_at is null order by m.user_id`, *gid, owner)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (rcpt, error) {
			var x rcpt
			err := r.Scan(&x.id, &x.lang)
			return x, err
		})
		return err
	})
	if err != nil {
		log.Printf("quiz: homework %d notify: %v", hwID, err)
		return
	}
	dueS := due.In(almatyLoc()).Format("02.01.2006 15:04")
	for _, m := range list {
		var text string
		if m.lang == "ru" {
			text = fmt.Sprintf("<b>%s: тест-задание</b>\n«%s» — до %s", html.EscapeString(group), html.EscapeString(title), dueS)
		} else {
			text = fmt.Sprintf("<b>%s: тест-тапсырма</b>\n«%s» — мерзімі %s", html.EscapeString(group), html.EscapeString(title), dueS)
		}
		if err := HWSend(ctx, m.id, text, notify.Opts{Key: fmt.Sprintf("quizhw:%d", hwID), Link: "/quiz/hw/" + code}); err != nil {
			log.Printf("quiz: homework %d notify %d: %v", hwID, m.id, err)
		}
	}
}

func almatyLoc() *time.Location {
	if l, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return l
	}
	return time.FixedZone("Asia/Almaty", 5*3600)
}

// ---------- lists ----------

// hwMine: GET /api/quiz/homework/mine — {assigned: homework given to me (group or link), created: homework I gave}.
// Runs under RLS: a student sees only the homework of their groups and links they opened.
func hwMine(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	now := HWNow()
	assigned, created := []*Homework{}, []*Homework{}
	// which homework the student may see is decided by RLS (owner, group member, link taker); the details (the
	// quiz's question count, which a private quiz does not show under RLS) are read by the server for those ids
	var ids []int64
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select id from quiz_homework where due_at > $1::timestamptz - interval '30 days' or owner_id = app_user_id()
			order by due_at desc, id desc limit 300`, now)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
		return err
	})
	if err == nil && len(ids) > 0 {
		err = db.Tx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select `+hwCols+`,
				(select count(*) from quiz_homework_attempts a where a.homework_id = h.id and a.user_id = $2),
				(select max(percentage) from quiz_homework_attempts a where a.homework_id = h.id and a.user_id = $2)`+hwFrom+`
				where h.id = any($1) order by h.due_at desc, h.id desc`, ids, u.ID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var x Homework
				if err := rows.Scan(&x.ID, &x.Code, &x.QuizID, &x.Title, &x.Subject, &x.Note, &x.DueAt, &x.MaxAttempts, &x.GroupID,
					&x.GroupName, &x.QuestionCount, &x.TimePerQuestion, &x.Shuffle, &x.CreatedAt, &x.ownerID, &x.AttemptsUsed, &x.BestPercentage); err != nil {
					return err
				}
				x.IsOwner, x.Closed = x.ownerID == u.ID, !now.Before(x.DueAt)
				if x.IsOwner {
					created = append(created, &x)
				} else {
					x.QuizID = 0
					assigned = append(assigned, &x)
				}
			}
			return rows.Err()
		})
	}
	if err == nil && len(created) > 0 {
		// counts over other students' rows: the server reads them for the owner's own homework only
		err = db.Tx(ctx, func(tx pgx.Tx) error {
			for _, x := range created {
				if err := tx.QueryRow(ctx, `select (select count(distinct user_id) from quiz_homework_attempts where homework_id = $1), `+assignedCount,
					x.ID).Scan(&x.Completed, &x.Assigned); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err != nil {
		internal(w, r, "homework mine", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"assigned": assigned, "created": created})
}

// assignedCount: group members without the owner, or the link's takers ($1 = homework id).
const assignedCount = `(select case when h.group_id is null
		then (select count(*) from quiz_homework_takers t where t.homework_id = h.id)
		else (select count(*) from study_group_members m where m.group_id = h.group_id and m.user_id <> h.owner_id) end
	from quiz_homework h where h.id = $1)`

// ---------- one homework ----------

// loadHW reads a homework by code as the server and decides what the viewer may do: owner, eligible (a member of
// the group; anyone signed in for a link homework) or nothing (nil, as not found).
func loadHW(ctx context.Context, tx pgx.Tx, code string, viewer int64, now time.Time) (*Homework, bool, error) {
	hw, err := scanHW(tx.QueryRow(ctx, `select `+hwCols+hwFrom+`where h.code = $1`, code), viewer, now)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if hw.IsOwner {
		return hw, false, nil
	}
	if hw.GroupID != nil {
		var member bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from study_group_members where group_id = $1 and user_id = $2)`,
			*hw.GroupID, viewer).Scan(&member); err != nil {
			return nil, false, err
		}
		if !member {
			return nil, false, nil
		}
	}
	if err := tx.QueryRow(ctx, `select count(*), max(percentage) from quiz_homework_attempts where homework_id = $1 and user_id = $2`,
		hw.ID, viewer).Scan(&hw.AttemptsUsed, &hw.BestPercentage); err != nil {
		return nil, false, err
	}
	return hw, true, nil
}

// hwOpen: GET /api/quiz/hw/{code} — the homework and, while the viewer can still play, its questions (no keys).
func hwOpen(w http.ResponseWriter, r *http.Request, u *auth.User) {
	code := hwCode(r.PathValue("code"))
	if code == "" {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	ctx := r.Context()
	now := HWNow()
	var hw *Homework
	var qs []PlayQuestion
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var eligible bool
		var err error
		hw, eligible, err = loadHW(ctx, tx, code, u.ID, now)
		if err != nil || hw == nil {
			return err
		}
		if !hw.IsOwner && !eligible {
			hw = nil
			return nil
		}
		if eligible && !hw.Closed && hw.AttemptsUsed < hw.MaxAttempts {
			var quizID int64
			if err := tx.QueryRow(ctx, `select quiz_id from quiz_homework where id = $1`, hw.ID).Scan(&quizID); err != nil {
				return err
			}
			qs, err = loadPlay(ctx, tx, &Meta{ID: quizID, TimePerQuestion: hw.TimePerQuestion}, nil)
		}
		return err
	})
	if err != nil {
		internal(w, r, "homework open", err)
		return
	}
	if hw == nil {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	if qs == nil {
		qs = []PlayQuestion{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"homework": hw, "questions": qs})
}

// hwJoin: POST /api/quiz/hw/{code}/join — a link homework lands in the student's list (idempotent).
func hwJoin(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !needConsent(w, r, u) {
		return
	}
	code := hwCode(r.PathValue("code"))
	if code == "" {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	ctx := r.Context()
	now := HWNow()
	var hw *Homework
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var eligible bool
		var err error
		hw, eligible, err = loadHW(ctx, tx, code, u.ID, now)
		if err != nil || hw == nil || !eligible {
			return err
		}
		if hw.GroupID == nil {
			_, err = tx.Exec(ctx, `insert into quiz_homework_takers (homework_id, user_id) values ($1, $2) on conflict do nothing`, hw.ID, u.ID)
		}
		return err
	})
	if err != nil {
		internal(w, r, "homework join", err)
		return
	}
	if hw == nil || hw.IsOwner {
		if hw != nil {
			hwFail(w, r, "hw_own", http.StatusForbidden)
			return
		}
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"homework": hw})
}

// HWResult is a graded homework attempt as the student sees it: right / wrong per question, never the key.
type HWResult struct {
	AttemptID    int64      `json:"attemptId"`
	Score        float64    `json:"score"`
	MaxScore     int        `json:"maxScore"`
	Percentage   int        `json:"percentage"`
	CorrectCount int        `json:"correctCount"`
	Total        int        `json:"total"`
	AttemptsLeft int        `json:"attemptsLeft"`
	Answers      []HWAnswer `json:"answers"`
}

// HWAnswer is one graded answer of a homework attempt.
type HWAnswer struct {
	Position   int     `json:"position"`
	QuestionID int64   `json:"questionId"`
	Graded     bool    `json:"graded"`
	IsCorrect  bool    `json:"isCorrect"`
	Credit     float64 `json:"credit"`
}

// hwSubmit: POST /api/quiz/hw/{code}/attempts {answers} — before the deadline, within the attempts limit.
func hwSubmit(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !needConsent(w, r, u) {
		return
	}
	code := hwCode(r.PathValue("code"))
	if code == "" {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	var in submitIn
	if err := httpx.Decode(r, &in, 512<<10); err != nil || len(in.Answers) > MaxQuestions {
		fail(w, r, "bad_answers", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	now := HWNow()
	var out HWResult
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// one submission per student and homework at a time, so two parallel posts cannot both use the last attempt
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('quizhw:' || $1 || ':' || $2::text, 0))`, code, u.ID); err != nil {
			return err
		}
		hw, eligible, err := loadHW(ctx, tx, code, u.ID, now)
		if err != nil {
			return err
		}
		switch {
		case hw == nil:
			return errHWNotFound
		case hw.IsOwner:
			return errHWOwn
		case !eligible:
			return errHWNotFound
		case hw.Closed:
			return errHWClosed
		case hw.AttemptsUsed >= hw.MaxAttempts:
			return errHWNoAttempts
		}
		var quizID int64
		if err := tx.QueryRow(ctx, `select quiz_id from quiz_homework where id = $1`, hw.ID).Scan(&quizID); err != nil {
			return err
		}
		qs, err := loadFull(ctx, tx, quizID)
		if err != nil {
			return err
		}
		if len(qs) == 0 {
			return errBadAnswers
		}
		res, err := gradeAll(qs, nil, in.Answers)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `insert into quiz_homework_attempts (homework_id, user_id, score, max_score, percentage,
			correct_count, total, time_spent, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`,
			hw.ID, u.ID, res.Score, res.MaxScore, res.Percentage, res.CorrectCount, res.Total, res.TimeSpent, now).Scan(&out.AttemptID); err != nil {
			return err
		}
		out.Answers = []HWAnswer{}
		for _, a := range res.Answers {
			out.Answers = append(out.Answers, HWAnswer{Position: a.Position, QuestionID: *a.QuestionID, Graded: a.Graded, IsCorrect: a.IsCorrect, Credit: a.Credit})
			if !a.Graded {
				continue
			}
			if _, err := tx.Exec(ctx, `insert into quiz_homework_answers (attempt_id, position, question_id, credit, is_correct)
				values ($1, $2, $3, $4, $5)`, out.AttemptID, a.Position, *a.QuestionID, a.Credit, a.IsCorrect); err != nil {
				return err
			}
		}
		if hw.GroupID == nil {
			if _, err := tx.Exec(ctx, `insert into quiz_homework_takers (homework_id, user_id) values ($1, $2) on conflict do nothing`, hw.ID, u.ID); err != nil {
				return err
			}
		}
		out.Score, out.MaxScore, out.Percentage, out.CorrectCount, out.Total = res.Score, res.MaxScore, res.Percentage, res.CorrectCount, res.Total
		out.AttemptsLeft = hw.MaxAttempts - hw.AttemptsUsed - 1
		return nil
	})
	switch {
	case errors.Is(err, errHWNotFound):
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
	case errors.Is(err, errHWOwn):
		hwFail(w, r, "hw_own", http.StatusForbidden)
	case errors.Is(err, errHWClosed):
		hwFail(w, r, "hw_closed", http.StatusConflict)
	case errors.Is(err, errHWNoAttempts):
		hwFail(w, r, "hw_no_attempts", http.StatusConflict)
	case errors.Is(err, errBadAnswers):
		fail(w, r, "bad_answers", http.StatusBadRequest)
	case err != nil:
		internal(w, r, "homework submit", err)
	default:
		httpx.JSON(w, http.StatusCreated, out)
	}
}

// ---------- owner ----------

// Report is what the owner sees: no student's answers, only who completed, best scores and per-question rates.
type Report struct {
	Homework     *Homework        `json:"homework"`
	Assigned     int              `json:"assigned"`
	Completed    int              `json:"completed"`
	Students     []ReportStudent  `json:"students"`
	Distribution []int            `json:"distribution"` // best scores in 0–19, 20–39, 40–59, 60–79, 80–100
	Hardest      []ReportQuestion `json:"hardest"`      // up to 5 graded questions, lowest correct rate first
	Average      *int             `json:"average"`
}

// ReportStudent is one assigned student: name, attempts, best percentage (null = not done).
type ReportStudent struct {
	Name     string     `json:"name"`
	Attempts int        `json:"attempts"`
	Best     *int       `json:"best"`
	LastAt   *time.Time `json:"lastAt"`
}

// ReportQuestion is a question's correct rate over each student's best attempt.
type ReportQuestion struct {
	QuestionID int64  `json:"questionId"`
	Position   int    `json:"position"`
	Prompt     string `json:"prompt"`
	Correct    int    `json:"correct"`
	Answered   int    `json:"answered"`
	Rate       int    `json:"rate"` // percent
}

// Bucket maps a percentage to the distribution index.
func Bucket(p int) int { return min(max(p, 0)/20, 4) }

// hwOwned reads the viewer's own homework by id (RLS: as the owner), nil when it is not theirs.
func hwOwned(ctx context.Context, uid, id int64, now time.Time) (*Homework, error) {
	var hw *Homework
	err := db.WithUser(ctx, uid, func(tx pgx.Tx) error {
		var err error
		hw, err = scanHW(tx.QueryRow(ctx, `select `+hwCols+hwFrom+`where h.id = $1 and h.owner_id = app_user_id()`, id), uid, now)
		if errors.Is(err, pgx.ErrNoRows) {
			hw = nil
			return nil
		}
		return err
	})
	return hw, err
}

// hwReport: GET /api/quiz/homework/{id}/report — the owner only (404 otherwise).
func hwReport(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	ctx := r.Context()
	hw, err := hwOwned(ctx, u.ID, id, HWNow())
	if err != nil {
		internal(w, r, "homework report", err)
		return
	}
	if hw == nil {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	rep, err := BuildReport(ctx, hw)
	if err != nil {
		internal(w, r, "homework report", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, rep)
}

// BuildReport aggregates a homework's attempts (server read, after the ownership check).
func BuildReport(ctx context.Context, hw *Homework) (*Report, error) {
	rep := &Report{Homework: hw, Students: []ReportStudent{}, Distribution: make([]int, 5), Hardest: []ReportQuestion{}}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// the assigned students (group members without the owner, or link takers) plus anyone who submitted
		rows, err := tx.Query(ctx, `with people as (
				select m.user_id from study_group_members m where $2::bigint is not null and m.group_id = $2 and m.user_id <> $3
				union select t.user_id from quiz_homework_takers t where t.homework_id = $1
				union select a.user_id from quiz_homework_attempts a where a.homework_id = $1)
			select coalesce(nullif(u.name, ''), '—'), count(a.id), max(a.percentage), max(a.created_at)
			from people p join users u on u.id = p.user_id and u.deleted_at is null
			left join quiz_homework_attempts a on a.homework_id = $1 and a.user_id = p.user_id
			group by p.user_id, u.name order by max(a.percentage) desc nulls last, u.name, p.user_id limit 1000`, hw.ID, hw.GroupID, hw.ownerID)
		if err != nil {
			return err
		}
		rep.Students, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReportStudent, error) {
			var s ReportStudent
			err := r.Scan(&s.Name, &s.Attempts, &s.Best, &s.LastAt)
			return s, err
		})
		if err != nil {
			return err
		}
		sum := 0
		for _, s := range rep.Students {
			if s.Best != nil {
				rep.Completed++
				rep.Distribution[Bucket(*s.Best)]++
				sum += *s.Best
			}
		}
		rep.Assigned = len(rep.Students)
		if rep.Completed > 0 {
			avg := sum / rep.Completed
			rep.Average = &avg
		}
		// per question over each student's best attempt (ties: the latest)
		rows, err = tx.Query(ctx, `with best as (
				select distinct on (user_id) id from quiz_homework_attempts where homework_id = $1
				order by user_id, percentage desc, created_at desc, id desc)
			select x.question_id, min(q.position), min(q.prompt), count(*) filter (where x.is_correct), count(*)
			from quiz_homework_answers x join best b on b.id = x.attempt_id join quiz_questions q on q.id = x.question_id
			group by x.question_id`, hw.ID)
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReportQuestion, error) {
			var q ReportQuestion
			err := r.Scan(&q.QuestionID, &q.Position, &q.Prompt, &q.Correct, &q.Answered)
			if q.Answered > 0 {
				q.Rate = q.Correct * 100 / q.Answered
			}
			return q, err
		})
		if err != nil {
			return err
		}
		sort.SliceStable(all, func(i, j int) bool {
			if all[i].Rate != all[j].Rate {
				return all[i].Rate < all[j].Rate
			}
			return all[i].Position < all[j].Position
		})
		rep.Hardest = all[:min(5, len(all))]
		return nil
	})
	return rep, err
}

// hwDelete: DELETE /api/quiz/homework/{id} — the owner withdraws a homework (attempts go with it).
func hwDelete(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	ctx := r.Context()
	var n int64
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from quiz_homework where id = $1 and owner_id = app_user_id()`, id)
		n = tag.RowsAffected()
		return err
	})
	if err != nil {
		internal(w, r, "homework delete", err)
		return
	}
	if n == 0 {
		hwFail(w, r, "hw_not_found", http.StatusNotFound)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
