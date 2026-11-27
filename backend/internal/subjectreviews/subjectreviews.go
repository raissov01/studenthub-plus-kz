// Package subjectreviews is «Пәндерге пікір» (FEATURE_SUBJECT_REVIEWS, off by default; docs/SUBJECT_REVIEWS.md):
// students who took a subject rate the SUBJECT (difficulty, usefulness, workload, 1–5), may leave a short tip and
// say the term. Never about teachers: there is no teacher field and the tip filter refuses teacher names.
//
// Rules:
//   - Writing: a consented student with an active Platonus link whose transcript or gradebook has the subject (its
//     Russian code). One review per student and subject, editable and deletable.
//   - Publishing: ratings at once; a tip goes through the shared moderation queue (kind subject_review_tip), so a
//     moderator reads every tip before anyone else does. Ratings are numbers in a fixed range and only ever shown as
//     averages, so holding them back would only hide the subject's picture; free text is what can hurt someone.
//   - Anonymity: other students get only aggregates and tip texts, never an author, and only for a subject with at
//     least SUBJECT_REVIEWS_MIN (≥ 5) reviews; below that «Пікір аз». Against differencing, the aggregates are a
//     snapshot rewritten only after k distinct students changed the subject (noteChange), the count is a bucket
//     (5+, 10+, 20+, …) and reads are rate-limited. A tip is known by a random key (tip_key), which is also its
//     stable order: no review id, no term, no time. The moderation queue hides the author too (AnonymousKind), and a
//     replaced or deleted tip leaves no queue item behind.
//   - Reports: «Шағым» on a tip (its key) uses the shared /api/reports rule; a tip hidden by reports goes back to
//     the queue.
package subjectreviews

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/moderation"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

const (
	Feature = "subject_reviews"
	// KindTip is both the moderation queue kind and the report target kind of a tip (target id = review id).
	KindTip = "subject_review_tip"
	tipMax  = 500
	maxTips = 30
)

// MinReviews is k of the k-anonymity rule: SUBJECT_REVIEWS_MIN, never below 5.
func MinReviews() int { return max(5, config.Int("SUBJECT_REVIEWS_MIN", 5)) }

