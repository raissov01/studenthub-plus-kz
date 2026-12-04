package wabot

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// weekFixture: the official classes of 06-057-25-02 by weekday (Monday = 1 … Saturday = 6), shaped like the real
// import (one-hour slots, bare room numbers, subgroup tags).
func weekFixture() map[time.Weekday][]Class {
	return map[time.Weekday][]Class{
		time.Monday: {
			{Starts: "10:00", Ends: "10:50", Subject: "Деректерді талдаудың статистикалық әдістері", Kind: "lecture", Teacher: "Нурпейсова А.А."},
			{Starts: "14:00", Ends: "15:50", Subject: "Бағдарламалық жүйелердің сәулетін жобалау (А)", Kind: "lab", Room: "2504", Teacher: "Таныкпаева Б.Е."},
			{Starts: "16:00", Ends: "16:50", Subject: "Имитациялық моделдеу", Kind: "lecture", Room: "1421", Teacher: "Айдынов З.П."},
			{Starts: "17:00", Ends: "18:50", Subject: "Имитациялық моделдеу (Б)", Kind: "lab", Room: "2504", Teacher: "Айдынов З.П."},
			{Starts: "19:00", Ends: "20:50", Subject: "Деректерді талдаудың статистикалық әдістері (Б)", Kind: "lab", Room: "2410", Teacher: "Айдынов З.П."},
		},
		time.Tuesday: {
			{Starts: "16:00", Ends: "17:50", Subject: "Визуалды бағдарламалау және деректерді интеллектуалды талдау (А)", Kind: "lab", Room: "2414А", Teacher: "Есенбаева Г.Р."},
			{Starts: "18:00", Ends: "18:50", Subject: "Микропроцессорлық кешендер және өндірістік бағдарламалау", Kind: "lecture", Room: "1421", Teacher: "Жукенов М.К."},
		},
		time.Wednesday: {
			{Starts: "18:00", Ends: "19:50", Subject: "Машиналық оқыту технологиялары (А)", Kind: "lab", Room: "2501", Teacher: "Сулейменова К.К."},
		},
		time.Thursday: {
			{Starts: "14:00", Ends: "14:50", Subject: "Имитациялық моделдеу (А)", Kind: "lab", Room: "2513", Teacher: "Айдынов З.П."},
			{Starts: "15:00", Ends: "15:50", Subject: "Имитациялық моделдеу (А)", Kind: "lab", Teacher: "Айдынов З.П."},
			{Starts: "18:00", Ends: "19:50", Subject: "Визуалды бағдарламалау және деректерді интеллектуалды талдау (Б)", Kind: "lab", Room: "2405", Teacher: "Есенбаева Г.Р."},
		},
		time.Friday: {
			{Starts: "14:00", Ends: "15:50", Subject: "Машиналық оқыту технологиялары (Б)", Kind: "lab", Room: "2512", Teacher: "Сулейменова К.К."},
			{Starts: "16:00", Ends: "16:50", Subject: "Бағдарламалық жүйелердің сәулетін жобалау", Kind: "lecture", Room: "1221", Teacher: "Таныкпаева Б.Е."},
			{Starts: "17:00", Ends: "17:50", Subject: "Визуалды бағдарламалау және деректерді интеллектуалды талдау", Kind: "lecture", Room: "1221", Teacher: "Таныкпаева Б.Е."},
			{Starts: "18:00", Ends: "18:50", Subject: "Машиналық оқыту технологиялары", Kind: "lecture", Room: "онлайн", Teacher: "Омарханова Д.Ж."},
		},
	}
}

// useWeek fixes the clock (Friday 2026-12-04 10:00, Almaty) and serves the fixture; it returns the dates asked.
func useWeek(t *testing.T, week map[time.Weekday][]Class, now time.Time) *[]string {
	t.Helper()
	var asked []string
	oldNow, oldDay := Now, GroupDay
	Now = func() time.Time { return now }
	GroupDay = func(_ context.Context, _ int64, d time.Time) ([]Class, bool, error) {
		asked = append(asked, d.Format("2006-01-02"))
		return week[d.Weekday()], false, nil
	}
	t.Cleanup(func() { Now, GroupDay = oldNow, oldDay })
	return &asked
}

