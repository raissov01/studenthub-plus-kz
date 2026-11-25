package ssc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// CreateDraft makes one saved application (status 1 «Сохранена») of the service and returns its id. It never submits.
// Used by the recon tool (cmd/platonus-recon) to read a service's real form config from the wrapper; the
// certificate flow uses CreateCertificate. A Platonus refusal comes back as *PlatonusError.
func (c *Client) CreateDraft(ctx context.Context, serviceID int) (int, error) {
	b, _ := json.Marshal(map[string]int{"serviceID": serviceID})
	body, _, err := c.do(ctx, "POST", c.apiPrefix()+"/application/"+c.lang+"/create", nil, b)
	if err != nil {
		return 0, err
	}
	var cr struct {
		ApplicationID int `json:"application_id"`
	}
	if err := json.Unmarshal(body, &cr); err != nil {
		return 0, fmt.Errorf("platonus ssc: decode create response: %w", err)
	}
	if cr.ApplicationID <= 0 {
		return 0, &PlatonusError{Text: parseMessage(body).Text, Raw: snippet(body)}
	}
	return cr.ApplicationID, nil
}

// DeleteDraft deletes a saved draft: DELETE .../application/{lang}?application_id=N (v6 SSCApplicationCardFactory).
// Platonus refuses it for anything already submitted.
func (c *Client) DeleteDraft(ctx context.Context, applicationID int) error {
	body, _, err := c.do(ctx, "DELETE", c.apiPrefix()+"/application/"+c.lang, url.Values{"application_id": {strconv.Itoa(applicationID)}}, nil)
	if err != nil {
		return err
	}
	if m := parseMessage(body); m.IsError() {
		return &PlatonusError{Text: m.Text, Raw: snippet(body)}
	}
	return nil
}
