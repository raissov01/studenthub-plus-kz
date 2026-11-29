package wabot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestParseGroupCmd(t *testing.T) {
	for in, want := range map[string][2]any{
		"кестені жазып тұр 06-057-25-02": {gtEnable, "06-057-25-02"},
		"пиши расписание 06057 25 02":    {gtEnable, "06-057-25-02"},
		"post timetable 06-057-25-02 kk": {gtEnable, "06-057-25-02 kk"},
		"кестені тоқтат":                 {gtDisable, ""},
		"останови расписание":            {gtDisable, ""},
		"кесте баптауы":                  {gtStatus, ""},
		"еске сал қос":                   {gtRemindOn, ""},
		"еске сал өшір":                  {gtRemindOff, ""},
		"напоминания выкл":               {gtRemindOff, ""},
		"кесте қашан?":                   {gtNone, ""},
		"грантқа қалай өтінім беремін":   {gtNone, ""},
	} {
		c, code := ParseGroupCmd(in)
		if c != want[0].(int) || code != want[1].(string) {
			t.Errorf("ParseGroupCmd(%q) = %d %q", in, c, code)
		}
	}
}

func TestGroupDigestFormat(t *testing.T) {
	t.Setenv("SITE_URL", "https://studenthub.studywithraissov.com")
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, almaty) // a Tuesday
	got := GroupDigest("kk", "06-057-25-02", day, false, []Class{
		{Starts: "08:00", Ends: "08:50", Subject: "Математика", Room: "1-305", Teacher: "Асқаров А."},
		{Starts: "09:00", Ends: "09:50", Subject: "Python (А)", Room: "2-210"},
		{Starts: "10:00", Ends: "10:50", Subject: "Python (Б)", Room: "2-211", Cancelled: true},
	}, true)
	for _, want := range []string{"*06-057-25-02 · Бүгін, 01.12 сейсенбі*", "Кесте өзгерді", "08:00–08:50 Математика · 1-305 · Асқаров А.", "Python (А) · 2-210", "~10:00–10:50 Python (Б) · 2-211~ (болмайды)", "/timetable"} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
	if j := jitter("abc", day); j < 0 || j > 90*time.Second {
		t.Fatalf("jitter %v", j)
	}
}

