package katutt

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/subgroup"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// a sheet shaped like the real «06-057-25-02» one (anonymised: teachers are «Оқытушы N.Т.»): the lab subjects are split
// in two, «(А)» on one weekday and «(Б)» on another, and one cell holds both subgroups' subjects of the same hours
func subgroupSheet() Sheet {
	h := func(s string) string { return s }
	rows := [][]string{
		{"САБАҚ КЕСТЕСІ 01.09.2026-12.12.2026 жж"},
		{`В057 "Бағдарламалық инженерия"`},
		{"06-057-25-02 қазақ тобы"},
		{"Апта күндері", "Сабақ уақыты", "Пән атауы", "Сабақ түрі", "Оқытушы", "Аудитория"},
	}
	add := func(day, time, subj, kind, teacher, room string) {
		rows = append(rows, []string{day, time, h(subj), kind, teacher, room})
	}
	add("Дүйсенбі", "8:00 - 8:50", "Ақпараттық технологиялардың математикалық негіздері", "-L", "Оқытушы 1.Т.", "1116")
	add("Сейсенбі", "10:00 - 10:50", "Python тілінде программалау (А)", "-Lab", "Оқытушы 2.Т.", "2406")
	add("Сейсенбі", "11:00 - 11:50", "Python тілінде программалау (А)", "-Lab", "Оқытушы 2.Т.", "2406")
	add("Сәрсенбі", "11:00 - 11:50", "C / C ++ машиналық - бағытталған бағдарламалау (А)", "-Lab", "Оқытушы 3.Т.", "2405")
	add("Сәрсенбі", "12:00 - 12:50", "C / C ++ машиналық - бағытталған бағдарламалау (А)", "-Lab", "Оқытушы 3.Т.", "2405")
	add("Сәрсенбі", "13:00 - 13:50", "C / C ++ машиналық - бағытталған бағдарламалау (А)", "-Lab", "Оқытушы 3.Т.", "2405")
	// both subgroups at the same hours: A has Python, B has Programming technology (teachers and rooms in the same order)
	add("Сәрсенбі", "14:00 - 14:50", "Python тілінде программалау (А) Программалау технологиясы (Б)", "-Lab", "Оқытушы 2.Т. Оқытушы 4.Т.", "2508 2515")
	add("Сәрсенбі", "15:00 - 15:50", "Python тілінде программалау (А) Программалау технологиясы (Б)", "-Lab", "Оқытушы 2.Т. Оқытушы 4.Т.", "2508 2515")
	add("Бейсенбі", "10:00 - 10:50", "Python тілінде программалау (Б)", "-Lab", "Оқытушы 2.Т.", "2405")
	add("Бейсенбі", "11:00 - 11:50", "Python тілінде программалау (Б)", "-Lab", "Оқытушы 2.Т.", "2405")
	add("Жұма", "13:00 - 13:50", "C / C ++ машиналық - бағытталған бағдарламалау (Б)", "-Lab", "Оқытушы 5.Т.", "2406")
	add("Жұма", "14:00 - 14:50", "C / C ++ машиналық - бағытталған бағдарламалау (Б)", "-Lab", "Оқытушы 5.Т.", "2406")
	// «(б) ,(а)» on one subject: for both subgroups
	add("Жұма", "15:00 - 15:50", "Желілік технологиялар және жүйелік әкімшілендіру (б) ,(а)", "-Lab", "Оқытушы 6.Т.", "2520")
	return Sheet{Name: "2 курс ПИ 02", Rows: rows}
}

