package main

import "testing"

// a hand-imported source is its file name and institute; without an institute a different file of the same name is
// another source, the same file the same one
func TestExamSourceRef(t *testing.T) {
	a := examSourceRef("2 курс ЭКЗ.xlsx", "Инженерно-технический институт", "0123456789abcdef0123")
	if a != "2 курс ЭКЗ.xlsx (Инженерно-технический институт)" {
		t.Fatalf("%q", a)
	}
	if b := examSourceRef("2 курс ЭКЗ.xlsx", "Аграрный институт", "0123456789abcdef0123"); b == a {
		t.Fatal("two institutes' files of one name are one source")
	}
	if examSourceRef("2 курс ЭКЗ.xlsx", "Инженерно-технический институт", "ffff") != a {
		t.Fatal("a corrected file of the same institute must replace its predecessor")
	}
	x := examSourceRef("2 курс ЭКЗ.xlsx", "", "0123456789abcdef0123")
	if x != "2 курс ЭКЗ.xlsx #0123456789ab" || examSourceRef("2 курс ЭКЗ.xlsx", " ", "0123456789abcdef0123") != x {
		t.Fatalf("%q", x)
	}
	if examSourceRef("2 курс ЭКЗ.xlsx", "", "ffffffffffffffff") == x {
		t.Fatal("another file of the same name without an institute is the same source")
	}
}
