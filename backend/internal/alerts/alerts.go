// Package alerts is saved searches with new-match alerts (FEATURE_ALERTS, on by default; docs/ALERTS.md).
//
// A student saves a search (query + filters) from «Іздеу» or a section; at most MaxPerUser per account.
// The daily /api/cron run (cronrun.OnDaily) reads /api/content (sheets, feeds, employers' jobs, admin
// records), notes when each item was first seen, and for every student collects the items that match one
// of their searches, appeared after the search was saved and were never alerted to them before. Those go
// out as ONE digest per Almaty day through notify (category «digest»: the student's switch, quiet hours and
// daily budget apply), linking to /alerts?id=<search>. An item alerts a student at most once
// (saved_search_hits); a day with a digest already sent waits for the next run.
//
// The «Сізге сәйкес» ranking runs on the device (frontend/src/lib/foryou.ts): the profile lives there.
package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/content"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Feature is the switch name (FEATURE_ALERTS, on unless set to off).
const Feature = "alerts"

// MaxPerUser caps the saved searches of one account.
const MaxPerUser = 10

// MaxDigestItems: the digest lists at most this many titles (the rest is «and N more»).
const MaxDigestItems = 5

// Now is the clock; tests move it.
var Now = time.Now

var (
	jsonMarshal   = json.Marshal
	jsonUnmarshal = json.Unmarshal
)

// Source returns the current /api/content; tests replace it.
var Source = func(ctx context.Context, now time.Time) content.Content { return content.Default.Load(ctx, now) }

// Notify queues one digest; tests replace it.
var Notify = func(ctx context.Context, userID int64, key, link, text string) error {
	_, err := notify.DigestAs(notify.WithLink(notify.WithKey(ctx, key), link), userID, notify.CatDigest, Now(), text)
	return err
}

var (
	msgInvalid   = httpx.Msg{KK: "Іздеу не сүзгі дұрыс емес.", RU: "Неверный запрос или фильтр."}
	msgName      = httpx.Msg{KK: "Атауы 1–80 таңба болсын.", RU: "Название — от 1 до 80 символов."}
	msgLimit     = httpx.Msg{KK: "Ең көбі 10 іздеу сақтауға болады. Біреуін өшіріңіз.", RU: "Можно сохранить не больше 10 поисков. Удалите один из них."}
	msgDuplicate = httpx.Msg{KK: "Бұл іздеу сақталып қойған.", RU: "Этот поиск уже сохранён."}
	msgNotFound  = httpx.Msg{KK: "Сақталған іздеу табылмады.", RU: "Сохранённый поиск не найден."}
)

func init() {
	me.RegisterExport("savedSearches", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select id, name, query, scope, filters, alerts, last_alert_at, created_at from saved_searches
			where user_id = app_user_id() order by id`)
	})
	cronrun.OnDaily(func(ctx context.Context, tx pgx.Tx) error {
		if !features.Enabled(Feature) {
			return nil
		}
		_, err := Run(ctx, tx, Now())
		return err
	})
}

// Routes wires the saved-search endpoints behind FEATURE_ALERTS.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/me/saved-searches", auth.Need(list))
	h("POST /api/me/saved-searches", auth.Write(auth.Need(create)))
	h("PATCH /api/me/saved-searches/{id}", auth.Write(auth.Need(update)))
	h("DELETE /api/me/saved-searches/{id}", auth.Write(auth.Need(remove)))
}

// Saved is one saved search as the API returns it.
type Saved struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Query       string     `json:"query"`
	Scope       string     `json:"scope"`
	Filters     Filters    `json:"filters"`
	Alerts      bool       `json:"alerts"`
	LastAlertAt *time.Time `json:"lastAlertAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

const cols = `id, name, query, scope, filters, alerts, last_alert_at, created_at`

func scan(row pgx.Row) (Saved, error) {
	var s Saved
	var f []byte
	err := row.Scan(&s.ID, &s.Name, &s.Query, &s.Scope, &f, &s.Alerts, &s.LastAlertAt, &s.CreatedAt)
	if err == nil {
		_ = json.Unmarshal(f, &s.Filters)
	}
	return s, err
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("alerts: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func list(w http.ResponseWriter, r *http.Request, u *auth.User) {
	out := []Saved{}
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `select `+cols+` from saved_searches where user_id = $1 order by id`, u.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			s, err := scan(rows)
			if err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, "list", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "max": MaxPerUser})
}

func cleanName(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	n := len([]rune(s))
	return s, n >= 1 && n <= 80 && !strings.ContainsRune(s, 0)
}

func limited(w http.ResponseWriter, r *http.Request, key string, n int, window time.Duration) bool {
	ok, retry := ratelimit.Allow(r.Context(), key, n, window)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
	}
	return !ok
}

