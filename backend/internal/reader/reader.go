// Package reader stores a student's own marks on the library's books and where they stopped (FEATURE_READER,
// on unless switched off; docs/READER.md). The books themselves are static files (/files/swr/<name>) read in
// the browser with pdf.js; nothing here touches them, and nothing is written into a PDF.
//
// Marks are made on the device and synced in batches from its offline queue (frontend/src/features/reader):
// every mark carries a device-made id and a revision (the device's edit time in ms). Sending the same batch twice
// changes nothing, an older revision never overwrites a newer one, and a deletion is a tombstone with its own
// revision, so two devices converge on the newest edit. Coordinates are page-relative (0..1), so a mark does not
// depend on the zoom or the screen it was made on.
package reader

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Feature is the switch name (FEATURE_READER, on unless set to off).
const Feature = "reader"

const (
	// MaxPerBook caps the live marks of one student in one book.
	MaxPerBook = 3000
	// MaxRowsPerBook caps the stored rows (live marks and tombstones) of one student in one book, so one book's
	// state always fits in one bounded answer.
	MaxRowsPerBook = 2 * MaxPerBook
	// MaxBytesPerBook caps the stored mark data of one student in one book (live marks and tombstones).
	MaxBytesPerBook = 4 << 20
	// MaxRowsPerUser and MaxBytesPerUser cap one student's marks over all books (disk use of one account).
	MaxRowsPerUser  = 30000
	MaxBytesPerUser = 16 << 20
	// StateReaders is how many book states the server builds at once: each one is held in memory whole.
	StateReaders = 4
	// MaxBatch caps the upserts (and, separately, the deletions) of one sync request.
	MaxBatch = 100
	// MaxBody is the largest sync request body.
	MaxBody = 1 << 20
	// MaxData is the largest encoded `data` of one mark (the table allows 64 KB).
	MaxData = 48 << 10
	// MaxPoints caps the points of one ink stroke.
	MaxPoints = 4000
	// MaxRects caps the rectangles of one highlight.
	MaxRects = 200
	// MaxText caps a note's or a quote's length (characters).
	MaxText = 2000
	// SyncPerHour and ProgressPerHour are the per-student rate limits of the write endpoints.
	SyncPerHour     = 600
	ProgressPerHour = 1200
	// RecentBooks is the length of «Менің кітаптарым».
	RecentBooks = 30
	// TombstoneDays: a deletion is kept this long for other devices, then purged.
	TombstoneDays = 30
)

var (
	msgInvalid  = httpx.Msg{KK: "Белгі дұрыс емес.", RU: "Неверная пометка."}
	msgLimit    = httpx.Msg{KK: "Бұл кітапта белгі тым көп. Біразын өшіріңіз.", RU: "В этой книге слишком много пометок. Удалите часть."}
	msgNotFound = httpx.Msg{KK: "Белгі табылмады.", RU: "Пометка не найдена."}
	msgBook     = httpx.Msg{KK: "Кітап табылмады.", RU: "Книга не найдена."}
	msgQuota    = httpx.Msg{KK: "Белгілерге арналған орын толды. Біразын өшіріңіз.", RU: "Место для пометок закончилось. Удалите часть."}
)

//go:embed books.txt
var booksTxt string

// library is the set of book ids the reader accepts (books.txt, from the frontend catalogue): any other id is a 404,
// so one account cannot spread marks over an unbounded number of made-up books.
var library = func() map[string]bool {
	m := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(booksTxt))
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
			m[l] = true
		}
	}
	return m
}()

// stateSem bounds the book states built at the same time (each is assembled in memory before it is written).
var stateSem = make(chan struct{}, StateReaders)

var (
	fileRe = regexp.MustCompile(`^[0-9]{1,12}$`)
	idRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{8,40}$`)
	blkRe  = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,40}$`)
	kinds  = map[string]bool{"highlight": true, "ink": true, "note": true, "bookmark": true}
	colors = map[string]bool{"yellow": true, "green": true, "blue": true, "pink": true, "red": true, "black": true, "violet": true}
)

