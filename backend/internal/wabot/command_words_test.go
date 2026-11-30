package wabot

import (
	"context"
	"strings"
	"testing"
)

func TestMixedTimetableCommandsAndTypos(t *testing.T) {
	for _, q := range []string{"расписание кос 07-455-25-02", "расписание қос 07-455-25-02", "распсание кос 07-455-25-02", "расписнаие қос 07-455-25-02", "кесте косшы 07-455-25-02", "enable shedule 07-455-25-02", "включи расписание 07-455-25-02"} {
		cmd, code := ParseGroupCmd(q)
		if cmd != gtEnable || code != "07-455-25-02" {
			t.Errorf("%q => %d %q", q, cmd, code)
		}
	}
	for _, q := range []string{"расписание қосу қалай?", "кестені қалай қосам?", "как добавить расписание 07-455-25-02?", "how to enable schedule 07-455-25-02"} {
		cmd, _ := ParseGroupCmd(q)
		if cmd != gtHelp {
			t.Errorf("how-to executed: %q cmd=%d", q, cmd)
		}
	}
	for _, q := range []string{"кесте қашан?", "07-455-25-02 расписание на сегодня", "03-077-25-02 кестесі қандай?"} {
		cmd, _ := ParseGroupCmd(q)
		if cmd != gtNone {
			t.Errorf("ordinary timetable question executed: %q cmd=%d", q, cmd)
		}
	}
	for _, q := range []string{"выключи расписание", "расписание выключи", "stop shedule"} {
		cmd, _ := ParseGroupCmd(q)
		if cmd != gtDisable {
			t.Errorf("stop misread as enable: %q cmd=%d", q, cmd)
		}
	}
	if cmd, _ := ParseGroupCmd("не включи расписание 07-455-25-02"); cmd == gtEnable {
		t.Fatal("negated command enabled timetable")
	}
}

func TestHowToDoesNotEnableAndTypoStillNeedsAdminAndConfirmation(t *testing.T) {
	s := env(t, false)
	memLimits(t)
	useAI(t)
	ttFixture(t)
	ctx := context.Background()
	group, member, admin := nextChat(true), nextChat(false), nextChat(false)
	say := func(sender string, isAdmin bool, q string) string {
		return joined(Handle(ctx, s, Incoming{Chat: group, Sender: sender, Group: true, SenderAdmin: isAdmin, Text: q}))
	}
	if out := say(admin, true, "Сива, расписание қосу қалай?"); !strings.Contains(out, "әкімшісі") {
		t.Fatalf("how-to missing: %q", out)
	}
	if row, err := loadGT(ctx, s.HashHex("chat", group)); err != nil || row != nil {
		t.Fatal("how-to changed timetable settings")
	}
	if out := say(member, false, "Сива, распсание кос 06-057-25-02"); !strings.Contains(out, "әкімші") {
		t.Fatalf("non-admin not rejected: %q", out)
	}
	if out := say(admin, true, "Сива, распсание кос 06-057-25-02"); !strings.Contains(out, "дұрыс па") {
		t.Fatalf("typo command missed: %q", out)
	}
	row, err := loadGT(ctx, s.HashHex("chat", group))
	if err != nil || row == nil || row.status != "pending" || row.code != "06-057-25-02" {
		t.Fatal("unconfirmed code changed/activated")
	}
}
