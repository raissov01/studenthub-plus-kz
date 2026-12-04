// Package social is the SIVA social feed (FEATURE_SOCIAL_FEED, off by default): a Reddit + Threads style feed of
// channel posts and student posts with topics, votes / likes / saves, threaded comments and reports. The contract
// the frontend codes against is docs/api/social.md; docs/SOCIAL.md describes the tables, the A/B reaction
// experiment, the bridge from the opportunity pipeline and the seed importer.
//
// Rules: anonymous visitors read, a signed-in student with consent writes. Text that the profanity filters catch
// and anything three students report is held as «pending» for a moderator. While SOCIAL_FEED_PREVIEW_USERS lists
// user ids, everyone else gets the same 404 as with the switch off.
package social

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/feeds"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Feature is the switch name (FEATURE_SOCIAL_FEED).
const Feature = "social_feed"

// Statuses of a post or a comment.
const (
	StatusPublished = "published"
	StatusPending   = "pending"
	StatusRemoved   = "removed"
)

// Deleted is the body of a removed comment that still has replies.
const Deleted = "[deleted]"

func init() {
	// the bridge: every change of the published opportunity set, and once a day from the main cron
	feeds.OnChange(func(ctx context.Context, tx pgx.Tx) error {
		if !features.Enabled(Feature) {
			return nil
		}
		_, err := MirrorFeed(ctx, tx)
		return err
	})
	cronrun.OnDaily(daily)
	registerAccountHooks()
}

// daily runs with the main cron: the bridge catch-up, the fingerprints of older channel posts (Dedupe) and the
// removal of images that never became part of a post.
// Each step runs in a savepoint; a failure is logged and never fails the cron record.
func daily(ctx context.Context, tx pgx.Tx) error {
	if !features.Enabled(Feature) {
		return nil
	}
	if err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { _, err := MirrorFeed(ctx, sp); return err }); err != nil {
		log.Printf("social: daily mirror: %v", err)
	}
	if err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { _, err := Dedupe(ctx, sp); return err }); err != nil {
		log.Printf("social: daily dedupe: %v", err)
	}
	if err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return pruneLooseImages(ctx, sp) }); err != nil {
		log.Printf("social: daily image prune: %v", err)
	}
	if err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return pruneRec(ctx, sp) }); err != nil {
		log.Printf("social: daily rec prune: %v", err)
	}
	return nil
}

// Routes wires the feed; every route answers 404 while the switch is off.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }

	h("GET /api/social/topics", read(listTopics))
	h("POST /api/social/topics/{slug}/follow", write(followTopic(true)))
	h("DELETE /api/social/topics/{slug}/follow", write(followTopic(false)))

	h("GET /api/social/me", read(myTrust))
	h("GET /api/social/feed", read(feed))
	h("GET /api/social/posts/{id}", read(getPost))
	h("POST /api/social/posts", write(paused(createPost)))
	h("DELETE /api/social/posts/{id}", write(deletePost))
	h("POST /api/social/images", write(paused(uploadImage)))
	h("GET /api/social/images/{name}", readBudget("soc:i:", "SOCIAL_IMAGE_READS_PER_MIN", 3000, serveImage))

	h("POST /api/social/posts/{id}/vote", write(paused(reactPost(kindVote))))
	h("POST /api/social/posts/{id}/like", write(paused(reactPost(kindLike))))
	h("POST /api/social/posts/{id}/save", write(reactPost(kindSave)))
	h("POST /api/social/posts/{id}/poll", write(paused(votePoll)))
	h("POST /api/social/comments/{id}/vote", write(paused(reactComment(kindVote))))
	h("POST /api/social/comments/{id}/like", write(paused(reactComment(kindLike))))

	h("GET /api/social/posts/{id}/comments", read(listComments))
	h("POST /api/social/posts/{id}/comments", write(paused(createComment)))
	h("DELETE /api/social/comments/{id}", write(deleteComment))

	h("POST /api/social/report", write(report))
	h("POST /api/social/appeal", write(appeal))

	h("GET /api/social/mutes", read(listMutes))
	h("POST /api/social/mutes", write(mute))
	h("DELETE /api/social/mutes", write(unmute))
	// «Сен үшін» (FEATURE_SOCIAL_REC; rec*.go): each answers 404 while that switch is off
	h("POST /api/social/impressions", beacon(logImpressions))
	h("POST /api/social/posts/{id}/hide", write(hidePost(true)))
	h("DELETE /api/social/posts/{id}/hide", write(hidePost(false)))
	h("GET /api/social/settings", read(signedIn(getRecSettings)))
	h("PUT /api/social/settings", write(putRecSettings))
	h("GET /api/cron/social-rec", rollupCron)

	h("GET /api/admin/social/queue", auth.NeedScope(queue, auth.ScopeModerator))
	h("POST /api/admin/social/{target}/{id}/decision", auth.Write(auth.NeedScope(decide, auth.ScopeModerator)))
	h("GET /api/admin/social/appeals", auth.NeedRole(appeals, "admin"))
	h("POST /api/admin/social/appeals/{id}/decision", auth.Write(auth.NeedRole(decideAppeal, "admin")))
	h("GET /api/admin/social/experiment", auth.NeedRole(experiment, "admin"))
}

