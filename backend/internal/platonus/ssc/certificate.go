package ssc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Certificate service ids: «СПРАВКА по месту требования» per institute (observed 2026-11).
const (
	ServiceEnergy      = 72 // Институт энергетики
	ServiceBusinessIT  = 73 // Институт бизнеса и цифровых технологий
	ServiceHumanities  = 74 // Институт гуманитарных и педагогических наук
	ServiceLand        = 75 // Институт земельных ресурсов и архитектуры
	ServiceAgro        = 76 // Институт сельского и лесного хозяйства
	ServiceVet         = 77 // Институт науки о животных и ветеринарии
	ServiceEngineering = 78 // Институт инжиниринга и пищевых технологий
)

// ErrStudentIDsMissing: neither the request nor the application's student block has the faculty/cafedra/profession
// ids; the created draft stays saved and is not submitted.
var ErrStudentIDsMissing = errors.New("platonus ssc: the application has no faculty/cafedra/profession ids")

// IsCertificateService reports whether id is one of the allowed automatic certificate services.
func IsCertificateService(id int) bool { return id >= ServiceEnergy && id <= ServiceEngineering }

// CertificateRequest describes a "справка по месту требования".
type CertificateRequest struct {
	ServiceID int   // 72..78, per the student's institute
	Languages []int // document languages: LangRU/LangKZ/LangEN

	RegionCatoID int    // CATO id from Regions()
	RegionCato   string // label from Regions() (documentForRegionCato); required by submit (verified 2026-11-25)
	RegionCatoRu string // documentForRegionCatoRu; RegionCato when empty
	RegionCatoKz string // documentForRegionCatoKz; RegionCato when empty
	OrgType      int    // documentForRegionOrgType - UNVERIFIED enum, only 3 was observed
	OrgName      string // where the certificate goes (free text)

	// What the UI copies into the application (vm.application.facultyID = vm.student.facultyID). Optional: 0 takes
	// the value from the created application's wrapper "student" block (the student card answers 0 at KATU,
	// observed 2026-11-23). A positive value overrides it.
	FacultyID    int
	CafedraID    int
	ProfessionID int

	// AnyService: the caller (internal/platonus/live) checked ServiceID against its own allowlist; the 72-78 rule
	// below is then not applied. NoRegion: the service has no region/organisation fields (showDocumentForRegion false).
	AnyService bool
	NoRegion   bool

	// SubmitReason is optional free text for services with applicationSubmitReasonMode 3/1
	// ("В связи с тем, что ..."). When set it is written to applicationSubmitReason and the RU/KZ/EN
	// variants. UNVERIFIED: the service observed (73) works with the server default.
	SubmitReason string

	// Agreement: the student confirmed they read the application text and agree with it (application.agreement).
	// Platonus refuses the submit without it («Подтвердите, что ознакомлены с текстом заявления…», 2026-11-27).
	Agreement bool
}

// Validate checks the request before anything is created in Platonus.
func (r CertificateRequest) Validate() error {
	switch {
	case r.ServiceID == 0 || (!r.AnyService && !IsCertificateService(r.ServiceID)):
		return fmt.Errorf("platonus ssc: serviceID %d is not an automatic certificate service (72-78)", r.ServiceID)
	case len(r.Languages) == 0:
		return errors.New("platonus ssc: at least one document language is required")
	case !r.NoRegion && r.RegionCatoID <= 0:
		return errors.New("platonus ssc: region (CATO id) is required")
	case !r.NoRegion && strings.TrimSpace(r.OrgName) == "":
		return errors.New("platonus ssc: organisation name is required")
	case !r.NoRegion && r.OrgType <= 0:
		return errors.New("platonus ssc: organisation type is required")
	case r.FacultyID < 0 || r.CafedraID < 0 || r.ProfessionID < 0:
		return errors.New("platonus ssc: negative faculty/cafedra/profession id")
	}
	seen := map[int]bool{}
	for _, l := range r.Languages {
		if l < LangRU || l > LangEN {
			return fmt.Errorf("platonus ssc: unsupported document language %d", l)
		}
		if seen[l] {
			return fmt.Errorf("platonus ssc: duplicate document language %d", l)
		}
		seen[l] = true
	}
	return nil
}

// CertificateResult is the outcome of CreateCertificate. ApplicationID is non-zero as soon as the
// application was created, even if a later step failed (the draft then exists in Platonus and the
// caller can inspect or delete it; this package never creates a second one).
type CertificateResult struct {
	ApplicationID int
	StatusID      int
	Status        string
	Message       string
}

// CreateCertificate creates exactly one application, fills it and submits it. No step is retried.
// Platonus error messages are returned as *PlatonusError.
func (c *Client) CreateCertificate(ctx context.Context, req CertificateRequest) (CertificateResult, error) {
	var res CertificateResult
	if err := req.Validate(); err != nil {
		return res, err
	}

	// 1. create
	createBody, _ := json.Marshal(map[string]int{"serviceID": req.ServiceID})
	body, _, err := c.do(ctx, "POST", c.apiPrefix()+"/application/"+c.lang+"/create", nil, createBody)
	if err != nil {
		return res, err
	}
	var cr struct {
		ApplicationID int `json:"application_id"`
	}
	if err := json.Unmarshal(body, &cr); err != nil {
		return res, fmt.Errorf("platonus ssc: decode create response: %w", err)
	}
	if cr.ApplicationID <= 0 {
		m := parseMessage(body)
		return res, &PlatonusError{Text: m.Text, Raw: snippet(body)}
	}
	res.ApplicationID = cr.ApplicationID

	// 2. load the object
	d, err := c.GetApplication(ctx, cr.ApplicationID)
	if err != nil {
		return res, fmt.Errorf("application %d created but could not be loaded: %w", cr.ApplicationID, err)
	}
	return c.fillSubmit(ctx, req, d, res)
}

