package chat

// Web search tool: behind a provider key. Brave Search (free tier) when BRAVE_API_KEY is set, else Google
// Programmable Search when GOOGLE_CSE_ID + GOOGLE_API_KEY are set, else disabled (weather and currency still work and
// the model answers from its own knowledge). SafeSearch strict, top 3 short results. The caller enforces the daily
// cap and the per-sender cooldown through ToolRequest.Allow.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

var reTags = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return strings.TrimSpace(reTags.ReplaceAllString(s, "")) }

var (
	braveBase  = "https://api.search.brave.com/res/v1/web/search"
	googleBase = "https://www.googleapis.com/customsearch/v1"
)

func braveKey() string  { return strings.TrimSpace(config.Str("BRAVE_API_KEY", "")) }
func googleKey() string { return strings.TrimSpace(config.Str("GOOGLE_API_KEY", "")) }
func googleCSE() string { return strings.TrimSpace(config.Str("GOOGLE_CSE_ID", "")) }

// WebSearchEnabled reports whether a search provider is configured and the tool set is on.
func WebSearchEnabled() bool {
	if !AssistantToolsEnabled() {
		return false
	}
	switch strings.ToLower(config.Str("WEB_SEARCH_PROVIDER", "")) {
	case "brave":
		return braveKey() != ""
	case "google":
		return googleKey() != "" && googleCSE() != ""
	case "off", "none", "disabled":
		return false
	}
	return braveKey() != "" || (googleKey() != "" && googleCSE() != "")
}

type searchHit struct{ title, snippet, url string }

func webSearchRun(ctx context.Context, args json.RawMessage, lang string) (string, error) {
	var a struct {
		Query string `json:"query"`
	}
	_ = json.Unmarshal(args, &a)
	q := strings.Join(strings.Fields(a.Query), " ")
	if n := len([]rune(q)); n < 2 || n > 200 {
		return [3]string{"Сұраныс дұрыс емес.", "Некорректный запрос.", "Invalid query."}[langIdx(lang)], nil
	}
	var hits []searchHit
	var err error
	if (strings.EqualFold(config.Str("WEB_SEARCH_PROVIDER", ""), "brave") || braveKey() != "") && braveKey() != "" {
		hits, err = braveSearch(ctx, q)
	} else {
		hits, err = googleSearch(ctx, q)
	}
	if err != nil {
		return "", err
	}
	if len(hits) == 0 {
		return [3]string{"Ештеңе табылмады.", "Ничего не найдено.", "Nothing found."}[langIdx(lang)], nil
	}
	if len(hits) > 3 {
		hits = hits[:3]
	}
	var b strings.Builder
	for i, h := range hits {
		fmt.Fprintf(&b, "%d. %s — %s (%s)\n", i+1, sanitize(h.title, 120), sanitize(h.snippet, 200), sanitize(h.url, 120))
	}
	return strings.TrimSpace(b.String()), nil
}

func searchGet(ctx context.Context, raw string, hdr map[string]string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	cl := toolHTTP
	if cl.Timeout == 0 {
		cl = &http.Client{Timeout: 8 * time.Second}
	}
	res, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("search http %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

func braveSearch(ctx context.Context, q string) ([]searchHit, error) {
	u := braveBase + "?" + url.Values{"q": {q}, "count": {"3"}, "safesearch": {"strict"}, "result_filter": {"web"}}.Encode()
	var data struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				Description string `json:"description"`
				URL         string `json:"url"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := searchGet(ctx, u, map[string]string{"X-Subscription-Token": braveKey()}, &data); err != nil {
		return nil, err
	}
	var out []searchHit
	for _, r := range data.Web.Results {
		out = append(out, searchHit{title: stripTags(r.Title), snippet: stripTags(r.Description), url: r.URL})
	}
	return out, nil
}

func googleSearch(ctx context.Context, q string) ([]searchHit, error) {
	u := googleBase + "?" + url.Values{
		"key": {googleKey()}, "cx": {googleCSE()}, "q": {q}, "num": {"3"}, "safe": {"active"},
	}.Encode()
	var data struct {
		Items []struct {
			Title   string `json:"title"`
			Snippet string `json:"snippet"`
			Link    string `json:"link"`
		} `json:"items"`
	}
	if err := searchGet(ctx, u, nil, &data); err != nil {
		return nil, err
	}
	var out []searchHit
	for _, r := range data.Items {
		out = append(out, searchHit{title: stripTags(r.Title), snippet: stripTags(r.Snippet), url: r.Link})
	}
	return out, nil
}
