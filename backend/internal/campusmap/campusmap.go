// Package campusmap is «Қате бар» on the campus map (docs/CAMPUS_MAP.md): a signed-in student reports that a building
// or a place of the map's static data file is wrong; the report goes to the shared moderation queue (kind
// campus_map_fix); a moderator writes the correction there (PATCH /api/admin/queue/{id}: the fix_* fields) and
// approves; the correction becomes an overlay (campus_map_fixes) that GET /api/campus-map/fixes serves to every map,
// and the reporter is told «түзетілді». Nothing goes to OpenStreetMap or 2GIS automatically: a moderator who thinks
// OSM is wrong too fixes it there by hand, with their own account.
//
// Rules: signed-in and consented accounts except employers; CAMPUS_MAP_REPORTS_PER_DAY (default 5) reports per
// student per Almaty day, plus the shared write budget; a reason from a fixed list and an optional text of ≤ 300.
package campusmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/moderation"
)

const (
	// Kind is the moderation queue kind of a report.
	Kind    = "campus_map_fix"
	textMax = 300
	nameMax = 160
)

// Reasons a student can pick (the app's labels: аты қате / орны қате / жұмыс уақыты өзгерген / жоқ / басқа).
var Reasons = []string{"name", "place", "hours", "gone", "other"}

// PerDay is the per-student daily limit (CAMPUS_MAP_REPORTS_PER_DAY, default 5, at least 1).
func PerDay() int { return max(1, config.Int("CAMPUS_MAP_REPORTS_PER_DAY", 5)) }

var targetRe = regexp.MustCompile(`^(b[0-9]{1,3}|c[0-9]{1,2}|g[0-9]{6,20})$`)

// ValidTarget: a building id of the data file (b1, c6) or a place id (g + 2GIS id). Shape only: the server does
// not ship the data file; a moderator sees the name the app sent with it.
func ValidTarget(s string) bool { return targetRe.MatchString(s) }

func init() {
	moderation.OnApprove(Kind, approve)
	moderation.OnReject(Kind, func(ctx context.Context, tx pgx.Tx, s moderation.Submission) error {
		_, err := tx.Exec(ctx, `update campus_map_reports set status = 'rejected' where submission_id = $1`, s.ID)
		return err
	})
	moderation.Editor(Kind, edit)
	moderation.Notice(Kind, notice)
	me.RegisterExport("campusMapReports", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select target, target_name, reason, body, status, created_at from campus_map_reports
			where user_id = app_user_id() order by id`)
	})
}

// Routes wires /api/campus-map.
func Routes(mux httpx.Router) {
	mux.Handle("POST /api/campus-map/reports", auth.Write(auth.Need(report)))
	mux.HandleFunc("GET /api/campus-map/fixes", fixes)
	// undoing a correction (a wrong «жоқ» hides the object, so no new report could be filed on it): list them and
	// delete every correction of one target, back to the static data
	mux.Handle("GET /api/admin/campus-map/fixes", auth.NeedScope(adminFixes, auth.ScopeModerator))
	mux.Handle("DELETE /api/admin/campus-map/fixes/{target}", auth.Write(auth.NeedScope(undoFixes, auth.ScopeModerator)))
}

// adminFixes: every target with corrections, merged (as the map gets them), newest first.
func adminFixes(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	var list []Fix
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		list, err = Fixes(ctx, tx)
		return err
	})
	if err != nil {
		log.Printf("campusmap: admin fixes: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"fixes": list})
}

// undoFixes: DELETE /api/admin/campus-map/fixes/{target} — the target shows its static data again; audited.
func undoFixes(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	target := r.PathValue("target")
	if !ValidTarget(target) {
		fail(w, r, "bad_target", http.StatusBadRequest)
		return
	}
	var n int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from campus_map_fixes where target = $1`, target)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		if n == 0 {
			return nil
		}
		_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'campus_map_fix_undo', jsonb_build_object('target', $2::text, 'rows', $3::bigint))`,
			u.ID, target, n)
		return err
	})
	if err != nil {
		log.Printf("campusmap: undo: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	if n == 0 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": n})
}

/* ---------- messages ---------- */

var msgs = map[string]httpx.Msg{
	"consent_required": {KK: "Алдымен деректерді өңдеуге келісім беріңіз.", RU: "Сначала дайте согласие на обработку данных."},
	"students_only":    {KK: "Картадағы қатені студент аккаунты ғана хабарлай алады.", RU: "Сообщить об ошибке на карте может только аккаунт студента."},
	"bad_target":       {KK: "Карта нысаны анықталмады.", RU: "Объект карты не определён."},
	"bad_reason":       {KK: "Не қате екенін таңдаңыз.", RU: "Выберите, что не так."},
	"bad_text":         {KK: "Түсініктеме 300 таңбадан аспасын, рұқсат етілмеген таңбасыз.", RU: "Комментарий — не длиннее 300 символов, без недопустимых символов."},
	"text_required":    {KK: "«Басқа» таңдалса, не қате екенін қысқаша жазыңыз.", RU: "Если выбрано «Другое», коротко напишите, что не так."},
	"limit":            {KK: "Бүгін картаға жеткілікті хабарлама жібердіңіз. Ертең қайталаңыз.", RU: "На сегодня вы отправили достаточно сообщений о карте. Повторите завтра."},
	"no_fix":           {KK: "Бекітер алдында «Түзету» арқылы түзетуді жазыңыз (атауы, орны, уақыты не «жоқ»).", RU: "Перед одобрением впишите исправление через «Исправить» (название, место, время или «нет»)."},
}

func fail(w http.ResponseWriter, r *http.Request, code string, status int) {
	httpx.Error(w, r, status, code, msgs[code])
}

/* ---------- POST /api/campus-map/reports ---------- */

type reportBody struct {
	Target string `json:"target"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

