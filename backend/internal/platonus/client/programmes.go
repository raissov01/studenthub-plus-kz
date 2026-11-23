package client

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

// Programme is an educational programme group ("B044 Management").
type Programme struct {
	ID   int
	Code string // "B044", empty when the name has no code prefix
	Name string
}

var programmeRe = regexp.MustCompile(`^([A-Za-z]\d{3})\s+(.+)$`)

// Programmes calls POST /rest/applicant/allProfessions/{lang} with body {}.
func (c *Client) Programmes(ctx context.Context) ([]Programme, error) {
	var v []struct {
		ID   int    `json:"ID"`
		Name string `json:"name"`
	}
	if err := c.getJSON(ctx, http.MethodPost, "/rest/applicant/allProfessions/"+c.lang(), map[string]any{}, &v); err != nil {
		return nil, err
	}
	out := make([]Programme, 0, len(v))
	for _, p := range v {
		name := strings.TrimSpace(p.Name)
		pr := Programme{ID: p.ID, Name: name}
		if m := programmeRe.FindStringSubmatch(name); m != nil {
			pr.Code, pr.Name = strings.ToUpper(m[1]), strings.TrimSpace(m[2])
		}
		out = append(out, pr)
	}
	return out, nil
}
