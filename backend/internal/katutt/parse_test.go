package katutt

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

// the fixtures are anonymised real sheets (testdata/make/README.md); «today» is fixed
var fixNow = time.Date(2026, 11, 27, 12, 0, 0, 0, Almaty)

type fixture struct {
	Institute string  `json:"institute"`
	File      string  `json:"file"`
	Sheets    []Sheet `json:"sheets"`
}

func loadFixture(t *testing.T, name string) fixture {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	return fx
}

func parseFixture(t *testing.T, name string) (map[string]GroupTT, []Problem) {
	t.Helper()
	fx := loadFixture(t, name)
	var all []GroupTT
	var probs []Problem
	for _, sh := range fx.Sheets {
		gs, ps, _ := ParseSheet(sh, ParseOptions{File: fx.File, AcadStart: AcadStart(fixNow)})
		all = append(all, gs...)
		probs = append(probs, ps...)
	}
	chosen, dup := Choose(all, fixNow)
	probs = append(probs, dup...)
	out := map[string]GroupTT{}
	for _, g := range chosen {
		out[g.Code] = g
	}
	return out, probs
}

func wantCodes(t *testing.T, got map[string]GroupTT, codes ...string) {
	t.Helper()
	if len(got) != len(codes) {
		var have []string
		for c := range got {
			have = append(have, c)
		}
		t.Fatalf("groups %v, want %v", have, codes)
	}
	for _, c := range codes {
		if _, ok := got[c]; !ok {
			t.Fatalf("no group %q", c)
		}
	}
}

func find(g GroupTT, wd int, start string) *Lesson {
	for i := range g.Lessons {
		if g.Lessons[i].Weekday == wd && g.Lessons[i].Starts == start {
			return &g.Lessons[i]
		}
	}
	return nil
}

// every lesson of every fixture: valid fields, no Zoom secrets, no job titles in the room
func checkLessons(t *testing.T, g GroupTT) {
	t.Helper()
	if len(g.Lessons) == 0 || len(g.Lessons) > 120 {
		t.Fatalf("%s: %d lessons", g.Code, len(g.Lessons))
	}
	for _, l := range g.Lessons {
		if l.Weekday < 0 || l.Weekday > 6 || l.Ends <= l.Starts || l.Subject == "" {
			t.Fatalf("%s: bad lesson %+v", g.Code, l)
		}
		if l.Kind != "lecture" && l.Kind != "practice" && l.Kind != "lab" {
			t.Fatalf("%s: kind %q", g.Code, l.Kind)
		}
		for _, v := range []string{l.Subject, l.Teacher, l.Room} {
			if strings.Contains(strings.ToLower(v), "пароль") || strings.Contains(v, "000 000") {
				t.Fatalf("%s: a secret leaked into %+v", g.Code, l)
			}
		}
		if strings.Contains(strings.ToLower(l.Room), "оқытушы") || strings.Contains(strings.ToLower(l.Room), "преподават") {
			t.Fatalf("%s: a job title as the room %+v", g.Code, l)
		}
	}
}

// Institute of business and digital technologies: four Kazakh groups side by side (kk header, an id column with
// Zoom passwords), then three Russian groups (ru header, ЛЗ / СПЗ kinds); hours merged into pairs.
func TestParseIBDT(t *testing.T) {
	got, probs := parseFixture(t, "ibdt.json")
	if len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
	wantCodes(t, got, "06-057-26-01", "06-057-26-02", "06-057-26-03", "06-057-26-04", "06-057-26-05", "06-057-26-06", "06-057-26-07")
	g := got["06-057-26-02"]
	if g.Lang != "kk" || g.Course != 1 || !strings.Contains(g.Programme, "В057") || g.Sheet != "1 курс ПИ 01,02,03,04" {
		t.Fatalf("meta %+v", g)
	}
	l := find(g, 0, "08:00")
	if l == nil || l.Ends != "09:50" || l.Kind != "practice" || l.Room != "2419" || !strings.HasPrefix(l.Subject, "Ақпараттық технологиялардың") {
		t.Fatalf("Monday 08:00 %+v", l)
	}
	if got["06-057-26-06"].Lang != "ru" || find(got["06-057-26-06"], 0, "08:00").Kind != "lab" { // «ЛЗ»
		t.Fatalf("ru group %+v", got["06-057-26-06"])
	}
	for _, g := range got {
		checkLessons(t, g)
	}
}