func TestParseSubgroups(t *testing.T) {
	gs, probs, _ := ParseSheet(subgroupSheet(), ParseOptions{File: "2 курс.xls", AcadStart: AcadStart(fixNow)})
	if len(probs) != 0 || len(gs) != 1 {
		t.Fatalf("groups %d problems %v", len(gs), probs)
	}
	g := gs[0]
	type want struct {
		wd                    int
		start, end, sub, name string
		teacher, room         string
	}
	wants := []want{
		{0, "08:00", "08:50", "", "Ақпараттық технологиялардың математикалық негіздері", "Оқытушы 1.Т.", "1116"},
		{1, "10:00", "11:50", "A", "Python тілінде программалау", "Оқытушы 2.Т.", "2406"},
		{2, "11:00", "13:50", "A", "C / C ++ машиналық - бағытталған бағдарламалау", "Оқытушы 3.Т.", "2405"},
		{2, "14:00", "15:50", "A", "Python тілінде программалау", "Оқытушы 2.Т.", "2508"},
		{2, "14:00", "15:50", "B", "Программалау технологиясы", "Оқытушы 4.Т.", "2515"},
		{3, "10:00", "11:50", "B", "Python тілінде программалау", "Оқытушы 2.Т.", "2405"},
		{4, "13:00", "14:50", "B", "C / C ++ машиналық - бағытталған бағдарламалау", "Оқытушы 5.Т.", "2406"},
		{4, "15:00", "15:50", "", "Желілік технологиялар және жүйелік әкімшілендіру", "Оқытушы 6.Т.", "2520"},
	}
	var got []want
	for _, l := range g.Lessons {
		got = append(got, want{l.Weekday, l.Starts, l.Ends, l.Subgroup, l.Subject, l.Teacher, l.Room})
	}
	if !reflect.DeepEqual(got, wants) {
		for i := range got {
			t.Logf("got  %+v", got[i])
		}
		t.Fatalf("lessons differ from the expected %d", len(wants))
	}
	// the raw text stays for the marked classes only
	for _, l := range g.Lessons {
		if (l.Subgroup != "" || l.Subject == "Желілік технологиялар және жүйелік әкімшілендіру") && l.Raw == "" {
			t.Errorf("no raw text on %+v", l)
		}
		if l.Weekday == 0 && l.Raw != "" {
			t.Errorf("raw text on a plain class %+v", l)
		}
	}
	if find(g, 2, "14:00") == nil || lessonKey(g.Lessons[3]) == lessonKey(g.Lessons[4]) {
		t.Error("the two subgroups' classes at one hour need different keys")
	}
	if lessonKey(g.Lessons[0]) != "0|08:00" {
		t.Errorf("a class without a subgroup changed its key: %q", lessonKey(g.Lessons[0]))
	}
	if n := len(uniqueLessons(g.Lessons)); n != len(g.Lessons) {
		t.Errorf("uniqueLessons dropped %d classes of different subgroups", len(g.Lessons)-n)
	}
}

func TestSplitPer(t *testing.T) {
	for _, c := range []struct {
		cell   string
		n      int
		spaces bool
		want   []string
	}{
		{"2508 2515", 2, true, []string{"2508", "2515"}},
		{"2508", 2, true, []string{"2508", "2508"}},
		{"Иванов А.А.", 2, false, []string{"Иванов А.А.", "Иванов А.А."}},
		{"Құрметқан.Т. Абдулхай.Н.Х,", 2, false, []string{"Құрметқан.Т.", "Абдулхай.Н.Х"}},
		{"Толеуова.С.Х Ахтай І", 2, false, []string{"Толеуова.С.Х", "Ахтай І"}},
		{"Жахиена А.Г. Ахметова Р.", 2, false, []string{"Жахиена А.Г.", "Ахметова Р."}},
		{"Иванов А.А. / Петров П.П.", 2, false, []string{"Иванов А.А.", "Петров П.П."}},
		{"Иванов А.А.", 1, false, []string{"Иванов А.А."}},
	} {
		if got := splitPer(c.cell, c.n, c.spaces); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitPer(%q, %d) = %q, want %q", c.cell, c.n, got, c.want)
		}
	}
}

func importSubgroupGroup(t *testing.T) (int64, GroupTT) {
	t.Helper()
	gs, _, _ := ParseSheet(subgroupSheet(), ParseOptions{File: "2 курс.xls", AcadStart: AcadStart(fixNow)})
	g := gs[0]
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, _, err := applyGroup(ctx, tx, Link{URL: "https://kazatu.edu.kz/x.zip", Institute: "Тест институты"}, g, uniqueLessons(g.Lessons))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return groupID(t, g.Code), g
}

func subSet(t *testing.T, uid int64, body map[string]any) int {
	t.Helper()
	return do(t, "PUT", "/api/katu-timetable/subgroup", uid, body).Code
}

