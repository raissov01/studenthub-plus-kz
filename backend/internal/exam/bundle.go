package exam

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// BundleFormat is the only accepted bundle version.
const BundleFormat = "exam-bundle/1"

// Bundle is one importable form (docs/exam-sim.md «Bundle format»). The importer never trusts review state from a
// bundle: every item starts as draft (or flagged when qa_flags is not empty), whatever KeyChecked says.
type Bundle struct {
	Format   string          `json:"format"`
	Exam     string          `json:"exam"`
	Form     BundleForm      `json:"form"`
	Assets   []BundleAsset   `json:"assets,omitempty"`
	Sections []BundleSection `json:"sections"`
}

type BundleForm struct {
	Slug        string            `json:"slug"`
	Title       string            `json:"title"`
	Kind        string            `json:"kind"`
	Source      string            `json:"source"`
	RightsNote  string            `json:"rights_note"`
	Access      string            `json:"access,omitempty"`
	Description map[string]string `json:"description,omitempty"`
	Config      json.RawMessage   `json:"config,omitempty"`
}

type BundleAsset struct {
	Ref  string `json:"ref"`
	File string `json:"file"`
}

type BundleSection struct {
	Kind          string            `json:"kind"`
	Title         string            `json:"title"`
	Directions    map[string]string `json:"directions,omitempty"`
	Adaptive      bool              `json:"adaptive,omitempty"`
	BreakAfterSec int               `json:"break_after_sec,omitempty"`
	Tools         json.RawMessage   `json:"tools,omitempty"`
	Modules       []BundleModule    `json:"modules"`
}

type BundleModule struct {
	Stage       int           `json:"stage"`
	Variant     string        `json:"variant"`
	DurationSec *int          `json:"duration_sec"`
	ReviewSec   int           `json:"review_sec,omitempty"`
	Stimuli     []BundleStim  `json:"stimuli,omitempty"`
	Groups      []BundleGroup `json:"groups"`
}

type BundleStim struct {
	Ref      string `json:"ref"`
	Kind     string `json:"kind"`
	Title    string `json:"title,omitempty"`
	BodyHTML string `json:"body_html,omitempty"`
	Asset    string `json:"asset,omitempty"`
}

type BundleGroup struct {
	Layout        string       `json:"layout"`
	PartNo        int          `json:"part_no,omitempty"`
	Stimulus      string       `json:"stimulus,omitempty"`
	Instructions  string       `json:"instructions,omitempty"`
	TemplateHTML  string       `json:"template_html,omitempty"`
	SharedOptions []Option     `json:"shared_options,omitempty"`
	OptionsReuse  bool         `json:"options_reuse,omitempty"`
	Items         []BundleItem `json:"items"`
}

type BundleItem struct {
	Number      int               `json:"number"`
	NumberSpan  int               `json:"number_span,omitempty"`
	Type        string            `json:"type"`
	Stem        string            `json:"stem"`
	Data        json.RawMessage   `json:"data,omitempty"`
	Key         json.RawMessage   `json:"key"`
	KeyChecked  bool              `json:"key_checked"`
	Explanation map[string]string `json:"explanation,omitempty"`
	Points      *float64          `json:"points,omitempty"`
	Scored      *bool             `json:"scored,omitempty"`
	Domain      string            `json:"domain,omitempty"`
	Skill       string            `json:"skill,omitempty"`
	Difficulty  *int              `json:"difficulty,omitempty"`
	SourceRef   string            `json:"source_ref,omitempty"`
	SourcePage  string            `json:"source_page,omitempty"`
	QAFlags     []string          `json:"qa_flags,omitempty"`
	QAReasons   map[string]string `json:"qa_reasons,omitempty"`
}

// Option is one answer choice ({"id":"A","text":"$-27$"}).
type Option struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// ItemData is the player view of an item's data column; only these fields are ever stored or served.
type ItemData struct {
	Options  []Option `json:"options,omitempty"`
	ChooseN  int      `json:"choose_n,omitempty"`
	MaxWords int      `json:"max_words,omitempty"`
	PrepSec  int      `json:"prep_sec,omitempty"`
	SpeakSec int      `json:"speak_sec,omitempty"`
	MinWords int      `json:"min_words,omitempty"`
}

// Key is the answer key column: one of the shapes per type.
type Key struct {
	Answer   string   `json:"answer,omitempty"`
	Answers  []string `json:"answers,omitempty"`
	Accept   []string `json:"accept,omitempty"`
	MaxWords int      `json:"max_words,omitempty"`
	Value    string   `json:"value,omitempty"`
}

