package community

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/points"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

// Campus feed («Кампус сұрақтары», FEATURE_CAMPUS).
//
// A closed feed per university: questions, discussions and single-choice polls, tagged with one
// topic, with one level of answers, upvotes, a best answer chosen by the asker and a «post of the
// day» (the top-scored post of the last 24 hours) pinned on top.
//
// Who: reading needs a signed-in account whose profile university is the feed's; posting,
// answering and voting also need a verified student (campusVerified → CampusVerifier). Other
// universities' posts answer 404. Moderators (admin_grants) read every feed and see real authors.
//
// Anonymity: «anonymous» shows «Аноним студент» to students. user_id is always stored; the
// author's id appears only in moderator JSON (authorId) and in the shared report queue. There are
// no private messages.
//
// Safety: a rule card accepted on the first post, a kk/ru obscenity filter, no phones / @handles /
// e-mails / links, per-user limits (CAMPUS_DAILY_POSTS, CAMPUS_HOURLY_ANSWERS), reports through
// the shared /api/reports rule (auto-hidden after REPORT_HIDE_AFTER distinct reporters, then the
// admin queue), moderator hide / edit, and account blocks (user_blocks, auth.Write).

var campusKinds = map[string]bool{"question": true, "discussion": true, "poll": true}

// CampusTopics in display order.
var CampusTopics = []string{"teachers", "schedule", "dorm", "events", "food", "study", "work", "other"}

func campusTopic(t string) bool {
	for _, x := range CampusTopics {
		if x == t {
			return true
		}
	}
	return false
}

var campusMsgs = map[string]httpx.Msg{
	"unverified":     {KK: "Жазу, жауап беру және дауыс беру тек расталған студенттерге ашық.", RU: "Писать, отвечать и голосовать могут только подтверждённые студенты."},
	"rules_required": {KK: "Алдымен кампус ережелерімен келісіңіз.", RU: "Сначала согласитесь с правилами кампуса."},
	"profanity":      {KK: "Мәтінде балағат сөз бар. Сыпайы жазыңыз.", RU: "В тексте есть нецензурные слова. Напишите вежливо."},
	"has_contact":    {KK: "Телефон, @username, email не сілтеме жазбаңыз: кампус лентасында жеке байланыс жарияланбайды.", RU: "Не пишите телефон, @username, email или ссылку: в ленте кампуса личные контакты не публикуются."},
	"daily_limit":    {KK: "Бүгін жеткілікті пост жарияладыңыз. Ертең жалғастырыңыз.", RU: "На сегодня лимит постов исчерпан. Продолжите завтра."},
	"hourly_limit":   {KK: "Жауаптар тым жиі. Бір сағаттан кейін қайталаңыз.", RU: "Слишком много ответов подряд. Попробуйте через час."},
	"bad_poll":       {KK: "Сауалнама: 2–6 әртүрлі нұсқа (әрқайсысы 80 таңбаға дейін), 1–14 күн.", RU: "Опрос: 2–6 разных вариантов (до 80 символов), 1–14 дней."},
	"already_voted":  {KK: "Сіз бұл сауалнамаға дауыс бергенсіз.", RU: "Вы уже голосовали в этом опросе."},
	"poll_closed":    {KK: "Сауалнама жабылған.", RU: "Опрос закрыт."},
	"not_question":   {KK: "Үздік жауапты тек сұрақта белгілеуге болады.", RU: "Лучший ответ можно отметить только в вопросе."},
}

func campusLimitDaily() int  { return config.Int("CAMPUS_DAILY_POSTS", 5) }
func campusLimitHourly() int { return config.Int("CAMPUS_HOURLY_ANSWERS", 10) }

func campusRoutes(mux httpx.Router) {
	h := func(p string, fn http.HandlerFunc) { handle(mux, FeatureCampus, p, fn) }
	h("GET /api/campus/me", campusMe)
	h("GET /api/campus/posts", auth.Need(campusList))
	h("GET /api/campus/posts/{id}", auth.Need(campusGet))
	h("POST /api/campus/posts", write(campusCreate))
	h("DELETE /api/campus/posts/{id}", write(campusDeletePost))
	h("POST /api/campus/posts/{id}/answers", write(campusAnswer))
	h("DELETE /api/campus/answers/{id}", write(campusDeleteAnswer))
	h("POST /api/campus/posts/{id}/best", write(campusBest))
	h("POST /api/campus/posts/{id}/poll", write(campusPollVote))
	h("POST /api/campus/vote", write(campusVote))
	h("POST /api/admin/campus/moderate", admin(campusModerate))
	h("POST /api/admin/campus/edit", admin(campusEdit))
}

