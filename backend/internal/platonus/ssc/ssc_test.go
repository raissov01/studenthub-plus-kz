package ssc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type authDoer struct{ calls atomic.Int32 }

func (a *authDoer) Do(r *http.Request) (*http.Response, error) {
	a.calls.Add(1)
	r.Header.Set("sid", "SID")
	r.Header.Set("token", "TOKEN")
	return http.DefaultClient.Do(r)
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// draftFixture turns the issued sample into a freshly created draft.
func draftFixture(t *testing.T, id int) []byte {
	t.Helper()
	var top map[string]any
	if err := json.Unmarshal(fixture(t, "application_issued.json"), &top); err != nil {
		t.Fatal(err)
	}
	app := top["application"].(map[string]any)
	app["applicationID"] = id
	app["currentStatus"] = 1
	app["currentStatusName"] = "Сохранена"
	app["selectedLanguagesIssuedDocument"] = []any{}
	app["documentForRegionCatoId"] = 0
	app["documentForRegionCato"] = ""
	app["documentForRegionOrgType"] = 0
	app["documentForRegionOrgName"] = ""
	b, _ := json.Marshal(top)
	return b
}

func TestListApplications(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/student_service_centre/ssc_application_card/ru/applications" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("sid") != "SID" || r.Header.Get("token") != "TOKEN" {
			t.Error("auth headers from Doer missing")
		}
		w.Write(fixture(t, "applications.json"))
	}))
	defer srv.Close()
	c := New(&authDoer{}, srv.URL)
	apps, err := c.ListApplications(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 5 {
		t.Fatalf("got %d apps", len(apps))
	}
	a := apps[1]
	if a.ID != 900001 || a.CryptID != "FAKEcryptAppIssued01==" || a.ServiceID != 73 || a.StatusID != StatusIssued ||
		a.Status != "Выдана" || !a.OnlineDownloadAllowed || len(a.Languages) != 1 || a.Languages[0] != LangEN || !a.Done() {
		t.Fatalf("bad row %+v", a)
	}
	if apps[0].Done() || len(apps[3].Scans) != 2 || apps[3].Scans[1].DocLang != 2 {
		t.Fatalf("bad rows %+v %+v", apps[0], apps[3])
	}
	if tm, err := ParsePlatTime(a.Created); err != nil || tm.Hour() != 10 || tm.Minute() != 11 {
		t.Fatalf("time %v %v", tm, err)
	}
}

func TestGetApplicationKeepsRawObject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/student_service_centre/ssc_application_card/application/ru" || r.URL.Query().Get("application_id") != "900001" {
			t.Errorf("url %s", r.URL)
		}
		w.Write(fixture(t, "application_issued.json"))
	}))
	defer srv.Close()
	d, err := New(&authDoer{}, srv.URL).GetApplication(context.Background(), 900001)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != 900001 || d.StatusID != StatusIssued || d.CryptID != "FAKEcryptAppIssued01==" || d.RegionCatoID != 1889 ||
		d.RegionOrgType != 3 || !d.ServiceAutomatic || len(d.Templates) != 3 || len(d.History) == 0 || d.Student.FacultyID != 3 {
		t.Fatalf("typed view %+v", d)
	}
	// every field of the inner object must survive a round trip
	var orig struct{ Application map[string]json.RawMessage }
	_ = json.Unmarshal(fixture(t, "application_issued.json"), &orig)
	out, _ := d.ObjectJSON()
	var back map[string]json.RawMessage
	_ = json.Unmarshal(out, &back)
	if len(back) != len(orig.Application) || len(back) < 100 {
		t.Fatalf("round trip lost fields: %d vs %d", len(back), len(orig.Application))
	}
	if tpl, ok := d.TemplateFor(LangKZ); !ok || tpl.CryptFileID != "FAKEtplKZ__slash__000001==" {
		t.Fatalf("kz template %+v", tpl)
	}
}