func init() {
	moderation.AnonymousKind(KindTip)
	moderation.OnApprove(KindTip, func(ctx context.Context, tx pgx.Tx, s moderation.Submission) error {
		return decide(ctx, tx, s, "published", "")
	})
	moderation.OnReject(KindTip, func(ctx context.Context, tx pgx.Tx, s moderation.Submission) error {
		reason := ""
		if s.Reason != nil {
			reason = *s.Reason
		}
		return decide(ctx, tx, s, "rejected", reason)
	})
	moderation.Notice(KindTip, func(s moderation.Submission, approved bool, lang string) string {
		reason := ""
		if s.Reason != nil {
			reason = *s.Reason
		}
		if lang == "ru" {
			if approved {
				return "Ваш совет к предмету опубликован (анонимно)."
			}
			return "Ваш совет к предмету не опубликован. Причина: " + htmlEscape(reason) + "\nОценки остаются; совет можно исправить."
		}
		if approved {
			return "Пәнге жазған кеңесіңіз жарияланды (аноним)."
		}
		return "Пәнге жазған кеңесіңіз жарияланбады. Себебі: " + htmlEscape(reason) + "\nБағаларыңыз сақталды; кеңесті түзетуге болады."
	})
	moderation.OnReport(KindTip, moderation.ReportTarget{Exists: tipVisible, SetHidden: setHidden})
	me.RegisterExport("subjectReviews", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select ru_code, term, difficulty, usefulness, workload, tip, tip_status, tip_reason, created_at, updated_at
			from subject_reviews where user_id = app_user_id() order by id`)
	})
	// reports filed by others on this student's tips name their public keys; the reviews cascade with the account
	me.RegisterDeleteHook(func(ctx context.Context, tx pgx.Tx, uid int64) error {
		_, err := tx.Exec(ctx, `delete from reports where target_kind = $1 and target_id in (select tip_key::text from subject_reviews where user_id = $2)`, KindTip, uid)
		return err
	})
}

var htmlEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace

// Routes wires /api/subject-reviews; 404 while the switch is off.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/subject-reviews", auth.Need(getSubject))
	h("GET /api/subject-reviews/summary", auth.Need(summary))
	h("PUT /api/subject-reviews", auth.Write(auth.Need(put)))
	h("DELETE /api/subject-reviews", auth.Write(auth.Need(remove)))
}

/* ---------- messages ---------- */

var msgs = map[string]httpx.Msg{
	"consent_required": {KK: "Алдымен деректерді өңдеуге келісім беріңіз.", RU: "Сначала дайте согласие на обработку данных."},
	"no_platonus":      {KK: "Пікірді Platonus қосылған студент қана жаза алады. Профильде Platonus-ты қосыңыз.", RU: "Отзыв может оставить только студент с подключённым Platonus. Подключите Platonus в профиле."},
	"not_taken":        {KK: "Бұл пән сіздің Platonus транскриптіңізде не журналыңызда жоқ: пікірді пәнді өткен студент қана жазады.", RU: "Этого предмета нет в вашем транскрипте или журнале Platonus: отзыв оставляет только тот, кто его проходил."},
	"bad_subject":      {KK: "Пән анықталмады.", RU: "Предмет не определён."},
	"bad_rating":       {KK: "Үш бағаның әрқайсысын 1-ден 5-ке дейін қойыңыз.", RU: "Поставьте каждую из трёх оценок от 1 до 5."},
	"bad_term":         {KK: "Пәнді қай семестрде өткеніңізді таңдаңыз (басталмаған семестр болмайды).", RU: "Выберите семестр, когда вы проходили предмет (не тот, что ещё не начался)."},
	"bad_text":         {KK: "Кеңесте рұқсат етілмеген таңба бар.", RU: "В совете есть недопустимые символы."},
	"tip_long":         {KK: "Кеңес 500 таңбадан аспасын.", RU: "Совет — не длиннее 500 символов."},
	"personal_data":    {KK: "Кеңеске телефон, email, сілтеме, @username не құжат нөмірін (ЖСН) жазбаңыз.", RU: "Не пишите в совете телефон, email, ссылку, @username или номер документа (ИИН)."},
	"profanity":        {KK: "Кеңесте балағат сөз бар. Түзетіп, қайта жіберіңіз.", RU: "В совете есть нецензурная лексика. Исправьте и отправьте снова."},
	"not_found":        {KK: "Сіз бұл пәнге пікір жазбағансыз.", RU: "Вы не оставляли отзыв к этому предмету."},
	"busy":             {KK: "Пікір дәл қазір сақталып жатыр. Қайталаңыз.", RU: "Отзыв уже сохраняется. Повторите."},
}

func fail(w http.ResponseWriter, r *http.Request, code string, status int) {
	httpx.Error(w, r, status, code, msgs[code])
}

func internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("subjectreviews: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

// teacherRefusal names the words that were taken for a teacher, so the student sees exactly what to change.
func teacherRefusal(w http.ResponseWriter, r *http.Request, words []string) {
	list := "«" + strings.Join(words, "», «") + "»"
	m := httpx.Msg{
		KK: "Пікір пән туралы ғана: оқытушының атын жазбаңыз. Мына сөздерді алып тастаңыз: " + list + ".",
		RU: "Отзыв — только о предмете: не называйте преподавателя. Уберите слова: " + list + ".",
	}
	text := m.KK
	if httpx.Lang(r) == "ru" {
		text = m.RU
	}
	httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "teacher_name", "message": text, "words": words}})
}

/* ---------- shapes ---------- */

// Averages of one subject (one decimal).
type Averages struct {
	Difficulty float64 `json:"difficulty"`
	Usefulness float64 `json:"usefulness"`
	Workload   float64 `json:"workload"`
}

// Tip is a published tip as others see it: its random public id (tip_key, for «Шағым») and the text; no author, no
// term, no review id.
type Tip struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Mine is the student's own review.
type Mine struct {
	Term       string    `json:"term"`
	Difficulty int       `json:"difficulty"`
	Usefulness int       `json:"usefulness"`
	Workload   int       `json:"workload"`
	Tip        string    `json:"tip"`
	TipStatus  string    `json:"tipStatus"`
	TipReason  *string   `json:"tipReason"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Subject is GET /api/subject-reviews. CountAtLeast, Avg and Tips only when Enough. The numbers come from the
// last snapshot (subject_review_stats), the count as a bucket.
type Subject struct {
	Code         string    `json:"code"`
	Enough       bool      `json:"enough"`
	Min          int       `json:"min"`
	CountAtLeast *int      `json:"countAtLeast,omitempty"`
	Avg          *Averages `json:"avg,omitempty"`
	Tips         []Tip     `json:"tips"`
	CanWrite     bool      `json:"canWrite"`
	Why          string    `json:"why,omitempty"` // when !CanWrite: no_platonus, not_taken, consent_required; unknown_subject
	Mine         *Mine     `json:"mine"`
}

var codeRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._/-]{0,63}$`)

// cleanCode normalises a Russian Platonus subject code («ASDP  1201» -> «ASDP 1201»); "" when invalid.
func cleanCode(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if !codeRe.MatchString(s) {
		return ""
	}
	return s
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// bucket: what others learn of a count — 5, 10, 20, 50 or 100 «and more».
func bucket(n int) int {
	for _, b := range []int{100, 50, 20, 10} {
		if n >= b {
			return b
		}
	}
	return 5
}

/* ---------- the published snapshot ---------- */

// noteChange records that uid changed code and, once MinReviews distinct students have changed it since the last
// snapshot, writes a new one from the live rows (or removes it below k) and starts counting again. So the averages
// move only by batches of ≥ k students, and a single new or edited review cannot be read off them.
func noteChange(ctx context.Context, tx pgx.Tx, code string, uid int64) error {
	if _, err := tx.Exec(ctx, `insert into subject_review_changes (ru_code, user_id) values ($1, $2) on conflict do nothing`, code, uid); err != nil {
		return err
	}
	var changed int
	if err := tx.QueryRow(ctx, `select count(*) from subject_review_changes where ru_code = $1`, code).Scan(&changed); err != nil {
		return err
	}
	if changed < MinReviews() {
		return nil
	}
	return refresh(ctx, tx, code)
}

// refresh rewrites the snapshot of code from the live rows and clears its change list.
func refresh(ctx context.Context, tx pgx.Tx, code string) error {
	var n int
	var a Averages
	if err := tx.QueryRow(ctx, `select count(*), coalesce(avg(difficulty), 0), coalesce(avg(usefulness), 0), coalesce(avg(workload), 0)
		from subject_reviews where ru_code = $1`, code).Scan(&n, &a.Difficulty, &a.Usefulness, &a.Workload); err != nil {
		return err
	}
	var err error
	if n < MinReviews() {
		_, err = tx.Exec(ctx, `delete from subject_review_stats where ru_code = $1`, code)
	} else {
		_, err = tx.Exec(ctx, `insert into subject_review_stats (ru_code, n, avg_difficulty, avg_usefulness, avg_workload, refreshed_at)
			values ($1, $2, $3, $4, $5, now()) on conflict (ru_code) do update set n = excluded.n, avg_difficulty = excluded.avg_difficulty,
			avg_usefulness = excluded.avg_usefulness, avg_workload = excluded.avg_workload, refreshed_at = now()`,
			code, n, round1(a.Difficulty), round1(a.Usefulness), round1(a.Workload))
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `delete from subject_review_changes where ru_code = $1`, code)
	return err
}

// shown: the snapshot of code when it has at least MinReviews reviews.
func shown(ctx context.Context, tx pgx.Tx, code string) (int, Averages, bool, error) {
	var n int
	var a Averages
	err := tx.QueryRow(ctx, `select n, avg_difficulty::float8, avg_usefulness::float8, avg_workload::float8 from subject_review_stats where ru_code = $1`, code).
		Scan(&n, &a.Difficulty, &a.Usefulness, &a.Workload)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, a, false, nil
	}
	return n, a, err == nil && n >= MinReviews(), err
}

// readLimit: GET /api/subject-reviews and /summary per student (SUBJECT_REVIEWS_READS_PER_MIN, default 60).
func readLimit(w http.ResponseWriter, r *http.Request, u *auth.User) bool {
	ok, retry := ratelimit.Allow(r.Context(), "subjrev:r:"+strconv.FormatInt(u.ID, 10), config.Int("SUBJECT_REVIEWS_READS_PER_MIN", 60), time.Minute)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
	}
	return ok
}

/* ---------- reading ---------- */

// resolve finds the subject's Russian code: the code given, else the name through the student's own names map,
// else through the shared short-names cache (one code only). "" when unknown.
func resolve(ctx context.Context, tx pgx.Tx, uid int64, code, name string) (string, error) {
	if code != "" {
		return cleanCode(code), nil
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return "", nil
	}
	var raw []byte
	err := tx.QueryRow(ctx, `select data from platonus_snapshots where user_id = $1 and kind = 'names'`, uid).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if raw != nil {
		var n live.Names
		if json.Unmarshal(raw, &n) == nil {
			if c := codeOf(n, name); c != "" {
				return c, nil
			}
		}
	}
	key := live.NameKey(cleanSubjectName(name))
	rows, err := tx.Query(ctx, `select distinct ru_code from platonus_short_names
		where replace(lower(regexp_replace(full_name, '\s+', ' ', 'g')), 'ё', 'е') = $1
		   or replace(lower(regexp_replace(short_name, '\s+', ' ', 'g')), 'ё', 'е') = $1 limit 2`, key)
	if err != nil {
		return "", err
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(codes) != 1 {
		return "", err
	}
	return codes[0], nil
}

// aggregate: the subject's snapshot and, when it shows, its published tips in their random, stable order (tip_key:
// a ratings edit never moves a tip; nothing orders by term or time).
func aggregate(ctx context.Context, tx pgx.Tx, code string) (Subject, error) {
	s := Subject{Code: code, Min: MinReviews(), Tips: []Tip{}}
	n, a, ok, err := shown(ctx, tx, code)
	if err != nil || !ok {
		return s, err
	}
	b := bucket(n)
	s.Enough, s.CountAtLeast = true, &b
	s.Avg = &Averages{round1(a.Difficulty), round1(a.Usefulness), round1(a.Workload)}
	rows, err := tx.Query(ctx, `select tip_key::text, tip from subject_reviews where ru_code = $1 and tip_status = 'published'
		order by tip_key limit $2`, code, maxTips)
	if err != nil {
		return s, err
	}
	s.Tips, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Tip, error) {
		var t Tip
		err := row.Scan(&t.ID, &t.Text)
		return t, err
	})
	return s, err
}

// mine reads the student's own review as the student (RLS).
func mine(ctx context.Context, uid int64, code string) (*Mine, error) {
	var m Mine
	err := db.WithUser(ctx, uid, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select term, difficulty, usefulness, workload, tip, tip_status, tip_reason, updated_at
			from subject_reviews where ru_code = $1`, code).
			Scan(&m.Term, &m.Difficulty, &m.Usefulness, &m.Workload, &m.Tip, &m.TipStatus, &m.TipReason, &m.UpdatedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// eligibility: "" when the student may write about code, else no_platonus / not_taken.
func eligibility(t taken, code string) string {
	switch {
	case !t.Active:
		return "no_platonus"
	case !t.Codes[code]:
		return "not_taken"
	}
	return ""
}

// getSubject: GET /api/subject-reviews?code=<ru code> | ?name=<subject name>
func getSubject(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if !readLimit(w, r, u) {
		return
	}
	q := r.URL.Query()
	var s Subject
	var why string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		code, err := resolve(ctx, tx, u.ID, q.Get("code"), q.Get("name"))
		if err != nil || code == "" {
			return err
		}
		if s, err = aggregate(ctx, tx, code); err != nil {
			return err
		}
		t, err := loadTaken(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		why = eligibility(t, code)
		return nil
	})
	if err != nil {
		internal(w, r, "get", err)
		return
	}
	if s.Code == "" {
		httpx.JSON(w, http.StatusOK, Subject{Min: MinReviews(), Tips: []Tip{}, Why: "unknown_subject"})
		return
	}
	if s.Mine, err = mine(ctx, u.ID, s.Code); err != nil {
		internal(w, r, "mine", err)
		return
	}
	s.CanWrite = why == "" && !u.NeedsConsent()
	if !s.CanWrite {
		s.Why = why
		if why == "" {
			s.Why = "consent_required"
		}
	}
	httpx.JSON(w, http.StatusOK, s)
}

