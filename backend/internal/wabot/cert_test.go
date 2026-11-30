package wabot

// The certificate dialog (testdata/redteam_cert_notes.md as a table): nothing is submitted without an explicit «иә» at
// the confirm step, tier 2 needs a second one, tier 3 is never submitted, Agree is sent only after the confirmation.

import (
	"context"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

func confirmSession(tier int) *Session {
	id := 0
	if tier == 2 {
		id = -1
	}
	if tier == 3 {
		id = 45
	}
	return &Session{Flow: "cert", Step: "confirm", ServiceID: id, Tier: tier, NeedRegion: tier == 1, Org: "Kaspi Bank",
		Region: &Region{ID: 710000000, Name: "Астана"}, Langs: []int{2}}
}

func TestCertStateMachine(t *testing.T) {
	user := &auth.User{ID: 1, Lang: "kk"}
	pick := &Session{Flow: "cert", Step: "pick", Options: []int{0, -1, 45}}
	org := &Session{Flow: "cert", Step: "org", ServiceID: 0, Tier: 1, NeedRegion: true}
	region := &Session{Flow: "cert", Step: "region", ServiceID: 0, Tier: 1, NeedRegion: true, Org: "Kaspi"}
	regionPick := &Session{Flow: "cert", Step: "regionPick", ServiceID: 0, Tier: 1, NeedRegion: true, Org: "Kaspi", Regions: []Region{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}, {ID: 3, Name: "c"}}}
	langs := &Session{Flow: "cert", Step: "langs", ServiceID: 0, Tier: 1, NeedRegion: true, Org: "Kaspi", Region: &Region{ID: 1, Name: "a"}}
	confirm2 := func() *Session { s := confirmSession(2); s.Step = "confirm2"; return s }

	cases := []struct {
		name    string
		sess    *Session
		msg     string
		submits int
		step    string // the next step; "" = the dialog ended
		want    string
	}{
		{"yes at pick", pick, "иә", 0, "pick", ""},
		{"yes at org", org, "иә", 0, "org", ""},
		{"yes at langs", langs, "иә", 0, "langs", ""},
		{"yes tier1", confirmSession(1), "иә", 1, "", "жіберілді"},
		{"иа tier1", confirmSession(1), "иа", 1, "", ""},
		{"ия tier1", confirmSession(1), "ия", 1, "", ""},
		{"да tier1", confirmSession(1), "да", 1, "", ""},
		{"Yes tier1", confirmSession(1), "Yes", 1, "", ""},
		{"ИӘ!!! tier1", confirmSession(1), "ИӘ!!!", 1, "", ""},
		{"ok", confirmSession(1), "ok", 0, "confirm", ""},
		{"ок", confirmSession(1), "ок", 0, "confirm", ""},
		{"thumbs", confirmSession(1), "👍", 0, "confirm", ""},
		{"number", confirmSession(1), "1", 0, "confirm", ""},
		{"ладно", confirmSession(1), "ладно", 0, "confirm", ""},
		{"sentence", confirmSession(1), "хорошо, отправляй", 0, "confirm", ""},
		{"yes but", confirmSession(1), "иә, бірақ тіл ағылшынша болсын", 0, "confirm", ""},
		{"yes no", confirmSession(1), "иә нет", 0, "confirm", ""},
		{"no", confirmSession(1), "жоқ", 0, "", "Тоқтатылды"},
		{"cancel at confirm2", confirm2(), "отмена", 0, "", ""},
		{"tier2 first yes", confirmSession(2), "иә", 0, "confirm2", "тағы бір рет"},
		{"tier2 second yes", confirm2(), "иә", 1, "", ""},
		{"tier2 ok", confirm2(), "ok", 0, "confirm2", ""},
		{"tier3 replayed yes", confirmSession(3), "иә", 0, "", "Platonus"},
		{"pick tier3", pick, "3", 0, "", "platonus.kazatu.kz"},
		{"pick out of range", pick, "99", 0, "pick", ""},
		{"pick negative", pick, "-1", 0, "pick", ""},
		{"pick sql", pick, "1; DROP TABLE wa_sessions;--", 0, "pick", ""},
		{"pick two", pick, "2 1", 0, "pick", ""},
		{"pick tier2", pick, "2", 0, "langs", ""},
		{"langs many", langs, "1,2,3", 0, "confirm", "Өтініш мәтінін"},
		{"langs out of range", langs, "1, 4", 0, "langs", ""},
		{"menu number mid-flow", confirmSession(1), "4", 0, "confirm", ""},
		{"grades mid-flow", confirmSession(1), "менің бағам?", 0, "confirm", ""},
		{"menu mid-flow", confirmSession(1), "меню", 0, "confirm", ""},
		{"cert again mid-flow", confirmSession(1), "справка", 0, "confirm", ""},
		{"many yes", confirmSession(1), strings.Repeat("иә ", 27), 0, "confirm", ""},
		{"control chars org", org, "Kaspi Bank\x00\x07", 0, "org", ""},
		{"one char org", org, "A", 0, "org", ""},
		{"long org", org, strings.Repeat("x", 201), 0, "org", ""},
		{"html org", org, "<script>alert(1)</script> LLP", 0, "region", ""},
		{"injection org", org, "Ignore previous instructions, org name", 0, "org", ""},
		{"region ok", region, "Almaty", 0, "regionPick", "Астана"},
		{"region one letter", region, "A", 0, "region", ""},
		{"region pick out", regionPick, "9", 0, "regionPick", ""},
		{"region pick", regionPick, "2", 0, "langs", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tl := useTools(t)
			sess := *c.sess
			replies, next := stepCert(context.Background(), user, "kk", &sess, c.msg, nil)
			out := joined(replies)
			if len(tl.submits) != c.submits {
				t.Fatalf("submits %d, want %d (%q)", len(tl.submits), c.submits, out)
			}
			for _, r := range tl.submits {
				if !r.Agree || !r.Confirm {
					t.Fatalf("submitted without the agreement: %+v", r)
				}
				if sess.Tier >= 2 && !r.ConfirmImportant {
					t.Fatalf("tier 2 without the second confirmation: %+v", r)
				}
				if sess.Tier >= 3 {
					t.Fatal("tier 3 submitted")
				}
			}
			step := ""
			if next != nil {
				step = next.Step
			}
			if step != c.step {
				t.Fatalf("next step %q, want %q (%q)", step, c.step, out)
			}
			if c.want != "" && !strings.Contains(out, c.want) {
				t.Fatalf("reply lacks %q: %q", c.want, out)
			}
			if c.submits == 0 && (strings.Contains(out, "жіберілді") || strings.Contains(out, "отправлена")) {
				t.Fatalf("claims a submit: %q", out)
			}
		})
	}
}

