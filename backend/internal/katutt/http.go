package katutt

import (
	"context"
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/subgroup"
)

func init() {
	me.RegisterExport("katuTimetableFollow", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select f.group_id, k.code, f.hidden, f.notify, f.updated_at from katu_tt_follow f
			left join katu_tt_groups k on k.group_id = f.group_id where f.user_id = app_user_id()`)
	})
	me.RegisterExport("katuTimetableSubgroup", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select s.group_id, k.code, s.subject_key, s.subgroup, s.updated_at from katu_tt_subgroup s
			left join katu_tt_groups k on k.group_id = s.group_id where s.user_id = app_user_id() order by s.group_id, s.subject_key`)
	})
}

// Routes wires /api/katu-timetable/*, the admin report and the daily cron; 404 while the switch is off.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/katu-timetable/catalog", auth.Need(catalog))
	h("PUT /api/katu-timetable/follow", auth.Write(auth.Need(follow)))
	h("PUT /api/katu-timetable/subgroup", auth.Write(auth.Need(setSubgroup)))
	h("GET /api/admin/katu-timetable", auth.NeedRole(report, "admin"))
	h("POST /api/admin/katu-timetable/import", auth.Write(auth.NeedRole(importNow, "admin")))
	h("GET /api/cron/katu-timetable", cron)
}

var msgs = map[string]httpx.Msg{
	"consent_required": {KK: "Алдымен деректерді өңдеуге келісім беріңіз.", RU: "Сначала дайте согласие на обработку данных."},
	"bad_follow":       {KK: "Топ таңдалмады: тізімнен топты таңдаңыз.", RU: "Группа не выбрана: выберите группу из списка."},
	"no_group":         {KK: "Мұндай топтың ресми кестесі жоқ.", RU: "Официального расписания такой группы нет."},
	"bad_subgroup":     {KK: "Кіші топ танылмады: А, Б немесе «білмеймін» таңдаңыз.", RU: "Подгруппа не распознана: выберите А, Б или «не знаю»."},
	"too_many":         {KK: "Пән бойынша таңдаулар тым көп.", RU: "Слишком много выборов по предметам."},
	"busy":             {KK: "Импорт қазір жүріп жатыр. Бір-екі минуттан кейін есепті жаңартыңыз.", RU: "Импорт уже идёт. Обновите отчёт через пару минут."},
}

func fail(w http.ResponseWriter, r *http.Request, code string, status int) {
	httpx.Error(w, r, status, code, msgs[code])
}

func internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("katutt: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

// CatalogGroup is one row of the picker.
type CatalogGroup struct {
	GroupID   int64  `json:"group_id"`
	Code      string `json:"code"`
	Institute string `json:"institute"`
	Course    *int   `json:"course"`
	Programme string `json:"programme"`
	Lang      string `json:"lang"`
	Stale     bool   `json:"stale"`
}

// catalog: GET /api/katu-timetable/catalog — every official group (≈800 rows) for the picker institute -> course ->
// group; public university data, the same for everyone.
func catalog(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var list []CatalogGroup
	var updated *time.Time
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `select group_id, code, institute, course, programme, lang, stale from katu_tt_groups
			order by institute, course nulls last, code limit 5000`)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CatalogGroup, error) {
			var g CatalogGroup
			err := r.Scan(&g.GroupID, &g.Code, &g.Institute, &g.Course, &g.Programme, &g.Lang, &g.Stale)
			return g, err
		})
		if err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), `select max(changed_at) from katu_tt_groups`).Scan(&updated)
	})
	if err != nil {
		internal(w, r, "catalog", err)
		return
	}
	if list == nil {
		list = []CatalogGroup{}
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	httpx.JSON(w, http.StatusOK, map[string]any{"groups": list, "updated_at": updated, "source": PageURL})
}

type followIn struct {
	Mode    string `json:"mode"` // auto (my Platonus group) | group | hidden
	GroupID int64  `json:"group_id"`
	Notify  *bool  `json:"notify"`
}

