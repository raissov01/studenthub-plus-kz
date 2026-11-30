package ssc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// ListApplications returns the student's applications (newest first as served by Platonus).
func (c *Client) ListApplications(ctx context.Context) ([]Application, error) {
	body, _, err := c.do(ctx, "GET", c.apiPrefix()+"/"+c.lang+"/applications", nil, nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		Applications []Application `json:"applications"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("platonus ssc: decode applications: %w", err)
	}
	if r.Applications == nil {
		return nil, errors.New("platonus ssc: response has no applications list")
	}
	return r.Applications, nil
}

// GetApplication loads one application (wrapper object) and keeps the raw inner object.
func (c *Client) GetApplication(ctx context.Context, id int) (*ApplicationDetail, error) {
	q := url.Values{"application_id": {strconv.Itoa(id)}}
	body, _, err := c.do(ctx, "GET", c.apiPrefix()+"/application/"+c.lang, q, nil)
	if err != nil {
		return nil, err
	}
	return parseDetail(body)
}

func parseDetail(body []byte) (*ApplicationDetail, error) {
	var top struct {
		Application json.RawMessage `json:"application"`
		Service     struct {
			Automatic bool       `json:"automaticallyProcessedService"`
			Templates []Template `json:"applicationReadyDocumentTemplates"`
		} `json:"service"`
		History []HistoryItem `json:"history"`
		Student StudentBrief  `json:"student"`
		Scans   []Scan        `json:"scans"`
	}
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, fmt.Errorf("platonus ssc: decode application: %w", err)
	}
	if len(top.Application) == 0 || string(top.Application) == "null" {
		m := parseMessage(body)
		return nil, fmt.Errorf("platonus ssc: response has no application object (%s)", m.Text)
	}
	d := &ApplicationDetail{Raw: json.RawMessage(body)}
	if err := json.Unmarshal(top.Application, &d.App); err != nil {
		return nil, fmt.Errorf("platonus ssc: decode application object: %w", err)
	}
	var a struct {
		ID         int    `json:"applicationID"`
		Crypt      string `json:"cryptApplicationID"`
		ServiceID  int    `json:"serviceID"`
		Status     int    `json:"currentStatus"`
		StatusName string `json:"currentStatusName"`
		Languages  []int  `json:"selectedLanguagesIssuedDocument"`
		CatoID     int    `json:"documentForRegionCatoId"`
		Cato       string `json:"documentForRegionCato"`
		OrgType    int    `json:"documentForRegionOrgType"`
		OrgName    string `json:"documentForRegionOrgName"`
		ShowRegion bool   `json:"showDocumentForRegion"`
	}
	if err := json.Unmarshal(top.Application, &a); err != nil {
		return nil, fmt.Errorf("platonus ssc: decode application fields: %w", err)
	}
	d.ID, d.CryptID, d.ServiceID = a.ID, a.Crypt, a.ServiceID
	d.StatusID, d.Status, d.Languages = a.Status, a.StatusName, a.Languages
	d.RegionCatoID, d.RegionCato, d.RegionOrgType, d.RegionOrgName = a.CatoID, a.Cato, a.OrgType, a.OrgName
	d.ShowDocumentForRegion = a.ShowRegion
	d.ServiceAutomatic = top.Service.Automatic
	d.Templates, d.History, d.Student, d.Scans = top.Service.Templates, top.History, top.Student, top.Scans
	return d, nil
}

// FindApplication returns the list row with the given id.
func (c *Client) FindApplication(ctx context.Context, id int) (Application, bool, error) {
	apps, err := c.ListApplications(ctx)
	if err != nil {
		return Application{}, false, err
	}
	for _, a := range apps {
		if a.ID == id {
			return a, true, nil
		}
	}
	return Application{}, false, nil
}

// ErrApplicationFailed is returned by WaitIssued for canceled/rejected applications.
var ErrApplicationFailed = errors.New("platonus ssc: application was canceled or rejected")

// WaitIssued polls the applications list (default every 15 s) until the application
// reaches «Выполнена»(5) or «Выдана»(6), a negative terminal status, or timeout.
// The first check happens immediately.
func (c *Client) WaitIssued(ctx context.Context, id int, timeout time.Duration) (Application, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last Application
	for {
		a, ok, err := c.FindApplication(ctx, id)
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return last, ErrTimeout
			}
			return last, err
		case !ok:
			// not visible (yet) - keep polling
		default:
			last = a
			if a.Done() {
				return a, nil
			}
			if a.Failed() {
				return a, fmt.Errorf("%w (status %d %q)", ErrApplicationFailed, a.StatusID, a.Status)
			}
		}
		select {
		case <-ctx.Done():
			return last, ErrTimeout
		case <-time.After(c.poll):
		}
	}
}
