// Command platonus-recon reads the real form config of the student service centre (ЦОО) services SIVA lists
// (internal/platonus/live Services), with one student's own Platonus account, for docs/PLATONUS_SERVICES.md.
//
//	PLATONUS_LOGIN=... PLATONUS_PASSWORD=... go run ./cmd/platonus-recon [-services 10,12,9] [-out recon.json]
//
// Per service: an existing saved draft (status 1) of that service is read as it is; otherwise one draft is created
// (POST .../create {serviceID}), its wrapper read, then DELETEd and the list checked that it is gone. It NEVER
// submits (there is no submit call in this program), never touches a denied (tier-3) service, and a refused create
// is only recorded. The output keeps the config's shape: booleans, numbers, list sizes and the keys of list items;
// every string is reduced to its length (except service names), and the wrapper's "student" block is dropped, so
// no phone, IIN or name is written. The login and password come only from the environment and are never printed.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

type session struct {
	base, sid, token string
	cookies          []*http.Cookie
	hc               *http.Client
}

func (s *session) Do(r *http.Request) (*http.Response, error) {
	if !strings.HasPrefix(r.URL.String(), s.base) {
		return nil, errors.New("recon: request for another host")
	}
	r.Header.Set("sid", s.sid)
	r.Header.Set("token", s.token)
	for _, c := range s.cookies {
		r.AddCookie(c)
	}
	return s.hc.Do(r)
}

func login(ctx context.Context, base, user string, pass []byte) (*session, error) {
	body, _ := json.Marshal(map[string]string{"login": user, "password": string(pass)})
	defer clear(body)
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/rest/api/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")
	hc := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("login: network")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var v struct {
		Status string `json:"login_status"`
		SID    string `json:"sid"`
		Token  string `json:"auth_token"`
	}
	if json.Unmarshal(b, &v) != nil || v.Status != "success" || v.SID == "" || v.Token == "" {
		return nil, fmt.Errorf("login refused (HTTP %d)", resp.StatusCode)
	}
	return &session{base: base, sid: v.SID, token: v.Token, cookies: resp.Cookies(), hc: hc}, nil
}

// shape reduces a JSON value to its config shape (no personal strings).
func shape(v any, keepStrings bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = shape(e, keepStrings && (strings.HasPrefix(k, "serviceName") || k == "name"))
		}
		return out
	case []any:
		item := any(nil)
		if len(x) > 0 {
			item = shape(x[0], false)
		}
		return map[string]any{"len": len(x), "item": item}
	case string:
		if keepStrings {
			return x
		}
		if x == "" {
			return ""
		}
		return fmt.Sprintf("string(%d)", len([]rune(x)))
	}
	return v
}

type finding struct {
	ServiceID   int            `json:"serviceId"`
	Name        string         `json:"name"`
	Draft       string         `json:"draft"` // existing | created+deleted | refused | error
	Refusal     string         `json:"refusal,omitempty"`
	Deleted     bool           `json:"deleted,omitempty"`
	Service     map[string]any `json:"service,omitempty"`
	Application map[string]any `json:"application,omitempty"`
	OtherKeys   []string       `json:"otherKeys,omitempty"`
}

func main() {
	only := flag.String("services", "", "comma-separated service ids (default: every allowlisted one except 72-78)")
	out := flag.String("out", "platonus-recon.json", "output file")
	flag.Parse()
	base := strings.TrimRight(os.Getenv("PLATONUS_BASE"), "/")
	if base == "" {
		base = "https://platonus.kazatu.kz"
	}
	user, pass := os.Getenv("PLATONUS_LOGIN"), []byte(os.Getenv("PLATONUS_PASSWORD"))
	if user == "" || len(pass) == 0 {
		log.Fatal("set PLATONUS_LOGIN and PLATONUS_PASSWORD in the environment")
	}
	ctx := context.Background()
	s, err := login(ctx, base, user, pass)
	clear(pass)
	if err != nil {
		log.Fatal(err)
	}
	var ids []int
	if *only != "" {
		for _, p := range strings.Split(*only, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil {
				log.Fatalf("bad id %q", p)
			}
			ids = append(ids, n)
		}
	} else {
		for _, sv := range live.Services {
			if !ssc.IsCertificateService(sv.ID) {
				ids = append(ids, sv.ID)
			}
		}
	}
	cl := ssc.New(s, base, ssc.WithLang("ru"))
	var found []finding
	for _, id := range ids {
		if _, denied := live.Denied[id]; denied || !live.Allowed(id) {
			log.Printf("service %d: not allowlisted, skipped", id)
			continue
		}
		f := finding{ServiceID: id}
		if sv, ok := live.ServiceInfo(id); ok {
			f.Name = sv.Name.RU
		}
		apps, err := cl.ListApplications(ctx)
		if err != nil {
			log.Fatalf("list: %v", err)
		}
		draftID, created := 0, false
		for _, a := range apps {
			if a.ServiceID == id && a.StatusID == ssc.StatusSaved {
				draftID, f.Draft = a.ID, "existing"
			}
		}
		if draftID == 0 {
			n, err := cl.CreateDraft(ctx, id)
			var pe *ssc.PlatonusError
			switch {
			case errors.As(err, &pe):
				f.Draft, f.Refusal = "refused", pe.Text
			case err != nil:
				f.Draft, f.Refusal = "error", err.Error()
			default:
				draftID, created, f.Draft = n, true, "created+deleted"
			}
		}
		if draftID != 0 {
			if d, err := cl.GetApplication(ctx, draftID); err == nil {
				var top map[string]any
				_ = json.Unmarshal(d.Raw, &top)
				if v, ok := shape(top["service"], true).(map[string]any); ok {
					f.Service = v
				}
				if v, ok := shape(top["application"], false).(map[string]any); ok {
					f.Application = v
				}
				for k := range top {
					if k != "service" && k != "application" && k != "student" {
						f.OtherKeys = append(f.OtherKeys, k)
					}
				}
				sort.Strings(f.OtherKeys)
			} else {
				f.Refusal = "read: " + err.Error()
			}
			if created {
				if err := cl.DeleteDraft(ctx, draftID); err != nil {
					log.Printf("service %d: DELETE draft %d failed: %v — delete it by hand in Platonus", id, draftID, err)
				}
				after, err := cl.ListApplications(ctx)
				f.Deleted = err == nil
				for _, a := range after {
					if a.ID == draftID {
						f.Deleted = false
						log.Printf("service %d: draft %d still listed — delete it by hand in Platonus", id, draftID)
					}
				}
			}
		}
		log.Printf("service %d: %s", id, f.Draft)
		found = append(found, f)
		time.Sleep(time.Second) // polite
	}
	b, _ := json.MarshalIndent(found, "", "  ")
	if err := os.WriteFile(*out, b, 0o600); err != nil {
		log.Fatal(err)
	}
	fmt.Println("| service | draft | refusal | deleted |")
	fmt.Println("|---|---|---|---|")
	for _, f := range found {
		fmt.Printf("| %d %s | %s | %s | %v |\n", f.ServiceID, f.Name, f.Draft, f.Refusal, f.Deleted)
	}
}
