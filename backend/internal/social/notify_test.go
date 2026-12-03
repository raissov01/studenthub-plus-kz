package social

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/community"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

// sentNote is one notification the real dispatcher accepted (the inbox row is the proof it went through notify).
type sentNote struct {
	user int64
	text string
	link string
}

var (
	notesMu sync.Mutex
	notes   []sentNote
)

func init() {
	// synchronous, and recorded on the way to the real dispatcher (no BOT_TOKEN in these tests: the inbox row and a
	// deferred outbox row are written, nothing leaves the process)
	NotifyAsync = func(fn func()) { fn() }
	real := NotifySend
	NotifySend = func(ctx context.Context, userID int64, text string, opts notify.Opts) error {
		err := real(ctx, userID, text, opts)
		if err == nil {
			notesMu.Lock()
			notes = append(notes, sentNote{userID, text, opts.Link})
			notesMu.Unlock()
		}
		return err
	}
}

func notesFor(uid int64) []sentNote {
	notesMu.Lock()
	defer notesMu.Unlock()
	var out []sentNote
	for _, n := range notes {
		if n.user == uid {
			out = append(out, n)
		}
	}
	return out
}

// optOut switches the student's social replies off in the settings.
func optOut(t *testing.T, uid int64) {
	t.Helper()
	err := db.Tx(ctx(), func(tx pgx.Tx) error {
		p, err := notify.LoadPrefs(ctx(), tx, uid)
		if err != nil {
			return err
		}
		p.On[notify.CatSocial] = false
		return notify.SavePrefs(ctx(), tx, uid, p)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func inbox(t *testing.T, uid int64) int {
	t.Helper()
	return scalar[int](t, `select count(*) from notifications where user_id = $1 and category = 'social'`, uid)
}

func comment(t *testing.T, uid int64, postID, parent, body string) M {
	t.Helper()
	in := M{"body": body}
	if parent != "" {
		in["parent_id"] = parent
	}
	return want(t, do(t, "POST", "/api/social/posts/"+postID+"/comments", uid, in), 201).json(t)["comment"].(M)
}

func TestReplyNotifyOptOutIsSilent(t *testing.T) {
	a, b := newUser(t, "student"), newUser(t, "student")
	optOut(t, a)
	p := post(t, a, "qa", "Жауап хабарламасы өшік кезде ештеңе жоқ")
	c := comment(t, b, p, "", "постқа пікір")
	comment(t, b, p, c["id"].(string), "өз пікіріме жауап")
	mine := comment(t, a, p, "", "автордың пікірі")
	comment(t, b, p, mine["id"].(string), "автордың пікіріне жауап")
	if n := inbox(t, a); n != 0 {
		t.Fatalf("category off: %d inbox rows", n)
	}
	if n := scalar[int](t, `select count(*) from notify_outbox where user_id = $1 and category = 'social'`, a); n != 0 {
		t.Fatalf("category off: %d outbox rows", n)
	}
	if n := scalar[int](t, `select count(*) from social_notify_last where user_id = $1`, a); n != 0 {
		t.Fatalf("category off: throttle row %d", n)
	}
	if n := scalar[int](t, `select count(*) from social_comments where post_id = $1::uuid and notified_at is null`, p); n != 0 {
		t.Fatalf("comments left unhandled: %d", n)
	}
}

func TestReplyNotifyTriggers(t *testing.T) {
	a, b := newUser(t, "student"), newUser(t, "student")

	// a top-level comment on my post -> me
	p1 := post(t, a, "qa", "Менің постым, пікір күтемін")
	c1 := comment(t, b, p1, "", "Жақсы сұрақ <b>екен</b>")
	got := notesFor(a)
	if len(got) != 1 || inbox(t, a) != 1 {
		t.Fatalf("top-level: %v", got)
	}
	if got[0].link != "/feed?id="+p1+"#c-"+c1["id"].(string) {
		t.Fatalf("link: %s", got[0].link)
	}
	name := community.ShortName(scalar[string](t, `select name from users where id = $1`, b))
	if !strings.Contains(got[0].text, "<b>"+name+" постыңызға пікір қалдырды</b>") || !strings.Contains(got[0].text, "«Жақсы сұрақ &lt;b&gt;екен&lt;/b&gt;»") {
		t.Fatalf("text: %q", got[0].text)
	}
	if l := scalar[string](t, `select link from notifications where user_id = $1 and category = 'social'`, a); l != got[0].link {
		t.Fatalf("inbox link: %s", l)
	}

	// never myself: my own comment on my own post, my reply to my own comment
	own := comment(t, a, p1, "", "өз постыма пікір")
	comment(t, a, p1, own["id"].(string), "өз пікіріме жауап")
	if n := len(notesFor(a)); n != 1 {
		t.Fatalf("self: %d", n)
	}

	// a reply to my comment (on someone else's post) -> me; the post's author is not told about a reply
	p2 := post(t, b, "qa", "Басқа студенттің посты")
	mine := comment(t, a, p2, "", "менің пікірім")
	if n := len(notesFor(b)); n != 1 {
		t.Fatalf("b, top-level on own post: %d", n)
	}
	comment(t, b, p2, mine["id"].(string), "саған жауап")
	got = notesFor(a)
	if len(got) != 2 || !strings.Contains(got[1].text, "пікіріңізге жауап берді") {
		t.Fatalf("reply: %v", got)
	}
	if n := len(notesFor(b)); n != 1 {
		t.Fatalf("b notified about a reply in the own thread: %d", n)
	}

	// the parent's author is also the post's author: one notification for the comment
	p3 := post(t, a, "qa", "Үшінші пост, бір адамға бір хабар")
	root := comment(t, a, p3, "", "автордың түбір пікірі")
	r := comment(t, b, p3, root["id"].(string), "автордың өзіне жауап")
	if n := scalar[int](t, `select count(*) from notifications where user_id = $1 and link like '%' || $2`, a, r["id"].(string)); n != 1 {
		t.Fatalf("same person: %d", n)
	}

	// Russian
	exec(t, `update users set lang = 'ru' where id = $1`, a)
	p4 := post(t, a, "qa", "Пост на русском для проверки")
	comment(t, b, p4, "", "ответ")
	got = notesFor(a)
	if last := got[len(got)-1]; !strings.Contains(last.text, "прокомментировал(а) ваш пост") {
		t.Fatalf("ru: %q", last.text)
	}
}

func TestReplyNotifyAfterModeration(t *testing.T) {
	a, b, admin := newUser(t, "student"), newUser(t, "student"), newUser(t, "admin")
	p := post(t, a, "general", "Модерациядан кейін хабарлама")
	held := comment(t, b, p, "", "Мынау деканат нағыз пиздец болды ғой")
	if held["status"] != "pending" || len(notesFor(a)) != 0 {
		t.Fatalf("held comment notified: %v %v", held["status"], notesFor(a))
	}
	removed := comment(t, b, p, "", "this teacher is a fucking idiot honestly")
	want(t, do(t, "POST", "/api/admin/social/comment/"+removed["id"].(string)+"/decision", admin, M{"action": "remove"}), 200)
	if n := len(notesFor(a)); n != 0 {
		t.Fatalf("removed comment notified: %d", n)
	}
	want(t, do(t, "POST", "/api/admin/social/comment/"+held["id"].(string)+"/decision", admin, M{"action": "publish"}), 200)
	if n := len(notesFor(a)); n != 1 {
		t.Fatalf("published by a moderator: %d", n)
	}
	// held again by reports and published again: still one notification
	exec(t, `update social_comments set status = 'pending', hold_reason = 'reports' where id = $1::uuid`, held["id"])
	want(t, do(t, "POST", "/api/admin/social/comment/"+held["id"].(string)+"/decision", admin, M{"action": "publish"}), 200)
	if n := len(notesFor(a)); n != 1 {
		t.Fatalf("published twice: %d", n)
	}
}

func TestReplyNotifyThrottle(t *testing.T) {
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	t.Cleanup(func() { notifyNow = time.Now })
	p := post(t, a, "qa", "Көп жауап келетін пост")
	other := post(t, a, "qa", "Бөлек пост, бөлек терезе")
	comment(t, b, p, "", "бірінші")
	comment(t, b, p, "", "екінші")
	comment(t, c, p, "", "үшінші")
	if n := len(notesFor(a)); n != 1 || inbox(t, a) != 1 {
		t.Fatalf("within the hour: %d", n)
	}
	// another post has its own window
	comment(t, b, other, "", "басқа постқа")
	if n := len(notesFor(a)); n != 2 {
		t.Fatalf("other post: %d", n)
	}
	// an hour later the next reply says how many arrived since the last notification
	notifyNow = func() time.Time { return time.Now().Add(NotifyWindow + time.Minute) }
	comment(t, c, p, "", "төртінші, соңғы")
	got := notesFor(a)
	if len(got) != 3 {
		t.Fatalf("after the window: %d", len(got))
	}
	name := community.ShortName(scalar[string](t, `select name from users where id = $1`, c))
	if txt := got[2].text; !strings.Contains(txt, "<b>Постыңызда 3 жаңа жауап</b>") || !strings.Contains(txt, "Соңғысы — "+name+": «төртінші, соңғы»") {
		t.Fatalf("aggregated: %q", txt)
	}
}

func TestReplyNotifyMutedReplierIsSilent(t *testing.T) {
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	t.Cleanup(func() { notifyNow = time.Now })
	p := post(t, a, "qa", "Жасырылған студенттің жауабы хабарланбайды")
	first := comment(t, b, p, "", "жасырылғанға дейінгі пікір")
	if n := len(notesFor(a)); n != 1 {
		t.Fatalf("before the mute: %d", n)
	}
	// a hides b by the comment; the window is cleared so only the mute can keep the next ones quiet
	want(t, do(t, "POST", "/api/social/mutes", a, M{"comment_id": first["id"]}), 201)
	exec(t, `delete from social_notify_last where user_id = $1`, a)
	comment(t, b, p, "", "жасырылған студенттің пікірі")
	mine := comment(t, a, p, "", "автордың пікірі")
	comment(t, b, p, mine["id"].(string), "жасырылған студенттің жауабы")
	if n := len(notesFor(a)); n != 1 || inbox(t, a) != 1 {
		t.Fatalf("muted replier notified: %d notes, %d inbox", n, inbox(t, a))
	}
	if n := scalar[int](t, `select count(*) from social_notify_last where user_id = $1`, a); n != 0 {
		t.Fatalf("muted replier claimed the window: %d", n)
	}
	// someone else still gets through, and the aggregated count leaves the muted student's replies out
	comment(t, c, p, mine["id"].(string), "басқа студенттің жауабы")
	got := notesFor(a)
	if len(got) != 2 || !strings.Contains(got[1].text, "пікіріңізге жауап берді") {
		t.Fatalf("other replier: %v", got)
	}
	notifyNow = func() time.Time { return time.Now().Add(NotifyWindow + time.Minute) }
	comment(t, b, p, "", "тағы жасырылған пікір")
	comment(t, c, p, "", "басқа студенттің екінші пікірі")
	got = notesFor(a)
	// since the last notification: the muted «тағы…» and c's comment; only c's counts (one reply, not «2 жаңа жауап»)
	if len(got) != 3 || !strings.Contains(got[2].text, "постыңызға пікір қалдырды") {
		t.Fatalf("aggregated count with a muted replier: %v", got)
	}
	// b is not muted the other way round: a's reply to b reaches b
	comment(t, a, p, first["id"].(string), "жасырған студенттің жауабы")
	if n := len(notesFor(b)); n != 1 {
		t.Fatalf("the muter's reply to the muted student: %d", n)
	}
}

func TestReplyNotifyFollowsTheFeedSwitch(t *testing.T) {
	a, b := newUser(t, "student"), newUser(t, "student")
	p := post(t, a, "qa", "Лента өшкенде хабар жоқ")
	c := comment(t, b, p, "", "пікір")
	exec(t, `update social_comments set notified_at = null where id = $1::uuid`, c["id"])
	exec(t, `delete from social_notify_last where user_id = $1`, a)
	before := len(notesFor(a))
	t.Setenv("FEATURE_SOCIAL_FEED", "false")
	afterPublish(ctx(), c["id"].(string))
	if n := len(notesFor(a)); n != before {
		t.Fatalf("switch off: %d -> %d", before, n)
	}
}

func TestReplyText(t *testing.T) {
	long := strings.Repeat("сөз ", 60)
	txt := ReplyText("kk", false, false, 1, "", "<script>"+long)
	if !strings.HasPrefix(txt, "<b>Біреу пікіріңізге жауап берді</b>\n«&lt;script&gt;") || strings.Contains(txt, "<script>") {
		t.Fatalf("anonymous + escape: %q", txt)
	}
	if s := Snippet("<script>"+long, snippetMax); utf8.RuneCountInString(s) > snippetMax || !strings.HasSuffix(s, "…") {
		t.Fatalf("snippet %d: %q", utf8.RuneCountInString(s), s)
	}
	if s := Snippet("  қысқа\n\nмәтін ", snippetMax); s != "қысқа мәтін" {
		t.Fatalf("short: %q", s)
	}
	if got := ReplyText("ru", false, false, 1, Deleted, "x"); !strings.HasPrefix(got, "<b>Кто-то ответил(а) на ваш комментарий</b>") {
		t.Fatalf("ru anonymous: %q", got)
	}
	for n, w := range map[int]string{2: "2 новых ответа", 5: "5 новых ответов", 21: "21 новый ответ", 12: "12 новых ответов"} {
		if got := ReplyText("ru", true, true, n, "А", "x"); !strings.Contains(got, "В вашем посте "+w) {
			t.Errorf("%d: %q", n, got)
		}
	}
	if got := ReplyText("kk", false, false, 4, "Ә<", "x"); !strings.Contains(got, "<b>Пікіріңізге 4 жаңа жауап</b>\nСоңғысы — Ә&lt;: «x»") {
		t.Fatalf("kk aggregated on a comment: %q", got)
	}
}