func init() {
	for section, q := range map[string]string{
		"campusPosts":     "select * from campus_posts where user_id = app_user_id() order by id",
		"campusAnswers":   "select * from campus_answers where user_id = app_user_id() order by id",
		"campusVotes":     "select * from campus_votes where user_id = app_user_id() order by created_at",
		"campusPollVotes": "select * from campus_poll_votes where user_id = app_user_id() order by created_at",
		"campusRules":     "select accepted_at from campus_rules_ack where user_id = app_user_id()",
	} {
		me.RegisterExport(section, func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) { return me.Rows(ctx, tx, q) })
	}
}

// ---------- JSON ----------

type campusOption struct {
	Idx   int    `json:"idx"`
	Label string `json:"label"`
	Votes *int   `json:"votes"` // null until the viewer voted, the poll closed, or the viewer wrote it
}

type campusPoll struct {
	Options  []campusOption `json:"options"`
	Total    *int           `json:"total"`
	MyVote   *int           `json:"myVote"`
	ClosesAt time.Time      `json:"closesAt"`
	Closed   bool           `json:"closed"`
}

type campusPost struct {
	ID          int64       `json:"id"`
	Kind        string      `json:"kind"`
	Topic       string      `json:"topic"`
	Title       string      `json:"title"`
	Body        string      `json:"body"`
	Anonymous   bool        `json:"anonymous"`
	Author      *qaAuthor   `json:"author"` // null: anonymous («Аноним студент»)
	Status      string      `json:"status"`
	EditedByMod bool        `json:"editedByMod"`
	BestAnswer  *int64      `json:"bestAnswerId"`
	Answers     int         `json:"answers"`
	Score       int         `json:"score"`
	Voted       bool        `json:"voted"`
	Mine        bool        `json:"mine"`
	CreatedAt   time.Time   `json:"createdAt"`
	Poll        *campusPoll `json:"poll"`
	// moderators only: who really wrote it (anonymous included)
	AuthorID *int64 `json:"authorId,omitempty"`

	closes *time.Time
}

type campusAnswerOut struct {
	ID          int64     `json:"id"`
	Body        string    `json:"body"`
	Anonymous   bool      `json:"anonymous"`
	Author      *qaAuthor `json:"author"`
	Score       int       `json:"score"`
	Voted       bool      `json:"voted"`
	Mine        bool      `json:"mine"`
	Best        bool      `json:"best"`
	EditedByMod bool      `json:"editedByMod"`
	CreatedAt   time.Time `json:"createdAt"`
	AuthorID    *int64    `json:"authorId,omitempty"`
}

// campusAuthor: the short name unless anonymous; the real id only for moderators.
func campusAuthor(v *auth.User, anonymous bool, name string, id int64) (*qaAuthor, *int64) {
	var aid *int64
	if v.Can(auth.ScopeModerator) {
		x := id
		aid = &x
	}
	if anonymous {
		return nil, aid
	}
	return &qaAuthor{Name: ShortName(name)}, aid
}

// cpCols: $1 is always the viewer (for «voted»).
const cpCols = `p.id, p.kind, p.topic, p.title, p.body, p.anonymous, p.status, p.edited_by_mod, p.best_answer, p.answers, p.score,
	p.poll_closes_at, p.created_at, p.user_id, coalesce(u.name, ''),
	exists (select 1 from campus_votes x where x.user_id = $1 and x.target_kind = 'post' and x.target_id = p.id)`

func scanCampusPost(row pgx.Row, v *auth.User) (campusPost, int64, error) {
	var p campusPost
	var uid int64
	var name string
	err := row.Scan(&p.ID, &p.Kind, &p.Topic, &p.Title, &p.Body, &p.Anonymous, &p.Status, &p.EditedByMod, &p.BestAnswer, &p.Answers, &p.Score,
		&p.closes, &p.CreatedAt, &uid, &name, &p.Voted)
	if err != nil {
		return p, 0, err
	}
	p.Author, p.AuthorID = campusAuthor(v, p.Anonymous, name, uid)
	p.Mine = v.ID == uid
	return p, uid, nil
}