// the student's subgroup choice: stored per group, applied by groups.LoadMine (the one shared filter), per-subject
// overrides, «білмеймін» shows both with a tag, RLS and input checks
func TestSubgroupChoiceEndToEnd(t *testing.T) {
	testdb.Need(t)
	gid, g := importSubgroupGroup(t)
	// the columns hold the normalised marker and the raw text
	var sub, raw, subj string
	if err := db.QueryRow(ctx, `select subgroup, subject_raw, subject from group_timetable_entries where group_id = $1 and source_key = '1|10:00|A'`, gid).Scan(&sub, &raw, &subj); err != nil {
		t.Fatal(err)
	}
	if sub != "A" || raw != "Python тілінде программалау (А)" || subj != "Python тілінде программалау" {
		t.Fatalf("stored %q %q %q", sub, raw, subj)
	}
	// importing the same sheet again changes nothing
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		ch, isNew, err := applyGroup(ctx, tx, Link{URL: "https://kazatu.edu.kz/x.zip", Institute: "Тест институты"}, g, uniqueLessons(g.Lessons))
		if ch != nil || isNew {
			t.Errorf("re-import: change %v new %v", ch, isNew)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	u := newUser(t, "student", "")
	followAs(t, u, gid, false)
	count := func(m *groups.Mine) (n, tagged int) {
		for _, e := range m.Entries {
			if e.GroupID == gid {
				n++
				if e.Subgroup != "" {
					tagged++
				}
			}
		}
		return
	}
	// not chosen: everything shows, the subgroup classes tagged, the chooser's data present
	m := mine(t, u)
	if n, tagged := count(m); n != 8 || tagged != 6 {
		t.Fatalf("undecided: %d classes, %d tagged", n, tagged)
	}
	info := m.Official.Subgroup
	if info == nil || !reflect.DeepEqual(info.Options, []string{"A", "B"}) || len(info.Subjects) != 3 || info.Choice.All != "" {
		t.Fatalf("info %+v", info)
	}
	for _, s := range info.Subjects {
		if strings.Contains(s.Name, "Желілік") {
			t.Fatal("a subject for both subgroups is not a subgroup subject")
		}
	}

	// A: only A's classes (and the plain ones), no tags
	if c := subSet(t, u, map[string]any{"group_id": gid, "subgroup": "A"}); c != 200 {
		t.Fatalf("set A: %d", c)
	}
	m = mine(t, u)
	if n, tagged := count(m); n != 5 || tagged != 0 {
		t.Fatalf("A: %d classes, %d tagged", n, tagged)
	}
	if !hasEntry(m, gid, 1, "10:00") || hasEntry(m, gid, 3, "10:00") || !hasEntry(m, gid, 0, "08:00") || !hasEntry(m, gid, 4, "15:00") || hasEntry(m, gid, 4, "13:00") {
		t.Fatal("A keeps Tuesday, not Thursday; plain classes stay")
	}
	if m.Official.Subgroup == nil || m.Official.Subgroup.Choice.All != "A" || len(m.Official.Subgroup.Subjects) != 3 {
		t.Fatalf("the chooser lost its data after choosing: %+v", m.Official.Subgroup)
	}
	// the Wednesday 14:00 cell: A has Python, B has the other subject
	for _, e := range m.Entries {
		if e.GroupID == gid && e.Weekday == 2 && e.Starts == "14:00" && e.Subject != "Python тілінде программалау" {
			t.Fatalf("A got %q at Wednesday 14:00", e.Subject)
		}
	}

	// Cyrillic Б is accepted
	if c := subSet(t, u, map[string]any{"group_id": gid, "subgroup": "Б"}); c != 200 {
		t.Fatalf("set Б: %d", c)
	}
	m = mine(t, u)
	if !hasEntry(m, gid, 3, "10:00") || hasEntry(m, gid, 1, "10:00") {
		t.Fatal("B keeps Thursday, not Tuesday")
	}
	// an override for one subject: Python as A while the default stays B
	key := subgroup.SubjectKey("Python тілінде программалау")
	if c := subSet(t, u, map[string]any{"group_id": gid, "subject": key, "subgroup": "A"}); c != 200 {
		t.Fatalf("override: %d", c)
	}
	m = mine(t, u)
	if !hasEntry(m, gid, 1, "10:00") || hasEntry(m, gid, 3, "10:00") || !hasEntry(m, gid, 4, "13:00") || hasEntry(m, gid, 2, "11:00") {
		t.Fatal("Python as A, C / C++ as B")
	}
	if m.Official.Subgroup.Choice.Subjects[key] != "A" {
		t.Fatalf("choice %+v", m.Official.Subgroup.Choice)
	}
	// removing the override, then the default: «білмеймін»
	if c := subSet(t, u, map[string]any{"group_id": gid, "subject": key, "subgroup": ""}); c != 200 {
		t.Fatal(c)
	}
	if c := subSet(t, u, map[string]any{"group_id": gid, "subgroup": ""}); c != 200 {
		t.Fatal(c)
	}
	m = mine(t, u)
	if n, tagged := count(m); n != 8 || tagged != 6 {
		t.Fatalf("back to undecided: %d classes, %d tagged", n, tagged)
	}
	var rows int
	_ = db.QueryRow(ctx, `select count(*) from katu_tt_subgroup where user_id = $1`, u).Scan(&rows)
	if rows != 0 {
		t.Fatalf("%d rows left", rows)
	}
	// the tag in text (bot, alerts)
	for _, e := range m.Entries {
		if e.GroupID == gid && e.Weekday == 1 && e.Starts == "10:00" && e.Title() != "Python тілінде программалау (А)" {
			t.Fatalf("title %q", e.Title())
		}
	}

	// a choice for one group does not touch another student, nor the plain filter on a manual group
	v := newUser(t, "student", "")
	followAs(t, v, gid, false)
	if c := subSet(t, u, map[string]any{"group_id": gid, "subgroup": "B"}); c != 200 {
		t.Fatal(c)
	}
	if n, tagged := count(mine(t, v)); n != 8 || tagged != 6 {
		t.Fatalf("another student's view changed: %d %d", n, tagged)
	}
	// RLS: v sees none of u's rows and cannot write one for u
	err = db.WithUser(ctx, v, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from katu_tt_subgroup`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("v sees %d rows of others", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithUser(ctx, v, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into katu_tt_subgroup (user_id, group_id, subgroup) values ($1, $2, 'A')`, u, gid)
		return err
	})
	if err == nil {
		t.Error("v wrote a row for u")
	}
	// input checks
	for _, bad := range []map[string]any{
		{"group_id": gid, "subgroup": "Z"}, {"group_id": gid, "subgroup": "AB"}, {"group_id": gid, "subgroup": "5"}, {"group_id": 0, "subgroup": "A"},
		{"group_id": gid, "subject": strings.Repeat("я", 200), "subgroup": "A"}, {},
	} {
		if c := subSet(t, u, bad); c != 400 {
			t.Errorf("%v -> %d", bad, c)
		}
	}
	if c := subSet(t, u, map[string]any{"group_id": 999999999, "subgroup": "A"}); c != 404 {
		t.Errorf("unknown group -> %d", c)
	}
	if c := subSet(t, 0, map[string]any{"group_id": gid, "subgroup": "A"}); c != 401 {
		t.Errorf("signed out -> %d", c)
	}
	// the cap on rows
	for i := 0; i < maxSubgroupRows; i++ {
		c := subSet(t, v, map[string]any{"group_id": gid, "subject": "пән " + strings.Repeat("x", i%50) + string(rune('a'+i%26)) + strings.Repeat("y", i/26), "subgroup": "A"})
		if c != 200 && c != 422 {
			t.Fatalf("row %d -> %d", i, c)
		}
	}
	if c := subSet(t, v, map[string]any{"group_id": gid, "subject": "тағы бір пән", "subgroup": "A"}); c != 422 {
		t.Errorf("over the cap -> %d", c)
	}
	// deleting the student removes the rows
	if err := db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `delete from users where id = $1`, u); return err }); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRow(ctx, `select count(*) from katu_tt_subgroup where user_id = $1`, u).Scan(&rows)
	if rows != 0 {
		t.Fatal("rows outlived the account")
	}
}