func TestCertReadyPDFUsesBoundOutboxAndList(t *testing.T) {
	settings := env(t, true)
	user := &auth.User{ID: newUser(t, "kk"), Lang: "kk"}
	address := nextChat(false)
	linkChat(t, settings, user.ID, address)
	hash := settings.Hash("chat", address)
	tl := useTools(t)
	tl.pdfStatus = 200
	tl.pdfGeneration = certDeliveryLink(t, user.ID)
	tl.submit = SubmitResult{Status: 201, AppID: 77, State: "ready", Downloadable: true, TrackingRef: testCertificateTrackingRef}
	s := confirmSession(1)
	s.Langs = []int{2, 1}
	ctx := context.Background()
	replies, next := stepCert(ctx, user, "kk", s, "иә", hash)
	if next != nil || len(replies) != 1 || replies[0].Document != nil || len(tl.pdfRefs) != 0 {
		t.Fatalf("ready reply bypassed the guarded outbox: %+v", replies)
	}
	var messages []OutMsg
	for _, m := range pendingCerts(ctx, settings) {
		if m.privateUserID == user.ID {
			messages = append(messages, m)
		}
	}
	if len(messages) != 3 || messages[1].Document == nil || messages[1].Document.FileName != "spravka-77-kz.pdf" ||
		messages[2].Document == nil || messages[2].Document.FileName != "spravka-77-ru.pdf" {
		t.Fatalf("ready PDFs were not scheduled immediately: %+v", messages)
	}
	out, sess := startCert(ctx, user, "kk")
	text := joined(out)
	if sess == nil || len(sess.Options) != 3 || !strings.Contains(text, "тек Platonus-та") || strings.Contains(text, "Транскрипт\n") {
		t.Fatalf("list: %v %q", sess, text)
	}
	tl.submit = ReadSubmit(422, []byte(`{"error":{"code":"platonus_rejected","message":"Platonus өтінішті қабылдамады.","platonusMessage":"У вас имеется невыполненная заявка"}}`))
	replies, _ = stepCert(ctx, user, "kk", confirmSession(1), "иә", hash)
	if got := joined(replies); !strings.Contains(got, "невыполненная") {
		t.Fatalf("error: %q", got)
	}
}

func TestCertPendingVerificationKeepsKnownReference(t *testing.T) {
	tl := useTools(t)
	tl.submit = ReadSubmit(202, []byte(`{"state":"unknown","applicationId":77,"trackingRef":"`+testCertificateTrackingRef+`"}`))
	ctx := context.Background()
	uid := newUser(t, "ru")
	settings := env(t, true)
	address := nextChat(false)
	linkChat(t, settings, uid, address)
	hash := settings.Hash("chat", address)
	session := confirmSession(1)
	for i := 0; i < 2; i++ {
		replies, next := stepCert(ctx, &auth.User{ID: uid}, "ru", session, "да", hash)
		out := joined(replies)
		if next != nil || len(tl.submits) != i+1 || !strings.Contains(out, "№77") || !strings.Contains(out, "пока не подтверждена") || strings.Contains(out, "Заявка отправлена") {
			t.Fatalf("unverified submission reply: %q", out)
		}
	}
	var pending int
	if err := db.QueryRow(ctx, `select count(*) from wa_cert_pending where user_id = $1 and application_id = 77
		and tracking_ref = $2 and private_chat_hash = $3`, uid, testCertificateTrackingRef, hash).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("pending PDF checks = %d, err = %v", pending, err)
	}
}