// attachPolls fills Poll for the poll posts of ps (votes hidden until the viewer voted, the poll
// closed, or the viewer is its author or a moderator).
func attachPolls(ctx context.Context, tx pgx.Tx, v *auth.User, ps []*campusPost) error {
	var ids []int64
	byID := map[int64]*campusPost{}
	now := Now()
	for _, p := range ps {
		if p.Kind == "poll" && p.closes != nil {
			ids = append(ids, p.ID)
			byID[p.ID] = p
			p.Poll = &campusPoll{Options: []campusOption{}, ClosesAt: *p.closes, Closed: !now.Before(*p.closes)}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `select post_id, idx, label, votes from campus_poll_options where post_id = any($1) order by post_id, idx`, ids)
	if err != nil {
		return err
	}
	counts := map[int64][]int{}
	for rows.Next() {
		var pid int64
		var o campusOption
		var n int
		if err := rows.Scan(&pid, &o.Idx, &o.Label, &n); err != nil {
			rows.Close()
			return err
		}
		byID[pid].Poll.Options = append(byID[pid].Poll.Options, o)
		counts[pid] = append(counts[pid], n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `select post_id, idx from campus_poll_votes where user_id = $1 and post_id = any($2)`, v.ID, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var idx int
		if err := rows.Scan(&pid, &idx); err != nil {
			rows.Close()
			return err
		}
		byID[pid].Poll.MyVote = &idx
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for pid, p := range byID {
		poll := p.Poll
		if poll.MyVote == nil && !poll.Closed && !p.Mine && !v.Can(auth.ScopeModerator) {
			continue
		}
		total := 0
		for i := range poll.Options {
			n := counts[pid][i]
			poll.Options[i].Votes = &n
			total += n
		}
		poll.Total = &total
	}
	return nil
}

// ---------- membership ----------

func campusUni(u *auth.User) string { return strings.TrimSpace(deref(u.University)) }

// campusReader resolves the feed a reader may see: their own university; a moderator may pass
// another one. "" with a written error otherwise.
func campusReader(w http.ResponseWriter, r *http.Request, u *auth.User) string {
	if want := strings.TrimSpace(r.URL.Query().Get("university")); want != "" && u.Can(auth.ScopeModerator) {
		if utf8.RuneCountInString(want) > 120 {
			bad(w, r)
			return ""
		}
		return want
	}
	uni := campusUni(u)
	if uni == "" {
		fail(w, r, "no_university", http.StatusForbidden)
	}
	return uni
}

// campusWriter: consent, a university and a verified student. Blocked accounts never get here
// (auth.Write answers 403 account_restricted).
func campusWriter(w http.ResponseWriter, r *http.Request, u *auth.User) (string, bool) {
	if !writer(w, r, u, true) {
		return "", false
	}
	ok, err := campusVerified(r.Context(), u.ID)
	if err != nil {
		internalErr(w, r, "campus verify", err)
		return "", false
	}
	if !ok {
		fail(w, r, "unverified", http.StatusForbidden)
		return "", false
	}
	return campusUni(u), true
}

// ---------- post of the day ----------

// postOfDay is the pinned post: among the university's active posts of the last 24 hours, the
// highest score (at least 1), then more answers, then the older post. Computed on read, so it is
// the same for every reader at the same moment and needs no cron.
func postOfDay(ctx context.Context, tx pgx.Tx, uni string, now time.Time) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `select p.id from campus_posts p join users u on u.id = p.user_id
		where p.university = $1 and p.status = 'active' and u.deleted_at is null
			and p.created_at > $2::timestamptz - interval '24 hours' and p.created_at <= $2 and p.score >= 1
		order by p.score desc, p.answers desc, p.id asc limit 1`, uni, now).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// ---------- handlers: reading ----------

// campusMe: GET /api/campus/me — what the viewer may do here, and whether the feed has news
// (the home card shows only then).
func campusMe(w http.ResponseWriter, r *http.Request) {
	u := auth.Current(r)
	out := map[string]any{"signedIn": u != nil, "university": nil, "member": false, "verified": false, "canPost": false,
		"block": "", "rulesAccepted": false, "recent": 0, "pinned": nil,
		"limits": map[string]int{"postsPerDay": campusLimitDaily(), "answersPerHour": campusLimitHourly()}}
	if u == nil {
		out["block"] = "signin"
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	ctx := r.Context()
	uni := campusUni(u)
	verified, err := campusVerified(ctx, u.ID)
	if err != nil {
		internalErr(w, r, "campus verify", err)
		return
	}
	out["verified"] = verified
	switch {
	case uni == "":
		out["block"] = "no_university"
	case u.NeedsConsent():
		out["block"] = "consent"
	case u.Blocked:
		out["block"] = "blocked"
	case !verified:
		out["block"] = "unverified"
	}
	out["canPost"] = out["block"] == ""
	if uni == "" {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	out["university"], out["member"] = uni, true
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var rules bool
		var recent int
		if err := tx.QueryRow(ctx, `select exists (select 1 from campus_rules_ack where user_id = $1),
				(select count(*) from campus_posts where university = $2 and status = 'active' and created_at > $3::timestamptz - interval '7 days')`,
			u.ID, uni, Now()).Scan(&rules, &recent); err != nil {
			return err
		}
		out["rulesAccepted"], out["recent"] = rules, recent
		id, err := postOfDay(ctx, tx, uni, Now())
		if err != nil || id == 0 {
			return err
		}
		var title string
		if err := tx.QueryRow(ctx, `select title from campus_posts where id = $1`, id).Scan(&title); err != nil {
			return err
		}
		out["pinned"] = map[string]any{"id": id, "title": title}
		return nil
	})
	if respond(w, r, "campus me", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// campusList: GET /api/campus/posts?topic=&sort=new|top&before=&page= — the viewer's university.
func campusList(w http.ResponseWriter, r *http.Request, u *auth.User) {
	uni := campusReader(w, r, u)
	if uni == "" {
		return
	}
	qs := r.URL.Query()
	topic, sort := qs.Get("topic"), qs.Get("sort")
	before, err1 := parseOptInt(qs.Get("before"))
	page, err2 := parseOptInt(qs.Get("page"))
	if (topic != "" && !campusTopic(topic)) || (sort != "" && sort != "new" && sort != "top") || err1 != nil || err2 != nil || page > 100 {
		bad(w, r)
		return
	}
	order := "p.id desc"
	if sort == "top" {
		order, before = "p.score desc, p.answers desc, p.id desc", 0
	} else {
		page = 0
	}
	const size = 30
	ctx := r.Context()
	posts := []*campusPost{}
	var pinned *campusPost
	topics := map[string]int{}
	for _, t := range CampusTopics {
		topics[t] = 0
	}
	total := 0
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+cpCols+` from campus_posts p join users u on u.id = p.user_id
			where p.university = $2 and p.status = 'active' and u.deleted_at is null and ($3 = '' or p.topic = $3) and ($4 = 0 or p.id < $4)
			order by `+order+` limit `+strconv.Itoa(size)+` offset $5`, u.ID, uni, topic, before, page*size)
		if err != nil {
			return err
		}
		for rows.Next() {
			p, _, err := scanCampusPost(rows, u)
			if err != nil {
				rows.Close()
				return err
			}
			if n := []rune(p.Body); len(n) > 240 {
				p.Body = string(n[:240]) + "…"
			}
			posts = append(posts, &p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if before == 0 && page == 0 && topic == "" {
			id, err := postOfDay(ctx, tx, uni, Now())
			if err != nil {
				return err
			}
			if id != 0 {
				p, _, err := scanCampusPost(tx.QueryRow(ctx, `select `+cpCols+` from campus_posts p join users u on u.id = p.user_id where p.id = $2`, u.ID, id), u)
				if err != nil {
					return err
				}
				pinned = &p
			}
		}
		all := posts
		if pinned != nil {
			all = append(all[:len(all):len(all)], pinned)
		}
		if err := attachPolls(ctx, tx, u, all); err != nil {
			return err
		}
		crow, err := tx.Query(ctx, `select topic, count(*) from campus_posts p join users u on u.id = p.user_id
			where p.university = $1 and p.status = 'active' and u.deleted_at is null group by topic`, uni)
		if err != nil {
			return err
		}
		defer crow.Close()
		for crow.Next() {
			var t string
			var n int
			if err := crow.Scan(&t, &n); err != nil {
				return err
			}
			topics[t] = n
			total += n
		}
		return crow.Err()
	})
	if respond(w, r, "campus list", err) {
		return
	}
	resp := map[string]any{"posts": posts, "pinned": pinned, "topics": topics, "total": total, "university": uni}
	if len(posts) == size {
		if sort == "top" {
			resp["nextPage"] = page + 1
		} else {
			resp["nextBefore"] = posts[len(posts)-1].ID
		}
	}
	httpx.JSON(w, http.StatusOK, resp)
}

func parseOptInt(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, errors.New("bad number")
	}
	return n, nil
}

// campusGet: GET /api/campus/posts/{id} — the post with its answers (best first, then by votes).
// Another university's post is 404; hidden ones only for the author and moderators.
func campusGet(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	mod := u.Can(auth.ScopeModerator)
	uni := campusUni(u)
	if uni == "" && !mod {
		fail(w, r, "no_university", http.StatusForbidden)
		return
	}
	ctx := r.Context()
	var p campusPost
	answers := []campusAnswerOut{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var postUni string
		if err := tx.QueryRow(ctx, `select university from campus_posts where id = $1`, id).Scan(&postUni); err != nil {
			return err
		}
		if postUni != uni && !mod {
			return pgx.ErrNoRows
		}
		var err error
		p, _, err = scanCampusPost(tx.QueryRow(ctx, `select `+cpCols+` from campus_posts p join users u on u.id = p.user_id
			where p.id = $2 and (u.deleted_at is null or $3)`, u.ID, id, mod), u)
		if err != nil {
			return err
		}
		if (p.Status != "active" && !p.Mine && !mod) || (p.Status == "deleted" && !mod) {
			return pgx.ErrNoRows
		}
		if err := attachPolls(ctx, tx, u, []*campusPost{&p}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select a.id, a.body, a.anonymous, a.score, a.edited_by_mod, a.created_at, a.user_id, coalesce(u.name, ''),
				exists (select 1 from campus_votes x where x.user_id = $1 and x.target_kind = 'answer' and x.target_id = a.id)
			from campus_answers a join users u on u.id = a.user_id
			where a.post_id = $2 and u.deleted_at is null and (a.status = 'active' or (a.status = 'hidden' and ($3 or a.user_id = $1)))
			order by a.id = coalesce($4, 0) desc, a.score desc, a.id`, u.ID, id, mod, p.BestAnswer)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a campusAnswerOut
			var uid int64
			var name string
			if err := rows.Scan(&a.ID, &a.Body, &a.Anonymous, &a.Score, &a.EditedByMod, &a.CreatedAt, &uid, &name, &a.Voted); err != nil {
				return err
			}
			a.Author, a.AuthorID = campusAuthor(u, a.Anonymous, name, uid)
			a.Mine = u.ID == uid
			a.Best = p.BestAnswer != nil && *p.BestAnswer == a.ID
			answers = append(answers, a)
		}
		return rows.Err()
	})
	if respond(w, r, "campus get", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"post": p, "answers": answers})
}

// ---------- handlers: writing ----------

// campusCreate: POST /api/campus/posts {kind, topic, title, body, anonymous, rules, options?, days?}
func campusCreate(w http.ResponseWriter, r *http.Request, u *auth.User) {
	uni, ok := campusWriter(w, r, u)
	if !ok {
		return
	}
	var b struct {
		Kind      string   `json:"kind"`
		Topic     string   `json:"topic"`
		Title     string   `json:"title"`
		Body      string   `json:"body"`
		Anonymous bool     `json:"anonymous"`
		Rules     bool     `json:"rules"`
		Options   []string `json:"options"`
		Days      int      `json:"days"`
	}
	if err := httpx.Decode(r, &b, 16<<10); err != nil || !campusKinds[b.Kind] || !campusTopic(b.Topic) {
		bad(w, r)
		return
	}
	title, ok1 := oneLine(b.Title, 8, 150)
	body, ok2 := cleanText(b.Body, 0, 2000)
	if !ok1 || !ok2 {
		fail(w, r, "bad_text", http.StatusBadRequest)
		return
	}
	var options []string
	days := b.Days
	if b.Kind == "poll" {
		if days == 0 {
			days = 3
		}
		if len(b.Options) < 2 || len(b.Options) > 6 || days < 1 || days > 14 {
			fail(w, r, "bad_poll", http.StatusBadRequest)
			return
		}
		seen := map[string]bool{}
		for _, o := range b.Options {
			o, ok := oneLine(o, 1, 80)
			if !ok || seen[strings.ToLower(o)] {
				fail(w, r, "bad_poll", http.StatusBadRequest)
				return
			}
			seen[strings.ToLower(o)] = true
			options = append(options, o)
		}
	} else if len(b.Options) > 0 || b.Days != 0 {
		fail(w, r, "bad_poll", http.StatusBadRequest)
		return
	}
	if code := campusTextProblem(title + "\n" + body + "\n" + strings.Join(options, "\n")); code != "" {
		fail(w, r, code, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	now := Now()
	var p campusPost
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from users where id = $1 for update`, u.ID); err != nil {
			return err
		}
		var accepted bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from campus_rules_ack where user_id = $1)`, u.ID).Scan(&accepted); err != nil {
			return err
		}
		if !accepted && !b.Rules {
			return refuse("rules_required", http.StatusBadRequest)
		}
		if !accepted {
			if _, err := tx.Exec(ctx, `insert into campus_rules_ack (user_id) values ($1) on conflict do nothing`, u.ID); err != nil {
				return err
			}
		}
		n, err := countToday(ctx, tx, `select count(*) from campus_posts where user_id = $1 and created_at >= $2`, u.ID)
		if err != nil {
			return err
		}
		if n >= campusLimitDaily() {
			return refuse("daily_limit", http.StatusTooManyRequests)
		}
		var closes *time.Time
		if b.Kind == "poll" {
			c := now.Add(time.Duration(days) * 24 * time.Hour)
			closes = &c
		}
		var id int64
		if err := tx.QueryRow(ctx, `insert into campus_posts (user_id, university, kind, topic, title, body, anonymous, poll_closes_at, created_at, updated_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9) returning id`,
			u.ID, uni, b.Kind, b.Topic, title, body, b.Anonymous, closes, now).Scan(&id); err != nil {
			return err
		}
		for i, o := range options {
			if _, err := tx.Exec(ctx, `insert into campus_poll_options (post_id, idx, label) values ($1, $2, $3)`, id, i, o); err != nil {
				return err
			}
		}
		p, _, err = scanCampusPost(tx.QueryRow(ctx, `select `+cpCols+` from campus_posts p join users u on u.id = p.user_id where p.id = $2`, u.ID, id), u)
		if err != nil {
			return err
		}
		return attachPolls(ctx, tx, u, []*campusPost{&p})
	})
	if respond(w, r, "campus create", err) {
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"post": p})
}

// campusAnswer: POST /api/campus/posts/{id}/answers {body, anonymous} — one level; the asker gets
// one batched «new answers» note per post per day.
func campusAnswer(w http.ResponseWriter, r *http.Request, u *auth.User) {
	uni, ok := campusWriter(w, r, u)
	if !ok {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	var b struct {
		Body      string `json:"body"`
		Anonymous bool   `json:"anonymous"`
	}
	if err := httpx.Decode(r, &b, 16<<10); err != nil {
		bad(w, r)
		return
	}
	body, ok := cleanText(b.Body, 2, 2000)
	if !ok {
		fail(w, r, "bad_text", http.StatusBadRequest)
		return
	}
	if code := campusTextProblem(body); code != "" {
		fail(w, r, code, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	now := Now()
	var asker, aid int64
	var title string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select 1 from users where id = $1 for update`, u.ID); err != nil {
			return err
		}
		var postUni string
		if err := tx.QueryRow(ctx, `select user_id, university, title from campus_posts where id = $1 and status = 'active' for update`, id).
			Scan(&asker, &postUni, &title); err != nil {
			return err
		}
		if postUni != uni {
			return pgx.ErrNoRows
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from campus_answers where user_id = $1 and created_at > $2::timestamptz - interval '1 hour'`,
			u.ID, now).Scan(&n); err != nil {
			return err
		}
		if n >= campusLimitHourly() {
			return refuse("hourly_limit", http.StatusTooManyRequests)
		}
		if err := tx.QueryRow(ctx, `insert into campus_answers (post_id, user_id, body, anonymous, created_at) values ($1, $2, $3, $4, $5) returning id`,
			id, u.ID, body, b.Anonymous, now).Scan(&aid); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update campus_posts set answers = answers + 1, updated_at = now() where id = $1`, id)
		return err
	})
	if respond(w, r, "campus answer", err) {
		return
	}
	if asker != u.ID {
		key := fmt.Sprintf("campus:answers:%d:%s", id, notify.Day(now))
		tellDigest(ctx, asker, key, fmt.Sprintf("/campus?id=%d", id), func(lang string) string {
			return tr(lang, "Кампустағы постыңызға жаңа жауап бар: «", "В вашем посте в кампусе новые ответы: «") + html.EscapeString(title) + "»"
		})
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"answer": map[string]any{"id": aid}})
}

