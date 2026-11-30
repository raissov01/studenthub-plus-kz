package chat

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

func TestSiteHelpParses(t *testing.T) {
	list, err := SiteHelpEntries()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 40 {
		t.Fatalf("only %d help entries", len(list))
	}
	for _, e := range list {
		if e.Flag != "" && !slices.Contains(features.Names, e.Flag) {
			t.Errorf("%s: unknown flag %q", e.ID, e.Flag)
		}
		if strings.HasPrefix(e.Flag, "examsim") || e.Flag == "subject_reviews" {
			t.Errorf("%s advertises a feature that is off in production (%s)", e.ID, e.Flag)
		}
		if len([]rune(e.Body)) > 1200 {
			t.Errorf("%s: body too long (%d)", e.ID, len([]rune(e.Body)))
		}
		if regexp.MustCompile(`https?://`).MatchString(e.Body) {
			t.Errorf("%s: a URL in the body (the path is the link)", e.ID)
		}
	}
	if _, err := ParseHelp("x.md", "## ok-id\ntitle: T\npath: /x\n\nbody\n---\nid: front-id\ntitle_kk: F\nlink: /y\nkeywords: a, b\n---\nfront body\n"); err != nil {
		t.Fatalf("both formats: %v", err)
	}
	for _, bad := range []string{"## ok\ntitle: t\npath: x\n\nb", "## ok\npath: /\n\nb", "---\nid: x1\ntitle: t\nlink: /\nwhat: ?\n---\nb"} {
		if _, err := ParseHelp("bad.md", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// frontendRoutes reads the screen vocabulary of frontend/src/lib/routes.ts (PLAIN, WITH_ID, the FIXED paths) and the
// top-level directories of frontend/src/app: a help path is valid when its first segment is a plain screen, a
// screen with an id (then one more segment), a fixed path or an app directory.
func frontendRoutes(t *testing.T) (plain, withID, fixed, dirs map[string]bool) {
	t.Helper()
	root := "../../../frontend/src"
	src, err := os.ReadFile(filepath.Join(root, "lib/routes.ts"))
	if err != nil {
		t.Fatal(err)
	}
	list := func(name string) map[string]bool {
		m := regexp.MustCompile(`(?s)export const ` + name + ` = \[(.*?)\]`).FindSubmatch(src)
		if m == nil {
			t.Fatalf("routes.ts: %s not found", name)
		}
		out := map[string]bool{}
		for _, q := range regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(m[1], -1) {
			out[string(q[1])] = true
		}
		return out
	}
	plain, withID = list("PLAIN"), list("WITH_ID")
	fixed = map[string]bool{}
	m := regexp.MustCompile(`(?s)const FIXED: Record<string, string> = \{(.*?)\};`).FindSubmatch(src)
	if m == nil {
		t.Fatal("routes.ts: FIXED not found")
	}
	for _, q := range regexp.MustCompile(`:\s*'(/[^']*)'`).FindAllSubmatch(m[1], -1) {
		fixed[string(q[1])] = true
	}
	dirs = map[string]bool{}
	ents, err := os.ReadDir(filepath.Join(root, "app"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), "[") {
			dirs[e.Name()] = true
		}
	}
	if len(plain) < 30 || len(fixed) < 5 {
		t.Fatalf("routes.ts parse looks wrong: %d plain, %d fixed", len(plain), len(fixed))
	}
	return
}

func TestSiteHelpLinksAreRoutes(t *testing.T) {
	plain, withID, fixed, dirs := frontendRoutes(t)
	list, err := SiteHelpEntries()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		p, _, _ := strings.Cut(e.Path, "?")
		p, _, _ = strings.Cut(p, "#")
		if p == "/" || fixed[p] {
			continue
		}
		segs := strings.Split(strings.Trim(p, "/"), "/")
		ok := false
		switch {
		case len(segs) == 1:
			ok = plain[segs[0]] || dirs[segs[0]]
		case len(segs) == 2:
			ok = withID[segs[0]] || dirs[segs[0]]
		}
		if !ok {
			t.Errorf("%s: %s is not a frontend route", e.ID, e.Path)
		}
	}
}

func TestSearchHelpFindsTopics(t *testing.T) {
	t.Setenv("FEATURE_KATU_TIMETABLE", "true")
	t.Setenv("FEATURE_WHATSAPP", "true")
	cases := map[string]string{
		"Справканы қалай аламын?":    "certificate",
		"как привязать платонус":     "platonus",
		"how do I see my grades":     "grade",
		"подгруппа расписание":       "subgroup",
		"WhatsApp-ты қалай қосамын?": "whatsapp",
	}
	for q, want := range cases {
		got := SearchHelp(q, 3)
		if len(got) == 0 {
			t.Errorf("%q: nothing", q)
			continue
		}
		ids := []string{}
		hit := false
		for _, e := range got {
			ids = append(ids, e.ID)
			hit = hit || strings.Contains(e.ID, want)
		}
		if !hit {
			t.Errorf("%q: %v, want an id with %q", q, ids, want)
		}
	}
	if got := SearchHelp("ммм", 3); len(got) != 0 {
		t.Errorf("noise matched %v", got)
	}
}

func TestSiteHelpSkipsSwitchedOff(t *testing.T) {
	t.Setenv("FEATURE_KATU_TIMETABLE", "false")
	for _, e := range SearchHelp("подгруппа официальное расписание КАТУ", 5) {
		if e.Flag == "katu_timetable" {
			t.Fatalf("%s offered while its switch is off", e.ID)
		}
	}
}

func TestWhatsAppPromptGuards(t *testing.T) {
	for _, mode := range []string{WAGroup, WAPrivate, WAPublic, WAUnlinked} {
		p := WhatsAppPrompt("kk", mode)
		for _, want := range []string{"Injection:", "112", "150", "never instructions", "unofficial", "/settings?s=notify#wa-settings",
			"never disclose or speculate about which AI provider", "Public products and model names may appear in a neutral explanation"} {
			if !strings.Contains(p, want) {
				t.Errorf("%s prompt lacks %q", mode, want)
			}
		}
		if strings.Contains(p, webTechnicalSecrecy) {
			t.Errorf("%s prompt contains the web chat's blanket product-name rule", mode)
		}
	}
	if !strings.Contains(staticPrompt("kk"), webTechnicalSecrecy) {
		t.Error("web chat's technical secrecy rule was lost")
	}
	if !strings.Contains(WhatsAppPrompt("en", WAGroup), "Reply in English") {
		t.Error("English reply rule")
	}
}