// follow: PUT /api/katu-timetable/follow — the student's choice; own row only (RLS).
func follow(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	var in followIn
	if err := httpx.Decode(r, &in, 1<<10); err != nil {
		fail(w, r, "bad_follow", http.StatusBadRequest)
		return
	}
	if in.Mode != "auto" && in.Mode != "group" && in.Mode != "hidden" {
		fail(w, r, "bad_follow", http.StatusBadRequest)
		return
	}
	var gid *int64
	if in.Mode == "group" {
		if in.GroupID <= 0 {
			fail(w, r, "bad_follow", http.StatusBadRequest)
			return
		}
		gid = &in.GroupID
	}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		if gid != nil {
			var ok bool
			if err := tx.QueryRow(r.Context(), `select exists (select 1 from katu_tt_groups where group_id = $1)`, *gid).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return errNoGroup
			}
		}
		// notify keeps its value unless sent; it is false for a new row (the opt-in rule)
		_, err := tx.Exec(r.Context(), `insert into katu_tt_follow (user_id, group_id, hidden, notify) values (app_user_id(), $1, $2, coalesce($3, false))
			on conflict (user_id) do update set group_id = excluded.group_id, hidden = excluded.hidden,
			notify = coalesce($3, katu_tt_follow.notify), updated_at = now()`, gid, in.Mode == "hidden", in.Notify)
		return err
	})
	if errors.Is(err, errNoGroup) {
		fail(w, r, "no_group", http.StatusNotFound)
		return
	}
	if err != nil {
		internal(w, r, "follow", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

type subgroupIn struct {
	GroupID  int64  `json:"group_id"`
	Subject  string `json:"subject"`  // "" = every subject; else a subject key from groups/mine (official.subgroup.subjects[].key)
	Subgroup string `json:"subgroup"` // A, B, C, 1…4 (Cyrillic letters accepted); "" = «білмеймін» / back to the default
}

// maxSubgroupRows caps one student's rows (a default plus overrides: far more than any group has subjects).
const maxSubgroupRows = 60

// setSubgroup: PUT /api/katu-timetable/subgroup — the student's subgroup for one official group, for every subject
// (subject "") or one subject; own rows only (RLS). An empty subgroup removes the row.
func setSubgroup(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		fail(w, r, "consent_required", http.StatusForbidden)
		return
	}
	var in subgroupIn
	if err := httpx.Decode(r, &in, 1<<10); err != nil || in.GroupID <= 0 {
		fail(w, r, "bad_subgroup", http.StatusBadRequest)
		return
	}
	sub := subgroup.Norm(in.Subgroup)
	key := subgroup.SubjectKey(in.Subject)
	if (in.Subgroup != "" && sub == "") || len([]rune(key)) > 120 {
		fail(w, r, "bad_subgroup", http.StatusBadRequest)
		return
	}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(r.Context(), `select exists (select 1 from katu_tt_groups where group_id = $1)`, in.GroupID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errNoGroup
		}
		if sub == "" {
			_, err := tx.Exec(r.Context(), `delete from katu_tt_subgroup where user_id = app_user_id() and group_id = $1 and subject_key = $2`, in.GroupID, key)
			return err
		}
		var n int
		if err := tx.QueryRow(r.Context(), `select count(*) from katu_tt_subgroup where user_id = app_user_id()
			and not (group_id = $1 and subject_key = $2)`, in.GroupID, key).Scan(&n); err != nil {
			return err
		}
		if n >= maxSubgroupRows {
			return errTooMany
		}
		_, err := tx.Exec(r.Context(), `insert into katu_tt_subgroup (user_id, group_id, subject_key, subgroup) values (app_user_id(), $1, $2, $3)
			on conflict (user_id, group_id, subject_key) do update set subgroup = excluded.subgroup, updated_at = now()`, in.GroupID, key, sub)
		return err
	})
	switch {
	case errors.Is(err, errNoGroup):
		fail(w, r, "no_group", http.StatusNotFound)
	case errors.Is(err, errTooMany):
		fail(w, r, "too_many", http.StatusUnprocessableEntity)
	case err != nil:
		internal(w, r, "subgroup", err)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

var (
	errNoGroup = errors.New("no such official group")
	errTooMany = errors.New("too many subgroup rows")
)

// report: GET /api/admin/katu-timetable — the last runs, every link of the page with its state, the latest run's
// problems and the group counts.
func report(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	out := map[string]any{"page": PageURL}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var runs, sources, problems []byte
		if err := tx.QueryRow(ctx, `select coalesce(jsonb_agg(x order by x.id desc), '[]') from (select id, trigger, status, started_at, finished_at, stats,
			jsonb_array_length(problems) as problem_count from katu_tt_runs order by id desc limit 20) x`).Scan(&runs); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select coalesce(jsonb_agg(s order by s.kind, s.institute), '[]') from (select url, kind, institute,
			to_char(label_date, 'YYYY-MM-DD') as label_date, status, error, fetched_at, changed_at, stats from katu_tt_sources) s`).Scan(&sources); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select coalesce((select problems from katu_tt_runs where finished_at is not null order by id desc limit 1), '[]')`).Scan(&problems); err != nil {
			return err
		}
		var groups, stale, entries, follows int
		if err := tx.QueryRow(ctx, `select (select count(*) from katu_tt_groups), (select count(*) from katu_tt_groups where stale),
			(select count(*) from group_timetable_entries where source = 'katu_official'), (select count(*) from katu_tt_follow where not hidden)`).
			Scan(&groups, &stale, &entries, &follows); err != nil {
			return err
		}
		out["runs"], out["sources"], out["problems"] = rawJSON(runs), rawJSON(sources), rawJSON(problems)
		out["groups"], out["stale"], out["entries"], out["follows"] = groups, stale, entries, follows
		return nil
	})
	if err != nil {
		internal(w, r, "report", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, out)
}