type fakeServer struct {
	t                      *testing.T
	creates, submits, gets atomic.Int32
	submitReply            string
	submitted              map[string]json.RawMessage
	submitQuery            string
	createReply            string
	statusAfterSubmit      int
	lastCreateBody         string
	noStudentIDs           bool
}

func (f *fakeServer) handler() http.Handler {
	const p = "/rest/student_service_centre/ssc_application_card/"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == p+"application/ru/create":
			f.creates.Add(1)
			b, _ := io.ReadAll(r.Body)
			f.lastCreateBody = string(b)
			if f.createReply != "" {
				w.Write([]byte(f.createReply))
				return
			}
			w.Write([]byte(`{"application_id":900777,"message":{"message":"ok","messageType":4}}`))
		case r.Method == "GET" && r.URL.Path == p+"application/ru":
			f.gets.Add(1)
			if f.submits.Load() > 0 && f.statusAfterSubmit != 0 {
				var top map[string]any
				_ = json.Unmarshal(draftFixture(f.t, 900777), &top)
				top["application"].(map[string]any)["currentStatus"] = f.statusAfterSubmit
				top["application"].(map[string]any)["currentStatusName"] = "Выполнена"
				b, _ := json.Marshal(top)
				w.Write(b)
				return
			}
			b := draftFixture(f.t, 900777)
			if f.noStudentIDs {
				var top map[string]any
				_ = json.Unmarshal(b, &top)
				st := top["student"].(map[string]any)
				st["facultyID"], st["cafedraID"], st["professionID"] = 0, 0, 0
				b, _ = json.Marshal(top)
			}
			w.Write(b)
		case r.Method == "POST" && r.URL.Path == p+"application/ru/submit":
			f.submits.Add(1)
			f.submitQuery = r.URL.RawQuery
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &f.submitted)
			w.Write([]byte(f.submitReply))
		default:
			f.t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	})
}

func goodReq() CertificateRequest {
	return CertificateRequest{
		ServiceID: ServiceBusinessIT, Languages: []int{LangRU, LangEN},
		RegionCatoID: 1889, RegionCato: "710000000 г.Астана", OrgType: 3, OrgName: "  Тестовая организация ",
		FacultyID: 3, CafedraID: 46, ProfessionID: 465,
	}
}

func TestCreateCertificateFlow(t *testing.T) {
	f := &fakeServer{t: t, submitReply: `{"message":{"message":"Заявка подана","messageType":4}}`, statusAfterSubmit: StatusCompleted}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	res, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), goodReq())
	if err != nil {
		t.Fatal(err)
	}
	if f.creates.Load() != 1 || f.submits.Load() != 1 {
		t.Fatalf("creates=%d submits=%d", f.creates.Load(), f.submits.Load())
	}
	if f.lastCreateBody != `{"serviceID":73}` {
		t.Fatalf("create body %s", f.lastCreateBody)
	}
	if f.submitQuery != "acknowledged=false" {
		t.Fatalf("query %q", f.submitQuery)
	}
	if res.ApplicationID != 900777 || res.StatusID != StatusCompleted || res.Message != "Заявка подана" {
		t.Fatalf("result %+v", res)
	}
	s := f.submitted
	eq := func(k, want string) {
		t.Helper()
		if got := string(s[k]); got != want {
			t.Errorf("%s = %s, want %s", k, got, want)
		}
	}
	eq("selectedLanguagesIssuedDocument", "[1,3]")
	eq("documentForRegionCatoId", "1889")
	eq("documentForRegionCato", `"710000000 г.Астана"`)
	eq("documentForRegionOrgType", "3")
	eq("documentForRegionOrgName", `"Тестовая организация"`)
	eq("facultyID", "3")
	eq("cafedraID", "46")
	eq("professionID", "465")
	eq("applicationID", "900777")
	if len(s) < 100 {
		t.Errorf("submit body is not the whole object: %d fields", len(s))
	}
}