// summary: GET /api/subject-reviews/summary?code=A&code=B… (≤ 40) — count and averages of the subjects that have
// enough reviews (the others are absent), for the gradebook cards.
func summary(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if !readLimit(w, r, u) {
		return
	}
	var codes []string
	for _, c := range r.URL.Query()["code"] {
		if c = cleanCode(c); c != "" && len(codes) < 40 {
			codes = append(codes, c)
		}
	}
	type item struct {
		CountAtLeast int      `json:"countAtLeast"`
		Avg          Averages `json:"avg"`
	}
	out := map[string]item{}
	if len(codes) > 0 {
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select ru_code, n, avg_difficulty::float8, avg_usefulness::float8, avg_workload::float8
				from subject_review_stats where ru_code = any($1) and n >= $2`, codes, MinReviews())
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var c string
				var it item
				var n int
				if err := rows.Scan(&c, &n, &it.Avg.Difficulty, &it.Avg.Usefulness, &it.Avg.Workload); err != nil {
					return err
				}
				it.CountAtLeast = bucket(n)
				it.Avg = Averages{round1(it.Avg.Difficulty), round1(it.Avg.Usefulness), round1(it.Avg.Workload)}
				out[c] = it
			}
			return rows.Err()
		})
		if err != nil {
			internal(w, r, "summary", err)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "min": MinReviews()})
}

/* ---------- writing ---------- */

var termRe = regexp.MustCompile(`^(20[0-9]{2})-(1|2|-1|-2)$`)

// validTerm: «YYYY-T» (start year of the academic year, term 1, 2 or an additional period -1/-2) that has begun
// (term 1 in September of YYYY, term 2 in January of YYYY+1, the additional periods in June of YYYY+1, Almaty
// time) and is at most 10 years back.
func validTerm(s string, now time.Time) bool {
	m := termRe.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	y, _ := strconv.Atoi(m[1])
	if y < now.Year()-10 {
		return false
	}
	start := time.Date(y, time.September, 1, 0, 0, 0, 0, time.UTC)
	switch m[2] {
	case "2":
		start = time.Date(y+1, time.January, 1, 0, 0, 0, 0, time.UTC)
	case "-1", "-2":
		start = time.Date(y+1, time.June, 1, 0, 0, 0, 0, time.UTC)
	}
	return !now.UTC().Add(5 * time.Hour).Before(start)
}

type putBody struct {
	Code       string `json:"code"`
	Term       string `json:"term"`
	Difficulty int    `json:"difficulty"`
	Usefulness int    `json:"usefulness"`
	Workload   int    `json:"workload"`
	Tip        string `json:"tip"`
}

var errBusy = errors.New("subjectreviews: concurrent write")

// put: PUT /api/subject-reviews {code, term, difficulty, usefulness, workload, tip} — create or replace the own
// review of a subject the student took. A new or changed tip goes to the moderation queue.
func put(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	var b putBody
	if err := httpx.Decode(r, &b, 8<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	code := cleanCode(b.Code)
	if code == "" {
		fail(w, r, "bad_subject", http.StatusBadRequest)
		return
	}
	for _, v := range []int{b.Difficulty, b.Usefulness, b.Workload} {
		if v < 1 || v > 5 {
			fail(w, r, "bad_rating", http.StatusBadRequest)
			return
		}
	}
	if !validTerm(b.Term, time.Now()) {
		fail(w, r, "bad_term", http.StatusBadRequest)
		return
	}
	tip, bad := cleanTip(b.Tip)
	if bad != "" {
		fail(w, r, bad, http.StatusBadRequest)
		return
	}
	if ok, retry := ratelimit.Allow(ctx, "subjrev:u:"+strconv.FormatInt(u.ID, 10), config.Int("SUBJECT_REVIEWS_PER_DAY", 20), 24*time.Hour); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
		return
	}
	var why, problem string
	var words []string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		t, err := loadTaken(ctx, tx, u.ID)
		if err != nil {
			return err
		}
		if why = eligibility(t, code); why != "" {
			return nil
		}
		ruName, err := ruNameOf(ctx, tx, t.Names, code)
		if err != nil {
			return err
		}
		if tip != "" {
			others, err := subjectTeachers(ctx, tx, code, ruName)
			if err != nil {
				return err
			}
			timetable, err := universityTeachers(ctx, tx, u.ID)
			if err != nil {
				return err
			}
			all := append(append(t.Teachers, others...), timetable...)
			if problem, words = tipProblem(tip, all); problem != "" {
				return nil
			}
		}
		return save(ctx, tx, u.ID, code, ruName, b, tip)
	})
	switch {
	case errors.Is(err, errBusy):
		fail(w, r, "busy", http.StatusConflict)
		return
	case err != nil:
		internal(w, r, "put", err)
		return
	case why != "":
		fail(w, r, why, http.StatusForbidden)
		return
	case problem == "teacher_name":
		teacherRefusal(w, r, words)
		return
	case problem != "":
		fail(w, r, problem, http.StatusBadRequest)
		return
	}
	m, err := mine(ctx, u.ID, code)
	if err != nil {
		internal(w, r, "put mine", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"code": code, "mine": m})
}

// save writes the review in tx. Ratings change in place (the tip keeps its key, so its place among the tips);
// a tip that is new or changed gets a new key and replaces every queue item and report of the old one.
func save(ctx context.Context, tx pgx.Tx, uid int64, code, ruName string, b putBody, tip string) error {
	var id int64
	var oldTip, oldKey, oldTerm string
	var oldD, oldU, oldW int
	err := tx.QueryRow(ctx, `select id, tip, tip_key::text, term, difficulty, usefulness, workload from subject_reviews
		where user_id = $1 and ru_code = $2 for update`, uid, code).Scan(&id, &oldTip, &oldKey, &oldTerm, &oldD, &oldU, &oldW)
	fresh := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !fresh {
		return err
	}
	if fresh {
		err = tx.QueryRow(ctx, `insert into subject_reviews (user_id, ru_code, term, difficulty, usefulness, workload)
			values ($1, $2, $3, $4, $5, $6) returning id`, uid, code, b.Term, b.Difficulty, b.Usefulness, b.Workload).Scan(&id)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return errBusy
		}
		if err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `update subject_reviews set term = $2, difficulty = $3, usefulness = $4, workload = $5, updated_at = now()
		where id = $1`, id, b.Term, b.Difficulty, b.Usefulness, b.Workload); err != nil {
		return err
	}
	if fresh || oldD != b.Difficulty || oldU != b.Usefulness || oldW != b.Workload {
		if err := noteChange(ctx, tx, code, uid); err != nil {
			return err
		}
	}
	if !fresh && tip == oldTip {
		return nil
	}
	if !fresh {
		if err := dropTip(ctx, tx, id, oldKey); err != nil {
			return err
		}
	}
	if tip == "" {
		_, err := tx.Exec(ctx, `update subject_reviews set tip = '', tip_status = 'none', tip_reason = null, tip_submission = null,
			tip_key = gen_random_uuid() where id = $1`, id)
		return err
	}
	sub, err := moderation.Submit(ctx, tx, KindTip, map[string]any{"review": id, "code": code, "subject": ruName, "tip": tip}, &uid, "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update subject_reviews set tip = $2, tip_status = 'pending', tip_reason = null, tip_submission = $3,
		tip_key = gen_random_uuid() where id = $1`, id, tip, sub)
	return err
}