// clean trims s and refuses control characters (newlines allowed when multi) and runes over max.
func clean(s string, max int, multi bool) (string, bool) {
	if !multi {
		s = strings.Join(strings.Fields(s), " ")
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) && !(multi && r == '\n') {
			return "", false
		}
	}
	return s, true
}

// Now is replaced in tests.
var Now = time.Now

var almaty = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return loc
	}
	return time.FixedZone("Asia/Almaty", 5*3600)
}()

func dayStart() time.Time {
	a := Now().In(almaty)
	return time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, almaty)
}

var errLimit = errors.New("campusmap: daily limit")

func report(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	if u.Role == "employer" {
		fail(w, r, "students_only", http.StatusForbidden)
		return
	}
	var b reportBody
	if err := httpx.Decode(r, &b, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if !ValidTarget(b.Target) {
		fail(w, r, "bad_target", http.StatusBadRequest)
		return
	}
	reason := ""
	for _, x := range Reasons {
		if b.Reason == x {
			reason = x
		}
	}
	if reason == "" {
		fail(w, r, "bad_reason", http.StatusBadRequest)
		return
	}
	text, ok := clean(b.Text, textMax, true)
	if !ok {
		fail(w, r, "bad_text", http.StatusBadRequest)
		return
	}
	if reason == "other" && utf8.RuneCountInString(text) < 3 {
		fail(w, r, "text_required", http.StatusBadRequest)
		return
	}
	name, ok := clean(b.Name, nameMax, false)
	if !ok {
		fail(w, r, "bad_target", http.StatusBadRequest)
		return
	}
	var id int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// one report at a time per student, so two parallel requests cannot both pass the count
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('campus_map_report'), $1::int)`, int32(u.ID)); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from campus_map_reports where user_id = $1 and created_at >= $2`, u.ID, dayStart()).Scan(&n); err != nil {
			return err
		}
		if n >= PerDay() {
			return errLimit
		}
		if err := tx.QueryRow(ctx, `insert into campus_map_reports (user_id, target, target_name, reason, body) values ($1, $2, $3, $4, $5)
			returning id`, u.ID, b.Target, name, reason, text).Scan(&id); err != nil {
			return err
		}
		sub, err := moderation.Submit(ctx, tx, Kind, map[string]any{"report": id, "target": b.Target, "name": name, "reason": reason, "text": text},
			&u.ID, deref(u.University))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update campus_map_reports set submission_id = $2 where id = $1`, id, sub)
		return err
	})
	switch {
	case errors.Is(err, errLimit):
		fail(w, r, "limit", http.StatusTooManyRequests)
	case err != nil:
		log.Printf("campusmap: report: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
	default:
		httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "status": "pending"})
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

/* ---------- moderation: the correction ---------- */

// A correction (campus_map_fixes.patch, what GET /api/campus-map/fixes returns per target) has any of: name
// {kk, ru} (the right name, either language may be missing), hours (opening hours as text), at [lon, lat] (the right
// point), gone (the place no longer exists: the map hides it), note (a line shown under the item).

// patchOf reads the fix_* fields a moderator wrote into the payload; empty when there are none.
func patchOf(p map[string]any) map[string]any {
	out := map[string]any{}
	str := func(k string) string { s, _ := p[k].(string); return strings.TrimSpace(s) }
	name := map[string]string{}
	if s := str("fix_name_kk"); s != "" {
		name["kk"] = s
	}
	if s := str("fix_name_ru"); s != "" {
		name["ru"] = s
	}
	if len(name) > 0 {
		out["name"] = name
	}
	if s := str("fix_hours"); s != "" {
		out["hours"] = s
	}
	if s := str("fix_note"); s != "" {
		out["note"] = s
	}
	if lat, lon, ok := latLon(p["fix_lat"], p["fix_lon"]); ok {
		out["at"] = []float64{lon, lat}
	}
	if g, _ := p["fix_gone"].(bool); g {
		out["gone"] = true
	}
	return out
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(x, ",", ".")), 64)
		return f, err == nil
	}
	return 0, false
}

// latLon: both set and inside Astana's box (51.0–51.3 N, 71.2–71.7 E).
func latLon(a, b any) (float64, float64, bool) {
	lat, ok1 := num(a)
	lon, ok2 := num(b)
	if !ok1 || !ok2 || math.IsNaN(lat) || math.IsNaN(lon) {
		return 0, 0, false
	}
	return lat, lon, lat >= 51.0 && lat <= 51.3 && lon >= 71.2 && lon <= 71.7
}

type fieldErr string

func (e fieldErr) Error() string { return string(e) }

// edit: the moderator's correction of a pending report. Only the fix_* fields change; the report itself stays.
func edit(old, in map[string]any, _ string) (map[string]any, error) {
	next := map[string]any{}
	for k, v := range old {
		if !strings.HasPrefix(k, "fix_") {
			next[k] = v
		}
	}
	for _, k := range []string{"fix_name_kk", "fix_name_ru", "fix_hours", "fix_note"} {
		v, ok := in[k]
		if !ok || v == nil {
			continue
		}
		s, isStr := v.(string)
		max := nameMax
		if k == "fix_hours" || k == "fix_note" {
			max = textMax
		}
		c, okc := clean(s, max, false)
		if !isStr || !okc {
			return nil, fieldErr(k)
		}
		if c != "" {
			next[k] = c
		}
	}
	_, hasLat := in["fix_lat"]
	_, hasLon := in["fix_lon"]
	if (hasLat || hasLon) && !(blank(in["fix_lat"]) && blank(in["fix_lon"])) {
		lat, lon, ok := latLon(in["fix_lat"], in["fix_lon"])
		if !ok {
			return nil, fieldErr("fix_lat")
		}
		next["fix_lat"], next["fix_lon"] = lat, lon
	}
	if v, ok := in["fix_gone"]; ok {
		g, isBool := v.(bool)
		if !isBool {
			return nil, fieldErr("fix_gone")
		}
		if g {
			next["fix_gone"] = true
		}
	}
	return next, nil
}

// blank: a field the moderator left empty (cleared)
func blank(v any) bool {
	if v == nil {
		return true
	}
	str, ok := v.(string)
	return ok && strings.TrimSpace(str) == ""
}

func payload(s moderation.Submission) map[string]any {
	var p map[string]any
	if err := json.Unmarshal(s.Payload, &p); err != nil || p == nil {
		return map[string]any{}
	}
	return p
}

// approve turns the moderator's correction into an overlay row; without one it refuses (409): approving a report
// that changes nothing would tell the student «түзетілді» for nothing.
func approve(ctx context.Context, tx pgx.Tx, s moderation.Submission) error {
	p := payload(s)
	patch := patchOf(p)
	if len(patch) == 0 {
		return &moderation.Refusal{Code: "no_fix", Msg: msgs["no_fix"]}
	}
	target, _ := p["target"].(string)
	if !ValidTarget(target) {
		return &moderation.Refusal{Code: "bad_target", Msg: msgs["bad_target"]}
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	var report *int64
	if v, ok := num(p["report"]); ok {
		id := int64(v)
		report = &id
	}
	var exists bool
	if report != nil {
		if err := tx.QueryRow(ctx, `select exists (select 1 from campus_map_reports where id = $1)`, *report).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			report = nil
		}
	}
	if _, err := tx.Exec(ctx, `insert into campus_map_fixes (target, patch, report_id) values ($1, $2::jsonb, $3)`, target, string(raw), report); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update campus_map_reports set status = 'fixed' where submission_id = $1`, s.ID)
	return err
}

