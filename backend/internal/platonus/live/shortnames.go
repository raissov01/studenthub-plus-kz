package live

// Short subject names. A student sees «Си/С++» instead of «Машинно-ориентированное программирование на Си/С++».
//
// One batched model call per sync for the subjects nobody has had shortened yet; the answers are cached for every
// student by (Russian subject code, language) in platonus_short_names, so a subject costs one call in total. The model
// may only shorten: every word of its answer must come from the full name (shortOK), otherwise the rule-based
// shortener (shortenRule) stands in. A model that is down, slow, not configured or wrong never fails or delays the
// sync past its timeout, and its failures are not cached: the next sync tries again.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

const (
	shortMax   = 22 // characters the model is asked to stay within
	shortLimit = 26 // what is accepted: Kazakh words are long («Ықтималдық пен статистика» is 25)
	shortChunk = 60 // subjects per model call
)

var shortLangs = []string{"kk", "ru", "en"}

// shortReq is one subject to shorten: the full name per language (a language Platonus did not give is absent).
type shortReq struct {
	Code  string
	Names map[string]string
}

// shortenLLM asks the model; it returns code -> language -> short name. Tests replace it.
var shortenLLM = shortenWithLLM

var shortHTTP = &http.Client{Timeout: 25 * time.Second}

/* ---------- the rule-based shortener ---------- */

var (
	progRU = regexp.MustCompile(`(?i)^.*программирован\p{L}*\s+на\s+(?:языке\s+)?(\S.*)$`)
	progEN = regexp.MustCompile(`(?i)^.*programming\s+(?:in|with)\s+(?:the\s+)?(?:language\s+)?(\S.*)$`)
	progKK = regexp.MustCompile(`(?i)^(\S.*?)\s+тілінде\s+бағдарламалау\p{L}*$`)
	// «… in computer science» and the like: filler after the subject, never part of its meaning
	fillerRU = regexp.MustCompile(`(?i)\s+(?:в|для)\s+(?:компьютерных\s+науках|информационных\s+технологиях|профессиональной\s+деятельности|профессиональной\s+сфере)\s*$`)
	fillerKK = regexp.MustCompile(`(?i)\s+(?:компьютерлік\s+ғылымдардағы|ақпараттық\s+технологиялардағы|кәсіби\s+қызметтегі)\s*$`)
	fillerEN = regexp.MustCompile(`(?i)\s+(?:in|for)\s+(?:computer\s+science|information\s+technology|professional\s+activity)\s*$`)
)

// shortenRule is the fallback: the language name of «programming in X» alone («Си/С++», «Python»), otherwise the
// name without a trailing filler phrase. It only removes words; a result longer than shortMax is kept whole (the
// screens clamp it) rather than cut mid-meaning.
func shortenRule(name, lang string) string {
	n := cleanName(name)
	if n == "" {
		return ""
	}
	var prog, filler *regexp.Regexp
	switch lang {
	case "ru":
		prog, filler = progRU, fillerRU
	case "kk":
		prog, filler = progKK, fillerKK
	default:
		prog, filler = progEN, fillerEN
	}
	if m := prog.FindStringSubmatch(n); m != nil {
		if t := strings.TrimSpace(m[1]); t != "" {
			return t
		}
	}
	if t := strings.TrimSpace(filler.ReplaceAllString(n, "")); t != "" {
		return t
	}
	return n
}

// shortOK: a model's short name is acceptable when it is not empty, fits shortMax and invents nothing, i.e. each of its
// words (split at spaces) appears inside the full name, ignoring case and ё.
func shortOK(full, short string) bool {
	short = cleanName(short)
	if short == "" || utf8.RuneCountInString(short) > shortLimit {
		return false
	}
	fold := func(x string) string { return strings.ReplaceAll(strings.ToLower(x), "ё", "е") } // lower first: «Ё» too
	f := fold(strings.Join(strings.Fields(full), " "))
	for _, w := range strings.Fields(fold(short)) {
		w = strings.Trim(w, ",.;:()«»\"'")
		if w == "" || strings.Contains(f, w) {
			continue
		}
		// an inflected form (Kazakh/Russian endings): the stem must appear in the full name
		r := []rune(w)
		stem := len(r) - 3
		if stem < 4 || !strings.Contains(f, string(r[:stem])) {
			return false
		}
	}
	return true
}

/* ---------- the cache ---------- */