func init() {
	me.RegisterExport("readerAnnotations", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select file_id, id, page, kind, color, data, rev, created_at, updated_at from reader_annotations
			where user_id = app_user_id() and not deleted order by file_id, page, created_at`)
	})
	me.RegisterExport("readerProgress", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select file_id, page, pages, zoom, mode, updated_at from reader_progress
			where user_id = app_user_id() order by updated_at desc`)
	})
}

// Routes wires the reader endpoints behind FEATURE_READER.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/reader/books", auth.Need(books))
	h("GET /api/reader/books/{file}", auth.Need(state))
	h("POST /api/reader/books/{file}/sync", auth.Write(auth.Need(syncBatch)))
	h("DELETE /api/reader/books/{file}/annotations/{id}", auth.Write(auth.Need(remove)))
	h("PUT /api/reader/books/{file}/progress", auth.Write(auth.Need(saveProgress)))
}

// Annotation is one mark as the API sends and receives it.
type Annotation struct {
	ID        string          `json:"id"`
	Page      int             `json:"page"`
	Kind      string          `json:"kind"`
	Color     *string         `json:"color"`
	Data      json.RawMessage `json:"data"`
	Rev       int64           `json:"rev"`
	Deleted   bool            `json:"deleted"`
	CreatedAt *time.Time      `json:"createdAt,omitempty"`
	UpdatedAt *time.Time      `json:"updatedAt,omitempty"`
}

// Progress is where a student stopped in one book.
type Progress struct {
	FileID    string    `json:"fileId"`
	Page      int       `json:"page"`
	Pages     *int      `json:"pages"`
	Zoom      float64   `json:"zoom"`
	Mode      string    `json:"mode"`
	UpdatedAt time.Time `json:"updatedAt"`
	Marks     int       `json:"marks"`
}

const cols = `id, page, kind, color, data, rev, deleted, created_at, updated_at`

func scan(row pgx.Row) (Annotation, error) {
	var a Annotation
	var data []byte
	var c, u time.Time
	err := row.Scan(&a.ID, &a.Page, &a.Kind, &a.Color, &data, &a.Rev, &a.Deleted, &c, &u)
	a.Data, a.CreatedAt, a.UpdatedAt = data, &c, &u
	return a, err
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("reader: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func limited(w http.ResponseWriter, r *http.Request, key string, n int) bool {
	ok, retry := ratelimit.Allow(r.Context(), key, n, time.Hour)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
	}
	return !ok
}

func fileOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	f := r.PathValue("file")
	if !fileRe.MatchString(f) || !library[f] {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
		return "", false
	}
	return f, true
}

// ---------- validation ----------

func unit(v float64) bool { return !math.IsNaN(v) && v >= 0 && v <= 1 }

func text(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !strings.ContainsRune(s, 0)
}

type rect [4]float64

func (q rect) ok() bool {
	return unit(q[0]) && unit(q[1]) && unit(q[2]) && unit(q[3]) && q[0]+q[2] <= 1.0001 && q[1]+q[3] <= 1.0001
}

