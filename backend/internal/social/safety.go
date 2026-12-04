package social

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

// Safety (docs/SOCIAL.md → «Қауіпсіздік»): report reasons and their urgency, the personal-data filter, the write
// kill switch, the post-first lock order of comment changes, and the moderation receipts (author and reporter).

// ---------- report reasons ----------

// Reasons are the report categories (social_reports.reason) in the order of the report sheet.
var Reasons = []string{"spam", "abuse", "bullying", "personal_data", "self_harm", "scam", "cheating", "wrong", "other"}

// urgent reasons hide a student's item after one counted report and come first in the queue.
var urgent = map[string]bool{"bullying": true, "personal_data": true, "self_harm": true}

// urgentSQL is the urgent reasons as an SQL list.
const urgentSQL = `('bullying', 'personal_data', 'self_harm')`

func isReason(s string) bool {
	for _, r := range Reasons {
		if r == s {
			return true
		}
	}
	return false
}

// reasonLabel names a category in the student's language (kk, ru, en).
func reasonLabel(lang, reason string) string {
	l, ok := reasonLabels[reason]
	if !ok {
		l = reasonLabels["other"]
	}
	switch lang {
	case "ru":
		return l[1]
	case "en":
		return l[2]
	}
	return l[0]
}

var reasonLabels = map[string][3]string{
	"spam":          {"спам не жарнама", "спам или реклама", "spam or advertising"},
	"abuse":         {"қорлау не дөрекілік", "оскорбления или грубость", "insults or abuse"},
	"bullying":      {"біреуді қудалау (буллинг)", "травля конкретного человека (буллинг)", "bullying or harassment"},
	"personal_data": {"жеке дерек (телефон, ЖСН, мекенжай)", "личные данные (телефон, ИИН, адрес)", "personal data (phone, ID number, address)"},
	"self_harm":     {"өзіне зиян келтіру белгісі", "признаки самоповреждения", "signs of self-harm"},
	"scam":          {"алаяқтық не жалған мүмкіндік", "мошенничество или фейковая возможность", "scam or fake opportunity"},
	"cheating":      {"емтихан жауабы, академиялық алаяқтық", "ответы на экзамен, академическое мошенничество", "exam answers, academic cheating"},
	"wrong":         {"қате не ескі ақпарат", "неверная или устаревшая информация", "wrong or outdated information"},
	"other":         {"ереже бұзу", "нарушение правил", "a rule violation"},
}

// ---------- personal data in student text ----------

// rePhone: a Kazakhstan mobile number in the usual spellings (+7 701 234 56 78, 8 (701) 234-56-78, 87012345678,
// 7012345678). reIIN: twelve digits in a row, the shape of an ИИН / БСН.
var (
	rePhone = regexp.MustCompile(`(?:^|\D)(?:\+\s?7|8|7)?[\s\-]?\(?\s?7\d{2}\s?\)?[\s\-]?\d{3}[\s\-]?\d{2}[\s\-]?\d{2}(?:\D|$)`)
	reIIN   = regexp.MustCompile(`(?:^|\D)\d{12}(?:\D|$)`)
)

// PersonalData reports a phone number or an ИИН-like number: the post or comment is held for a moderator
// (status pending, mod_reason personal_data), never rejected.
func PersonalData(text string) bool {
	return rePhone.MatchString(text) || reIIN.MatchString(text)
}

// holdFor is the status, hold reason and category of new student text: the obscenity / threat filters (abuse) and
// the personal-data filter hold it; "" when it passes.
func holdFor(text string) (hold, reason string) {
	switch {
	case PersonalData(text):
		return "filter", "personal_data"
	case Flagged(text):
		return "filter", "abuse"
	}
	return "", ""
}

// ---------- the write kill switch ----------

// WritesOn is SOCIAL_WRITE_ENABLED (default true). Off: students cannot post, comment, react or vote in polls (503);
// reading, reports, appeals, saves, mutes and moderation keep working. /api/config carries it as socialWrite.
func WritesOn() bool { return config.Bool("SOCIAL_WRITE_ENABLED", true) }

// paused answers 503 writes_paused while the kill switch is off; moderators still write (e.g. an explanation).
func paused(fn auth.Handler) auth.Handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		if !WritesOn() && !isMod(u) {
			w.Header().Set("Retry-After", "3600")
			fail(w, r, "writes_paused", http.StatusServiceUnavailable)
			return
		}
		fn(w, r, u)
	}
}

// ---------- lock order ----------

// item is a post or a comment, locked for a change. A comment's post row is locked first, the order every path
// that touches a comment keeps (a reply locks the post, the comment counter trigger locks the post): the reply and
// the deletion of its parent cannot wait on each other.
type item struct {
	target, id, postID string
	owner              *int64
	status, kind       string
	body               string
	removedByAdmin     bool
	removedAt          bool
	holdReason         *string
	modReason          *string
}

