package chat

import (
	"strings"
	"testing"
)

func TestMemesFile(t *testing.T) {
	list, ex, err := Memes()
	if err != nil {
		t.Fatal(err)
	}
	active := 0
	seen := map[string]bool{}
	for _, m := range list {
		if m.Phrase == "" || m.Added == "" || seen[m.Phrase] {
			t.Errorf("bad or duplicate entry %+v", m)
		}
		seen[m.Phrase] = true
		if len([]rune(m.Phrase)) > 60 {
			t.Errorf("%q: catchphrases only, not lyrics or long quotes", m.Phrase)
		}
		if m.Active {
			active++
		}
	}
	if active < 5 || len(ex) < 5 || len(ex) > 8 {
		t.Fatalf("active %d, examples %d", active, len(ex))
	}
	for _, off := range []string{"Зарплату выдают кукишами", "Пухосос купить", "Блути-фрути"} {
		for _, m := range list {
			if m.Phrase == off && m.Active {
				t.Errorf("%q must stay inactive", off)
			}
		}
	}
}

func TestToneBlock(t *testing.T) {
	if ToneBlock("сессия", Tone{}) != "" {
		t.Fatal("tone block without the fun tone")
	}
	b := ToneBlock("Сессияны жабамын, дедлайн ертең", Tone{Fun: true})
	if !strings.Contains(b, "at most ONE") || !strings.Contains(b, "facts") || strings.Count(b, "«") > 2*MaxMemes+20 {
		t.Fatalf("block: %s", b)
	}
	if strings.Contains(b, "кукишами") || strings.Contains(b, "Пухосос") {
		t.Fatal("an inactive phrase offered")
	}
	if n := len(pickMemes("сессия дедлайн экзамен ертең platonus тағы", false, nil)); n > MaxMemes {
		t.Fatalf("%d phrases", n)
	}
	for _, m := range pickMemes("сессияны жабамын, Асан туралы", true, nil) {
		if m.NeverAboutPerson {
			t.Fatalf("%q offered about a person", m.Phrase)
		}
	}
}