// ErrNotDraft: SubmitDraft was given an application that is not an editable draft of that service.
var ErrNotDraft = errors.New("platonus ssc: the application is not a saved draft of this service")

// SubmitDraft fills and submits an existing saved draft (status 1 «Сохранена») of the same service instead of
// creating a new application: Platonus refuses `create` while the student has an unfinished application of a
// service that allows only one («У вас имеется невыполненная заявка…», observed 2026-11-24). Exactly one submit,
// never retried; no create.
func (c *Client) SubmitDraft(ctx context.Context, req CertificateRequest, applicationID int) (CertificateResult, error) {
	res := CertificateResult{ApplicationID: applicationID}
	if err := req.Validate(); err != nil {
		return res, err
	}
	d, err := c.GetApplication(ctx, applicationID)
	if err != nil {
		return res, fmt.Errorf("draft %d could not be loaded: %w", applicationID, err)
	}
	if d.ID != applicationID || d.ServiceID != req.ServiceID || d.StatusID != StatusSaved {
		return res, fmt.Errorf("%w (application %d, service %d, status %d)", ErrNotDraft, d.ID, d.ServiceID, d.StatusID)
	}
	return c.fillSubmit(ctx, req, d, res)
}

// fillSubmit: steps 3-5 of a certificate on a loaded application object.
func (c *Client) fillSubmit(ctx context.Context, req CertificateRequest, d *ApplicationDetail, res CertificateResult) (CertificateResult, error) {
	cr := struct{ ApplicationID int }{res.ApplicationID}

	// 3. fill, exactly like the UI form does; the ids come from the wrapper's student block unless given
	fac, caf, prof := req.FacultyID, req.CafedraID, req.ProfessionID
	if fac == 0 {
		fac = d.Student.FacultyID
	}
	if caf == 0 {
		caf = d.Student.CafedraID
	}
	if prof == 0 {
		prof = d.Student.ProfessionID
	}
	if fac <= 0 || caf <= 0 || prof <= 0 {
		// the draft exists (status «Сохранена») but is not submitted
		return res, fmt.Errorf("%w (application %d)", ErrStudentIDsMissing, cr.ApplicationID)
	}
	langs := append([]int(nil), req.Languages...)
	sets := []struct {
		k string
		v any
	}{
		{"selectedLanguagesIssuedDocument", langs},
		{"facultyID", fac},
		{"cafedraID", caf},
		{"professionID", prof},
	}
	if !req.NoRegion {
		sets = append(sets, struct {
			k string
			v any
		}{"documentForRegionCatoId", req.RegionCatoID}, struct {
			k string
			v any
		}{"documentForRegionOrgType", req.OrgType}, struct {
			k string
			v any
		}{"documentForRegionOrgName", strings.TrimSpace(req.OrgName)})
	}
	// the region's names (all three are required; one known name stands for the others)
	ru, kz, any1 := strings.TrimSpace(req.RegionCatoRu), strings.TrimSpace(req.RegionCatoKz), strings.TrimSpace(req.RegionCato)
	if any1 == "" {
		any1 = ru
	}
	if any1 == "" {
		any1 = kz
	}
	if ru == "" {
		ru = any1
	}
	if kz == "" {
		kz = any1
	}
	if any1 != "" && !req.NoRegion {
		for _, kv := range [][2]string{{"documentForRegionCato", any1}, {"documentForRegionCatoRu", ru}, {"documentForRegionCatoKz", kz}} {
			sets = append(sets, struct {
				k string
				v any
			}{kv[0], kv[1]})
		}
	}
	// contact fields the submit requires, from the wrapper's student block (as the Platonus UI shows them)
	if p := strings.TrimSpace(d.Student.MobilePhone); p != "" {
		sets = append(sets, struct {
			k string
			v any
		}{"mobilePhone", p})
	}
	if e := strings.TrimSpace(d.Student.Email); e != "" {
		sets = append(sets, struct {
			k string
			v any
		}{"email", e})
	}
	if r := strings.TrimSpace(req.SubmitReason); r != "" {
		for _, k := range []string{"applicationSubmitReason", "applicationSubmitReasonRU", "applicationSubmitReasonKZ", "applicationSubmitReasonEN"} {
			sets = append(sets, struct {
				k string
				v any
			}{k, r})
		}
	}
	if req.Agreement {
		sets = append(sets, struct {
			k string
			v any
		}{"agreement", true})
	}
	for _, s := range sets {
		if err := d.Set(s.k, s.v); err != nil {
			return res, err
		}
	}
	obj, err := d.ObjectJSON()
	if err != nil {
		return res, err
	}

	// 4. submit (acknowledged=false; never auto-acknowledge companion prompts)
	sbody, _, err := c.do(ctx, "POST", c.apiPrefix()+"/application/"+c.lang+"/submit",
		url.Values{"acknowledged": {"false"}}, obj)
	if err != nil {
		return res, fmt.Errorf("application %d created but submit failed: %w", cr.ApplicationID, err)
	}
	var sr struct {
		CompanionRequiresAck bool `json:"companionRequiresAck"`
	}
	_ = json.Unmarshal(sbody, &sr)
	m := parseMessage(sbody)
	res.Message = m.Text
	if sr.CompanionRequiresAck || m.IsError() {
		text := m.Text
		if sr.CompanionRequiresAck && text == "" {
			text = "companion service requires acknowledgement"
		}
		return res, &PlatonusError{Text: text, Raw: snippet(sbody)}
	}

	// 5. best-effort status
	if nd, err := c.GetApplication(ctx, cr.ApplicationID); err == nil {
		res.StatusID, res.Status = nd.StatusID, nd.Status
	}
	return res, nil
}
