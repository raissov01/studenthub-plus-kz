package ssc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

// ErrCreationUnconfirmed indicates the create POST may have made a draft.
var ErrCreationUnconfirmed = errors.New("platonus ssc: draft creation unconfirmed")

// CreateDraft makes one saved application (status 1 «Сохранена») and returns its ID.
// ErrCreationUnconfirmed indicates that the POST may have made a draft. A caller
// coordinating retries can reconcile through ListApplications before issuing another POST.
func (c *Client) CreateDraft(ctx context.Context, serviceID int) (int, error) {
	createBody, _ := json.Marshal(map[string]int{"serviceID": serviceID})
	body, _, err := c.do(ctx, "POST", c.apiPrefix()+"/application/"+c.lang+"/create", nil, createBody)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrCreationUnconfirmed, err)
	}
	var cr struct {
		ApplicationID int `json:"application_id"`
	}
	if err := json.Unmarshal(body, &cr); err != nil {
		return 0, fmt.Errorf("%w: decode create response: %w", ErrCreationUnconfirmed, err)
	}
	if cr.ApplicationID > 0 {
		return cr.ApplicationID, nil
	}
	if m := parseMessage(body); m.IsError() {
		return 0, &PlatonusError{Text: m.Text, Raw: snippet(body)}
	}
	return 0, ErrCreationUnconfirmed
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