func loadShortCache(ctx context.Context, codes []string) map[[2]string][2]string {
	out := map[[2]string][2]string{}
	if len(codes) == 0 {
		return out
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select ru_code, lang, full_name, short_name from platonus_short_names where ru_code = any($1)`, codes)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var code, lang, full, short string
			if err := rows.Scan(&code, &lang, &full, &short); err != nil {
				return err
			}
			out[[2]string{code, lang}] = [2]string{full, short}
		}
		return rows.Err()
	})
	if err != nil {
		log.Printf("platonus: short names cache: %v", err)
		return map[[2]string][2]string{}
	}
	return out
}

type shortCacheTransaction func(context.Context, func(pgx.Tx) error) error

func saveShortCache(ctx context.Context, rows [][4]string, write shortCacheTransaction) {
	if len(rows) == 0 {
		return
	}
	err := write(ctx, func(tx pgx.Tx) error {
		for _, r := range rows { // code, lang, full, short
			if _, err := tx.Exec(ctx, `insert into platonus_short_names (ru_code, lang, full_name, short_name) values ($1, $2, $3, $4)
				on conflict (ru_code, lang) do update set full_name = excluded.full_name, short_name = excluded.short_name, created_at = now()`,
				r[0], r[1], r[2], r[3]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errSyncSuperseded) {
		log.Printf("platonus: short names save: %v", err)
	}
}

/* ---------- putting it together ---------- */

func fullName(v SubjectName, lang string) string {
	switch lang {
	case "kk":
		return v.KK
	case "ru":
		return v.RU
	}
	return v.EN
}

// applyShortNames fills ShortKK/ShortRU/ShortEN of every subject: from the shared cache, else from one model call for
// the subjects not cached yet, else by rule. Short names equal to the full name are left empty.
func applyShortNames(ctx context.Context, n *Names) {
	applyShortNamesForLink(ctx, n, nil)
}

func applyShortNamesForLink(ctx context.Context, n *Names, link *syncLink) {
	if len(n.ByCode) == 0 {
		return
	}
	codes := make([]string, 0, len(n.ByCode))
	for c := range n.ByCode {
		codes = append(codes, c)
	}
	cache := loadShortCache(ctx, codes)
	short := map[[2]string]string{}
	var miss []shortReq
	for _, code := range codes {
		v := n.ByCode[code]
		need := shortReq{Code: code, Names: map[string]string{}}
		for _, lang := range shortLangs {
			full := fullName(v, lang)
			if full == "" {
				continue
			}
			if c, ok := cache[[2]string{code, lang}]; ok && c[0] == full {
				short[[2]string{code, lang}] = c[1]
			} else {
				need.Names[lang] = full
			}
		}
		if len(need.Names) > 0 {
			miss = append(miss, need)
		}
	}
	if len(miss) > 0 && config.Str("OPENAI_API_KEY", "") != "" {
		var save [][4]string
		for i := 0; i < len(miss); i += shortChunk {
			if link != nil && link.check(ctx) != nil {
				break
			}
			chunk := miss[i:min(i+shortChunk, len(miss))]
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			got, err := shortenLLM(cctx, chunk)
			cancel()
			if err != nil {
				log.Printf("platonus: short names model: %v", err) // the rule-based names stand in; nothing is cached
				break
			}
			for _, rq := range chunk {
				for lang, full := range rq.Names {
					if s := cleanName(got[rq.Code][lang]); shortOK(full, s) {
						short[[2]string{rq.Code, lang}] = s
						save = append(save, [4]string{rq.Code, lang, full, s})
					}
				}
			}
		}
		write := db.Tx
		if link != nil {
			write = link.tx
		}
		saveShortCache(ctx, save, write)
	}
	for _, code := range codes {
		v := n.ByCode[code]
		for _, lang := range shortLangs {
			full := fullName(v, lang)
			if full == "" {
				continue
			}
			s, ok := short[[2]string{code, lang}]
			if !ok {
				s = shortenRule(full, lang)
			}
			if s == full {
				s = ""
			}
			switch lang {
			case "kk":
				v.ShortKK = s
			case "ru":
				v.ShortRU = s
			default:
				v.ShortEN = s
			}
		}
		n.ByCode[code] = v
	}
}

/* ---------- the model ---------- */

const shortPrompt = `You shorten university subject names for a student app. For every item return a short display name per language.
Rules: at most 22 characters; keep key terms and abbreviations exactly (C++, Python, SQL, Си/С++, ИКТ); drop filler such as «в компьютерных науках», «на языке», «основы … в …» only when the meaning stays clear; a «programming in X» subject becomes just X; use only words that already appear in that language's full name, never invent or translate; if a name is already short or cannot be shortened safely return it unchanged. Answer in the same language as each full name; skip a language that is missing.`

func shortenWithLLM(ctx context.Context, items []shortReq) (map[string]map[string]string, error) {
	type outItem struct {
		Code string `json:"code"`
		KK   string `json:"kk"`
		RU   string `json:"ru"`
		EN   string `json:"en"`
	}
	in := make([]map[string]string, 0, len(items))
	for _, it := range items {
		m := map[string]string{"code": it.Code}
		for l, f := range it.Names {
			m[l] = f
		}
		in = append(in, m)
	}
	user, _ := json.Marshal(in)
	str := map[string]any{"type": "string"}
	schema := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"items"},
		"properties": map[string]any{"items": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"code", "kk", "ru", "en"},
			"properties": map[string]any{"code": str, "kk": str, "ru": str, "en": str},
		}}},
	}
	req := map[string]any{
		"model": config.Str("OPENAI_MODEL", "gpt-4.1-mini"), "temperature": 0, "max_tokens": 4000,
		"messages":        []map[string]string{{"role": "system", "content": shortPrompt}, {"role": "user", "content": string(user)}},
		"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "short_names", "strict": true, "schema": schema}},
	}
	payload, _ := json.Marshal(req)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, config.Str("OPENAI_BASE_URL", "https://api.openai.com/v1")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+config.Str("OPENAI_API_KEY", ""))
	res, err := shortHTTP.Do(hreq)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, &shortStatusErr{res.StatusCode}
	}
	var data struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(b, &data); err != nil || len(data.Choices) == 0 {
		return nil, &shortStatusErr{0}
	}
	var out struct {
		Items []outItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(data.Choices[0].Message.Content), &out); err != nil {
		return nil, err
	}
	got := map[string]map[string]string{}
	for _, it := range out.Items {
		got[it.Code] = map[string]string{"kk": it.KK, "ru": it.RU, "en": it.EN}
	}
	return got, nil
}

type shortStatusErr struct{ code int }

func (e *shortStatusErr) Error() string {
	return "short names model: unusable answer (status " + http.StatusText(e.code) + ")"
}
