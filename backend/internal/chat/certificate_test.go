package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

// hooks installs the Platonus hooks for one test: enabled/active for a signed-in user, and counts drafts.
func hooks(t *testing.T, signedIn, enabled, active bool) *int {
	t.Helper()
	drafts := 0
	oldTool, oldDraft, oldUser := CertTool, CertDraft, currentUser
	t.Cleanup(func() { CertTool, CertDraft, currentUser = oldTool, oldDraft, oldUser })
	currentUser = func(*http.Request) *auth.User {
		if !signedIn {
			return nil
		}
		return &auth.User{ID: 7}
	}
	CertTool = func(_ context.Context, u *auth.User) (bool, bool, bool) {
		return enabled, u != nil && active, u != nil && active
	}
	CertDraft = func(u *auth.User, args json.RawMessage) (any, error) {
		drafts++
		var a map[string]any
		_ = json.Unmarshal(args, &a)
		return map[string]any{"orgName": a["orgName"], "languages": []int{2}, "orgType": 3}, nil
	}
	return &drafts
}

const toolReply = `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function",
	"function":{"name":"prepare_certificate","arguments":"{\"languages\":[\"kz\"],\"orgName\":\"Halyk Bank\",\"region\":\"Астана\"}"}}]}}]}`

func TestCertificateToolReturnsADraftOnly(t *testing.T) {
	u := newUpstream(t)
	t.Setenv("FEATURE_ASSISTANT_TOOLS", "false") // isolate the certificate tool from the public-info tools

	drafts := hooks(t, true, true, true)
	u.reply = toolReply
	r := post(t, "10.1.0.1", map[string]any{"lang": "kk", "messages": []any{user("Halyk Bank-ке анықтама керек, қазақша")}})
	if r.code != 200 {
		t.Fatalf("%d %v", r.code, r.body)
	}
	got := u.last(t)
	tools, _ := got["tools"].([]any)
	if len(tools) != 1 || got["tool_choice"] != "auto" || !strings.Contains(fmtJSON(tools), "prepare_certificate") {
		t.Fatalf("tools not offered: %v", got["tools"])
	}
	action, _ := r.body["action"].(map[string]any)
	draft, _ := action["draft"].(map[string]any)
	if action["type"] != "platonus_certificate" || draft["orgName"] != "Halyk Bank" || *drafts != 1 {
		t.Fatalf("action %v", r.body)
	}
	if txt, _ := r.body["text"].(string); !strings.Contains(txt, "растаңыз") {
		t.Fatalf("text %q", txt)
	}
}

func TestCertificateToolOnlyForActiveLink(t *testing.T) {
	for _, c := range []struct {
		name                      string
		signedIn, enabled, active bool
		hint                      string
	}{
		{"anonymous", false, true, false, "connects Platonus in Settings"},
		{"no link", true, true, false, "connects Platonus in Settings"},
		{"switched off", true, false, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := newUpstream(t)
			t.Setenv("FEATURE_ASSISTANT_TOOLS", "false")
			drafts := hooks(t, c.signedIn, c.enabled, c.active)
			u.reply = toolReply // even if the model tried, no draft comes back
			r := post(t, "10.2.0.1", map[string]any{"lang": "ru", "messages": []any{user("нужна справка")}})
			got := u.last(t)
			if _, ok := got["tools"]; ok {
				t.Fatal("tools offered")
			}
			if _, ok := r.body["action"]; ok || *drafts != 0 {
				t.Fatalf("draft returned: %v", r.body)
			}
			var sysB strings.Builder
			for _, m := range got["messages"].([]any) {
				mm := m.(map[string]any)
				if mm["role"] == "system" {
					sysB.WriteString(mm["content"].(string))
				}
			}
			sys := sysB.String()
			if c.hint == "" && strings.Contains(sys, "справка") && strings.Contains(sys, "Settings") {
				t.Fatalf("a certificate hint leaked while switched off: %s", sys)
			}
			if c.hint != "" && !strings.Contains(sys, c.hint) {
				t.Fatalf("no hint: %s", sys)
			}
		})
	}
}

func fmtJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