// create: POST /api/me/saved-searches {name, query, scope, filters, alerts?}.
func create(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	var body struct {
		Name    string  `json:"name"`
		Query   string  `json:"query"`
		Scope   string  `json:"scope"`
		Filters Filters `json:"filters"`
		Alerts  *bool   `json:"alerts"`
	}
	if err := httpx.Decode(r, &body, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	s := Search{Query: body.Query, Scope: body.Scope, Filters: body.Filters}
	if !s.valid() {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_search", msgInvalid)
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		body.Name = s.Query
	}
	name, ok := cleanName(body.Name)
	if !ok {
		if strings.TrimSpace(body.Name) != "" {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_name", msgName)
			return
		}
		name = "—"
	}
	alertsOn := body.Alerts == nil || *body.Alerts
	if limited(w, r, "alerts:create:u:"+strconv.FormatInt(u.ID, 10), 30, time.Hour) {
		return
	}
	filters, _ := json.Marshal(s.Filters)
	errLimit, errDup := errors.New("limit"), errors.New("dup")
	var saved Saved
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		// one at a time per student, so two parallel saves cannot pass the cap together
		if _, err := tx.Exec(ctx, `select 1 from users where id = $1 for update`, u.ID); err != nil {
			return err
		}
		var n int
		var dup bool
		if err := tx.QueryRow(ctx, `select count(*), coalesce(bool_or(query = $2 and scope = $3 and filters = $4::jsonb), false)
			from saved_searches where user_id = $1`, u.ID, s.Query, s.Scope, string(filters)).Scan(&n, &dup); err != nil {
			return err
		}
		if dup {
			return errDup
		}
		if n >= MaxPerUser {
			return errLimit
		}
		var err error
		saved, err = scan(tx.QueryRow(ctx, `insert into saved_searches (user_id, name, query, scope, filters, alerts)
			values ($1, $2, $3, $4, $5::jsonb, $6) returning `+cols, u.ID, name, s.Query, s.Scope, string(filters), alertsOn))
		if err != nil || !alertsOn {
			return err
		}
		// asking for alerts is the explicit opt-in to «new opportunities» messages (that category is off by default)
		return notify.EnableCategory(ctx, tx, u.ID, notify.CatDigest)
	})
	switch {
	case errors.Is(err, errLimit):
		httpx.Error(w, r, http.StatusConflict, "limit_reached", msgLimit)
	case errors.Is(err, errDup):
		httpx.Error(w, r, http.StatusConflict, "duplicate", msgDuplicate)
	case err != nil:
		fail(w, r, "create", err)
	default:
		httpx.JSON(w, http.StatusCreated, map[string]any{"item": saved})
	}
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// update: PATCH /api/me/saved-searches/{id} {name?, alerts?} — own rows only (RLS).
func update(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	var body struct {
		Name   *string `json:"name"`
		Alerts *bool   `json:"alerts"`
	}
	if err := httpx.Decode(r, &body, 2<<10); err != nil || (body.Name == nil && body.Alerts == nil) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	var name *string
	if body.Name != nil {
		n, ok := cleanName(*body.Name)
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_name", msgName)
			return
		}
		name = &n
	}
	var saved Saved
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var err error
		saved, err = scan(tx.QueryRow(r.Context(), `update saved_searches set name = coalesce($2, name), alerts = coalesce($3, alerts),
			updated_at = now() where id = $1 returning `+cols, id, name, body.Alerts))
		if err != nil || body.Alerts == nil || !*body.Alerts {
			return err
		}
		return notify.EnableCategory(r.Context(), tx, u.ID, notify.CatDigest)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"item": saved})
}

// remove: DELETE /api/me/saved-searches/{id} — own rows only (RLS).
func remove(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	var n int64
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `delete from saved_searches where id = $1`, id)
		n = tag.RowsAffected()
		return err
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	if n == 0 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- the daily run ----------

type due struct {
	searchID int64
	name     string
	item     Item
}

