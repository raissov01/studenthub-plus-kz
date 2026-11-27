package exam

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// ItemView is the player view of an item: an allow-list, never a key, rationale, review state or QA flag.
type ItemView struct {
	ID         int64           `json:"id"`
	GroupID    int64           `json:"group_id"`
	Position   int             `json:"position"`
	Number     int             `json:"number"`
	NumberSpan int             `json:"number_span"`
	Type       string          `json:"type"`
	Stem       string          `json:"stem"`
	Data       json.RawMessage `json:"data"`
	StimulusID *int64          `json:"stimulus_id"`
	Points     float64         `json:"points"`
}

type GroupView struct {
	ID            int64           `json:"id"`
	Position      int             `json:"position"`
	PartNo        int             `json:"part_no"`
	StimulusID    *int64          `json:"stimulus_id"`
	Layout        string          `json:"layout"`
	Instructions  string          `json:"instructions"`
	TemplateHTML  string          `json:"template_html"`
	SharedOptions json.RawMessage `json:"shared_options"`
	OptionsReuse  bool            `json:"options_reuse"`
}

type StimulusView struct {
	ID       int64           `json:"id"`
	Kind     string          `json:"kind"`
	Title    string          `json:"title"`
	BodyHTML string          `json:"body_html"`
	Parts    json.RawMessage `json:"audio_parts"`
}

// Content is one module as served to the student who started it.
type Content struct {
	ModuleID int64             `json:"module_id"`
	Groups   []GroupView       `json:"groups"`
	Stimuli  []StimulusView    `json:"stimuli"`
	Items    []ItemView        `json:"items"`
	Assets   map[string]string `json:"assets"`
}