func TestCreateCertificateSubmitErrorNoRetry(t *testing.T) {
	f := &fakeServer{t: t, submitReply: `{"message":{"message":"Нельзя подавать более одной справки","messageType":1}}`}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	res, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), goodReq())
	var pe *PlatonusError
	if !errors.As(err, &pe) || pe.Text != "Нельзя подавать более одной справки" {
		t.Fatalf("err = %v", err)
	}
	if res.ApplicationID != 900777 {
		t.Errorf("draft id must be reported: %+v", res)
	}
	if f.creates.Load() != 1 || f.submits.Load() != 1 {
		t.Fatalf("creates=%d submits=%d (no retry allowed)", f.creates.Load(), f.submits.Load())
	}
}

func TestCreateCertificateCreateRejected(t *testing.T) {
	f := &fakeServer{t: t, createReply: `{"application_id":0,"message":{"message":"Услуга недоступна","messageType":1}}`}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	_, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), goodReq())
	var pe *PlatonusError
	if !errors.As(err, &pe) || pe.Text != "Услуга недоступна" {
		t.Fatalf("err = %v", err)
	}
	if f.creates.Load() != 1 || f.submits.Load() != 0 {
		t.Fatalf("creates=%d submits=%d", f.creates.Load(), f.submits.Load())
	}
}

func TestCreateCertificateHTTPErrorNoRetry(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(500)
	}))
	defer srv.Close()
	_, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), goodReq())
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 500 || n.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, n.Load())
	}
}

func TestCreateCertificateValidationMakesNoRequests(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n.Add(1) }))
	defer srv.Close()
	c := New(&authDoer{}, srv.URL)
	bad := []func(*CertificateRequest){
		func(r *CertificateRequest) { r.ServiceID = 8 },
		func(r *CertificateRequest) { r.ServiceID = 27 },
		func(r *CertificateRequest) { r.Languages = nil },
		func(r *CertificateRequest) { r.Languages = []int{4} },
		func(r *CertificateRequest) { r.Languages = []int{1, 1} },
		func(r *CertificateRequest) { r.RegionCatoID = 0 },
		func(r *CertificateRequest) { r.OrgName = "  " },
		func(r *CertificateRequest) { r.OrgType = 0 },
		func(r *CertificateRequest) { r.FacultyID = -1 },
	}
	for i, mut := range bad {
		r := goodReq()
		mut(&r)
		if _, err := c.CreateCertificate(context.Background(), r); err == nil {
			t.Errorf("case %d: expected validation error", i)
		}
	}
	if n.Load() != 0 {
		t.Fatalf("%d requests were made for invalid input", n.Load())
	}
}

func TestWaitIssued(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := polls.Add(1)
		st := 4
		if n >= 3 {
			st = 6
		}
		_, _ = w.Write([]byte(`{"applications":[{"id":5,"status_id":` + string(rune('0'+st)) + `,"status":"x"}]}`))
	}))
	defer srv.Close()
	c := New(&authDoer{}, srv.URL, WithPollInterval(5*time.Millisecond))
	a, err := c.WaitIssued(context.Background(), 5, 2*time.Second)
	if err != nil || a.StatusID != StatusIssued || polls.Load() != 3 {
		t.Fatalf("a=%+v err=%v polls=%d", a, err, polls.Load())
	}
}