// ---------- guards ----------

// previewUsers is SOCIAL_FEED_PREVIEW_USERS: nil when the feed is open to everyone.
func previewUsers() map[int64]bool { return features.SocialPreviewUsers() }

// allowed reports whether the caller may see the feed at all (the preview list, when one is set).
func allowed(u *auth.User) bool {
	list := previewUsers()
	return list == nil || (u != nil && list[u.ID])
}

// read is a GET anyone may call: the signed-in user (nil for a visitor) is passed along. Reads have a per-minute
// budget (SOCIAL_READS_PER_MIN, 240 by default) per account, or per IP for a visitor: a campus behind one NAT
// address must not share one budget among its signed-in students.
func read(fn func(http.ResponseWriter, *http.Request, *auth.User)) http.HandlerFunc {
	return readBudget("soc:r:", "SOCIAL_READS_PER_MIN", 240, fn)
}

// readBudget is read with its own counter. Images have a separate, generous one (SOCIAL_IMAGE_READS_PER_MIN, 3000):
// one feed page is up to 80 image requests, which would spend the JSON budget in a few pages.
func readBudget(prefix, env string, def int, fn func(http.ResponseWriter, *http.Request, *auth.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r, u := auth.Touch(w, r)
		if !allowed(u) {
			notFound(w, r)
			return
		}
		key := prefix + "ip:" + httpx.ClientIP(r)
		if u != nil {
			key = prefix + "u:" + strconv.FormatInt(u.ID, 10)
		}
		if ok, retry := ratelimit.Allow(r.Context(), key, config.Int(env, def), time.Minute); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
			return
		}
		fn(w, r, u)
	}
}

// signedIn is a read that needs an account (after read's preview check, so the feed stays hidden from outsiders).
func signedIn(fn auth.Handler) func(http.ResponseWriter, *http.Request, *auth.User) {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		if u == nil {
			httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
			return
		}
		fn(w, r, u)
	}
}

// write is a signed-in, origin-checked, rate-limited mutation. The preview list is checked first, so someone
// outside it gets the 404 of a missing route whatever the session and the origin (never a 401 or 403 that would
// tell the feed exists).
func write(fn auth.Handler) http.HandlerFunc {
	inner := auth.Write(auth.Need(fn))
	return func(w http.ResponseWriter, r *http.Request) {
		if previewUsers() != nil {
			var u *auth.User
			if r, u = auth.Touch(w, r); !allowed(u) {
				notFound(w, r)
				return
			}
		}
		inner(w, r)
	}
}

// beacon guards the impressions log, a background write the feed sends every few seconds: the preview list (404
// outside it, like write), an allowed Origin (CSRF), signed in, not blocked, then its own per-account budget
// SOCIAL_IMPRESSIONS_PER_MIN (20 batches a minute). It is not counted against RATE_WRITE_PER_MIN, neither per account
// nor per IP: students behind one campus NAT address must not spend each other's reactions and comments on it.
func beacon(fn auth.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if previewUsers() != nil {
			var u *auth.User
			if r, u = auth.Touch(w, r); !allowed(u) {
				notFound(w, r)
				return
			}
		}
		if !auth.OriginAllowed(r) {
			httpx.Error(w, r, http.StatusForbidden, "bad_origin", auth.MsgOrigin)
			return
		}
		auth.Need(func(w http.ResponseWriter, r *http.Request, u *auth.User) {
			if u.Blocked {
				httpx.Error(w, r, http.StatusForbidden, "account_restricted", auth.MsgBlocked)
				return
			}
			if ok, retry := ratelimit.Allow(r.Context(), "soc:imp:u:"+strconv.FormatInt(u.ID, 10), config.Int("SOCIAL_IMPRESSIONS_PER_MIN", 20), time.Minute); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
				httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
				return
			}
			fn(w, r, u)
		})(w, r)
	}
}

// dailyAllowed counts one more action of the user in a 24-hour window.
func dailyAllowed(ctx context.Context, what string, userID int64, limit int) bool {
	ok, _ := ratelimit.Allow(ctx, "soc:"+what+":u:"+strconv.FormatInt(userID, 10), limit, 24*time.Hour)
	return ok
}

// ---------- errors ----------

