package ssc

import (
	"encoding/json"
	"time"
)

// Application is one row of the applications list.
type Application struct {
	ID                    int    `json:"id"`
	CryptID               string `json:"cryptID"`
	ServiceID             int    `json:"service_id"`
	ServiceName           string `json:"service_name"`
	Created               string `json:"created"` // "dd-mm-yyyy HH:MM", Kazakhstan local time
	LastStatusDate        string `json:"last_status_date"`
	StatusID              int    `json:"status_id"`
	Status                string `json:"status"`
	OnlineDownloadAllowed bool   `json:"allowGetReadyDocOnline"`
	Languages             []int  `json:"selectedLanguagesIssuedDocument"`
	Scans                 []Scan `json:"scans"`
}

// Scan is an attached ready document (registered scan). UNVERIFIED beyond the fields below.
type Scan struct {
	ID      int    `json:"id"`
	CryptID string `json:"cryptID"`
	DocLang int    `json:"docLang"`
	Name    string `json:"name"`
}

// Done reports status Completed or Issued.
func (a Application) Done() bool { return a.StatusID == StatusCompleted || a.StatusID == StatusIssued }

// Failed reports a terminal negative status (canceled/rejected).
func (a Application) Failed() bool {
	switch a.StatusID {
	case StatusCanceled, StatusCanceledAtRequest, StatusRejected:
		return true
	}
	return false
}

// Template is service.applicationReadyDocumentTemplates[i].
type Template struct {
	FileID      int    `json:"fileID"`
	CryptFileID string `json:"cryptFileID"`
	Lang        int    `json:"lang"`
	Name        string `json:"name"`
}

// HistoryItem is one row of the application history.
type HistoryItem struct {
	DateTime string `json:"dateTime"`
	Status   string `json:"status"`
	StatusID int    `json:"statusID"`
	Remark   string `json:"remark"`
}

// ApplicationDetail is GET .../application/{lang}?application_id=N.
//
// The response is a wrapper {student, application, service, history, ...}. The
// submit call must send the inner "application" object back (the UI posts
// `vm.application = response.application`), so it is kept raw to round-trip
// every field untouched.
type ApplicationDetail struct {
	// Raw is the full response body.
	Raw json.RawMessage

	// App is the inner "application" object, field by field, as raw JSON.
	App map[string]json.RawMessage

	// Typed view of key fields.
	ID                    int
	CryptID               string
	ServiceID             int
	StatusID              int
	Status                string
	Languages             []int
	RegionCatoID          int
	RegionCato            string
	RegionOrgType         int
	RegionOrgName         string
	ShowDocumentForRegion bool
	ServiceAutomatic      bool // service.automaticallyProcessedService
	Templates             []Template
	Scans                 []Scan
	History               []HistoryItem
	Student               StudentBrief
}

// StudentBrief is the (non-sensitive) subset of the "student" block we expose.
type StudentBrief struct {
	FacultyID    int `json:"facultyID"`
	CafedraID    int `json:"cafedraID"`
	ProfessionID int `json:"professionID"`
	Course       int `json:"course"`
	// verified live 2026-11-23 (the student card answers 0 for the ids above at KATU)
	SpecializationID int    `json:"specializationID"`
	GroupName        string `json:"groupName"`
}

// ObjectJSON marshals the inner application object (what submit expects).
func (d *ApplicationDetail) ObjectJSON() ([]byte, error) { return json.Marshal(d.App) }

// Set replaces one field of the application object.
func (d *ApplicationDetail) Set(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	d.App[key] = b
	return nil
}

// TemplateFor returns the ready-document template for a document language.
func (d *ApplicationDetail) TemplateFor(lang int) (Template, bool) {
	for _, t := range d.Templates {
		if t.Lang == lang && t.CryptFileID != "" {
			return t, true
		}
	}
	return Template{}, false
}

// Region is a CATO locality (AutoCompleteServlet item).
type Region struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// ParsePlatTime parses "dd-mm-yyyy HH:MM" (also "dd.mm.yyyy HH:MM") as Kazakhstan time (UTC+5).
func ParsePlatTime(s string) (time.Time, error) {
	loc := time.FixedZone("+05", 5*3600)
	for _, layout := range []string{"02-01-2006 15:04", "02.01.2006 15:04", "02-01-2006"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, &time.ParseError{Value: s, Message: "unrecognised Platonus date"}
}