func TestWaitIssuedTimeoutAndRejected(t *testing.T) {
	status := atomic.Int32{}
	status.Store(4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"applications":[{"id":5,"status_id":` + string(rune('0'+status.Load())) + `}]}`))
	}))
	defer srv.Close()
	c := New(&authDoer{}, srv.URL, WithPollInterval(5*time.Millisecond))
	if _, err := c.WaitIssued(context.Background(), 5, 40*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Fatalf("want timeout, got %v", err)
	}
	status.Store(7)
	if _, err := c.WaitIssued(context.Background(), 5, time.Second); !errors.Is(err, ErrApplicationFailed) {
		t.Fatalf("want failed, got %v", err)
	}
}

func TestDownloadReadyDoc(t *testing.T) {
	pdf := []byte("%PDF-1.7\nfake")
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.RawQuery
		if strings.Contains(r.URL.Path, "FAKEtplEN") {
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", `attachment; filename="spravka.pdf"`)
			w.Write(pdf)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>login</html>"))
	}))
	defer srv.Close()
	c := New(&authDoer{}, srv.URL)
	d, err := parseDetail(fixture(t, "application_issued.json"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := c.DownloadReadyDoc(context.Background(), d, LangEN)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/rest/student_service_centre/ssc_application_card/downloadReadyDoc/FAKEcryptAppIssued01==/FAKEtplEN0000003==" ||
		gotQuery != "docLang=3" {
		t.Fatalf("url %s?%s", gotPath, gotQuery)
	}
	if doc.Filename != "spravka.pdf" || string(doc.Data) != string(pdf) || doc.Lang != LangEN {
		t.Fatalf("doc %+v", doc)
	}
	// only language 3 was selected for this application
	if _, err := c.DownloadReadyDoc(context.Background(), d, LangRU); !errors.Is(err, ErrLanguageNotIssued) {
		t.Fatalf("want ErrLanguageNotIssued, got %v", err)
	}
	// non-PDF body is rejected
	d.Languages = []int{LangKZ}
	if _, err := c.DownloadReadyDoc(context.Background(), d, LangKZ); !errors.Is(err, ErrNotPDF) {
		t.Fatalf("want ErrNotPDF, got %v", err)
	}
	// scan wins over template
	d.Languages = nil
	d.Scans = []Scan{{CryptID: "FAKEtplEN0000003==", DocLang: LangKZ}}
	if doc, err := c.DownloadReadyDoc(context.Background(), d, LangKZ); err != nil || doc.Filename != "spravka.pdf" {
		t.Fatalf("scan source: %v %+v", err, doc)
	}
	d.Templates, d.Scans = nil, nil
	if _, err := c.DownloadReadyDoc(context.Background(), d, LangKZ); !errors.Is(err, ErrNoDocSource) {
		t.Fatalf("want ErrNoDocSource, got %v", err)
	}
}

func TestRegions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/AutoCompleteServlet" || r.URL.Query().Get("term") != "астана" {
			t.Errorf("url %s", r.URL)
		}
		w.Write([]byte(`[{"label":"710000000 г.Астана","value":"1889"},{"label":"x","value":1890},{"label":"bad","value":"abc"}]`))
	}))
	defer srv.Close()
	got, err := New(&authDoer{}, srv.URL).Regions(context.Background(), " астана ")
	if err != nil || len(got) != 2 || got[0].ID != 1889 || got[1].ID != 1890 || got[0].Name != "710000000 г.Астана" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := New(&authDoer{}, srv.URL).Regions(context.Background(), " "); err == nil {
		t.Fatal("empty query must fail")
	}
}

func TestLangMapping(t *testing.T) {
	if LangID("ru") != 1 || LangID("kz") != 2 || LangID("en") != 3 || LangCode(2) != "kz" || LangID("zz") != 0 {
		t.Fatal("mapping")
	}
}

func TestParseMessageShapes(t *testing.T) {
	cases := map[string]Message{
		// the real submit answers (verified 2026-11-25): the text is messageHeader / reasonList
		`{"message":{"messageHeader":"Невозможно сохранить данные. Заполните все обязательные поля","reasonList":[],"messageType":1,"message":""}}`: {
			Text: "Невозможно сохранить данные. Заполните все обязательные поля", Header: "Невозможно сохранить данные. Заполните все обязательные поля", Type: 1},
		`{"message":{"messageHeader":"Ошибка","reasonList":["Не указан телефон"," "],"messageType":1}}`: {
			Text: "Ошибка: Не указан телефон", Header: "Ошибка", Reasons: []string{"Не указан телефон"}, Type: 1},
		`{"message":{"reasonList":["Заявка подана"],"messageType":4}}`: {Text: "Заявка подана", Reasons: []string{"Заявка подана"}, Type: 4},
		`{"message":{"message":"a","messageType":1}}`:                  {Text: "a", Type: 1},
		`{"message":"plain","messageType":4}`:                          {Text: "plain", Type: 4},
		`{"message":"x"}`:                                              {Text: "x"},
		`not json`:                                                     {Text: "not json"},
	}
	for in, want := range cases {
		if got := parseMessage([]byte(in)); fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
			t.Errorf("%s: got %+v want %+v", in, got, want)
		}
	}
}

func TestSubmitCarriesTheRequiredFields(t *testing.T) {
	f := &fakeServer{t: t, submitReply: `{"message":{"messageHeader":"Заявка подана","reasonList":[],"messageType":4}}`}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	r := goodReq()
	r.RegionCato, r.RegionCatoRu, r.RegionCatoKz = "710000000 г.Астана", "710000000 г.Астана", "710000000 Астана қ."
	r.Languages = []int{LangRU}
	if _, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"mobilePhone": `"+7(700)000-00-00"`, "email": `"25B00000@example.test"`, // from the wrapper's student block
		"documentForRegionCatoId": "1889", "documentForRegionCato": `"710000000 г.Астана"`,
		"documentForRegionCatoRu": `"710000000 г.Астана"`, "documentForRegionCatoKz": `"710000000 Астана қ."`,
		"selectedLanguagesIssuedDocument": "[1]", "documentForRegionOrgType": "3",
	} {
		if got := string(f.submitted[k]); got != want {
			t.Errorf("%s = %s, want %s", k, got, want)
		}
	}
	// one name known: it stands for all three
	r.RegionCatoRu, r.RegionCatoKz = "", ""
	if _, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if string(f.submitted["documentForRegionCatoKz"]) != `"710000000 г.Астана"` {
		t.Fatalf("kz name: %s", f.submitted["documentForRegionCatoKz"])
	}
}

func TestSubmitErrorTextIsTheHeader(t *testing.T) {
	f := &fakeServer{t: t, submitReply: `{"message":{"messageHeader":"Невозможно сохранить данные. Заполните все обязательные поля","reasonList":[],"messageType":1}}`}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	_, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), goodReq())
	var pe *PlatonusError
	if !errors.As(err, &pe) || pe.Text != "Невозможно сохранить данные. Заполните все обязательные поля" {
		t.Fatalf("err %v", err)
	}
}

func TestTemplatesByPosition(t *testing.T) {
	d := &ApplicationDetail{Templates: []Template{{CryptFileID: "kz", Lang: 9}, {CryptFileID: "ru", Lang: 9}, {CryptFileID: "en", Lang: 9}}}
	for lang, want := range map[int]string{LangRU: "ru", LangKZ: "kz", LangEN: "en"} {
		if tp, ok := d.TemplateFor(lang); !ok || tp.CryptFileID != want {
			t.Errorf("lang %d: %+v", lang, tp)
		}
	}
}

func TestCreateCertificateTakesIDsFromTheStudentBlock(t *testing.T) {
	f := &fakeServer{t: t, submitReply: `{"message":{"message":"ok","messageType":4}}`}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	r := goodReq()
	r.FacultyID, r.CafedraID, r.ProfessionID = 0, 0, 0
	if _, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"facultyID": "3", "cafedraID": "12", "professionID": "11"} {
		if got := string(f.submitted[k]); got != want {
			t.Errorf("%s = %s, want %s (wrapper student block)", k, got, want)
		}
	}
}

func TestCreateCertificateWithoutIDsAnywhereIsNotSubmitted(t *testing.T) {
	f := &fakeServer{t: t, submitReply: `{"message":{"message":"ok","messageType":4}}`, noStudentIDs: true}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	r := goodReq()
	r.FacultyID, r.CafedraID, r.ProfessionID = 0, 0, 0
	res, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), r)
	if !errors.Is(err, ErrStudentIDsMissing) || res.ApplicationID != 900777 || f.submits.Load() != 0 || f.creates.Load() != 1 {
		t.Fatalf("err=%v res=%+v submits=%d", err, res, f.submits.Load())
	}
}

func TestStudentBriefFields(t *testing.T) {
	d, err := parseDetail(fixture(t, "application_issued.json"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Student.FacultyID != 3 || d.Student.ProfessionID != 11 || d.Student.Course != 2 || d.Student.GroupName != "00-000-00-00" || d.Student.SpecializationID != 13 {
		t.Fatalf("%+v", d.Student)
	}
}

func TestSubmitDraftReusesWithoutCreate(t *testing.T) {
	f := &fakeServer{t: t, submitReply: `{"message":{"message":"ok","messageType":4}}`}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := New(&authDoer{}, srv.URL)
	res, err := c.SubmitDraft(context.Background(), goodReq(), 900777)
	if err != nil || res.ApplicationID != 900777 || f.creates.Load() != 0 || f.submits.Load() != 1 {
		t.Fatalf("err=%v res=%+v creates=%d submits=%d", err, res, f.creates.Load(), f.submits.Load())
	}
	if string(f.submitted["documentForRegionCatoId"]) != "1889" {
		t.Fatalf("not filled: %s", f.submitted["documentForRegionCatoId"])
	}
	r := goodReq()
	r.ServiceID = ServiceAgro // the draft is service 73
	if _, err := c.SubmitDraft(context.Background(), r, 900777); !errors.Is(err, ErrNotDraft) || f.submits.Load() != 1 {
		t.Fatalf("other service: %v submits %d", err, f.submits.Load())
	}
}

func TestSubmitRequiresAcknowledgmentOrVerifiedStatus(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		status      int
		wantErr     error
	}{
		{"empty", "", StatusSaved, ErrSubmissionUnconfirmed},
		{"html", "<html>login</html>", StatusSaved, ErrSubmissionUnconfirmed},
		{"malformed", `{"message":`, StatusSaved, ErrSubmissionUnconfirmed},
		{"unrecognized", `{"success":true}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"missing message text", `{"message":{"messageType":4}}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"malformed refusal", `{"message":false,"messageType":1}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"empty refusal", `{"message":{"messageType":1}}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"malformed reasons", `{"message":{"messageType":4,"reasonList":[2,"ok"]}}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"null reason", `{"message":{"messageType":4,"reasonList":[null,"ok"]}}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"bad message type", `{"message":{"messageType":"4"}}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"malformed nested message", `{"message":false,"messageType":4}`, StatusSaved, ErrSubmissionUnconfirmed},
		{"verified acknowledgment", `{"message":{"messageHeader":"Заявка подана","messageType":4}}`, StatusSaved, nil},
		{"authoritative status", `{"message":`, StatusAccepted, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeServer{t: t, submitReply: tc.reply, statusAfterSubmit: tc.status}
			srv := httptest.NewServer(f.handler())
			t.Cleanup(srv.Close)
			res, err := New(&authDoer{}, srv.URL).CreateCertificate(context.Background(), goodReq())
			if !errors.Is(err, tc.wantErr) || res.ApplicationID != 900777 || f.creates.Load() != 1 || f.submits.Load() != 1 {
				t.Fatalf("result %+v, error %v, creates %d, submits %d", res, err, f.creates.Load(), f.submits.Load())
			}
		})
	}
}

func TestCreateDraftRequiresAValidReceiptOrExplicitRefusal(t *testing.T) {
	for _, reply := range []string{
		`{"message":false,"messageType":1}`,
		`{"message":{"messageType":1}}`,
		`{"application_id":900777,"message":{"messageType":4,"reasonList":[2,"ok"]}}`,
		`{"application_id":900777,"message":{"messageType":1,"message":"refused"}}`,
	} {
		f := &fakeServer{t: t, createReply: reply}
		srv := httptest.NewServer(f.handler())
		id, err := New(&authDoer{}, srv.URL).CreateDraft(context.Background(), ServiceBusinessIT)
		srv.Close()
		if id != 0 || !errors.Is(err, ErrCreationUnconfirmed) || f.creates.Load() != 1 {
			t.Fatalf("unconfirmed receipt %s: ID %d, error %v, attempts %d", reply, id, err, f.creates.Load())
		}
	}
}
