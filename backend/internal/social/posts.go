package social

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/market"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Limits of the contract.
const (
	bodyMin, bodyMax = 10, 4000
	titleMax         = 200
	maxImages        = 4
	imageMaxBytes    = 5 << 20
)

type postInput struct {
	Topic    string     `json:"topic"`
	Title    string     `json:"title"`
	Body     string     `json:"body"`
	LinkURL  string     `json:"link_url"`
	ImageIDs []string   `json:"image_ids"`
	Poll     *pollInput `json:"poll"`
}

// createPost: POST /api/social/posts. The post is published at once unless the text filter flags it (pending).
func createPost(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in postInput
	if err := httpx.Decode(r, &in, 32<<10); err != nil {
		bad(w, r)
		return
	}
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	body, ok := cleanText(in.Body, bodyMin, bodyMax)
	if !ok {
		fail(w, r, "bad_text", http.StatusBadRequest)
		return
	}
	title, ok := cleanText(in.Title, 0, titleMax)
	if !ok {
		fail(w, r, "bad_title", http.StatusBadRequest)
		return
	}
	link, ok := cleanLink(in.LinkURL)
	if !ok {
		fail(w, r, "bad_link", http.StatusBadRequest)
		return
	}
	if len(in.ImageIDs) > maxImages {
		fail(w, r, "bad_image", http.StatusBadRequest)
		return
	}
	seen := map[string]bool{}
	for i, id := range in.ImageIDs {
		id = strings.ToLower(id)
		in.ImageIDs[i] = id
		if !reUUID.MatchString(id) || seen[id] {
			fail(w, r, "bad_image", http.StatusBadRequest)
			return
		}
		seen[id] = true
	}
	var pollOptions []string
	var pollLen int
	if in.Poll != nil {
		if pollOptions, pollLen, ok = in.Poll.clean(); !ok {
			fail(w, r, "bad_poll", http.StatusBadRequest)
			return
		}
	}
	ctx := r.Context()
	trust, err := trustOf(ctx, u)
	if respond(w, r, "trust", err) {
		return
	}
	lim := limitsOf(trust)
	// a TL0 account cannot smuggle a link in through a poll option either
	if !lim.Links && (link != "" || len(in.ImageIDs) > 0 || hasLink(append([]string{title, body}, pollOptions...)...)) {
		fail(w, r, lockedCode(trust), http.StatusForbidden)
		return
	}
	// the topic is checked before the daily budget is spent
	var topicID int
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select id from social_topics where slug = $1`, in.Topic).Scan(&topicID)
		if errors.Is(err, pgx.ErrNoRows) {
			return refuse("bad_topic", http.StatusBadRequest)
		}
		return err
	})
	if respond(w, r, "post topic", err) {
		return
	}
	if !dailyAllowed(ctx, "post", u.ID, lim.PostsPerDay) {
		fail(w, r, "daily_limit", http.StatusTooManyRequests)
		return
	}
	status := StatusPublished
	// the poll's options pass the same filters as the text (obscenity, threats, phone numbers, ИИН)
	hold, modReason := holdFor(title + "\n" + body + "\n" + strings.Join(pollOptions, "\n"))
	if hold != "" {
		status = StatusPending
	} else if trust.Pending {
		status, hold = StatusPending, "trust"
	}
	var p Post
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `insert into social_posts (kind, user_id, topic_id, title, body, link_url, status, hold_reason, mod_reason)
			values ('student', $1, $2, nullif($3, ''), $4, nullif($5, ''), $6, nullif($7, ''), nullif($8, '')) returning id::text`,
			u.ID, topicID, title, body, link, status, hold, modReason).Scan(&id); err != nil {
			return err
		}
		if pollOptions != nil {
			if err := insertPoll(ctx, tx, id, pollOptions, pollLen); err != nil {
				return err
			}
		}
		for i, img := range in.ImageIDs {
			tag, err := tx.Exec(ctx, `update social_images set post_id = $1::uuid, position = $2
				where id = $3::uuid and user_id = $4 and post_id is null`, id, i, img, u.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return refuse("bad_image", http.StatusBadRequest)
			}
		}
		var err error
		p, err = loadPost(ctx, tx, id, u.ID)
		return err
	})
	if respond(w, r, "create post", err) {
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"post": p})
}

// deletePost: DELETE /api/social/posts/{id}. The author deletes the post with its comments and images; a
// moderator's removal keeps the row as «removed» (the record of the decision).
func deletePost(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathUUID(r, "id")
	if !ok {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	var files []string
	var d decision
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		it, err := lockItem(ctx, tx, "post", id)
		if err != nil {
			return err
		}
		status := it.status
		mine := it.ownedBy(u.ID)
		switch {
		case mine && status == StatusRemoved: // a moderator's removal is the record of the decision: it stays
			return nil
		case mine:
			rows, err := tx.Query(ctx, `select name from social_images where post_id = $1::uuid`, id)
			if err != nil {
				return err
			}
			if files, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `delete from social_posts where id = $1::uuid`, id)
			return err
		case isMod(u):
			d, err = setStatus(ctx, tx, it, StatusRemoved, u, "")
			return err
		case status == StatusPublished:
			return refuse("forbidden", http.StatusForbidden)
		}
		return pgx.ErrNoRows // someone else's hidden post: not disclosed
	})
	if respond(w, r, "delete post", err) {
		return
	}
	sendReceipts(ctx, d.receipts())
	for _, name := range files {
		removeImageFile(name)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- images (re-encoded by market.ProcessMax: EXIF/GPS and every other metadata dropped) ----------

var imageNameRe = regexp.MustCompile(`^[0-9a-f]{32}\.jpg$`)

// ImageDir is $UPLOAD_DIR/social.
func ImageDir() string { return filepath.Join(config.Str("UPLOAD_DIR", "./uploads"), "social") }

func imageURL(name string) string { return "/api/social/images/" + name }

func removeImageFile(name string) {
	if imageNameRe.MatchString(name) {
		_ = os.Remove(filepath.Join(ImageDir(), name))
	}
}

var errImageTooLarge = errors.New("image_too_large")

// readImage takes the multipart part "file" (or a raw body) of at most imageMaxBytes.
func readImage(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, imageMaxBytes+64<<10)
	var src io.Reader = r.Body
	if mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "multipart/form-data" {
		mr, err := r.MultipartReader()
		if err != nil || params["boundary"] == "" {
			return nil, errors.New("bad multipart")
		}
		for {
			part, err := mr.NextPart()
			if err != nil {
				var mb *http.MaxBytesError
				if errors.As(err, &mb) {
					return nil, errImageTooLarge
				}
				return nil, err
			}
			if part.FormName() == "file" {
				src = part
				break
			}
			part.Close()
		}
	}
	data, err := io.ReadAll(io.LimitReader(src, imageMaxBytes+1))
	if err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			return nil, errImageTooLarge
		}
		return nil, err
	}
	if len(data) > imageMaxBytes {
		return nil, errImageTooLarge
	}
	return data, nil
}

// uploadImage: POST /api/social/images (multipart "file") → {id, url, w, h}; pass the id in image_ids.
func uploadImage(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	// a TL0 account may not attach images: refused before the upload is read or stored (and before the hourly budget)
	trust, err := trustOf(r.Context(), u)
	if respond(w, r, "trust", err) {
		return
	}
	if !limitsOf(trust).Images {
		fail(w, r, lockedCode(trust), http.StatusForbidden)
		return
	}
	if ok, _ := ratelimit.Allow(r.Context(), "soc:img:u:"+strconv.FormatInt(u.ID, 10), config.Int("SOCIAL_IMAGES_PER_HOUR", 20), time.Hour); !ok {
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
		return
	}
	data, err := readImage(w, r)
	if errors.Is(err, errImageTooLarge) {
		fail(w, r, "image_too_large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		fail(w, r, "image_invalid", http.StatusBadRequest)
		return
	}
	out, iw, ih, err := market.ProcessMax(r.Context(), data, imageMaxBytes)
	if err != nil {
		fail(w, r, "image_invalid", http.StatusBadRequest)
		return
	}
	var rb [16]byte
	if _, err := rand.Read(rb[:]); err != nil {
		respond(w, r, "image name", err)
		return
	}
	name := hex.EncodeToString(rb[:]) + ".jpg"
	if err := saveImage(name, out); err != nil {
		respond(w, r, "image save", err)
		return
	}
	var id string
	err = db.Tx(r.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `insert into social_images (user_id, name, w, h, bytes) values ($1, $2, $3, $4, $5) returning id::text`,
			u.ID, name, iw, ih, len(out)).Scan(&id)
	})
	if err != nil {
		removeImageFile(name)
		respond(w, r, "image register", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "url": imageURL(name), "w": iw, "h": ih})
}

func saveImage(name string, data []byte) error {
	dir := ImageDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".up-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o640)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

// serveImage: GET /api/social/images/{name} — public while its post is published; before that (and for a hidden
// post) only the uploader and the moderators.
func serveImage(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	if !imageNameRe.MatchString(name) {
		notFound(w, r)
		return
	}
	ctx := r.Context()
	var owner int64
	var public bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select i.user_id, coalesce(p.status = 'published', false)
			from social_images i left join social_posts p on p.id = i.post_id where i.name = $1`, name).Scan(&owner, &public)
	})
	if respond(w, r, "image", err) {
		return
	}
	if !public && (u == nil || (u.ID != owner && !isMod(u))) {
		notFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(ImageDir(), name))
	if err != nil {
		notFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		notFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if public {
		// short: a moderator's removal of the post must take the image away within minutes
		h.Set("Cache-Control", "public, max-age=300")
	} else {
		h.Set("Cache-Control", "private, no-store")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// pruneLooseImages removes uploads older than a day that never became part of a post (daily cron).
func pruneLooseImages(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `delete from social_images where post_id is null and created_at < now() - interval '1 day' returning name`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range names {
		removeImageFile(n)
	}
	return nil
}

// ---------- account deletion and export ----------

func registerAccountHooks() {
	// Before the account row goes: the student's image files, and their comments. A comment with someone else's
	// comment anywhere below it stays as «[deleted]» (its author becomes null through the foreign key), so nobody
	// else's reply is lost; the others are deleted.
	me.RegisterDeleteHook(func(ctx context.Context, tx pgx.Tx, userID int64) error {
		rows, err := tx.Query(ctx, `select name from social_images where user_id = $1`, userID)
		if err != nil {
			return err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, n := range names {
			if !imageNameRe.MatchString(n) {
				return fmt.Errorf("invalid social image name")
			}
			if err := os.Remove(filepath.Join(ImageDir(), n)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("delete social image: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `with recursive below as (
				select c.id as root, k.id, k.user_id from social_comments c join social_comments k on k.parent_id = c.id where c.user_id = $1
				union all
				select b.root, k.id, k.user_id from below b join social_comments k on k.parent_id = b.id)
			update social_comments c set body = $2, status = 'removed', hold_reason = null
			where c.user_id = $1 and (c.status = 'removed'
				or c.id in (select root from below where user_id is distinct from $1))`, userID, Deleted); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from social_comments c where c.user_id = $1 and c.status <> 'removed'`, userID); err != nil {
			return err
		}
		// what «Сен үшін» learned about other students' taste for this author (their own rows go with the account)
		_, err = tx.Exec(ctx, `delete from social_user_author_aff where target = 'u:' || $1::bigint`, userID)
		return err
	})
	for section, q := range map[string]string{
		"socialPosts":        "select * from social_posts where user_id = app_user_id() order by created_at",
		"socialComments":     "select * from social_comments where user_id = app_user_id() order by created_at",
		"socialReactions":    "select * from social_reactions where user_id = app_user_id() order by id",
		"socialTopicFollows": "select * from social_topic_follows where user_id = app_user_id() order by created_at",
		"socialReports":      "select * from social_reports where reporter_id = app_user_id() order by id",
		// the student's appeals; who decided one (another account's id) is not the student's data
		"socialAppeals":    "select id, post_id, comment_id, note, status, decision_note, decided_at, created_at from social_appeals where user_id = app_user_id() order by id",
		"socialImages":     "select id, post_id, name, w, h, bytes, created_at from social_images where user_id = app_user_id() order by created_at",
		"socialNotifyLast": "select post_id, sent_at from social_notify_last where user_id = app_user_id() order by sent_at",
		// another student's account id is not the exporter's data: only whether a mute is of a student
		"socialMutes":     "select id, channel_id, muted_user_id is not null as muted_student, created_at from social_mutes where user_id = app_user_id() order by created_at",
		"socialPollVotes": "select * from social_poll_votes where user_id = app_user_id() order by created_at",
		// «Сен үшін» (rec*.go): what was logged and learned for the personalized tab
		"socialImpressions":    "select post_id, session_id, surface, position, reason, dwell_ms, opened, engaged, seen_at, updated_at from social_impressions where user_id = app_user_id() order by seen_at",
		"socialFeedback":       "select * from social_feedback where user_id = app_user_id() order by created_at",
		"socialTopicAffinity":  "select topic_id, score, updated_at from social_user_topic_aff where user_id = app_user_id() order by topic_id",
		"socialAuthorAffinity": "select case when target like 'ch:%' then target else 'student' end as target, score, updated_at from social_user_author_aff where user_id = app_user_id() order by target",
	} {
		me.RegisterExport(section, func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) { return me.Rows(ctx, tx, q) })
	}
}