func lockItem(ctx context.Context, tx pgx.Tx, target, id string) (item, error) {
	it := item{target: target, id: id}
	if target == "comment" {
		if err := tx.QueryRow(ctx, `select post_id::text from social_comments where id = $1::uuid`, id).Scan(&it.postID); err != nil {
			return it, err
		}
		if _, err := tx.Exec(ctx, `select 1 from social_posts where id = $1::uuid for update`, it.postID); err != nil {
			return it, err
		}
		it.kind = "student"
		err := tx.QueryRow(ctx, `select user_id, status, body, removed_by_admin, removed_at is not null, hold_reason, mod_reason
			from social_comments where id = $1::uuid for update`, id).
			Scan(&it.owner, &it.status, &it.body, &it.removedByAdmin, &it.removedAt, &it.holdReason, &it.modReason)
		return it, err
	}
	it.postID = id
	err := tx.QueryRow(ctx, `select user_id, status, kind, body, removed_by_admin, removed_at is not null, hold_reason, mod_reason
		from social_posts where id = $1::uuid for update`, id).
		Scan(&it.owner, &it.status, &it.kind, &it.body, &it.removedByAdmin, &it.removedAt, &it.holdReason, &it.modReason)
	return it, err
}

func (it item) ownedBy(id int64) bool { return it.owner != nil && *it.owner == id }

// link is where a receipt sends the author: the post, scrolled to the comment.
func (it item) link() string {
	if it.target == "comment" {
		return "/feed?id=" + it.postID + "#c-" + it.id
	}
	return "/feed?id=" + it.postID
}

// ---------- receipts (notify category «moderation») ----------

var (
	// ModerationSend delivers one moderation receipt through the shared dispatcher. Tests replace it.
	ModerationSend = func(ctx context.Context, userID int64, text string, opts notify.Opts) error {
		_, err := notify.Send(ctx, userID, notify.CatModeration, text, opts)
		return err
	}
)

// receipt is one message to send after the transaction committed.
type receipt struct {
	user int64
	key  string
	link string
	text func(lang string) string
}

// sendReceipts delivers the receipts in the background (NotifyAsync); a failure is only logged.
func sendReceipts(ctx context.Context, list []receipt) {
	if len(list) == 0 || !features.Enabled(Feature) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	NotifyAsync(func() {
		for _, rc := range list {
			var lang string
			if err := db.QueryRow(ctx, `select coalesce(lang, 'kk') from users where id = $1 and deleted_at is null`, rc.user).Scan(&lang); err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					log.Printf("social: receipt %s: %v", rc.key, err)
				}
				continue
			}
			err := ModerationSend(ctx, rc.user, rc.text(lang), notify.Opts{Key: rc.key, Link: rc.link, ReplyMarkup: openButton(lang, rc.link)})
			if err != nil {
				log.Printf("social: receipt %s to %d: %v", rc.key, rc.user, err)
			}
		}
	})
}

func tr3(lang, kk, ru, en string) string {
	switch lang {
	case "ru":
		return ru
	case "en":
		return en
	}
	return kk
}

// authorReceipt: the author's item was hidden by reports (hidden) or removed by a moderator.
func authorReceipt(it item, hidden bool, reason, key string) receipt {
	return receipt{user: *it.owner, key: key, link: it.link(), text: func(lang string) string {
		what := tr3(lang, "Жазбаңыз", "Ваша запись", "Your post")
		if it.target == "comment" {
			what = tr3(lang, "Пікіріңіз", "Ваш комментарий", "Your comment")
		}
		why := html.EscapeString(reasonLabel(lang, reason))
		if hidden {
			return "<b>" + what + tr3(lang, " уақытша жасырылды", " временно скрыт(а)", " is hidden for now") + "</b>\n" +
				tr3(lang, "Себебі: "+why+". Модератор қарайды. Қате деп ойласаңыз, қайта қарауды сұраңыз.",
					"Причина: "+why+". Модератор проверит. Если считаете это ошибкой, попросите пересмотреть.",
					"Reason: "+why+". A moderator will review it. If you think this is a mistake, ask for a review.")
		}
		return "<b>" + what + tr3(lang, " модератор шешімімен өшірілді", " удален(а) модератором", " was removed by a moderator") + "</b>\n" +
			tr3(lang, "Себебі: "+why+". Келіспесеңіз, бір рет қайта қарауды сұрай аласыз.",
				"Причина: "+why+". Если не согласны, можно один раз попросить пересмотреть.",
				"Reason: "+why+". If you disagree, you can ask for one review.")
	}}
}