// BundleError is one validation problem: where (JSON path) and a stable code.
type BundleError struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

func (e BundleError) Error() string { return e.Path + ": " + e.Code }

// QAFlagCodes are the accepted qa_flags values.
var QAFlagCodes = []string{"bad_key", "math_garbled", "needs_figure", "ocr_noise", "options_mismatch",
	"explanation_disagrees", "missing_content", "duplicate", "other"}

var (
	reSlug     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	reOptionID = regexp.MustCompile(`^[A-Z]$`)
	reBlank    = regexp.MustCompile(`\{\{q:(\d+)\}\}`)
	reRef      = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

var sectionKinds = map[string][]string{
	"sat":            {"rw", "math"},
	"ielts_academic": {"listening", "reading", "writing", "speaking"},
}

var itemTypes = []string{"mcq", "mcq_multi", "tfng", "ynng", "gap", "gap_choice", "match", "spr", "essay", "speaking"}

// keyish are data fields that would leak an answer to the player; data is served as is.
var keyish = []string{"answer", "answers", "accept", "key", "correct", "is_correct", "isCorrect", "solution", "explanation"}

// MaxBundleItems caps one form.
const MaxBundleItems = 400

// ValidateBundle checks the whole bundle and returns every problem found (empty = importable).
func ValidateBundle(b *Bundle) []BundleError {
	var errs []BundleError
	add := func(path, code string) { errs = append(errs, BundleError{path, code}) }
	if b.Format != BundleFormat {
		add("format", "unsupported_format")
	}
	kinds, ok := sectionKinds[b.Exam]
	if !ok {
		add("exam", "unknown_exam")
	}
	f := b.Form
	if !reSlug.MatchString(f.Slug) {
		add("form.slug", "bad_slug")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(f.Title)); n < 1 || n > 200 {
		add("form.title", "bad_title")
	}
	if !slices.Contains([]string{"full", "section", "preview"}, f.Kind) {
		add("form.kind", "bad_kind")
	}
	if !slices.Contains([]string{"siva_original", "licensed", "mynew_port"}, f.Source) {
		add("form.source", "bad_source")
	}
	// rights: every form says what covers it (the DB only forces it for 'licensed')
	if n := utf8.RuneCountInString(strings.TrimSpace(f.RightsNote)); n == 0 {
		add("form.rights_note", "rights_note_required")
	} else if n > 1000 {
		add("form.rights_note", "too_long")
	}
	if f.Access != "" && f.Access != "free" && f.Access != "premium" {
		add("form.access", "bad_access")
	}
	if len(f.Config) > 0 {
		var c formConfig
		if json.Unmarshal(f.Config, &c) != nil {
			add("form.config", "bad_config")
		} else if c.OfflineGraceSec != nil && (*c.OfflineGraceSec < 0 || *c.OfflineGraceSec > 3600) {
			add("form.config.offline_grace_sec", "out_of_range")
		}
	}
	// assets need the zip upload and the asset store (slice 3); a JSON bundle carries none
	if len(b.Assets) > 0 {
		add("assets", "assets_unsupported")
	}
	if len(b.Sections) == 0 || len(b.Sections) > 10 {
		add("sections", "bad_count")
	}
	seenKind := map[string]bool{}
	total := 0
	for si, s := range b.Sections {
		sp := fmt.Sprintf("sections[%d]", si)
		if ok && !slices.Contains(kinds, s.Kind) {
			add(sp+".kind", "bad_section_kind")
		}
		if seenKind[s.Kind] {
			add(sp+".kind", "duplicate_section")
		}
		seenKind[s.Kind] = true
		if t := strings.TrimSpace(s.Title); t == "" || utf8.RuneCountInString(t) > 200 {
			add(sp+".title", "bad_title")
		}
		if s.BreakAfterSec < 0 || s.BreakAfterSec > 1800 {
			add(sp+".break_after_sec", "out_of_range")
		}
		if !s.Adaptive && len(s.Modules) != 1 {
			add(sp+".modules", "linear_needs_one_module")
		}
		if s.Adaptive {
			add(sp+".adaptive", "adaptive_unsupported") // SAT routing: slice 2
		}
		for mi, m := range s.Modules {
			mp := fmt.Sprintf("%s.modules[%d]", sp, mi)
			if !((m.Stage == 1 && m.Variant == "base") || (m.Stage == 2 && (m.Variant == "easier" || m.Variant == "harder"))) {
				add(mp, "bad_stage_variant")
			}
			if m.DurationSec == nil {
				if f.Kind != "preview" {
					add(mp+".duration_sec", "required")
				}
			} else if *m.DurationSec < 60 || *m.DurationSec > 14400 {
				add(mp+".duration_sec", "out_of_range")
			}
			if m.ReviewSec < 0 || m.ReviewSec > 600 {
				add(mp+".review_sec", "out_of_range")
			}
			stims := map[string]bool{}
			for ti, st := range m.Stimuli {
				tp := fmt.Sprintf("%s.stimuli[%d]", mp, ti)
				if !reRef.MatchString(st.Ref) || stims[st.Ref] {
					add(tp+".ref", "bad_ref")
				}
				stims[st.Ref] = true
				if !slices.Contains([]string{"passage", "writing_prompt", "speaking_prompt", "figure"}, st.Kind) {
					add(tp+".kind", "bad_kind") // audio stimuli need assets (slice 3)
				}
				if utf8.RuneCountInString(SanitizeHTML(st.BodyHTML, true)) > 60000 {
					add(tp+".body_html", "too_long")
				}
				if st.Asset != "" {
					add(tp+".asset", "assets_unsupported")
				}
			}
			if len(m.Groups) == 0 {
				add(mp+".groups", "empty")
			}
			next := 0
			for gi, g := range m.Groups {
				gp := fmt.Sprintf("%s.groups[%d]", mp, gi)
				if !slices.Contains([]string{"single", "split", "audio", "essay", "speaking"}, g.Layout) {
					add(gp+".layout", "bad_layout")
				}
				if g.Stimulus != "" && !stims[g.Stimulus] {
					add(gp+".stimulus", "unknown_ref")
				}
				if utf8.RuneCountInString(g.Instructions) > 2000 {
					add(gp+".instructions", "too_long")
				}
				if utf8.RuneCountInString(SanitizeHTML(g.TemplateHTML, false)) > 20000 {
					add(gp+".template_html", "too_long")
				}
				errs = append(errs, validateOptions(gp+".shared_options", g.SharedOptions)...)
				if len(g.Items) == 0 {
					add(gp+".items", "empty")
				}
				blanks := map[int]bool{}
				for _, mt := range reBlank.FindAllStringSubmatch(g.TemplateHTML, -1) {
					var n int
					fmt.Sscan(mt[1], &n)
					blanks[n] = true
				}
				for ii, it := range g.Items {
					ip := fmt.Sprintf("%s.items[%d]", gp, ii)
					total++
					span := it.NumberSpan
					if span == 0 {
						span = 1
					}
					if span < 1 || span > 3 {
						add(ip+".number_span", "out_of_range")
						span = 1
					}
					if it.Number < 1 || it.Number > 200 {
						add(ip+".number", "out_of_range")
					} else if next != 0 && it.Number != next {
						add(ip+".number", "not_contiguous")
					}
					next = it.Number + span
					if g.TemplateHTML != "" && (it.Type == "gap" || it.Type == "gap_choice") && !blanks[it.Number] {
						add(ip+".number", "blank_missing_in_template")
					}
					errs = append(errs, validateItem(ip, it, g)...)
				}
			}
		}
	}
	if total > MaxBundleItems {
		add("sections", "too_many_items")
	}
	return errs
}

func validateOptions(path string, opts []Option) []BundleError {
	var errs []BundleError
	seen := map[string]bool{}
	for i, o := range opts {
		if !reOptionID.MatchString(o.ID) || seen[o.ID] {
			errs = append(errs, BundleError{fmt.Sprintf("%s[%d].id", path, i), "bad_option_id"})
		}
		seen[o.ID] = true
		if strings.TrimSpace(o.Text) == "" || utf8.RuneCountInString(o.Text) > 2000 {
			errs = append(errs, BundleError{fmt.Sprintf("%s[%d].text", path, i), "bad_option_text"})
		}
	}
	return errs
}

func validateItem(ip string, it BundleItem, g BundleGroup) []BundleError {
	var errs []BundleError
	add := func(path, code string) { errs = append(errs, BundleError{path, code}) }
	if !slices.Contains(itemTypes, it.Type) {
		add(ip+".type", "bad_type")
		return errs
	}
	if utf8.RuneCountInString(it.Stem) > 6000 {
		add(ip+".stem", "too_long")
	}
	var data ItemData
	if len(it.Data) > 0 && string(it.Data) != "null" {
		var raw map[string]json.RawMessage
		if json.Unmarshal(it.Data, &raw) != nil {
			add(ip+".data", "bad_data")
			return errs
		}
		for k := range raw {
			if slices.Contains(keyish, k) {
				add(ip+".data."+k, "key_in_data")
			}
		}
		dec := json.NewDecoder(strings.NewReader(string(it.Data)))
		dec.DisallowUnknownFields()
		if dec.Decode(&data) != nil {
			add(ip+".data", "unknown_data_field")
		}
	}
	errs = append(errs, validateOptions(ip+".data.options", data.Options)...)
	var key Key
	kdec := json.NewDecoder(strings.NewReader(string(it.Key)))
	kdec.DisallowUnknownFields() // a misspelt key field ("anwser") must not import as an empty key
	if len(it.Key) == 0 || kdec.Decode(&key) != nil {
		add(ip+".key", "bad_key_shape")
		return errs
	}
	var keyRaw map[string]json.RawMessage
	_ = json.Unmarshal(it.Key, &keyRaw)
	ids := func(opts []Option) []string {
		out := make([]string, len(opts))
		for i, o := range opts {
			out[i] = o.ID
		}
		return out
	}
	itemIDs, sharedIDs := ids(data.Options), ids(g.SharedOptions)
	switch it.Type {
	case "mcq":
		if len(data.Options) < 2 || len(data.Options) > 10 {
			add(ip+".data.options", "bad_count")
		}
		if !slices.Contains(itemIDs, key.Answer) {
			add(ip+".key.answer", "answer_not_an_option")
		}
	case "mcq_multi":
		if len(data.Options) < 3 || len(data.Options) > 10 {
			add(ip+".data.options", "bad_count")
		}
		if len(key.Answers) < 2 || data.ChooseN != len(key.Answers) {
			add(ip+".key.answers", "bad_answers")
		}
		for _, a := range key.Answers {
			if !slices.Contains(itemIDs, a) {
				add(ip+".key.answers", "answer_not_an_option")
			}
		}
	case "tfng":
		if !slices.Contains([]string{"TRUE", "FALSE", "NOT GIVEN"}, key.Answer) {
			add(ip+".key.answer", "bad_tfng")
		}
	case "ynng":
		if !slices.Contains([]string{"YES", "NO", "NOT GIVEN"}, key.Answer) {
			add(ip+".key.answer", "bad_ynng")
		}
	case "gap_choice", "match":
		pool := sharedIDs
		if len(itemIDs) > 0 {
			pool = itemIDs
		}
		if !slices.Contains(pool, key.Answer) {
			add(ip+".key.answer", "answer_not_an_option")
		}
	case "gap":
		if len(key.Accept) == 0 {
			add(ip+".key.accept", "required")
		}
	case "spr":
		if len(key.Accept) == 0 {
			add(ip+".key.accept", "required")
		}
	case "essay", "speaking":
		if len(keyRaw) != 0 {
			add(ip+".key", "must_be_empty")
		}
	}
	if it.Difficulty != nil && (*it.Difficulty < 1 || *it.Difficulty > 3) {
		add(ip+".difficulty", "out_of_range")
	}
	if it.Points != nil && (*it.Points < 0 || *it.Points > 100) {
		add(ip+".points", "out_of_range")
	}
	if utf8.RuneCountInString(it.SourceRef) > 200 {
		add(ip+".source_ref", "too_long")
	}
	for k, v := range it.Explanation {
		if k != "en" && k != "kk" && k != "ru" {
			add(ip+".explanation."+k, "bad_lang")
		}
		if utf8.RuneCountInString(v) > 20000 {
			add(ip+".explanation."+k, "too_long")
		}
	}
	for _, fl := range it.QAFlags {
		if !slices.Contains(QAFlagCodes, fl) {
			add(ip+".qa_flags", "bad_flag")
		}
	}
	for fl, reason := range it.QAReasons {
		if !slices.Contains(it.QAFlags, fl) {
			add(ip+".qa_reasons."+fl, "flag_not_set")
		}
		if utf8.RuneCountInString(reason) > 1000 {
			add(ip+".qa_reasons."+fl, "too_long")
		}
	}
	return errs
}
