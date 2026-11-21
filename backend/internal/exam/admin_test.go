package exam

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

type importResp struct {
	BatchID int64       `json:"batch_id"`
	FormID  int64       `json:"form_id"`
	Stats   ImportStats `json:"stats"`
}

func TestImportValidationKeyCheckAndPublishGate(t *testing.T) {
	admin := newUser(t, "admin")
	student := newUser(t, "student")
	slug := fmt.Sprintf("gate-%d", time.Now().UnixNano()%1e9)
	b := fixture(slug, 3)
	b.Sections[0].Modules[0].Groups[0].Items[2].QAFlags = []string{"math_garbled"}
	b.Sections[0].Modules[0].Groups[0].Items[2].QAReasons = map[string]string{"math_garbled": "unbalanced braces in option C"}
	b.Sections[0].Modules[0].Groups[0].Items[0].KeyChecked = true // never trusted
	raw, _ := json.Marshal(b)

	if w := do(t, "POST", "/api/admin/exam/imports", student, "", raw); w.Code != 403 {
		t.Fatalf("student import: %d", w.Code)
	}
	// invalid bundle: 422 with the full error list, nothing written
	bad := fixture(slug, 3)
	bad.Form.RightsNote = ""
	bad.Sections[1].Modules[0].Groups[0].Items[0].Key = json.RawMessage(`{"answer":"Q"}`)
	badRaw, _ := json.Marshal(bad)
	w := do(t, "POST", "/api/admin/exam/imports", admin, "", badRaw)
	if w.Code != 422 || errCode(w) != "bad_bundle" || !strings.Contains(w.Body.String(), "rights_note_required") ||
		!strings.Contains(w.Body.String(), "answer_not_an_option") {
		t.Fatalf("bad bundle: %d %s", w.Code, w.Body)
	}
	if n := scalar[int](t, "select count(*) from exam_forms where slug = $1", slug); n != 0 {
		t.Fatalf("invalid bundle wrote %d forms", n)
	}
	if w := do(t, "POST", "/api/admin/exam/imports", admin, "", `{"format":"exam-bundle/1","exam":"sat","form":{"sluggg":"x"}}`); w.Code != 422 {
		t.Fatalf("unknown field: %d", w.Code)
	}

	w = do(t, "POST", "/api/admin/exam/imports", admin, "", raw)
	if w.Code != 201 {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	imp := decode[importResp](t, w)
	if imp.Stats.Items != 6 || imp.Stats.Flagged != 1 {
		t.Fatalf("stats: %+v", imp.Stats)
	}
	if n := scalar[int](t, "select count(*) from exam_items where form_id = $1 and key_checked_at is not null", imp.FormID); n != 0 {
		t.Fatalf("bundle marked %d keys checked", n)
	}
	if note := scalar[string](t, `select v.note from exam_item_reviews v join exam_items i on i.id = v.item_id
		where i.form_id = $1 and v.action = 'flag'`, imp.FormID); !strings.Contains(note, "unbalanced braces") {
		t.Fatalf("flag reason: %q", note)
	}
	// queue with keys for the admin
	w = do(t, "GET", fmt.Sprintf("/api/admin/exam/forms/%d/items?status=flagged", imp.FormID), admin, "", nil)
	q := decode[struct {
		Items []AdminItem `json:"items"`
	}](t, w)
	if len(q.Items) != 1 || q.Items[0].FlagNote == nil || !strings.Contains(string(q.Items[0].Key), "answer") {
		t.Fatalf("flagged queue: %s", w.Body)
	}
	// a draft form is invisible to students
	if w := do(t, "GET", fmt.Sprintf("/api/exam/forms/%d", imp.FormID), student, "", nil); w.Code != 404 {
		t.Fatalf("draft visible: %d", w.Code)
	}
	if w := do(t, "POST", fmt.Sprintf("/api/exam/forms/%d/attempts", imp.FormID), student, "", map[string]any{"agreed": true, "session_id": uuid()}); w.Code != 404 {
		t.Fatalf("attempt on a draft: %d", w.Code)
	}

	// publish gate: refused while any item is unchecked
	publish := func() *string {
		w := do(t, "POST", fmt.Sprintf("/api/admin/exam/forms/%d/publish", imp.FormID), admin, "", nil)
		if w.Code == 200 {
			return nil
		}
		c := errCode(w)
		return &c
	}
	if c := publish(); c == nil || *c != "form_unreviewed" {
		t.Fatalf("publish unchecked: %v", c)
	}
	w = do(t, "GET", fmt.Sprintf("/api/admin/exam/forms/%d", imp.FormID), admin, "", nil)
	tree := decode[struct {
		Items []AdminItem `json:"items"`
	}](t, w)
	// fix a key in the draft (optimistic lock), then check every key but one
	first := tree.Items[0]
	if w := do(t, "PATCH", fmt.Sprintf("/api/admin/exam/items/%d", first.ID), admin, "", map[string]any{"key": map[string]any{"answer": "E"},
		"updated_at": first.UpdatedAt.Add(-time.Second)}); errCode(w) != "version_conflict" {
		t.Fatalf("stale edit: %d %s", w.Code, w.Body)
	}
	if w := do(t, "PATCH", fmt.Sprintf("/api/admin/exam/items/%d", first.ID), admin, "", map[string]any{"key": map[string]any{"answer": "Q"},
		"updated_at": first.UpdatedAt}); w.Code != 422 {
		t.Fatalf("invalid key edit: %d %s", w.Code, w.Body)
	}
	if w := do(t, "PATCH", fmt.Sprintf("/api/admin/exam/items/%d", first.ID), admin, "", map[string]any{"key": map[string]any{"answer": "E"},
		"updated_at": first.UpdatedAt}); w.Code != 200 {
		t.Fatalf("edit: %d %s", w.Code, w.Body)
	}
	for _, it := range tree.Items[:len(tree.Items)-1] {
		if w := do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/key-check", it.ID), admin, "", map[string]any{"note": "ok vs p.2"}); w.Code != 200 {
			t.Fatalf("key-check: %d %s", w.Code, w.Body)
		}
	}
	if c := publish(); c == nil || *c != "form_unreviewed" {
		t.Fatalf("publish with one unchecked: %v", c)
	}
	last := tree.Items[len(tree.Items)-1]
	do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/flag", last.ID), admin, "", map[string]any{"flag": "needs_figure", "on": true})
	do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/key-check", last.ID), admin, "", nil)
	if n := scalar[int](t, "select cardinality(qa_flags) from exam_items where id = $1", last.ID); n != 0 {
		t.Fatalf("key-check kept flags: %d", n)
	}
	// re-flagging takes the approval back
	do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/flag", last.ID), admin, "", map[string]any{"flag": "bad_key", "on": true})
	if c := publish(); c == nil || *c != "form_unreviewed" {
		t.Fatalf("publish with a flagged item: %v", c)
	}
	do(t, "POST", fmt.Sprintf("/api/admin/exam/items/%d/key-check", last.ID), admin, "", nil)
	w = do(t, "POST", fmt.Sprintf("/api/admin/exam/forms/%d/validate", imp.FormID), admin, "", nil)
	if !strings.Contains(w.Body.String(), "question_count") || strings.Contains(w.Body.String(), "unapproved") {
		t.Fatalf("validate: %s", w.Body)
	}
	if c := publish(); c != nil {
		t.Fatalf("publish: %s", *c)
	}
	// published content is frozen; key-check/edit refused
	if w := do(t, "PATCH", fmt.Sprintf("/api/admin/exam/items/%d", first.ID), admin, "", map[string]any{"stem": "changed",
		"updated_at": scalar[time.Time](t, "select updated_at from exam_items where id = $1", first.ID)}); errCode(w) != "form_frozen" {
		t.Fatalf("edit after publish: %d %s", w.Code, w.Body)
	}
	// the batch is readable, the form shows up in the admin list
	if w := do(t, "GET", fmt.Sprintf("/api/admin/exam/imports/%d", imp.BatchID), admin, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "committed") {
		t.Fatalf("batch: %d %s", w.Code, w.Body)
	}
	w = do(t, "GET", "/api/admin/exam/forms?exam=sat&status=published", admin, "", nil)
	if !strings.Contains(w.Body.String(), slug) || !strings.Contains(w.Body.String(), `"approved":6`) {
		t.Fatalf("admin forms: %s", w.Body)
	}
	// errata on a draft is refused (drafts are edited with PATCH); archive works
	if w := do(t, "POST", fmt.Sprintf("/api/admin/exam/forms/%d/archive", imp.FormID), admin, "", nil); w.Code != 200 {
		t.Fatalf("archive: %d", w.Code)
	}
	// exam rollout switch
	if w := do(t, "PATCH", "/api/admin/exams/sat", admin, "", map[string]any{"is_live": true}); w.Code != 200 {
		t.Fatalf("patch exam: %d %s", w.Code, w.Body)
	}
	if w := do(t, "PATCH", "/api/admin/exams/sat", student, "", map[string]any{"is_live": false}); w.Code != 403 {
		t.Fatalf("student patch exam: %d", w.Code)
	}
}
