package groups

import (
	"reflect"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/subgroup"
)

func officialEntries() []Entry {
	e := func(id int64, gid int64, wd int, subject, sub string) Entry {
		return Entry{ID: id, GroupID: gid, Weekday: wd, Starts: "10:00", Ends: "11:50", Subject: subject, Kind: "lab", Parity: "every", Subgroup: sub}
	}
	return []Entry{
		e(1, 7, 1, "Python тілінде программалау", "A"),
		e(2, 7, 3, "Python тілінде программалау", "B"),
		e(3, 7, 2, "C / C ++ машиналық - бағытталған бағдарламалау", "A"),
		e(4, 7, 4, "C / C ++ машиналық - бағытталған бағдарламалау", "B"),
		e(5, 7, 0, "Математика", ""),
		e(6, 8, 3, "Python тілінде программалау", ""), // a manual group's class: never touched
	}
}

func ids(es []Entry) []int64 {
	out := []int64{}
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

func TestFilterSubgroup(t *testing.T) {
	in := officialEntries()
	py := "Python тілінде программалау"

	// not chosen: everything stays, the subgroup classes keep their tag
	got := FilterSubgroup(in, 7, subgroup.Choice{})
	if !reflect.DeepEqual(ids(got), []int64{1, 2, 3, 4, 5, 6}) || got[0].Subgroup != "A" || got[1].Subgroup != "B" {
		t.Fatalf("undecided: %v %+v", ids(got), got)
	}
	// А: Tuesday / Wednesday stay, Thursday / Friday go; the kept ones lose the tag; plain and manual classes stay
	got = FilterSubgroup(in, 7, subgroup.Choice{All: "A"})
	if !reflect.DeepEqual(ids(got), []int64{1, 3, 5, 6}) || got[0].Subgroup != "" || got[1].Subgroup != "" {
		t.Fatalf("A: %v %+v", ids(got), got)
	}
	// Б, and the same choice written with the other scheme
	for _, all := range []string{"B", "2"} {
		if got = FilterSubgroup(in, 7, subgroup.Choice{All: all}); !reflect.DeepEqual(ids(got), []int64{2, 4, 5, 6}) {
			t.Fatalf("%s: %v", all, ids(got))
		}
	}
	// a per-subject override: Python as А while the default is Б
	c := subgroup.Choice{All: "B", Subjects: map[string]string{subgroup.SubjectKey(py): "A"}}
	if got = FilterSubgroup(in, 7, c); !reflect.DeepEqual(ids(got), []int64{1, 4, 5, 6}) {
		t.Fatalf("override: %v", ids(got))
	}
	// an override only: the other subject stays undecided (both, tagged)
	c = subgroup.Choice{Subjects: map[string]string{subgroup.SubjectKey(py): "B"}}
	got = FilterSubgroup(in, 7, c)
	if !reflect.DeepEqual(ids(got), []int64{2, 3, 4, 5, 6}) || got[0].Subgroup != "" || got[1].Subgroup != "A" {
		t.Fatalf("override only: %v %+v", ids(got), got)
	}
	// the input is not modified
	if !reflect.DeepEqual(in, officialEntries()) {
		t.Fatal("FilterSubgroup changed its input")
	}
	// another group id: nothing of the official group is filtered
	if got = FilterSubgroup(in, 99, subgroup.Choice{All: "A"}); len(got) != len(in) {
		t.Fatal("filtered a group that is not the official one")
	}
}

func TestOfficialSubgroupInfo(t *testing.T) {
	in := officialEntries()
	if OfficialSubgroupInfo(in[4:], 7, subgroup.Choice{}) != nil {
		t.Fatal("a group without subgroup classes needs no chooser")
	}
	info := OfficialSubgroupInfo(in, 7, subgroup.Choice{All: "A", Subjects: map[string]string{"x": "B"}})
	if info == nil || !reflect.DeepEqual(info.Options, []string{"A", "B"}) || len(info.Subjects) != 2 || info.Choice.All != "A" || info.Choice.Subjects["x"] != "B" {
		t.Fatalf("%+v", info)
	}
	for _, s := range info.Subjects {
		if !reflect.DeepEqual(s.Subs, []string{"A", "B"}) || s.Key != subgroup.SubjectKey(s.Name) {
			t.Fatalf("subject %+v", s)
		}
	}
	// the classes marked 1 / 2 on one sheet and А / Б on another are the same two subgroups
	mixed := []Entry{{GroupID: 7, Subject: "Физика", Subgroup: "1"}, {GroupID: 7, Subject: "Физика", Subgroup: "B"}, {GroupID: 7, Subject: "Химия", Subgroup: "A"}}
	if info = OfficialSubgroupInfo(mixed, 7, subgroup.Choice{}); len(info.Options) != 2 {
		t.Fatalf("options %v", info.Options)
	}
}

func TestSubgroupLabelAndTitle(t *testing.T) {
	for in, want := range map[string]string{"A": "А", "B": "Б", "C": "В", "1": "1", "2": "2"} {
		if got := SubgroupLabel(in); got != want {
			t.Errorf("SubgroupLabel(%q) = %q", in, got)
		}
	}
	if got := (Entry{Subject: "Физика", Subgroup: "B"}).Title(); got != "Физика (Б)" {
		t.Errorf("title %q", got)
	}
	if got := (Entry{Subject: "Физика"}).Title(); got != "Физика" {
		t.Errorf("title %q", got)
	}
}