// reportReceipt: the reporter's report was accepted (outcome "") or decided (removed / published).
func reportReceipt(reporter int64, it item, outcome, key string) receipt {
	rc := receipt{user: reporter, key: key}
	if outcome == StatusPublished {
		rc.link = it.link()
	}
	rc.text = func(lang string) string {
		switch outcome {
		case StatusRemoved:
			return "<b>" + tr3(lang, "Шағымыңыз қаралды", "Ваша жалоба рассмотрена", "Your report was reviewed") + "</b>\n" +
				tr3(lang, "Жазба ережені бұзғаны үшін өшірілді. Рақмет!", "Запись удалена за нарушение правил. Спасибо!", "The item was removed for breaking the rules. Thank you!")
		case StatusPublished:
			return "<b>" + tr3(lang, "Шағымыңыз қаралды", "Ваша жалоба рассмотрена", "Your report was reviewed") + "</b>\n" +
				tr3(lang, "Модератор жазбаны ереже бұзбайды деп тапты.", "Модератор не нашёл нарушения правил.", "A moderator found that the item does not break the rules.")
		}
		return "<b>" + tr3(lang, "Шағымыңыз қабылданды", "Ваша жалоба принята", "Your report was received") + "</b>\n" +
			tr3(lang, "Модератор қарап шыққан соң нәтижесін хабарлаймыз.", "Сообщим результат, когда модератор проверит.", "We will tell you the outcome once a moderator reviews it.")
	}
	return rc
}

// appealReceipt: the admin decided the author's appeal; note is the admin's optional explanation to the author.
func appealReceipt(it item, reversed bool, reason, note string, appealID int64) receipt {
	return receipt{user: *it.owner, key: fmt.Sprintf("social-appeal:%d", appealID), link: it.link(), text: func(lang string) string {
		extra := ""
		if note != "" {
			extra = "\n" + tr3(lang, "Әкімшінің түсіндірмесі: ", "Комментарий администратора: ", "The admin's note: ") + html.EscapeString(note)
		}
		if reversed {
			return "<b>" + tr3(lang, "Қайта қарау: жазбаңыз қайтарылды", "Пересмотр: ваша запись восстановлена", "Review: your post is restored") + "</b>\n" +
				tr3(lang, "Әкімші шешімді өзгертті. Рақмет, күттіңіз.", "Администратор изменил решение. Спасибо за ожидание.", "An admin changed the decision. Thanks for waiting.") + extra
		}
		why := html.EscapeString(reasonLabel(lang, reason))
		return "<b>" + tr3(lang, "Қайта қарау: шешім өзгеріссіз", "Пересмотр: решение оставлено", "Review: the decision stands") + "</b>\n" +
			tr3(lang, "Себебі: "+why+". Бұл шешім түпкілікті.", "Причина: "+why+". Это решение окончательное.", "Reason: "+why+". This decision is final.") + extra
	}}
}

// ---------- the author's view of a held or removed item ----------

// Moderation is what the author (and a moderator) sees on an item that is not published: why, and the appeal.
type Moderation struct {
	Hold      *string `json:"hold"`   // filter | reports | trust | null (removed)
	Reason    *string `json:"reason"` // a report category, or null (a trust hold)
	Appeal    string  `json:"appeal"` // none | open | upheld | reversed
	CanAppeal bool    `json:"can_appeal"`
}

// moderationOf builds it from the item's columns; nil for a published item.
func moderationOf(status string, hold, reason, appeal *string, removedByMod bool) *Moderation {
	if status == StatusPublished || (status == StatusRemoved && !removedByMod) {
		return nil
	}
	m := &Moderation{Hold: hold, Reason: reason, Appeal: "none"}
	if status == StatusRemoved {
		m.Hold = nil
	}
	if appeal != nil {
		m.Appeal = *appeal
	}
	m.CanAppeal = m.Appeal == "none" && (status == StatusRemoved || (hold != nil && *hold == "reports"))
	return m
}

// moderationColumns: the hold, the category and the author's appeal of a not-published row of alias a (social_posts
// p / social_comments c); col is the appeals column (post_id / comment_id).
func moderationColumns(a, col string) string {
	return a + `.hold_reason, ` + a + `.mod_reason, ` + a + `.removed_at is not null,
	case when ` + a + `.status <> 'published' then (select x.status from social_appeals x where x.` + col + ` = ` + a + `.id and x.user_id = ` + a + `.user_id) end`
}

// msgsSafety are the error texts of this file (merged into msgs).
var msgsSafety = map[string]httpx.Msg{
	"writes_paused": {KK: "Ағынға жазу уақытша тоқтатылды. Оқуға болады — сәлден соң қайта келіңіз.",
		RU: "Публикация в ленте временно приостановлена. Читать можно — загляните чуть позже."},
	"own_submission": {KK: "Өз жазбаңыз туралы шешімді басқа модератор қабылдайды.", RU: "Решение о вашей собственной записи принимает другой модератор."},
	"admin_decision": {KK: "Бұл жазбаны әкімші өшірген, оны тек әкімші қайтара алады.", RU: "Эту запись удалил администратор, вернуть её может только администратор."},
	"appeal_exists":  {KK: "Бұл шешімге қайта қарау сұралып қойған.", RU: "Пересмотр этого решения уже запрошен."},
	"not_appealable": {KK: "Бұл жазба бойынша қайта қарау сұралмайды.", RU: "Для этой записи пересмотр недоступен."},
	"bad_note":       {KK: "Түсіндірме 500 таңбадан аспасын.", RU: "Пояснение не длиннее 500 символов."},
}

func init() {
	for k, v := range msgsSafety {
		msgs[k] = v
	}
}