// Run sends the day's alert digests and returns how many students got one.
func Run(ctx context.Context, tx pgx.Tx, now time.Time) (int, error) {
	items := Items(Source(ctx, now))
	today := content.AlmatyToday(now)
	keys := make([]string, 0, len(items))
	byKey := make(map[string]Item, len(items))
	for _, it := range items {
		if _, dup := byKey[it.Key()]; dup {
			continue
		}
		byKey[it.Key()] = it
		keys = append(keys, it.Key())
	}
	// the first run ever only learns what exists: nothing that was already there counts as new
	var bootstrap bool
	if err := tx.QueryRow(ctx, `select not exists (select 1 from content_first_seen)`).Scan(&bootstrap); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `insert into content_first_seen (item_key, first_seen)
		select k, case when $3 then '-infinity'::timestamptz else $2 end from unnest($1::text[]) k on conflict do nothing`, keys, now, bootstrap); err != nil {
		return 0, err
	}
	// items present before alerts existed (first_seen = -infinity) are never new
	seen := map[string]time.Time{}
	rows, err := tx.Query(ctx, `select item_key, first_seen from content_first_seen
		where item_key = any($1) and first_seen <> '-infinity'::timestamptz`, keys)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var k string
		var t time.Time
		if err := rows.Scan(&k, &t); err != nil {
			rows.Close()
			return 0, err
		}
		seen[k] = t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	type search struct {
		id, user  int64
		name      string
		lang      string
		s         Search
		createdAt time.Time
	}
	var searches []search
	srows, err := tx.Query(ctx, `select s.id, s.user_id, s.name, s.query, s.scope, s.filters, s.created_at, u.lang
		from saved_searches s join users u on u.id = s.user_id and u.deleted_at is null
		where s.alerts and not exists (select 1 from saved_search_digests d where d.user_id = s.user_id and d.day = $1::date)
		order by s.user_id, s.id`, today)
	if err != nil {
		return 0, err
	}
	for srows.Next() {
		var x search
		var f []byte
		if err := srows.Scan(&x.id, &x.user, &x.name, &x.s.Query, &x.s.Scope, &f, &x.createdAt, &x.lang); err != nil {
			srows.Close()
			return 0, err
		}
		_ = json.Unmarshal(f, &x.s.Filters)
		searches = append(searches, x)
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return 0, err
	}

	type digest struct {
		user int64
		lang string
		list []due
	}
	var digests []digest
	for i := 0; i < len(searches); {
		j := i
		for j < len(searches) && searches[j].user == searches[i].user {
			j++
		}
		mine := searches[i:j]
		i = j
		var cand []due
		picked := map[string]bool{}
		for _, s := range mine {
			for _, k := range keys {
				first, ok := seen[k]
				if !ok || picked[k] || !first.After(s.createdAt) {
					continue
				}
				if Matches(s.s, byKey[k], today) {
					picked[k] = true
					cand = append(cand, due{searchID: s.id, name: s.name, item: byKey[k]})
				}
			}
		}
		if len(cand) == 0 {
			continue
		}
		user := mine[0].user
		ck := make([]string, len(cand))
		for n, c := range cand {
			ck[n] = c.item.Key()
		}
		already := map[string]bool{}
		hrows, err := tx.Query(ctx, `select item_key from saved_search_hits where user_id = $1 and item_key = any($2)`, user, ck)
		if err != nil {
			return 0, err
		}
		for hrows.Next() {
			var k string
			if err := hrows.Scan(&k); err != nil {
				hrows.Close()
				return 0, err
			}
			already[k] = true
		}
		hrows.Close()
		if err := hrows.Err(); err != nil {
			return 0, err
		}
		fresh := cand[:0]
		for _, c := range cand {
			if !already[c.item.Key()] {
				fresh = append(fresh, c)
			}
		}
		if len(fresh) == 0 {
			continue
		}
		var claimed bool
		if err := tx.QueryRow(ctx, `insert into saved_search_digests (user_id, day, items) values ($1, $2::date, $3)
			on conflict do nothing returning true`, user, today, len(fresh)).Scan(&claimed); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		if !claimed {
			continue
		}
		for _, c := range fresh {
			if _, err := tx.Exec(ctx, `insert into saved_search_hits (user_id, item_key, search_id, alerted_at) values ($1, $2, $3, $4)
				on conflict do nothing`, user, c.item.Key(), c.searchID, now); err != nil {
				return 0, err
			}
			if _, err := tx.Exec(ctx, `update saved_searches set last_alert_at = $2 where id = $1`, c.searchID, now); err != nil {
				return 0, err
			}
		}
		digests = append(digests, digest{user: user, lang: mine[0].lang, list: fresh})
	}
	for _, d := range digests {
		key := "alerts:" + strconv.FormatInt(d.user, 10) + ":" + today
		if err := Notify(ctx, d.user, key, digestLink(d.list), digestText(d.lang, d.list)); err != nil {
			log.Printf("alerts: digest %d: %v", d.user, err)
		}
	}
	return len(digests), nil
}

// digestLink deep-links the digest: the one search's results, or the list of saved searches.
func digestLink(list []due) string {
	id := list[0].searchID
	for _, d := range list[1:] {
		if d.searchID != id {
			return "/alerts"
		}
	}
	return "/alerts?id=" + strconv.FormatInt(id, 10)
}

// digestText is the digest message in the student's language.
func digestText(lang string, list []due) string {
	var b strings.Builder
	name := list[0].name
	single := digestLink(list) != "/alerts"
	switch {
	case lang == "ru" && single:
		fmt.Fprintf(&b, "По сохранённому поиску «%s» новых совпадений: %d", name, len(list))
	case lang == "ru":
		fmt.Fprintf(&b, "По сохранённым поискам новых совпадений: %d", len(list))
	case single:
		fmt.Fprintf(&b, "«%s» сақталған іздеуіңізге жаңа сәйкестік: %d", name, len(list))
	default:
		fmt.Fprintf(&b, "Сақталған іздеулеріңізге жаңа сәйкестік: %d", len(list))
	}
	for n, d := range list {
		if n == MaxDigestItems {
			if lang == "ru" {
				fmt.Fprintf(&b, "\n…и ещё %d", len(list)-n)
			} else {
				fmt.Fprintf(&b, "\n…және тағы %d", len(list)-n)
			}
			break
		}
		b.WriteString("\n• " + d.item.Title(lang))
	}
	return b.String()
}