type anchor struct {
	Block string `json:"block"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type highlightData struct {
	Rects  []rect  `json:"rects"`
	Quote  string  `json:"quote"`
	Prefix string  `json:"prefix,omitempty"`
	Suffix string  `json:"suffix,omitempty"`
	Anchor *anchor `json:"anchor,omitempty"`
	Note   string  `json:"note,omitempty"`
}

type inkData struct {
	Tool   string       `json:"tool"`
	Width  float64      `json:"width"`
	Points [][3]float64 `json:"points"`
}

type noteData struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Text string  `json:"text"`
}

type bookmarkData struct {
	Label string `json:"label"`
}

// decodeStrict decodes raw into v rejecting unknown fields, so the stored shape is exactly the checked one.
func decodeStrict(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

// clean validates one mark and returns its data re-encoded in the checked shape.
func clean(a Annotation) ([]byte, bool) {
	if !idRe.MatchString(a.ID) || a.Page < 1 || a.Page > 20000 || !kinds[a.Kind] || a.Rev <= 0 || a.Rev > 1<<53 {
		return nil, false
	}
	if a.Color != nil && !colors[*a.Color] {
		return nil, false
	}
	if len(a.Data) == 0 || len(a.Data) > MaxData {
		return nil, false
	}
	var v any
	switch a.Kind {
	case "highlight":
		var d highlightData
		if decodeStrict(a.Data, &d) != nil || len(d.Rects) > MaxRects || !text(d.Quote, MaxText) || !text(d.Prefix, 64) ||
			!text(d.Suffix, 64) || !text(d.Note, MaxText) || (len(d.Rects) == 0 && d.Anchor == nil) || strings.TrimSpace(d.Quote) == "" {
			return nil, false
		}
		for _, q := range d.Rects {
			if !q.ok() {
				return nil, false
			}
		}
		if d.Anchor != nil && (!blkRe.MatchString(d.Anchor.Block) || d.Anchor.Start < 0 || d.Anchor.End <= d.Anchor.Start || d.Anchor.End > 1_000_000) {
			return nil, false
		}
		v = d
	case "ink":
		var d inkData
		if decodeStrict(a.Data, &d) != nil || (d.Tool != "pen" && d.Tool != "marker") || !(d.Width > 0 && d.Width <= 0.1) ||
			len(d.Points) < 1 || len(d.Points) > MaxPoints {
			return nil, false
		}
		for _, p := range d.Points {
			if !unit(p[0]) || !unit(p[1]) || !unit(p[2]) {
				return nil, false
			}
		}
		v = d
	case "note":
		var d noteData
		if decodeStrict(a.Data, &d) != nil || !unit(d.X) || !unit(d.Y) || !text(d.Text, MaxText) || strings.TrimSpace(d.Text) == "" {
			return nil, false
		}
		v = d
	case "bookmark":
		var d bookmarkData
		if decodeStrict(a.Data, &d) != nil || !text(d.Label, 120) {
			return nil, false
		}
		v = d
	}
	out, err := json.Marshal(v)
	if err != nil || len(out) > MaxData {
		return nil, false
	}
	return out, true
}

// ---------- handlers ----------

// state: GET /api/reader/books/{file}[?offset=&limit=] — the student's marks in this book (with tombstones, so
// another device drops what was deleted here) and the saved position. A book holds at most MaxRowsPerBook rows and
// MaxBytesPerBook of data, so the default page (MaxRowsPerBook) is the whole book; `next` is the offset of the
// following page when there is one.
func state(w http.ResponseWriter, r *http.Request, u *auth.User) {
	file, ok := fileOf(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	offset, limit := 0, MaxRowsPerBook
	if s := q.Get("offset"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 0 || v > MaxRowsPerBook {
			httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
			return
		}
		offset = v
	}
	if s := q.Get("limit"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 1 || v > MaxRowsPerBook {
			httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
			return
		}
		limit = v
	}
	ctx := r.Context()
	select {
	case stateSem <- struct{}{}:
		defer func() { <-stateSem }()
	case <-ctx.Done():
		return
	}
	items := []Annotation{}
	var prog *Progress
	var next *int
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+cols+` from reader_annotations where user_id = $1 and file_id = $2
			order by page, created_at, id offset $3 limit $4`, u.ID, file, offset, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := scan(rows)
			if err != nil {
				return err
			}
			items = append(items, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(items) > limit {
			items = items[:limit]
			n := offset + limit
			next = &n
		}
		var p Progress
		err = tx.QueryRow(ctx, `select file_id, page, pages, zoom, mode, updated_at from reader_progress where user_id = $1 and file_id = $2`, u.ID, file).
			Scan(&p.FileID, &p.Page, &p.Pages, &p.Zoom, &p.Mode, &p.UpdatedAt)
		if err == nil {
			prog = &p
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return nil
	})
	if err != nil {
		fail(w, r, "state", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "progress": prog, "max": MaxPerBook, "next": next})
}

type deletion struct {
	ID  string `json:"id"`
	Rev int64  `json:"rev"`
}

// syncBatch: POST /api/reader/books/{file}/sync {upserts: [Annotation], deletes: [{id, rev}]}. Idempotent: an
// item whose stored revision is the same or newer is left alone. Answers the stored state of every id it was sent,
// so the device adopts the server's copy where that one is newer.
func syncBatch(w http.ResponseWriter, r *http.Request, u *auth.User) {
	file, ok := fileOf(w, r)
	if !ok {
		return
	}
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	var body struct {
		Upserts []Annotation `json:"upserts"`
		Deletes []deletion   `json:"deletes"`
	}
	if err := httpx.Decode(r, &body, MaxBody); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if len(body.Upserts) > MaxBatch || len(body.Deletes) > MaxBatch || len(body.Upserts)+len(body.Deletes) == 0 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_batch", msgInvalid)
		return
	}
	type up struct {
		a    Annotation
		data []byte
	}
	ups := make([]up, 0, len(body.Upserts))
	seen := map[string]bool{}
	for _, a := range body.Upserts {
		data, ok := clean(a)
		if !ok || seen[a.ID] {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_annotation", msgInvalid)
			return
		}
		seen[a.ID] = true
		ups = append(ups, up{a, data})
	}
	for _, d := range body.Deletes {
		if !idRe.MatchString(d.ID) || d.Rev <= 0 || d.Rev > 1<<53 || seen[d.ID] {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_annotation", msgInvalid)
			return
		}
		seen[d.ID] = true
	}
	if limited(w, r, "reader:sync:u:"+strconv.FormatInt(u.ID, 10), SyncPerHour) {
		return
	}
	errLimit, errQuota := errors.New("limit"), errors.New("quota")
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	out := []Annotation{}
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		// one sync at a time per student, so two parallel batches cannot pass the cap together
		if _, err := tx.Exec(ctx, `select 1 from users where id = $1 for update`, u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from reader_annotations where user_id = $1 and file_id = $2 and deleted
			and updated_at < now() - $3::int * interval '1 day'`, u.ID, file, TombstoneDays); err != nil {
			return err
		}
		newIDs, newBytes := 0, 0
		for _, x := range ups {
			if !x.a.Deleted {
				newIDs++
			}
			newBytes += len(x.data)
		}
		if len(ups) > 0 {
			// what is stored after this batch: the rows it does not touch, plus its own upserts (tombstones included,
			// they are rows with data too). Deletions alone never grow anything, so they always pass.
			var live, rows, bytes, userRows, userBytes int
			if err := tx.QueryRow(ctx, `select
					count(*) filter (where file_id = $2 and not deleted),
					count(*) filter (where file_id = $2),
					coalesce(sum(octet_length(data::text)) filter (where file_id = $2), 0),
					count(*),
					coalesce(sum(octet_length(data::text)), 0)
				from reader_annotations where user_id = $1 and not (file_id = $2 and id = any($3))`, u.ID, file, ids).
				Scan(&live, &rows, &bytes, &userRows, &userBytes); err != nil {
				return err
			}
			if live+newIDs > MaxPerBook {
				return errLimit
			}
			if rows+len(ups) > MaxRowsPerBook || bytes+newBytes > MaxBytesPerBook ||
				userRows+len(ups) > MaxRowsPerUser || userBytes+newBytes > MaxBytesPerUser {
				return errQuota
			}
		}
		for _, x := range ups {
			if _, err := tx.Exec(ctx, `insert into reader_annotations (user_id, file_id, id, page, kind, color, data, rev, deleted)
				values ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)
				on conflict (user_id, file_id, id) do update set page = excluded.page, kind = excluded.kind, color = excluded.color,
					data = excluded.data, rev = excluded.rev, deleted = excluded.deleted, updated_at = now()
				where reader_annotations.rev < excluded.rev`,
				u.ID, file, x.a.ID, x.a.Page, x.a.Kind, x.a.Color, string(x.data), x.a.Rev, x.a.Deleted); err != nil {
				return err
			}
		}
		for _, d := range body.Deletes {
			if _, err := tx.Exec(ctx, `update reader_annotations set deleted = true, rev = $4, updated_at = now()
				where user_id = $1 and file_id = $2 and id = $3 and rev < $4`, u.ID, file, d.ID, d.Rev); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `select `+cols+` from reader_annotations where user_id = $1 and file_id = $2 and id = any($3) order by id`, u.ID, file, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := scan(rows)
			if err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	switch {
	case errors.Is(err, errLimit):
		httpx.Error(w, r, http.StatusConflict, "limit_reached", msgLimit)
	case errors.Is(err, errQuota):
		httpx.Error(w, r, http.StatusConflict, "quota_reached", msgQuota)
	case err != nil:
		fail(w, r, "sync", err)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
	}
}