func importAs(t *testing.T, code string, mutate func(*GroupTT)) (int64, *change) {
	t.Helper()
	gs, _, _ := ParseSheet(subgroupSheet(), ParseOptions{File: "2 курс.xls", AcadStart: AcadStart(fixNow)})
	g := gs[0]
	g.Code = code
	if mutate != nil {
		mutate(&g)
	}
	var ch *change
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		ch, _, e = applyGroup(ctx, tx, Link{URL: "https://kazatu.edu.kz/x.zip", Institute: "Тест институты"}, g, uniqueLessons(g.Lessons))
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return groupID(t, code), ch
}

func sqlExec(t *testing.T, q string, args ...any) {
	t.Helper()
	if err := db.Tx(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, q, args...); return e }); err != nil {
		t.Fatal(err)
	}
}

// rows imported before subgroups (one class per cell, weekday|start) move to the new keys in place: no diff, no alert
func TestLegacyRowsMigrateSilently(t *testing.T) {
	testdb.Need(t)
	gid, _ := importAs(t, "06-057-25-03", nil)
	u := newUser(t, "student", "")
	followAs(t, u, gid, true)
	// put the group back into the old shape
	sqlExec(t, `update group_timetable_entries set source_key = '1|10:00', subject = 'Python тілінде программалау (А)', subgroup = '', subject_raw = ''
		where group_id = $1 and source_key = '1|10:00|A'`, gid)
	sqlExec(t, `delete from group_timetable_entries where group_id = $1 and source_key in ('2|14:00|A', '2|14:00|B')`, gid)
	sqlExec(t, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, room, teacher, kind, source, source_key, source_version)
		values ($1, 2, '14:00', '15:50', 'Python тілінде программалау (А) Программалау технологиясы (Б)', '2508 2515', 'Оқытушы 2.Т. Оқытушы 4.Т.', 'lab', 'katu_official', '2|14:00', 1)`, gid)
	sqlExec(t, `update katu_tt_groups set content_hash = 'old-shape' where group_id = $1`, gid)
	before := entryIDs(t, gid)
	takeSent()

	_, ch := importAs(t, "06-057-25-03", nil)
	if ch != nil {
		t.Fatalf("a re-import of unchanged classes reported a change: %+v", ch.lines)
	}
	if n := notifyChanges(ctx, nil); n != 0 || len(takeSent()) != 0 {
		t.Fatal("an alert was sent")
	}
	after := entryIDs(t, gid)
	if after["1|10:00|A"] != before["1|10:00"] || after["2|14:00|A"] != before["2|14:00"] || after["2|14:00|B"] == 0 {
		t.Fatalf("rows were not moved in place: before %v after %v", before, after)
	}
	if _, old := after["1|10:00"]; old {
		t.Fatal("the legacy key is still there")
	}
	var n int
	_ = db.QueryRow(ctx, `select count(*) from group_timetable_entries where group_id = $1 and (subgroup = '') and subject like '%(%'`, gid).Scan(&n)
	if n != 0 {
		t.Fatalf("%d rows still carry a marker in the subject", n)
	}
	// and a genuine change afterwards is still a change
	_, ch = importAs(t, "06-057-25-03", func(g *GroupTT) {
		for i := range g.Lessons {
			if g.Lessons[i].Weekday == 3 {
				g.Lessons[i].Room = "9999"
			}
		}
	})
	if ch == nil || len(ch.lines) != 1 {
		t.Fatalf("a changed room: %+v", ch)
	}
}

// a change in one subgroup's class alerts that subgroup's students (and those who have not chosen), not the other's
func TestAlertsFollowTheSubgroup(t *testing.T) {
	testdb.Need(t)
	gid, _ := importAs(t, "06-057-25-04", nil)
	ua, ub, uc := newUser(t, "student", ""), newUser(t, "student", ""), newUser(t, "student", "")
	for _, u := range []int64{ua, ub, uc} {
		followAs(t, u, gid, true)
	}
	sqlExec(t, `insert into katu_tt_subgroup (user_id, group_id, subgroup) values ($1, $3, 'A'), ($2, $3, 'B')`, ua, ub, gid)
	takeSent()
	_, ch := importAs(t, "06-057-25-04", func(g *GroupTT) { // Thursday's Python is the (Б) class
		for i := range g.Lessons {
			if g.Lessons[i].Weekday == 3 {
				g.Lessons[i].Room = "9999"
			}
		}
	})
	if ch == nil {
		t.Fatal("no change")
	}
	notifyChanges(ctx, []change{*ch})
	got := map[int64]bool{}
	for _, s := range takeSent() {
		got[s.uid] = true
	}
	if got[ua] || !got[ub] || !got[uc] || len(got) != 2 {
		t.Fatalf("alerted %v (А %d, Б %d, no choice %d)", got, ua, ub, uc)
	}
}

func TestSplitPerRoomsNeedDigits(t *testing.T) {
	if got := splitPer("3106 б", 2, true); !reflect.DeepEqual(got, []string{"3106 б", "3106 б"}) {
		t.Fatalf("%q", got)
	}
	if got := splitPer("2508 2515", 2, true); !reflect.DeepEqual(got, []string{"2508", "2515"}) {
		t.Fatalf("%q", got)
	}
}
