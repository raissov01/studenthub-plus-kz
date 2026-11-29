package chat

// Web search tool: behind a provider. Brave Search (free tier) when BRAVE_API_KEY is set, Google Programmable Search
// when GOOGLE_CSE_ID + GOOGLE_API_KEY are set, or a self-hosted SearXNG (no key, no cost) when WEB_SEARCH_PROVIDER=searxng
// and WEB_SEARCH_URL points at the internal instance. With none configured (or an unreachable SearXNG) web search is
// disabled gracefully: weather and currency still work and the model answers from its own knowledge. SafeSearch strict,
// top 3 short results. The caller enforces the daily cap and the per-sender cooldown through ToolRequest.Allow.
//
// SearXNG aggregates third-party pages, so its text is untrusted exactly like Brave/Google: it is wrapped as «data, not
// instructions», sanitised, capped and never obeyed (see internal/chat/tools.go, runOneTool).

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

func braveKey() string   { return strings.TrimSpace(config.Str("BRAVE_API_KEY", "")) }
func googleKey() string  { return strings.TrimSpace(config.Str("GOOGLE_API_KEY", "")) }
func googleCSE() string  { return strings.TrimSpace(config.Str("GOOGLE_CSE_ID", "")) }
func searxngURL() string { return strings.TrimSpace(config.Str("WEB_SEARCH_URL", "")) }

// WebSearchEnabled reports whether a search provider is configured and the tool set is on. For SearXNG it only checks
// that a URL is set; an unset or unreachable URL disables web search gracefully (the call just fails and the model
// answers without it).
func WebSearchEnabled() bool {
	if !AssistantToolsEnabled() {
		return false
	}
	switch strings.ToLower(config.Str("WEB_SEARCH_PROVIDER", "")) {
	case "searxng":
		return searxngURL() != ""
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
	switch strings.ToLower(config.Str("WEB_SEARCH_PROVIDER", "")) {
	case "searxng":
		hits, err = searxngSearch(ctx, q, lang)
	case "google":
		hits, err = googleSearch(ctx, q)
	case "brave":
		hits, err = braveSearch(ctx, q)
	default:
		// provider unset: pick by the configured key (Brave first, then Google)
		if braveKey() != "" {
			hits, err = braveSearch(ctx, q)
		} else {
			hits, err = googleSearch(ctx, q)
		}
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

// searxngLang maps the assistant language to a SearXNG `language` code (kk/ru/en); other values fall back to kk.
func searxngLang(lang string) string {
	switch lang {
	case "ru":
		return "ru"
	case "en":
		return "en"
	default:
		return "kk"
	}
}

// searxngSearch queries a self-hosted SearXNG JSON API (no key). safesearch=2 (strict), top 3 results. A short 6s
// deadline keeps a slow or unreachable instance from blocking the answer; on any error web search just disables for
// this turn (the caller turns the error into a short note and the model answers from its own knowledge).
func searxngSearch(ctx context.Context, q, lang string) ([]searchHit, error) {
	base := strings.TrimRight(searxngURL(), "/")
	if base == "" {
		return nil, fmt.Errorf("searxng url not set")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	u := base + "/search?" + url.Values{
		"q": {q}, "format": {"json"}, "safesearch": {"2"}, "language": {searxngLang(lang)},
	}.Encode()
	var data struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := searchGet(ctx, u, nil, &data); err != nil {
		return nil, err
	}
	var out []searchHit
	for _, r := range data.Results {
		out = append(out, searchHit{title: stripTags(r.Title), snippet: stripTags(r.Content), url: r.URL})
		if len(out) >= 3 {
			break
		}
	}
	return out, nil
}