var friday = time.Date(2026, 12, 4, 10, 0, 0, 0, almaty)

func allText(out []Reply) string {
	var parts []string
	for _, r := range out {
		parts = append(parts, r.Text)
	}
	return strings.Join(parts, "\n\n")
}

func TestGroupScheduleFullWeekIsTheWholeWeekSplitWithinTheLimit(t *testing.T) {
	s := v2env(t, true)
	ttFixture(t)
	big := weekFixture()
	// a heavy Saturday so the week needs more than one message
	for i := 0; i < 6; i++ {
		big[time.Saturday] = append(big[time.Saturday], Class{Starts: "08:00", Ends: "09:50", Subject: "Шет тілі және кәсіби қазақ тілі практикумы", Kind: "practice", Room: "4405", Teacher: "Саматанова А.Р."})
	}
	asked := useWeek(t, big, friday)
	m := useModel(t, callStep("group_schedule", `{"code":"06-057-25-02","day":"week"}`))
	out := Handle(context.Background(), s, Incoming{ID: "gw1", Chat: nextChat(false), Text: "06-057-25-02 толық кесте"})
	if m.calls() != 1 || len(out) < 2 {
		t.Fatalf("week: %d replies, calls %d: %+v", len(out), m.calls(), out)
	}
	if len(*asked) != 7 || (*asked)[0] != "2026-11-30" || (*asked)[6] != "2026-12-06" {
		t.Fatalf("the week asked: %v", *asked)
	}
	for _, r := range out {
		if n := utf8.RuneCountInString(r.Text); n > MaxReply {
			t.Fatalf("a message of %d runes", n)
		}
	}
	all := allText(out)
	for _, want := range []string{"🎓 *06-057-25-02 · сабақ кестесі*", "🗓 *Осы апта*", "📅 *30.11, дүйсенбі*", "📅 *01.12, сейсенбі*",
		"📅 *04.12, жұма*", "📅 *05.12, сенбі*", "🕐 10:00–10:50", "📚 Имитациялық моделдеу · дәріс", "🏫 ауд. 1421 · 👤 Айдынов З.П.", "🏫 онлайн"} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q in\n%s", want, all)
		}
	}
	// nothing cut: every class of the week is there
	n := 0
	for _, cs := range big {
		n += len(cs)
	}
	if got := strings.Count(all, "🕐 "); got != n {
		t.Fatalf("%d classes shown of %d", got, n)
	}
	// a message break falls between days: every continuation starts with a day heading
	for _, r := range out[1:] {
		if !strings.HasPrefix(r.Text, "📅 *") {
			t.Fatalf("a continuation does not start at a day: %q", r.Text[:40])
		}
	}
	if strings.Contains(all, "жексенбі") || strings.Contains(all, "Толық кесте") {
		t.Fatalf("an empty Sunday or the link in the week:\n%s", all)
	}
}

func TestGroupScheduleWeekOnSundayIsTheNextWeek(t *testing.T) {
	ttFixture(t)
	asked := useWeek(t, weekFixture(), time.Date(2026, 12, 6, 12, 0, 0, 0, almaty))
	out := gsr(t, &v2Turn{lang: "kk"}, "week")
	if (*asked)[0] != "2026-12-07" || !strings.Contains(out[0].Text, "🗓 *Келесі апта* (07.12 – 11.12)") {
		t.Fatalf("sunday: %v %q", *asked, out[0].Text)
	}
}