// Agriculture and forestry: «Апта кундері» (a typo), «Дуйсенбі»; two period sheets of one group — the one covering
// today wins.
func TestParseISiLHPeriods(t *testing.T) {
	got, probs := parseFixture(t, "isilh.json")
	if len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
	wantCodes(t, got, "01-077-23-01", "01-077-23-05")
	g := got["01-077-23-01"]
	if g.Sheet != "4 Агро.  12.10 по 11.12" || g.From == nil || g.From.Format("2006-01-02") != "2026-10-12" || g.To.Format("2006-01-02") != "2026-12-11" {
		t.Fatalf("period %+v %v %v", g.Sheet, g.From, g.To)
	}
	if g.Course != 4 || got["01-077-23-05"].Lang != "ru" {
		t.Fatalf("meta %+v", g)
	}
	// on 2026-10-01 the first period applies
	fx := loadFixture(t, "isilh.json")
	var all []GroupTT
	for _, sh := range fx.Sheets {
		gs, _, _ := ParseSheet(sh, ParseOptions{File: fx.File, AcadStart: 2026})
		all = append(all, gs...)
	}
	early, _ := Choose(all, time.Date(2026, 10, 1, 12, 0, 0, 0, Almaty))
	for _, e := range early {
		if e.Code == "01-077-23-01" && e.Sheet != "4 Агро. 28.09 по 09.10" {
			t.Fatalf("on 1 October: %q", e.Sheet)
		}
	}
	for _, g := range got {
		checkLessons(t, g)
	}
}