// NotifyDigest queues a digest item (one combined message a day, quiet hours and the daily budget
// applied by the dispatcher); tests replace it.
var NotifyDigest = func(ctx context.Context, userID int64, text string) error {
	_, err := notify.DigestAs(ctx, userID, notify.CatCommunity, Now(), text)
	return err
}

// tellDigest is tell for a batched note: the key folds repeats (several answers to one post on one
// day) into one item.
func tellDigest(ctx context.Context, userID int64, key, link string, text func(lang string) string) {
	ctx = context.WithoutCancel(ctx)
	safego.Go("community: digest", func() {
		lang := "kk"
		if p, err := db.Pool(ctx); err == nil {
			_ = p.QueryRow(ctx, `select lang from users where id = $1`, userID).Scan(&lang)
		}
		c := notify.WithLink(notify.WithKey(ctx, key), link)
		if err := NotifyDigest(c, userID, text(lang)); err != nil {
			log.Printf("community: digest %d %s: %v", userID, key, err)
		}
	})
}

// campusBest: POST /api/campus/posts/{id}/best {answerId|null} — the asker of a question only. The
// answer's author earns a capped award (points rule campus_best; never for one's own answer);
// switching takes the earlier award back.
func campusBest(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if _, ok := campusWriter(w, r, u); !ok {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	var b struct {
		AnswerID *int64 `json:"answerId"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil {
		bad(w, r)
		return
	}
	ctx := r.Context()
	var award *points.Award
	var winner int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var prev *int64
		var kind string
		if err := tx.QueryRow(ctx, `select best_answer, kind from campus_posts where id = $1 and user_id = $2 and status = 'active' for update`,
			id, u.ID).Scan(&prev, &kind); err != nil {
			return err
		}
		if kind != "question" {
			return refuse("not_question", http.StatusBadRequest)
		}
		if b.AnswerID != nil {
			if err := tx.QueryRow(ctx, `select user_id from campus_answers where id = $1 and post_id = $2 and status = 'active'`,
				*b.AnswerID, id).Scan(&winner); err != nil {
				return err
			}
		}
		if prev != nil && (b.AnswerID == nil || *prev != *b.AnswerID) {
			var prevAuthor int64
			err := tx.QueryRow(ctx, `select user_id from campus_answers where id = $1`, *prev).Scan(&prevAuthor)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil && prevAuthor != u.ID {
				if err := points.Reverse(ctx, tx, prevAuthor, ReasonCampusBest, "campus_answer", strconv.FormatInt(*prev, 10)); err != nil {
					internalLog("campus reverse", err)
				}
			}
		}
		if _, err := tx.Exec(ctx, `update campus_posts set best_answer = $2, updated_at = now() where id = $1`, id, b.AnswerID); err != nil {
			return err
		}
		if b.AnswerID != nil && winner != u.ID {
			award = grant(ctx, tx, points.Earn{UserID: winner, Reason: ReasonCampusBest, RefType: "campus_answer", RefID: strconv.FormatInt(*b.AnswerID, 10)})
		}
		return nil
	})
	if respond(w, r, "campus best", err) {
		return
	}
	if b.AnswerID != nil && winner != u.ID {
		tell(ctx, winner, fmt.Sprintf("campus:best:%d", *b.AnswerID), fmt.Sprintf("/campus?id=%d", id), func(lang string) string {
			return tr(lang, "Кампустағы жауабыңыз үздік жауап деп белгіленді. Рақмет!", "Ваш ответ в кампусе отмечен как лучший. Спасибо!")
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "bestAnswerId": b.AnswerID, "award": award})
}

// campusVote: POST /api/campus/vote {kind: post|answer, id, up} — an upvote toggle; not on own items,
// only inside one's university.
func campusVote(w http.ResponseWriter, r *http.Request, u *auth.User) {
	uni, ok := campusWriter(w, r, u)
	if !ok {
		return
	}
	var b struct {
		Kind string `json:"kind"`
		ID   int64  `json:"id"`
		Up   *bool  `json:"up"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil || (b.Kind != "post" && b.Kind != "answer") || b.ID <= 0 || b.Up == nil {
		bad(w, r)
		return
	}
	q := `select p.user_id, p.university from campus_posts p where p.id = $1 and p.status = 'active' for update`
	table := "campus_posts"
	if b.Kind == "answer" {
		q = `select a.user_id, p.university from campus_answers a join campus_posts p on p.id = a.post_id
			where a.id = $1 and a.status = 'active' and p.status = 'active' for update of a`
		table = "campus_answers"
	}
	ctx := r.Context()
	var score int
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var owner int64
		var postUni string
		if err := tx.QueryRow(ctx, q, b.ID).Scan(&owner, &postUni); err != nil {
			return err
		}
		if postUni != uni {
			return pgx.ErrNoRows
		}
		if owner == u.ID {
			return refuse("own_item", http.StatusBadRequest)
		}
		var err error
		if *b.Up {
			_, err = tx.Exec(ctx, `insert into campus_votes (user_id, target_kind, target_id) values ($1, $2, $3) on conflict do nothing`, u.ID, b.Kind, b.ID)
		} else {
			_, err = tx.Exec(ctx, `delete from campus_votes where user_id = $1 and target_kind = $2 and target_id = $3`, u.ID, b.Kind, b.ID)
		}
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `update `+table+` set score = (select count(*) from campus_votes where target_kind = $2 and target_id = $1)
			where id = $1 returning score`, b.ID, b.Kind).Scan(&score)
	})
	if respond(w, r, "campus vote", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"score": score, "voted": *b.Up})
}