func TestGroupScheduleNamedWeekday(t *testing.T) {
	s := v2env(t, true)
	ttFixture(t)
	asked := useWeek(t, weekFixture(), friday)
	useModel(t, callStep("group_schedule", `{"code":"06-057-25-02","day":"tuesday"}`))
	out := Handle(context.Background(), s, Incoming{ID: "gw2", Chat: nextChat(false), Text: "06-057-25-02 сейсенбі кестесі"})
	if len(*asked) != 1 || (*asked)[0] != "2026-12-08" || len(out) != 1 {
		t.Fatalf("tuesday after friday is next week's: %v %+v", *asked, out)
	}
	if !strings.Contains(out[0].Text, "📅 *08.12, сейсенбі*") || !strings.Contains(out[0].Text, "Микропроцессорлық") || strings.Contains(out[0].Text, "Имитациялық") {
		t.Fatalf("tuesday: %q", out[0].Text)
	}
	// the same weekday as today is today
	*asked = nil
	gsr(t, &v2Turn{lang: "kk"}, "friday")
	if (*asked)[0] != "2026-12-04" {
		t.Fatalf("friday on a friday: %v", *asked)
	}
}

func TestGroupScheduleTodayAndTomorrowKeepTheirContent(t *testing.T) {
	ttFixture(t)
	useWeek(t, weekFixture(), friday)
	e := &v2Turn{lang: "kk"}
	out := gsr(t, e, "today")
	want := "🎓 *06-057-25-02 · сабақ кестесі*\n📅 *Бүгін, 04.12, жұма*\n\n" +
		"🕐 14:00–15:50\n📚 Машиналық оқыту технологиялары (Б) · зертханалық\n🏫 ауд. 2512 · 👤 Сулейменова К.К.\n\n" +
		"🕐 16:00–16:50\n📚 Бағдарламалық жүйелердің сәулетін жобалау · дәріс\n🏫 ауд. 1221 · 👤 Таныкпаева Б.Е.\n\n" +
		"🕐 17:00–17:50\n📚 Визуалды бағдарламалау және деректерді интеллектуалды талдау · дәріс\n🏫 ауд. 1221 · 👤 Таныкпаева Б.Е.\n\n" +
		"🕐 18:00–18:50\n📚 Машиналық оқыту технологиялары · дәріс\n🏫 онлайн · 👤 Омарханова Д.Ж.\n\n" +
		"Толық кесте: "
	if len(out) != 1 || !strings.HasPrefix(out[0].Text, want) || !strings.HasSuffix(out[0].Text, "/timetable") {
		t.Fatalf("today:\n%s", out[0].Text)
	}
	out = gsr(t, e, "tomorrow")
	if !strings.Contains(out[0].Text, "📅 *Ертең, 05.12, сенбі*\n") || !strings.Contains(out[0].Text, "Сабақ жоқ.") {
		t.Fatalf("tomorrow (no classes): %q", out[0].Text)
	}
	// a cancelled / changed class keeps its mark; ru and en heads
	GroupDay = func(context.Context, int64, time.Time) ([]Class, bool, error) {
		return []Class{{Starts: "09:00", Ends: "09:50", Subject: "Физика", Kind: "practice", Cancelled: true, Changed: true}, {Starts: "10:00", Subject: "Химия", Changed: true}}, false, nil
	}
	ru := gsr(t, &v2Turn{lang: "ru"}, "today")[0].Text
	if !strings.Contains(ru, "🎓 *06-057-25-02 · расписание занятий*") || !strings.Contains(ru, "📅 *Сегодня, 04.12, пятница*") ||
		!strings.Contains(ru, "📚 ~Физика · практика~ (отменена)") || !strings.Contains(ru, "🕐 10:00\n📚 Химия (изменена)") {
		t.Fatalf("ru:\n%s", ru)
	}
	if en := gsr(t, &v2Turn{lang: "en"}, "tomorrow")[0].Text; !strings.Contains(en, "📅 *Tomorrow, 05.12, Saturday*") {
		t.Fatalf("en: %s", en)
	}
	// a day off
	GroupDay = func(context.Context, int64, time.Time) ([]Class, bool, error) { return nil, true, nil }
	if off := gsr(t, e, "today")[0].Text; !strings.HasSuffix(off, "📅 *Бүгін, 04.12, жұма*\nДемалыс күні.") {
		t.Fatalf("day off: %q", off)
	}
}

