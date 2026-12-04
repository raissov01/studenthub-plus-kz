package social

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/community"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

// Reply notifications (docs/SOCIAL.md → «Жауап хабарламалары»): when a comment is published (at once, or later by a
// moderator), the author of the comment it answers hears about it; a top-level comment on a student post goes to the
// post's author. Channel posts have no author to tell; nobody hears about their own comment; one comment notifies a
// student at most once. The category «social» is on by default; once the student turns it off nothing is
// written (no inbox row, no push, no bot message). A reply from a student the recipient muted is not told about and
// not counted. Per (student, post) at most one notification an hour; the next
// one says how many replies arrived since the last.

var (
	// NotifySend delivers one notification through the shared dispatcher (quiet hours, daily budget, push first,
	// the bot as the fallback, the inbox row). Tests replace it.
	NotifySend = func(ctx context.Context, userID int64, text string, opts notify.Opts) error {
		_, err := notify.Send(ctx, userID, notify.CatSocial, text, opts)
		return err
	}
	// NotifyAsync runs the notification after the response, behind safego (a panic is logged, never kills the
	// process); tests make it synchronous.
	NotifyAsync = func(fn func()) { safego.Go("social: notify", fn) }
	// notifyNow is the clock of the throttle window (tests move it).
	notifyNow = time.Now
)

const (
	// NotifyWindow: one notification per student and post within this time.
	NotifyWindow = time.Hour
	snippetMax   = 80
)

// errSkip vetoes a notification inside the dispatcher's transaction: nothing is written.
var errSkip = errors.New("social: notification skipped")

// afterPublish notifies about a comment that was just published. Call it after the publishing transaction
// committed; the work runs in the background and a failure is only logged.
func afterPublish(ctx context.Context, commentID string) {
	if !features.Enabled(Feature) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	NotifyAsync(func() {
		if err := notifyComment(ctx, commentID); err != nil {
			log.Printf("social: reply notification for %s: %v", commentID, err)
		}
	})
}

type recipient struct {
	id         int64
	lang       string
	postAuthor bool // the student wrote the post: the aggregated line says «your post»
}

// notifyComment claims the comment (notified_at, once) and notifies its recipient.
func notifyComment(ctx context.Context, commentID string) error {
	var postID, body string
	var parentID *string
	var author *int64
	err := db.QueryRow(ctx, `update social_comments set notified_at = now()
		where id = $1::uuid and status = 'published' and notified_at is null
		returning post_id::text, parent_id::text, user_id, body`, commentID).Scan(&postID, &parentID, &author, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // not published, or already handled
	}
	if err != nil {
		return err
	}
	var name string
	var list []recipient
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if author != nil {
			if err := tx.QueryRow(ctx, `select coalesce(name, '') from users where id = $1 and deleted_at is null`, *author).Scan(&name); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			name = community.ShortName(name) // as in the feed: «Аружан Т.», never the full name
		}
		// a reply: the parent comment's author; a top-level comment: the student post's author. distinct on: one
		// recipient gets one notification per comment. A student who muted the replier hears nothing about it.
		rows, err := tx.Query(ctx, `select distinct on (x.user_id) x.user_id, coalesce(u.lang, 'kk'),
				exists (select 1 from social_posts p where p.id = $1::uuid and p.kind = 'student' and p.user_id = x.user_id)
			from (
				select k.user_id from social_comments k where $2::uuid is not null and k.id = $2::uuid and k.status <> 'removed'
				union all
				select p.user_id from social_posts p where $2::uuid is null and p.id = $1::uuid and p.kind = 'student'
			) x
			join users u on u.id = x.user_id and u.deleted_at is null
			join social_posts p on p.id = $1::uuid and p.status = 'published'
			where x.user_id is distinct from $3::bigint
			  and not exists (select 1 from social_mutes m where m.user_id = x.user_id and m.muted_user_id = $3::bigint)
			order by x.user_id`, postID, parentID, author)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (recipient, error) {
			var x recipient
			err := r.Scan(&x.id, &x.lang, &x.postAuthor)
			return x, err
		})
		return err
	})
	if err != nil {
		return err
	}
	for _, rc := range list {
		if err := notifyOne(ctx, rc, postID, commentID, parentID == nil, name, body); err != nil {
			log.Printf("social: reply notification %s to %d: %v", commentID, rc.id, err)
		}
	}
	return nil
}