// notice: «түзетілді» on approval, the reason on rejection.
func notice(s moderation.Submission, approved bool, lang string) string {
	p := payload(s)
	name, _ := p["name"].(string)
	name = html.EscapeString(name)
	reason := ""
	if s.Reason != nil {
		reason = html.EscapeString(*s.Reason)
	}
	if lang == "ru" {
		if approved {
			return fmt.Sprintf("Карта: по вашему сообщению «%s» исправлено. Спасибо!", name)
		}
		return fmt.Sprintf("Карта: ваше сообщение о «%s» рассмотрено, изменений нет.\nПричина: %s", name, reason)
	}
	if approved {
		return fmt.Sprintf("Карта: «%s» туралы хабарламаңыз бойынша түзетілді. Рахмет!", name)
	}
	return fmt.Sprintf("Карта: «%s» туралы хабарламаңыз қаралды, өзгеріс енгізілмеді.\nСебебі: %s", name, reason)
}

/* ---------- GET /api/campus-map/fixes ---------- */

// Fix is the merged correction of one target: later approvals win field by field.
type Fix struct {
	Target string         `json:"target"`
	Patch  map[string]any `json:"patch"`
	At     time.Time      `json:"at"`
}

// Fixes merges every approved correction per target (oldest first, so the newest field wins).
func Fixes(ctx context.Context, tx pgx.Tx) ([]Fix, error) {
	rows, err := tx.Query(ctx, `select target, patch, approved_at from campus_map_fixes order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byTarget := map[string]*Fix{}
	var order []string
	for rows.Next() {
		var t string
		var raw []byte
		var at time.Time
		if err := rows.Scan(&t, &raw, &at); err != nil {
			return nil, err
		}
		var p map[string]any
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		f := byTarget[t]
		if f == nil {
			f = &Fix{Target: t, Patch: map[string]any{}}
			byTarget[t] = f
			order = append(order, t)
		}
		for k, v := range p {
			f.Patch[k] = v
		}
		f.At = at
	}
	out := make([]Fix, 0, len(order))
	for _, t := range order {
		out = append(out, *byTarget[t])
	}
	return out, rows.Err()
}

func fixes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var list []Fix
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		list, err = Fixes(ctx, tx)
		return err
	})
	if errors.Is(err, db.ErrNoDB) {
		list, err = []Fix{}, nil
	}
	if err != nil {
		log.Printf("campusmap: fixes: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	// public facts; a fresh approval shows within five minutes
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.JSON(w, http.StatusOK, map[string]any{"fixes": list})
}