func TestGroupScheduleWeekInAGroupChatIsCapped(t *testing.T) {
	ttFixture(t)
	huge := map[time.Weekday][]Class{}
	for wd := time.Monday; wd <= time.Saturday; wd++ {
		for i := 0; i < 8; i++ {
			huge[wd] = append(huge[wd], Class{Starts: "08:00", Ends: "08:50", Subject: strings.Repeat("Ұзын пән атауы ", 7), Kind: "lecture", Room: "1421", Teacher: "Айдынов З.П."})
		}
	}
	useWeek(t, huge, time.Date(2026, 12, 2, 9, 0, 0, 0, almaty)) // Wednesday
	priv := gsr(t, &v2Turn{lang: "kk"}, "week")
	if len(priv) <= groupWeekMaxMsgs || strings.Count(allText(priv), "🕐 ") != 48 {
		t.Fatalf("a private chat gets the whole week: %d messages", len(priv))
	}
	grp := gsr(t, &v2Turn{lang: "kk", group: true}, "week")
	all := allText(grp)
	if len(grp) > groupWeekMaxMsgs || strings.Contains(all, "30.11, дүйсенбі") || !strings.Contains(all, "📅 *02.12, сәрсенбі*") ||
		!strings.Contains(grp[len(grp)-1].Text, "«Сива, 06-057-25-02 ") || !strings.HasSuffix(grp[len(grp)-1].Text, "кестесі»") {
		t.Fatalf("group cap: %d messages\n%s", len(grp), all)
	}
	for _, r := range grp {
		if utf8.RuneCountInString(r.Text) > MaxReply {
			t.Fatal("over MaxReply")
		}
	}
	// a shown day is never shown half
	if strings.Count(all, "🕐 ")%8 != 0 {
		t.Fatalf("a day was cut: %d classes", strings.Count(all, "🕐 "))
	}
}

func TestGroupScheduleToolOffersTheWeekAndWeekdays(t *testing.T) {
	s := v2env(t, true)
	e := &v2Turn{s: s, lang: "kk", dry: true, thread: &agentThread{}}
	for _, tl := range e.toolSet(context.Background()) {
		if tl.Tool.Name != "group_schedule" {
			continue
		}
		day := tl.Tool.Parameters["properties"].(map[string]any)["day"].(map[string]any)
		got := strings.Join(toStrings(day["enum"]), ",")
		if got != "today,tomorrow,monday,tuesday,wednesday,thursday,friday,saturday,sunday,week" || !strings.Contains(tl.Tool.Description, "толық кесте") {
			t.Fatalf("group_schedule: %s / %s", got, tl.Tool.Description)
		}
		return
	}
	t.Fatal("no group_schedule tool")
}

func toStrings(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		var out []string
		for _, s := range x {
			out = append(out, s.(string))
		}
		return out
	}
	return nil
}

func gsr(t *testing.T, e *v2Turn, day string) []Reply {
	t.Helper()
	out, err := e.groupScheduleReplies(context.Background(), TTGroup{ID: 1, Code: "06-057-25-02"}, day)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGroupScheduleUnknownGroupUnchanged(t *testing.T) {
	s := v2env(t, true)
	ttFixture(t)
	asked := useWeek(t, weekFixture(), friday)
	useModel(t, callStep("group_schedule", `{"code":"06-057-25-03","day":"week"}`))
	out := Handle(context.Background(), s, Incoming{ID: "gw3", Chat: nextChat(false), Text: "06-057-25-03 толық кесте"})
	if len(out) != 1 || out[0].Text != "06-057-25-03 тобын таппадым. Мүмкін: 06-057-25-02" || len(*asked) != 0 {
		t.Fatalf("unknown group: %+v asked %v", out, *asked)
	}
}