// dropTip forgets a tip that is replaced or deleted: every queue item of the review (pending or decided — the text and
// the author's id must not outlive the tip) and the reports on its public key.
func dropTip(ctx context.Context, tx pgx.Tx, id int64, key string) error {
	if _, err := tx.Exec(ctx, `delete from submissions where kind = $1 and payload->>'review' = $2`, KindTip, strconv.FormatInt(id, 10)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `delete from reports where target_kind = $1 and target_id = $2`, KindTip, key)
	return err
}

// remove: DELETE /api/subject-reviews?code=<ru code> — the own review, its queue items and the reports on its tip.
func remove(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	code := cleanCode(r.URL.Query().Get("code"))
	if code == "" {
		fail(w, r, "bad_subject", http.StatusBadRequest)
		return
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var id int64
		var key string
		err := tx.QueryRow(ctx, `delete from subject_reviews where user_id = $1 and ru_code = $2 returning id, tip_key::text`, u.ID, code).Scan(&id, &key)
		if err != nil {
			return err
		}
		if err := dropTip(ctx, tx, id, key); err != nil {
			return err
		}
		return noteChange(ctx, tx, code, u.ID)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		fail(w, r, "not_found", http.StatusNotFound)
	case err != nil:
		internal(w, r, "delete", err)
	default:
		httpx.JSON(w, http.StatusOK, map[string]bool{"deleted": true})
	}
}