// notifyOne sends one recipient's notification unless the category is off or the post's window is still open.
func notifyOne(ctx context.Context, rc recipient, postID, commentID string, top bool, name, body string) error {
	now := notifyNow()
	var on bool
	var last *time.Time
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := notify.LoadPrefs(ctx, tx, rc.id)
		if err != nil {
			return err
		}
		if on = p.Allows(notify.CatSocial); !on {
			return nil
		}
		err = tx.QueryRow(ctx, `select sent_at from social_notify_last where user_id = $1 and post_id = $2::uuid`, rc.id, postID).Scan(&last)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil || !on || (last != nil && now.Sub(*last) < NotifyWindow) {
		return err
	}
	count := 1
	if last != nil {
		// every reply to the student since the last notification (the throttled ones and this one)
		if err := db.QueryRow(ctx, `select count(*) from social_comments c
			where c.post_id = $1::uuid and c.status = 'published' and c.created_at > $3 and c.user_id is distinct from $2
			  and not exists (select 1 from social_mutes m where m.user_id = $2 and m.muted_user_id = c.user_id)
			  and ((c.parent_id is null and exists (select 1 from social_posts p where p.id = c.post_id and p.kind = 'student' and p.user_id = $2))
			    or c.parent_id in (select k.id from social_comments k where k.post_id = $1::uuid and k.user_id = $2))`,
			postID, rc.id, *last).Scan(&count); err != nil {
			return err
		}
		count = max(count, 1)
	}
	link := "/feed?id=" + postID + "#c-" + commentID
	guard := func(ctx context.Context, tx pgx.Tx) error {
		// in the dispatcher's own transaction, before any inbox or outbox row: the switch (it may have changed) and
		// the window, claimed under the row lock so two replies at once send one notification
		p, err := notify.LoadPrefs(ctx, tx, rc.id)
		if err != nil {
			return err
		}
		if !p.Allows(notify.CatSocial) {
			return errSkip
		}
		tag, err := tx.Exec(ctx, `insert into social_notify_last (user_id, post_id, sent_at) values ($1, $2::uuid, $3)
			on conflict (user_id, post_id) do update set sent_at = excluded.sent_at where social_notify_last.sent_at <= $4`,
			rc.id, postID, now, now.Add(-NotifyWindow))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errSkip
		}
		return nil
	}
	err = NotifySend(ctx, rc.id, ReplyText(rc.lang, top, rc.postAuthor, count, name, body), notify.Opts{
		Now: now, Key: "social-reply:" + commentID, Link: link, AcceptGuard: guard, ReplyMarkup: openButton(rc.lang, link),
	})
	if errors.Is(err, errSkip) {
		return nil
	}
	return err
}

// ReplyText is the notification (Telegram HTML; the inbox keeps the plain text, a push takes the bold line as its
// title). One reply: who and what; several since the last notification: how many, then the latest.
func ReplyText(lang string, top, postAuthor bool, count int, name, body string) string {
	ru := lang == "ru"
	who := strings.TrimSpace(name)
	if who == "" || who == Deleted {
		who = pick(ru, "Біреу", "Кто-то")
	}
	who = html.EscapeString(who)
	quote := "«" + html.EscapeString(Snippet(body, snippetMax)) + "»"
	if count <= 1 {
		var head string
		switch {
		case top:
			head = pick(ru, who+" постыңызға пікір қалдырды", who+" прокомментировал(а) ваш пост")
		default:
			head = pick(ru, who+" пікіріңізге жауап берді", who+" ответил(а) на ваш комментарий")
		}
		return "<b>" + head + "</b>\n" + quote
	}
	var head string
	if postAuthor {
		head = pick(ru, fmt.Sprintf("Постыңызда %d жаңа жауап", count), fmt.Sprintf("В вашем посте %d %s", count, ruReplies(count)))
	} else {
		head = pick(ru, fmt.Sprintf("Пікіріңізге %d жаңа жауап", count), fmt.Sprintf("На ваш комментарий %d %s", count, ruReplies(count)))
	}
	return "<b>" + head + "</b>\n" + pick(ru, "Соңғысы — ", "Последний — ") + who + ": " + quote
}

// ruReplies: «1 новый ответ», «3 новых ответа», «5 новых ответов».
func ruReplies(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return "новый ответ"
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 10 || n%100 >= 20):
		return "новых ответа"
	}
	return "новых ответов"
}

func pick(ru bool, kk, r string) string {
	if ru {
		return r
	}
	return kk
}

// Snippet is the comment on one line, at most n runes (an ellipsis when cut, at a word boundary when it can).
func Snippet(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)[:n-1]
	cut := string(r)
	if i := strings.LastIndex(cut, " "); i > len(cut)/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:—–-") + "…"
}

// openButton is the bot message's «open» button (Telegram takes only https URL buttons, so none elsewhere).
func openButton(lang, link string) json.RawMessage {
	site := config.SiteURL()
	if !strings.HasPrefix(site, "https://") {
		return nil
	}
	raw, _ := json.Marshal(map[string]any{"inline_keyboard": [][]map[string]string{{{
		"text": pick(lang == "ru", "Ашу", "Открыть"), "url": site + link,
	}}}})
	return raw
}