func TestParseSharedProgrammeBesideApprovalStamp(t *testing.T) {
	// The official workbook merges the B077 heading across both tables, with
	// separate group codes below the merge and a sign-off over the right table.
	const programme = "В077 “Өсімдік қорғау және карантин”"
	const rightGroup = "01-077-26-24"
	header := []string{"Апта күндері", "Сабақ уақыты", "Пән атауы", "Сабақ түрі"}
	times := []string{"8:00-8:50", "9:00-9:50", "10:00-10:50", "11:00-11:50", "12:00-12:50", "13:00-13:50"}
	span := func(first, last int, value string) []string {
		cells := make([]string, last+1)
		cells[first] = value
		for i := first + 1; i < last; i++ {
			cells[i] = mergedRight
		}
		cells[last] = mergedRightEnd
		return cells
	}
	long := "В077 " + strings.Repeat("ө", 120)
	for _, tc := range []struct {
		name, leftCode, rightCode, beforeQuote, afterQuote, want string
		headings                                                 [][]string
		leftStartsEarlier                                        bool
	}{
		{name: "matching programme", rightCode: rightGroup, headings: [][]string{span(0, 7, programme)}, want: programme},
		{name: "other programme number", rightCode: "01-078-26-24", headings: [][]string{span(0, 7, programme)}},
		{name: "parallel programmes in the same category", leftCode: "01-079-26-23", rightCode: "01-079-26-24",
			headings: [][]string{span(0, 3, "В079 “Лесное хозяйство”")}, afterQuote: `Институт сельского и лесного хозяйства "Лесное хозяйство" B079`},
		{name: "unmerged heading of a different table", rightCode: rightGroup, headings: [][]string{{programme}}},
		{name: "unterminated merge", rightCode: rightGroup, headings: [][]string{{programme, mergedRight, mergedRight, mergedRight, mergedRight, mergedRight, mergedRight, mergedRight}}},
		{name: "programme in unrelated column", rightCode: rightGroup, headings: [][]string{span(3, 7, programme)}},
		{name: "programme after sign-off from own merged heading", rightCode: rightGroup, headings: [][]string{span(4, 7, programme)}, want: programme},
		{name: "merged cell listing two programmes", rightCode: rightGroup, headings: [][]string{span(0, 7, programme+" / В079 Орман шаруашылығы")}},
		{name: "credential-shaped merged cell", rightCode: rightGroup, headings: [][]string{span(0, 7, "В077 Zoom пароль 000000")}},
		{name: "programme-shaped subject in neighbor lesson", rightCode: rightGroup, leftStartsEarlier: true},
		{name: "conflicting headings", rightCode: rightGroup, headings: [][]string{span(0, 7, programme), span(0, 7, "В077 “Басқа бағдарлама”")}},
		{name: "conflict beyond display limit", rightCode: rightGroup, headings: [][]string{span(0, 7, long+" А"), span(0, 7, long+" Б")}},
		{name: "oversized merged heading", rightCode: rightGroup, headings: [][]string{span(0, 7, long+strings.Repeat("ө", 40))}},
		{name: "matching headings differ by whitespace", rightCode: rightGroup,
			headings: [][]string{span(0, 7, programme), span(0, 7, strings.ReplaceAll(programme, " ", "  "))}, want: programme},
		{name: "legitimate local label selected before sign-off", rightCode: rightGroup,
			beforeQuote: `"Нөмірсіз бағдарлама"`, want: `"Нөмірсіз бағдарлама"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := [][]string{
				{"", "", "", "", "", "", "", `"Бекітемін"`},
				{"", "", "", "", "", "", "", `"_____" __________ 2026 ж.`},
			}
			leftCode := tc.leftCode
			if leftCode == "" {
				leftCode = "01-077-26-23"
			}
			rows = append(rows, tc.headings...)
			if tc.beforeQuote != "" {
				rows = append([][]string{{"", "", "", "", "", "", tc.beforeQuote}}, rows...)
			}
			if tc.afterQuote != "" {
				rows = append(rows, []string{"", "", "", "", "", "", tc.afterQuote})
			}
			rows = append(rows, []string{leftCode + " қазақ тобы", "", "", "", tc.rightCode + " қазақ тобы"})
			if tc.leftStartsEarlier {
				rows = append(rows, header, []string{"Дүйсенбі", "7:00-7:50", "В077 Пән атауының коды", "Л"})
				rows = append(rows, []string{"", "", "", "", header[0], header[1], header[2], header[3]})
			} else {
				rows = append(rows, append(append([]string{}, header...), header...))
			}
			for _, span := range times {
				rows = append(rows, []string{"Дүйсенбі", span, "Пән 1", "Л", "Дүйсенбі", span, "Пән 2", "СЗ"})
			}
			sheet := Sheet{Name: "1 ЗиКР.каз", Rows: rows, programmeHeadings: resolveMerged(rows)}
			groups, problems, _ := ParseSheet(sheet, ParseOptions{AcadStart: 2026})
			if len(problems) != 0 || len(groups) != 2 {
				t.Fatalf("got %d groups and problems %v", len(groups), problems)
			}
			g := groups[1]
			if groups[0].Code != leftCode || g.Code != tc.rightCode || g.Course != 1 {
				t.Fatalf("got groups %q, %q and course %d for the second group", groups[0].Code, g.Code, g.Course)
			}
			if g.Programme != tc.want {
				t.Fatalf("got programme %q for %s, want %q", g.Programme, g.Code, tc.want)
			}
			if len(g.Lessons) != 1 || g.Lessons[0].Starts != "08:00" || g.Lessons[0].Ends != "13:50" {
				t.Fatalf("unexpected lesson times %+v", g.Lessons)
			}
		})
	}
}

// Animal science and veterinary: two blocks ten columns apart, the code above the second block.
func TestParseInZhV(t *testing.T) {
	got, probs := parseFixture(t, "inzhv.json")
	if len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
	wantCodes(t, got, "04-083-25-01", "04-083-25-02")
	if got["04-083-25-02"].Course != 2 || find(got["04-083-25-02"], 0, "11:00") == nil {
		t.Fatalf("%+v", got["04-083-25-02"])
	}
	for _, g := range got {
		checkLessons(t, g)
	}
}

// Engineering and food technologies (.xlsx): one code for a Kazakh and a Russian group of the same period becomes
// two groups; a sheet without any group code is a problem, not a guess.
func TestParseIIPT(t *testing.T) {
	got, probs := parseFixture(t, "iipt.json")
	if len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
	wantCodes(t, got, "02-076-24-29 kk", "02-076-24-29 ru")
	if got["02-076-24-29 ru"].Sheet != "05.10-06.11 СОПР СМС" || got["02-076-24-29 kk"].Course != 3 {
		t.Fatalf("%+v", got["02-076-24-29 ru"])
	}
	none, probs := parseFixture(t, "iipt_nocode.json")
	if len(none) != 0 || len(probs) == 0 || !strings.Contains(probs[0].Reason, "no group code") {
		t.Fatalf("no-code sheet: %v %v", none, probs)
	}
}

// Energy: subgroups «(А)» / «(Б)» under the programme line; «1 недель» / «7 недель» sheets read their periods from
// the title row (both past on 27.11: the latest one is kept).
func TestParseEnergy(t *testing.T) {
	got, probs := parseFixture(t, "ie.json")
	if len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
	wantCodes(t, got, "05-059-24-27", "05-059-24-28 а", "05-059-24-28 б")
	weeks, _ := parseFixture(t, "ie_weeks.json")
	g := weeks["05-183-23-19"]
	if g.Sheet != "4 183 ЭО 1 недель" || g.To == nil || g.To.Format("2006-01-02") != "2026-10-23" {
		t.Fatalf("weeks %q %v", g.Sheet, g.To)
	}
	for _, g := range got {
		checkLessons(t, g)
	}
}

// Land resources and architecture: two «Аудитория» columns (the second one filled), «Студ.» (studio) kind, codes
// written «03-073 -26- 17» and «03-074-24--21».
func TestParseIZRiA(t *testing.T) {
	got, probs := parseFixture(t, "izria.json")
	if len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
	wantCodes(t, got, "03-073-26-16", "03-073-26-17", "03-073-26-18")
	l := find(got["03-073-26-16"], 0, "08:00")
	if l == nil || l.Room != "1001Б" || l.Ends != "09:50" {
		t.Fatalf("second room column: %+v", l)
	}
	if s := find(got["03-073-26-17"], 2, "13:00"); s == nil || s.Kind != "practice" { // «Студ.»
		t.Fatalf("studio: %+v", s)
	}
	geod, _ := parseFixture(t, "izria_geod.json")
	wantCodes(t, geod, "03-074-24-19", "03-074-24-20", "03-074-24-21")
	for _, g := range got {
		checkLessons(t, g)
	}
}

// The .xlsx reader: weekday cells merged per day, rooms as numbers — the same groups as the text grid.
func TestReadWorkbookXLSX(t *testing.T) {
	b, err := os.ReadFile("testdata/ibdt.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	sheets, err := ReadWorkbook("ibdt.xlsx", b)
	if err != nil || len(sheets) != 1 {
		t.Fatalf("%v %d", err, len(sheets))
	}
	gs, probs, _ := ParseSheet(sheets[0], ParseOptions{File: "ibdt.xlsx", AcadStart: 2026})
	if len(probs) != 0 || len(gs) != 4 {
		t.Fatalf("%d groups, %v", len(gs), probs)
	}
	want, _ := parseFixture(t, "ibdt.json")
	for _, g := range gs {
		w := want[g.Code]
		if !sameLessons(g.Lessons, w.Lessons) {
			t.Fatalf("%s: xlsx %d lessons vs grid %d\n%+v\n%+v", g.Code, len(g.Lessons), len(w.Lessons), g.Lessons[:2], w.Lessons[:2])
		}
	}
	if _, err := ReadWorkbook("x.xls", []byte("not a workbook")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestUnzipCP866(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	enc, _ := charmap.CodePage866.NewEncoder().String("ИСиЛХ 1 курс.xlsx")
	xb, _ := os.ReadFile("testdata/ibdt.xlsx")
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: enc, Method: zip.Deflate, NonUTF8: true})
	_, _ = w.Write(xb)
	w2, _ := zw.Create("readme.txt")
	_, _ = w2.Write([]byte("x"))
	_ = zw.Close()
	files, skipped, err := Unzip(buf.Bytes())
	if err != nil || len(files) != 1 || files[0].Name != "ИСиЛХ 1 курс.xlsx" || len(skipped) != 1 {
		t.Fatalf("%v %+v %v", err, files, skipped)
	}
	res, err := ParseArchive("ИБЦТ", buf.Bytes(), fixNow)
	if err != nil || res.Files != 1 || len(res.Groups) != 4 || res.Groups[0].Course != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	if _, _, err := Unzip([]byte("PK garbage")); err == nil {
		t.Fatal("garbage zip accepted")
	}
}

func TestHelpers(t *testing.T) {
	for in, want := range map[string]int{"Дүйсенбі": 0, "Дуйсенбі": 0, "Понедельник": 0, "Сәрсенбі": 2, "Жүма": 4, "Жұма ": 4, "Пятница": 4, "Сенбі": 5, "Суббота": 5, "Математика": -1, "": -1} {
		if got := weekday(in); got != want {
			t.Errorf("weekday(%q) = %d, want %d", in, got, want)
		}
	}
	for in, want := range map[string]string{"-L": "lecture", "Л": "lecture", "-Lab": "lab", "ЛЗ": "lab", "LAB": "lab", "-P": "practice", "Р": "practice", "СПЗ": "practice", "спз": "practice", "-S": "practice", "PS": "practice", "Студ.": "practice", "СРСП": "practice", "??": ""} {
		if got := kind(in); got != want {
			t.Errorf("kind(%q) = %q, want %q", in, got, want)
		}
	}
	if a, b, ok := timeRange("8:00 - 8:50"); !ok || a != "08:00" || b != "08:50" {
		t.Error("timeRange")
	}
	if _, _, ok := timeRange("9:50 - 9:00"); ok {
		t.Error("backwards range accepted")
	}
	if h := codesIn("01-077-23-01 а орыс топ", 0); len(h) != 1 || h[0].code != "01-077-23-01 а" || h[0].lang != "ru" {
		t.Errorf("sub: %+v", h)
	}
	if h := codesIn("логин 986-632-72-97 пароль", 0); len(h) != 0 {
		t.Errorf("a Zoom id taken for a code: %+v", h)
	}
	if clean("Рахымбекова Р.К               Байтуова К") != "Рахымбекова Р.К / Байтуова К" || clean("2419.0") != "2419" {
		t.Error("clean")
	}
	if f, _ := titlePeriod("САБАҚ КЕСТЕСІ 01.09.2025 ж. - 11.12.2026ж.", 2026); f != nil {
		t.Error("a title from another academic year accepted")
	}
	if f, to := titlePeriod("Сабақ кестесі 19.10.2026 - 23.10.2026 ж.", 2026); f == nil || to.Day() != 23 {
		t.Error("title period")
	}
	if courseFromCode("06-057-26-01", 2026) != 1 || courseFromCode("01-077-23-01", 2026) != 4 {
		t.Error("courseFromCode")
	}
}
