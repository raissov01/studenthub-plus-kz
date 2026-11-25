package ssc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Regions searches CATO localities for the "document for region" field.
//
// Source (INFERRED, not exercised live): the v6 UI binds select2 #documentForRegionCatoSelect to
// `GET /AutoCompleteServlet?term=<text>` which returns `[{label, value}]`; value is the CATO id that
// goes into documentForRegionCatoId and label (e.g. "710000000 г.Астана") into documentForRegionCato.
func (c *Client) Regions(ctx context.Context, query string) ([]Region, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("platonus ssc: empty region query")
	}
	body, _, err := c.do(ctx, "GET", "/AutoCompleteServlet", url.Values{"term": {query}}, nil)
	if err != nil {
		return nil, err
	}
	var items []struct {
		Label string `json:"label"`
		// language variants, if the servlet sends them (UNVERIFIED field names; absent in the known answer)
		LabelRu string          `json:"labelRu"`
		LabelKz string          `json:"labelKz"`
		NameRu  string          `json:"nameRu"`
		NameKz  string          `json:"nameKz"`
		Value   json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("platonus ssc: decode regions: %w", err)
	}
	out := make([]Region, 0, len(items))
	for _, it := range items {
		s := strings.Trim(string(it.Value), `"`)
		id, err := strconv.Atoi(s)
		if err != nil || id <= 0 {
			continue
		}
		r := Region{ID: id, Name: it.Label, NameRu: firstNonEmpty(it.LabelRu, it.NameRu), NameKz: firstNonEmpty(it.LabelKz, it.NameKz)}
		out = append(out, r)
	}
	return out, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}