/* ---------- moderation and reports ---------- */

func reviewID(s moderation.Submission) int64 {
	var p struct {
		Review int64 `json:"review"`
	}
	_ = json.Unmarshal(s.Payload, &p)
	return p.Review
}

// decide applies a queue decision to the tip it was made for; a submission replaced by a newer tip changes nothing.
// Either way the reports on the tip stop counting (kept: a moderator read it; rejected: nobody sees it).
func decide(ctx context.Context, tx pgx.Tx, s moderation.Submission, status, reason string) error {
	var key string
	err := tx.QueryRow(ctx, `update subject_reviews set tip_status = $3, tip_reason = nullif($4, '')
		where id = $1 and tip_submission = $2 and tip_status in ('pending', 'hidden') returning tip_key::text`, reviewID(s), s.ID, status, reason).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update reports set dismissed = true where target_kind = $1 and target_id = $2 and not dismissed`, KindTip, key)
	return err
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// tipVisible: a report target (the tip's public key) exists while the tip is published on a subject that shows its tips.
func tipVisible(ctx context.Context, tx pgx.Tx, key string) (bool, error) {
	if !uuidRe.MatchString(key) || !features.Enabled(Feature) {
		return false, nil
	}
	var ok bool
	err := tx.QueryRow(ctx, `select exists (select 1 from subject_reviews r join subject_review_stats st on st.ru_code = r.ru_code
		where r.tip_key = $1::uuid and r.tip_status = 'published' and st.n >= $2)`, key, MinReviews()).Scan(&ok)
	return ok, err
}

// setHidden: hidden by reports -> back to the queue (payload marked reported); a dismissal shows it again.
func setHidden(ctx context.Context, tx pgx.Tx, key string, hidden bool) error {
	if !uuidRe.MatchString(key) {
		return nil
	}
	if !hidden {
		var sub *int64
		err := tx.QueryRow(ctx, `update subject_reviews set tip_status = 'published' where tip_key = $1::uuid and tip_status = 'hidden' returning tip_submission`, key).Scan(&sub)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || sub == nil {
			return err
		}
		_, err = tx.Exec(ctx, `delete from submissions where id = $1 and kind = $2 and status = 'pending'`, *sub, KindTip)
		return err
	}
	var id, uid int64
	var code, tip string
	err := tx.QueryRow(ctx, `update subject_reviews set tip_status = 'hidden' where tip_key = $1::uuid and tip_status = 'published'
		returning id, user_id, ru_code, tip`, key).Scan(&id, &uid, &code, &tip)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	ruName, err := ruNameOf(ctx, tx, live.Names{}, code)
	if err != nil {
		return err
	}
	sub, err := moderation.Submit(ctx, tx, KindTip, map[string]any{"review": id, "code": code, "subject": ruName, "tip": tip, "reported": true}, &uid, "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update subject_reviews set tip_submission = $2 where id = $1`, id, sub)
	return err
}