type rawJSON []byte

func (j rawJSON) MarshalJSON() ([]byte, error) {
	if len(j) == 0 {
		return []byte("null"), nil
	}
	return j, nil
}

// one background import at a time from this process (the database lock covers the timer and other processes)
var running sync.Mutex

// RunTimeout bounds one run (seven archives of ≤ 1 MB and ~400 sheets take well under a minute).
var RunTimeout = 10 * time.Minute

// Background starts the admin's run detached from the request (tests make it synchronous).
var Background = func(fn func()) { safego.Go("katutt: import run", fn) }

// importNow: POST /api/admin/katu-timetable/import {force?} — starts a run in the background; the report shows it.
func importNow(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var in struct {
		Force bool `json:"force"`
	}
	if r.ContentLength > 0 {
		if err := httpx.Decode(r, &in, 256); err != nil {
			in.Force = false
		}
	}
	if !running.TryLock() {
		fail(w, r, "busy", http.StatusConflict)
		return
	}
	uid := u.ID
	Background(func() {
		defer running.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), RunTimeout)
		defer cancel()
		if _, err := Default.Run(ctx, "admin", &uid, in.Force); err != nil && !errors.Is(err, ErrBusy) {
			log.Printf("katutt: admin run: %v", err)
		}
	})
	httpx.JSON(w, http.StatusAccepted, map[string]any{"started": true})
}

// cron: GET /api/cron/katu-timetable with "Authorization: Bearer $CRON_SECRET" (daily, studenthub-katu-timetable.timer).
func cron(w http.ResponseWriter, r *http.Request) {
	secret := config.Str("CRON_SECRET", "")
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if secret == "" || !ok || subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) != 1 {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	if !running.TryLock() {
		fail(w, r, "busy", http.StatusConflict)
		return
	}
	defer running.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), RunTimeout)
	defer cancel()
	st, err := Default.Run(ctx, "timer", nil, false)
	if errors.Is(err, ErrBusy) {
		fail(w, r, "busy", http.StatusConflict)
		return
	}
	if err != nil {
		internal(w, r, "cron", err)
		return
	}
	httpx.JSON(w, http.StatusOK, st)
}
