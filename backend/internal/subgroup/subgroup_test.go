package subgroup

import (
	"reflect"
	"testing"
)

func names(ps []Part) [][2]string {
	var out [][2]string
	for _, p := range ps {
		out = append(out, [2]string{p.Name, p.Sub})
	}
	return out
}

func TestSplit(t *testing.T) {
	cases := []struct {
		in   string
		want [][2]string
	}{
		// real variants (06-057-25-02, KN, IT, economics sheets)
		{"Python тілінде программалау (А)", [][2]string{{"Python тілінде программалау", "A"}}},
		{"C / C ++ машиналық - бағытталған бағдарламалау (Б)", [][2]string{{"C / C ++ машиналық - бағытталған бағдарламалау", "B"}}},
		{"Ақпараттық-коммуникациялық технологиялар (а)", [][2]string{{"Ақпараттық-коммуникациялық технологиялар", "A"}}},
		{"Ақпараттық-коммуникациялық технологиялар(б)", [][2]string{{"Ақпараттық-коммуникациялық технологиялар", "B"}}},
		{"Операционные системы(Б)", [][2]string{{"Операционные системы", "B"}}},
		{"Информационные технологии в сельском хозяйстве ( А)", [][2]string{{"Информационные технологии в сельском хозяйстве", "A"}}},
		{"Управление IT проектами (B)", [][2]string{{"Управление IT проектами", "B"}}},
		{"Моделирование информационных процессов и систем (A)", [][2]string{{"Моделирование информационных процессов и систем", "A"}}},
		{"Основы информационной безопасности (Minor) (Б)", [][2]string{{"Основы информационной безопасности (Minor)", "B"}}},
		{"Деректер қорының заманауи технологиялары (Oracle) (А)", [][2]string{{"Деректер қорының заманауи технологиялары (Oracle)", "A"}}},
		// two subjects in one cell: A has the first, B the second at that hour
		{"Python тілінде программалау (А) Программалау технологиясы (Б)", [][2]string{{"Python тілінде программалау", "A"}, {"Программалау технологиясы", "B"}}},
		{"Операциялық жүйелер (А) Операциялық жүйелер (Б)", [][2]string{{"Операциялық жүйелер", "A"}, {"Операциялық жүйелер", "B"}}},
		{"C / C ++ машиналық - бағытталған бағдарламалау (А)/ Python тілінде программалау (Б)", [][2]string{{"C / C ++ машиналық - бағытталған бағдарламалау", "A"}, {"Python тілінде программалау", "B"}}},
		{"DevOps үшін операциялық жүйелер (Б),Объектіге бағытталған бағдарламалау негіздері (А)", [][2]string{{"DevOps үшін операциялық жүйелер", "B"}, {"Объектіге бағытталған бағдарламалау негіздері", "A"}}},
		// both markers on one subject: for everyone
		{"Желілік технологиялар және жүйелік әкімшілендіру (б) ,(а)", [][2]string{{"Желілік технологиялар және жүйелік әкімшілендіру", ""}}},
		// no marker
		{"Python тілінде программалау", [][2]string{{"Python тілінде программалау", ""}}},
		{"SQL деректер базасын жобалау IІ", [][2]string{{"SQL деректер базасын жобалау IІ", ""}}},
		{"Қаржылық есеп 1", [][2]string{{"Қаржылық есеп 1", ""}}},
		{"Plan B", [][2]string{{"Plan B", ""}}},
		{"Адалбек А", [][2]string{{"Адалбек А", ""}}},
		// text after the marker: not a marker at the end
		{"Физика (А) лекция", [][2]string{{"Физика (А) лекция", ""}}},
		{"(А)", [][2]string{{"(А)", ""}}},
		// other writings
		{"Физика (В)", [][2]string{{"Физика", "C"}}},
		{"Физика 1-топ", [][2]string{{"Физика", "1"}}},
		{"Физика 2 топ", [][2]string{{"Физика", "2"}}},
		{"Физика 1 п/гр", [][2]string{{"Физика", "1"}}},
		{"Физика (2 подгруппа)", [][2]string{{"Физика", "2"}}},
		{"Физика (1)", [][2]string{{"Физика", "1"}}},
		{"Физика (II)", [][2]string{{"Физика", "2"}}},
		{"Физика (ІІ)", [][2]string{{"Физика", "2"}}},
		{"Физика А тобы", [][2]string{{"Физика", "A"}}},
		{"Физика 1-топ, Химия 2-топ", [][2]string{{"Физика", "1"}, {"Химия", "2"}}},
		{"Физика [Б]", [][2]string{{"Физика", "B"}}},
	}
	for _, c := range cases {
		if got := names(Split(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Split(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormOrdSame(t *testing.T) {
	for in, want := range map[string]string{"А": "A", "б": "B", "В": "C", "a": "A", "1": "1", "II": "2", "ІІ": "2", "x": "", "": "", "5": ""} {
		if got := Norm(in); got != want {
			t.Errorf("Norm(%q) = %q, want %q", in, got, want)
		}
	}
	if !Same("A", "1") || !Same("Б", "2") || Same("A", "B") || Same("", "") || Same("A", "") {
		t.Error("Same")
	}
	if !Valid("A") || !Valid("3") || Valid("а") || Valid("") || Valid("AB") {
		t.Error("Valid")
	}
}

func TestChoiceShow(t *testing.T) {
	py := "Python тілінде программалау"
	c := Choice{}
	if show, decided := c.Show(py, "A"); !show || decided {
		t.Errorf("undecided: show=%v decided=%v", show, decided)
	}
	if show, decided := c.Show(py, ""); !show || decided {
		t.Errorf("plain class undecided: show=%v decided=%v", show, decided)
	}
	c = Choice{All: "A"}
	for _, x := range []struct {
		sub  string
		show bool
	}{{"A", true}, {"B", false}, {"", true}, {"1", true}, {"2", false}} {
		if show, decided := c.Show(py, x.sub); show != x.show || !decided {
			t.Errorf("A / %q: show=%v decided=%v", x.sub, show, decided)
		}
	}
	// an override for one subject beats the default; the key ignores case and spacing
	c = Choice{All: "A", Subjects: map[string]string{SubjectKey(py): "B"}}
	if show, _ := c.Show("  PYTHON  тілінде   программалау ", "B"); !show {
		t.Error("override B must keep B")
	}
	if show, _ := c.Show(py, "A"); show {
		t.Error("override B must hide A")
	}
	if show, _ := c.Show("Басқа пән", "A"); !show {
		t.Error("other subject keeps the default A")
	}
	// only an override, no default: other subjects stay undecided
	c = Choice{Subjects: map[string]string{SubjectKey(py): "A"}}
	if _, decided := c.Show("Басқа пән", "B"); decided {
		t.Error("no default: undecided")
	}
}

func TestSplitRawHasNoLeadingSeparator(t *testing.T) {
	for _, in := range []string{"Python (А)/ Программалау технологиясы (Б)", "Python (А), Программалау технологиясы (Б)"} {
		ps := Split(in)
		if len(ps) != 2 || ps[0].Raw != "Python (А)" || ps[1].Raw != "Программалау технологиясы (Б)" {
			t.Errorf("%q -> %+v", in, ps)
		}
	}
}