// loadContent reads a module's content in tx. Called inside db.WithUser for students, so RLS refuses the rows of
// a module the caller has not started (an empty result, which the handler never reaches anyway).
func loadContent(ctx context.Context, tx pgx.Tx, moduleID int64) (*Content, error) {
	c := &Content{ModuleID: moduleID, Groups: []GroupView{}, Stimuli: []StimulusView{}, Items: []ItemView{}, Assets: map[string]string{}}
	rows, err := tx.Query(ctx, `select id, position, part_no, stimulus_id, layout, instructions, template_html, shared_options,
		options_reuse from exam_groups where module_id = $1 order by position`, moduleID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g GroupView
		if err := rows.Scan(&g.ID, &g.Position, &g.PartNo, &g.StimulusID, &g.Layout, &g.Instructions, &g.TemplateHTML,
			&g.SharedOptions, &g.OptionsReuse); err != nil {
			rows.Close()
			return nil, err
		}
		c.Groups = append(c.Groups, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `select id, kind, title, body_html, audio_parts from exam_stimuli where module_id = $1 order by id`, moduleID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s StimulusView
		if err := rows.Scan(&s.ID, &s.Kind, &s.Title, &s.BodyHTML, &s.Parts); err != nil {
			rows.Close()
			return nil, err
		}
		c.Stimuli = append(c.Stimuli, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `select id, group_id, position, number, number_span, type, stem, data, stimulus_id, points::float8
		from exam_items where module_id = $1 order by position`, moduleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it ItemView
		var data []byte
		if err := rows.Scan(&it.ID, &it.GroupID, &it.Position, &it.Number, &it.NumberSpan, &it.Type, &it.Stem, &data,
			&it.StimulusID, &it.Points); err != nil {
			return nil, err
		}
		it.Data = playerData(data)
		c.Items = append(c.Items, it)
	}
	return c, rows.Err()
}

// playerData re-marshals stored data through ItemData, so even a hand-edited row cannot leak a field.
func playerData(raw []byte) json.RawMessage {
	var d ItemData
	_ = json.Unmarshal(raw, &d)
	out, _ := json.Marshal(d)
	return out
}

type sectionOverview struct {
	ID            int64            `json:"id"`
	Position      int              `json:"position"`
	Kind          string           `json:"kind"`
	Title         string           `json:"title"`
	Directions    json.RawMessage  `json:"directions"`
	BreakAfterSec int              `json:"break_after_sec"`
	Tools         json.RawMessage  `json:"tools"`
	Minutes       int              `json:"minutes"`
	Questions     int              `json:"questions"`
	Modules       []moduleOverview `json:"modules,omitempty"`
}

type moduleOverview struct {
	ID          int64  `json:"id"`
	Stage       int    `json:"stage"`
	Variant     string `json:"variant"`
	DurationSec *int   `json:"duration_sec"`
	Questions   int    `json:"questions"`
}

// sectionsOf lists a form's sections with their stage-1 durations (owner tx; the caller checked visibility).
func sectionsOf(ctx context.Context, tx pgx.Tx, formID int64, withModules bool) ([]sectionOverview, error) {
	rows, err := tx.Query(ctx, `select s.id, s.position, s.kind, s.title, s.directions, s.break_after_sec, s.tools,
			m.id, m.stage, m.variant, m.duration_sec, m.question_count
		from exam_sections s join exam_modules m on m.section_id = s.id
		where s.form_id = $1 order by s.position, m.stage, m.variant`, formID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sectionOverview{}
	for rows.Next() {
		var s sectionOverview
		var m moduleOverview
		if err := rows.Scan(&s.ID, &s.Position, &s.Kind, &s.Title, &s.Directions, &s.BreakAfterSec, &s.Tools,
			&m.ID, &m.Stage, &m.Variant, &m.DurationSec, &m.Questions); err != nil {
			return nil, err
		}
		if n := len(out); n > 0 && out[n-1].ID == s.ID {
			if withModules {
				out[n-1].Modules = append(out[n-1].Modules, m)
			}
			if m.Stage == 2 && m.Variant == "harder" {
				out[n-1].Questions += m.Questions
				if m.DurationSec != nil {
					out[n-1].Minutes += *m.DurationSec / 60
				}
			}
			continue
		}
		s.Questions = m.Questions
		if m.DurationSec != nil {
			s.Minutes = *m.DurationSec / 60
		}
		if withModules {
			s.Modules = []moduleOverview{m}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

type catalogForm struct {
	ID          int64             `json:"id"`
	Slug        string            `json:"slug"`
	Title       string            `json:"title"`
	Kind        string            `json:"kind"`
	Access      string            `json:"access"`
	Description json.RawMessage   `json:"description"`
	Sections    []sectionOverview `json:"sections"`
	OpenAttempt *int64            `json:"open_attempt"`
	Best        *float64          `json:"best"`
}

type catalogExam struct {
	Code  string          `json:"code"`
	Name  string          `json:"name"`
	Tools json.RawMessage `json:"tools"`
	Forms []catalogForm   `json:"forms"`
}

// catalog: GET /api/exam/catalog?exam=&kind= — published forms of live exams; badges when signed in.
func catalog(w http.ResponseWriter, r *http.Request) {
	if httpx.HasNUL(r) {
		bad(w, r)
		return
	}
	exam, kind := r.URL.Query().Get("exam"), r.URL.Query().Get("kind")
	var uid int64
	if u := auth.Current(r); u != nil {
		uid = u.ID
	}
	out := []catalogExam{}
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `select e.code, e.name, e.tools, f.id, f.slug, f.title, f.kind, f.access, f.description,
				(select a.id from exam_attempts a where a.form_id = f.id and a.user_id = $3 and a.status = 'in_progress'),
				(select max(s.scaled)::float8 from exam_scores s join exam_attempts a on a.id = s.attempt_id
				  where a.form_id = f.id and a.user_id = $3 and s.section_kind = 'overall' and a.status = 'scored')
			from exams e join exam_forms f on f.exam_id = e.id and f.status = 'published'
			where e.is_live and ($1 = '' or e.code = $1) and ($2 = '' or f.kind = $2)
			order by e.position, f.published_at desc, f.id desc limit 500`, exam, kind, uid)
		if err != nil {
			return err
		}
		var forms []*catalogForm
		for rows.Next() {
			var ex catalogExam
			var f catalogForm
			if err := rows.Scan(&ex.Code, &ex.Name, &ex.Tools, &f.ID, &f.Slug, &f.Title, &f.Kind, &f.Access, &f.Description,
				&f.OpenAttempt, &f.Best); err != nil {
				rows.Close()
				return err
			}
			if n := len(out); n == 0 || out[n-1].Code != ex.Code {
				ex.Forms = []catalogForm{}
				out = append(out, ex)
			}
			out[len(out)-1].Forms = append(out[len(out)-1].Forms, f)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range out {
			for j := range out[i].Forms {
				forms = append(forms, &out[i].Forms[j])
			}
		}
		for _, f := range forms {
			if f.Sections, err = sectionsOf(r.Context(), tx, f.ID, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		internal(w, r, "catalog", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"exams": out})
}

// rules is the fixed rules text shown before a start (S03); content language stays English.
var rules = map[string]map[string]string{
	// one text for every exam until the per-exam rules (SAT break, IELTS listening play-once) land with their slices
	"default": {
		"en": "Each section (module) is timed. Its clock starts when it opens and keeps running if you leave. Answers save automatically, also offline; when time is up the module is submitted. You cannot return to a submitted module. Every score is an unofficial estimate.",
		"kk": "Әр бөлімнің (модульдің) уақыты бар. Уақыт бөлім ашылғанда басталады және шығып кетсеңіз де жүре береді. Жауаптар өздігінен сақталады (офлайн да). Уақыт біткенде модуль тапсырылады. Тапсырылған модульге қайта оралуға болмайды. Барлық балл — ресми емес бағалау.",
		"ru": "У каждого раздела (модуля) есть время. Оно идёт с момента открытия и не останавливается, если вы выйдете. Ответы сохраняются автоматически, в том числе офлайн; когда время выйдет, модуль сдаётся. Вернуться к сданному модулю нельзя. Все баллы — неофициальная оценка.",
	},
}

func rulesFor(code string) map[string]string {
	if r, ok := rules[code]; ok {
		return r
	}
	return rules["default"]
}

// formOverview: GET /api/exam/forms/{id} — sections, modules, rules, my attempts on this form.
func formOverview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	u := auth.Current(r)
	var uid int64
	admin := false
	if u != nil {
		uid, admin = u.ID, u.Role == "admin"
	}
	var out map[string]any
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var f struct {
			ID                                  int64
			Code, Name, Slug, Title, Kind, Stat string
			Access, Source                      string
			Version                             int
			Desc, Tools                         json.RawMessage
			Live                                bool
		}
		err := tx.QueryRow(r.Context(), `select f.id, e.code, e.name, f.slug, f.title, f.kind, f.status, f.access, f.source,
				f.version, f.description, e.tools, e.is_live
			from exam_forms f join exams e on e.id = f.exam_id where f.id = $1`, id).Scan(&f.ID, &f.Code, &f.Name, &f.Slug,
			&f.Title, &f.Kind, &f.Stat, &f.Access, &f.Source, &f.Version, &f.Desc, &f.Tools, &f.Live)
		if err != nil {
			return err
		}
		if !admin && (f.Stat != "published" || !f.Live) {
			return pgx.ErrNoRows
		}
		secs, err := sectionsOf(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		atts := []map[string]any{}
		if uid != 0 {
			rows, err := tx.Query(r.Context(), `select a.id, a.status, a.mode, a.started_at,
					(select s.scaled::float8 from exam_scores s where s.attempt_id = a.id and s.section_kind = 'overall' and s.source = 'auto')
				from exam_attempts a where a.form_id = $1 and a.user_id = $2 order by a.id desc limit 20`, id, uid)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var aid int64
				var st, mode string
				var started any
				var score *float64
				if err := rows.Scan(&aid, &st, &mode, &started, &score); err != nil {
					return err
				}
				atts = append(atts, map[string]any{"id": aid, "status": st, "mode": mode, "started_at": started, "score": score})
			}
			if err := rows.Err(); err != nil {
				return err
			}
		}
		out = map[string]any{
			"form": map[string]any{"id": f.ID, "exam": f.Code, "exam_name": f.Name, "slug": f.Slug, "title": f.Title,
				"kind": f.Kind, "status": f.Stat, "access": f.Access, "source": f.Source, "version": f.Version,
				"description": f.Desc, "tools": f.Tools},
			"sections": secs,
			"rules":    rulesFor(f.Code),
			"attempts": atts,
		}
		return nil
	})
	if isNoRows(err) {
		fail(w, r, "form_not_found", http.StatusNotFound)
		return
	}
	if err != nil {
		internal(w, r, "form overview", err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func trimLower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