var msgs = map[string]httpx.Msg{
	"consent_required": {KK: "Алдымен деректерді өңдеуге келісім беріңіз.", RU: "Сначала дайте согласие на обработку данных."},
	"bad_topic":        {KK: "Мұндай тақырып жоқ.", RU: "Такой темы нет."},
	"bad_text":         {KK: "Мәтін тым қысқа не тым ұзын.", RU: "Текст слишком короткий или слишком длинный."},
	"bad_title":        {KK: "Тақырып 200 таңбадан аспасын.", RU: "Заголовок не длиннее 200 символов."},
	"bad_link":         {KK: "Сілтеме http не https болуы керек.", RU: "Ссылка должна начинаться с http или https."},
	"bad_image":        {KK: "Сурет табылмады — қайта жүктеңіз (ең көбі 4).", RU: "Изображение не найдено — загрузите заново (не больше 4)."},
	"daily_limit":      {KK: "Бүгінгі шекке жеттіңіз. Ертең жалғастырыңыз.", RU: "Достигнут дневной лимит. Продолжите завтра."},
	"own_item":         {KK: "Өз жазбаңызға шағым жасалмайды.", RU: "На свою запись пожаловаться нельзя."},
	"image_too_large":  {KK: "Сурет тым үлкен (ең көбі 5 МБ).", RU: "Изображение слишком большое (максимум 5 МБ)."},
	"deleted":          {KK: "Өшірілген пікір қайта жарияланбайды.", RU: "Удалённый комментарий нельзя опубликовать снова."},
	"trust_locked": {KK: "Жаңа аккаунтта сілтеме мен сурет жоқ. Аккаунт 3 күн болып, 3 пікір жариялағаннан кейін ашылады.",
		RU: "В новом аккаунте нельзя добавлять ссылки и изображения. Откроется, когда аккаунту исполнится 3 дня и вы опубликуете 3 комментария."},
	"trust_demoted": {KK: "Модератор жазбаңызды өшіргендіктен, 7 күн бойы сілтеме мен сурет қосуға болмайды.",
		RU: "Модератор удалил вашу запись, поэтому 7 дней нельзя добавлять ссылки и изображения."},
	"image_invalid": {KK: "Суретті қабылдау мүмкін болмады (JPEG, PNG не WebP, 5 МБ дейін).", RU: "Изображение не принято (JPEG, PNG или WebP, до 5 МБ)."},
	"mute_limit":    {KK: "Жасырылғандар тізімі толды (500). Біреуін қайтарып, қайталаңыз.", RU: "Список скрытых заполнен (500). Верните кого-нибудь и повторите."},
	"bad_poll":      {KK: "Сауалнамада 2–4 әртүрлі нұсқа (әрқайсысы 80 таңбаға дейін) және 1, 3 не 7 күн болсын.", RU: "В опросе 2–4 разных варианта (каждый до 80 символов) и срок 1, 3 или 7 дней."},
	"bad_option":    {KK: "Мұндай жауап нұсқасы жоқ.", RU: "Такого варианта ответа нет."},
	"already_voted": {KK: "Сіз бұл сауалнамада дауыс бердіңіз.", RU: "Вы уже проголосовали в этом опросе."},
	"poll_closed":   {KK: "Сауалнама аяқталды.", RU: "Опрос завершён."},
	"forbidden":     httpx.MsgForbid,
	"not_found":     httpx.MsgNotFound,
}

func fail(w http.ResponseWriter, r *http.Request, code string, status int) {
	m, ok := msgs[code]
	if !ok {
		m = httpx.MsgBad
	}
	httpx.Error(w, r, status, code, m)
}

func bad(w http.ResponseWriter, r *http.Request) { fail(w, r, "bad_request", http.StatusBadRequest) }

func notFound(w http.ResponseWriter, r *http.Request) {
	httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
}

// codeErr carries a user-facing error code out of a transaction.
type codeErr struct {
	code   string
	status int
}

func (e *codeErr) Error() string { return "social: " + e.code }

func refuse(code string, status int) error { return &codeErr{code, status} }

// respond maps a transaction error to the HTTP answer; true when one was written.
func respond(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	if err == nil {
		return false
	}
	var ce *codeErr
	switch {
	case errors.As(err, &ce):
		fail(w, r, ce.code, ce.status)
	case errors.Is(err, pgx.ErrNoRows):
		notFound(w, r)
	default:
		log.Printf("social: %s: %v", what, err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
	}
	return true
}

var reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// pathUUID reads a uuid path value; anything else is an unknown id (404), never a database error.
func pathUUID(r *http.Request, name string) (string, bool) {
	id := strings.ToLower(r.PathValue(name))
	return id, reUUID.MatchString(id)
}

// userID is the viewer's id for SQL: 0 (no row matches) for a visitor.
func userID(u *auth.User) int64 {
	if u == nil {
		return 0
	}
	return u.ID
}

func isMod(u *auth.User) bool { return u.Can(auth.ScopeModerator) }