// campusPollVote: POST /api/campus/posts/{id}/poll {option} — one vote per person, final.
func campusPollVote(w http.ResponseWriter, r *http.Request, u *auth.User) {
	uni, ok := campusWriter(w, r, u)
	if !ok {
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	var b struct {
		Option *int `json:"option"`
	}
	if err := httpx.Decode(r, &b, 1<<10); err != nil || b.Option == nil || *b.Option < 0 || *b.Option > 5 {
		bad(w, r)
		return
	}
	ctx := r.Context()
	var p campusPost
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var postUni, kind string
		var closes *time.Time
		if err := tx.QueryRow(ctx, `select university, kind, poll_closes_at from campus_posts where id = $1 and status = 'active' for update`, id).
			Scan(&postUni, &kind, &closes); err != nil {
			return err
		}
		if postUni != uni {
			return pgx.ErrNoRows
		}
		if kind != "poll" || closes == nil {
			return refuse("bad_poll", http.StatusBadRequest)
		}
		if !Now().Before(*closes) {
			return refuse("poll_closed", http.StatusConflict)
		}
		var exists bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from campus_poll_options where post_id = $1 and idx = $2)`, id, *b.Option).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return refuse("bad_poll", http.StatusBadRequest)
		}
		tag, err := tx.Exec(ctx, `insert into campus_poll_votes (post_id, user_id, idx) values ($1, $2, $3) on conflict do nothing`, id, u.ID, *b.Option)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return refuse("already_voted", http.StatusConflict)
		}
		if _, err := tx.Exec(ctx, `update campus_poll_options set votes = votes + 1 where post_id = $1 and idx = $2`, id, *b.Option); err != nil {
			return err
		}
		p, _, err = scanCampusPost(tx.QueryRow(ctx, `select `+cpCols+` from campus_posts p join users u on u.id = p.user_id where p.id = $2`, u.ID, id), u)
		if err != nil {
			return err
		}
		return attachPolls(ctx, tx, u, []*campusPost{&p})
	})
	if respond(w, r, "campus poll", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"poll": p.Poll})
}

func campusDeletePost(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `update campus_posts set status = 'deleted', updated_at = now() where id = $1 and user_id = $2 and status <> 'deleted'`, id, u.ID)
		if err == nil && tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return err
	})
	if respond(w, r, "campus delete", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func campusDeleteAnswer(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var pid int64
		err := tx.QueryRow(r.Context(), `update campus_answers set status = 'deleted' where id = $1 and user_id = $2 and status <> 'deleted' returning post_id`, id, u.ID).Scan(&pid)
		if err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `update campus_posts set answers = greatest(answers - 1, 0),
			best_answer = case when best_answer = $2 then null else best_answer end where id = $1`, pid, id)
		return err
	})
	if respond(w, r, "campus delete answer", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- moderation ----------

// campusModerate: POST /api/admin/campus/moderate {kind: post|answer, id, hidden, reason}.
var campusModerate = adminModerate(TargetCampusPost, TargetCampusAnswer)

// campusEdit: POST /api/admin/campus/edit {kind: post|answer, id, title?, body, reason} — a moderator
// rewrites a post or answer (e.g. a remark about a teacher's person instead of their teaching) and
// it shows «edited by a moderator». Audited with the reason.
func campusEdit(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var b struct {
		Kind   string  `json:"kind"`
		ID     int64   `json:"id"`
		Title  *string `json:"title"`
		Body   string  `json:"body"`
		Reason string  `json:"reason"`
	}
	if err := httpx.Decode(r, &b, 16<<10); err != nil || b.ID <= 0 || (b.Kind != "post" && b.Kind != "answer") || (b.Kind == "answer" && b.Title != nil) {
		bad(w, r)
		return
	}
	reason, ok := oneLine(b.Reason, 3, 300)
	if !ok {
		fail(w, r, "reason_short", http.StatusBadRequest)
		return
	}
	minBody := 0
	if b.Kind == "answer" {
		minBody = 2
	}
	body, ok := cleanText(b.Body, minBody, 2000)
	if !ok {
		fail(w, r, "bad_text", http.StatusBadRequest)
		return
	}
	var title *string
	if b.Title != nil {
		t, ok := oneLine(*b.Title, 8, 150)
		if !ok {
			fail(w, r, "bad_text", http.StatusBadRequest)
			return
		}
		title = &t
	}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var tag interface{ RowsAffected() int64 }
		var err error
		if b.Kind == "post" {
			tag, err = tx.Exec(r.Context(), `update campus_posts set title = coalesce($2, title), body = $3, edited_by_mod = true, updated_at = now()
				where id = $1 and status <> 'deleted'`, b.ID, title, body)
		} else {
			tag, err = tx.Exec(r.Context(), `update campus_answers set body = $2, edited_by_mod = true where id = $1 and status <> 'deleted'`, b.ID, body)
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		_, err = tx.Exec(r.Context(), `insert into audit_log (actor_id, action, reason, meta)
			values ($1, 'campus_edit', $2, jsonb_build_object('kind', $3::text, 'id', $4::bigint))`, u.ID, reason, b.Kind, b.ID)
		return err
	})
	if respond(w, r, "campus edit", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}