// remove: DELETE /api/reader/books/{file}/annotations/{id}?rev=<ms> — one mark, own rows only (RLS). Without rev
// the deletion wins over any stored revision.
func remove(w http.ResponseWriter, r *http.Request, u *auth.User) {
	file, ok := fileOf(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !idRe.MatchString(id) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	rev := time.Now().UnixMilli()
	if s := r.URL.Query().Get("rev"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v <= 0 || v > 1<<53 {
			httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
			return
		}
		rev = v
	}
	if limited(w, r, "reader:sync:u:"+strconv.FormatInt(u.ID, 10), SyncPerHour) {
		return
	}
	var found bool
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `select exists(select 1 from reader_annotations where user_id = $1 and file_id = $2 and id = $3 and not deleted)`,
			u.ID, file, id).Scan(&found); err != nil || !found {
			return err
		}
		_, err := tx.Exec(ctx, `update reader_annotations set deleted = true, rev = greatest(rev + 1, $4), updated_at = now()
			where user_id = $1 and file_id = $2 and id = $3`, u.ID, file, id, rev)
		return err
	})
	switch {
	case err != nil:
		fail(w, r, "delete", err)
	case !found:
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

// saveProgress: PUT /api/reader/books/{file}/progress {page, pages?, zoom?, mode?}.
func saveProgress(w http.ResponseWriter, r *http.Request, u *auth.User) {
	file, ok := fileOf(w, r)
	if !ok {
		return
	}
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	var body struct {
		Page  int      `json:"page"`
		Pages *int     `json:"pages"`
		Zoom  *float64 `json:"zoom"`
		Mode  string   `json:"mode"`
	}
	if err := httpx.Decode(r, &body, 1<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	zoom := 1.0
	if body.Zoom != nil {
		zoom = *body.Zoom
	}
	if body.Mode == "" {
		body.Mode = "page"
	}
	if body.Page < 1 || body.Page > 20000 || (body.Pages != nil && (*body.Pages < body.Page || *body.Pages > 20000)) ||
		math.IsNaN(zoom) || zoom < 0.25 || zoom > 6 || (body.Mode != "page" && body.Mode != "text") {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_progress", httpx.MsgBad)
		return
	}
	if limited(w, r, "reader:progress:u:"+strconv.FormatInt(u.ID, 10), ProgressPerHour) {
		return
	}
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into reader_progress (user_id, file_id, page, pages, zoom, mode) values ($1, $2, $3, $4, $5, $6)
			on conflict (user_id, file_id) do update set page = excluded.page, pages = coalesce(excluded.pages, reader_progress.pages),
				zoom = excluded.zoom, mode = excluded.mode, updated_at = now()`, u.ID, file, body.Page, body.Pages, zoom, body.Mode)
		return err
	})
	if err != nil {
		fail(w, r, "progress", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

// books: GET /api/reader/books — «Менің кітаптарым»: the most recently read books with their position and the
// number of live marks.
func books(w http.ResponseWriter, r *http.Request, u *auth.User) {
	out := []Progress{}
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select p.file_id, p.page, p.pages, p.zoom, p.mode, p.updated_at,
				(select count(*) from reader_annotations a where a.user_id = p.user_id and a.file_id = p.file_id and not a.deleted)
			from reader_progress p where p.user_id = $1 order by p.updated_at desc limit $2`, u.ID, RecentBooks)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Progress
			if err := rows.Scan(&p.FileID, &p.Page, &p.Pages, &p.Zoom, &p.Mode, &p.UpdatedAt, &p.Marks); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, "books", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}