// ttFixture creates an official group 06-057-25-02 and returns its id.
func ttFixture(t *testing.T) int64 {
	t.Helper()
	testdb.Need(t)
	ctx := context.Background()
	var gid int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var n int
		_ = tx.QueryRow(ctx, `select count(*) from katu_tt_groups where code = '06-057-25-02'`).Scan(&n)
		if n > 0 {
			return tx.QueryRow(ctx, `select group_id from katu_tt_groups where code = '06-057-25-02'`).Scan(&gid)
		}
		if err := tx.QueryRow(ctx, `insert into study_groups(university,name,join_code,source) values ('Сейфуллин университеті','06-057-25-02','KATUWAB2','katu_official') returning id`).Scan(&gid); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into katu_tt_groups(group_id,code,base_code,institute,source_url,content_hash) values ($1,'06-057-25-02','06-057-25-02','IT','https://kazatu.edu.kz/x','h')`, gid)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return gid
}

func TestGroupTimetableFlow(t *testing.T) {
	s := env(t, false) // works with the private features off
	memLimits(t)
	ai := useAI(t)
	gid := ttFixture(t)
	ctx := context.Background()
	g, admin, member := nextChat(true), nextChat(false), nextChat(false)
	say := func(sender string, isAdmin bool, text string) string {
		return joined(Handle(ctx, s, Incoming{Chat: g, Sender: sender, Group: true, Text: text, SenderAdmin: isAdmin}))
	}
	if out := say(member, false, "Сива, кестені жазып тұр 06-057-25-02"); !strings.Contains(out, "әкімші") {
		t.Fatalf("non-admin: %q", out)
	}
	if out := say(admin, true, "Сива, кестені жазып тұр 06-057-25-03"); !strings.Contains(out, "06-057-25-02") {
		t.Fatalf("near code suggestion: %q", out)
	}
	if out := say(admin, true, "Сива, кестені жазып тұр 06-057-25-02"); !strings.Contains(out, "дұрыс па") {
		t.Fatalf("confirm question: %q", out)
	}
	if out := say(member, false, "Сива, иә"); !strings.Contains(out, "әкімші") {
		t.Fatalf("a member confirmed: %q", out)
	}
	if out := say(admin, true, "Сива, иә"); !strings.Contains(out, "07:30") {
		t.Fatalf("confirmed: %q", out)
	}
	if out := say(member, false, "Сива, кесте баптауы"); !strings.Contains(out, "06-057-25-02") {
		t.Fatalf("status: %q", out)
	}
	if out := say(admin, true, "Сива, еске сал қос"); !strings.Contains(out, "10 минут") {
		t.Fatalf("reminders on: %q", out)
	}
	if ai.calls != 0 {
		t.Fatalf("commands went to the model: %d", ai.calls)
	}

	// the outbox: 07:29 nothing; 07:32 the digest once; a holiday / empty day skipped; the cap holds
	classes := []Class{{Starts: "08:00", Ends: "08:50", Subject: "Математика", Room: "1-305"}, {Starts: "09:00", Ends: "09:50", Subject: "Python (А)"}}
	holiday := false
	old, oldDay := Now, GroupDay
	t.Cleanup(func() { Now, GroupDay = old, oldDay })
	calls := 0
	GroupDay = func(_ context.Context, id int64, _ time.Time) ([]Class, bool, error) {
		calls++
		if id != gid {
			t.Fatalf("group %d", id)
		}
		return classes, holiday, nil
	}
	at := func(h, m int, wd int) time.Time { // 2026-11-30 is a Monday
		return time.Date(2026, 11, 30+wd, h, m, 0, 0, almaty)
	}
	box := func(tm time.Time) []OutMsg { Now = func() time.Time { return tm }; return groupOutbox(ctx, s) }
	if got := box(at(7, 29, 1)); len(got) != 0 {
		t.Fatalf("before 07:30: %+v", got)
	}
	got := box(at(7, 32, 1))
	if len(got) != 1 || !strings.Contains(got[0].Text, "Математика") || got[0].Chat != g {
		t.Fatalf("digest: %+v", got)
	}
	if again := box(at(7, 40, 1)); len(again) != 0 {
		t.Fatalf("digest twice: %+v", again)
	}
	// 10 minutes before 08:00: one reminder, once
	if r := box(at(7, 51, 1)); len(r) != 1 || !strings.Contains(r[0].Text, "9 минуттан") {
		t.Fatalf("reminder: %+v", r)
	}
	if r := box(at(7, 53, 1)); len(r) != 0 {
		t.Fatalf("reminder twice: %+v", r)
	}
	// a holiday: nothing, and the day is marked handled
	holiday = true
	if r := box(at(7, 35, 2)); len(r) != 0 {
		t.Fatalf("holiday: %+v", r)
	}
	holiday = false
	classes = nil
	if r := box(at(7, 35, 3)); len(r) != 0 {
		t.Fatalf("empty day: %+v", r)
	}
	// Sunday 20:00 → Monday's classes
	classes = []Class{{Starts: "08:00", Subject: "Физика"}}
	if r := box(at(20, 2, 6)); len(r) != 1 || !strings.Contains(r[0].Text, "Ертең") {
		t.Fatalf("sunday: %+v", r)
	}
	// the daily cap
	t.Setenv("WA_GROUP_PROACTIVE_DAILY", "1")
	_ = gtExec(ctx, `update wa_group_timetable set sent_on = $2::date, sent_count = 1, last_digest = null where group_hash = $1`, s.HashHex("chat", g), at(0, 0, 4).Format("2006-01-02"))
	if r := box(at(7, 35, 4)); len(r) != 0 {
		t.Fatalf("over the cap: %+v", r)
	}
	// paused: nothing at all
	t.Setenv("WA_PAUSED", "true")
	if r := Outbox(ctx, Load()); len(r) != 0 {
		t.Fatalf("paused: %+v", r)
	}
	t.Setenv("WA_PAUSED", "")
	// removed from the group: off
	if err := GroupGone(ctx, s, g); err != nil {
		t.Fatal(err)
	}
	if row, _ := loadGT(ctx, s.HashHex("chat", g)); row != nil {
		t.Fatal("still on after removal")
	}
	// disable by an admin
	say(admin, true, "Сива, кестені жазып тұр 06-057-25-02")
	say(admin, true, "Сива, иә")
	if out := say(member, false, "Сива, кестені тоқтат"); !strings.Contains(out, "әкімші") {
		t.Fatalf("member stop: %q", out)
	}
	if out := say(admin, true, "Сива, кестені тоқтат"); !strings.Contains(out, "тоқтатылды") {
		t.Fatalf("stop: %q", out)
	}
}
