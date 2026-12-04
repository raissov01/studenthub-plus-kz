package coworking

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// ---------- admin model ----------

type AdminSeat struct {
	ID        int64  `json:"id"`
	SpaceID   int64  `json:"space_id"`
	Label     string `json:"label"`
	Capacity  int    `json:"capacity"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	W         int    `json:"w"`
	H         int    `json:"h"`
	HasSocket bool   `json:"has_socket"`
	QRToken   string `json:"qr_token"`
	Active    bool   `json:"active"`
}

type AdminSpace struct {
	ID        int64       `json:"id"`
	Slug      string      `json:"slug"`
	NameKK    string      `json:"name_kk"`
	NameRU    string      `json:"name_ru"`
	NameEN    *string     `json:"name_en"`
	Location  string      `json:"location"`
	OpenHour  int         `json:"open_hour"`
	CloseHour int         `json:"close_hour"`
	LayoutW   int         `json:"layout_w"`
	LayoutH   int         `json:"layout_h"`
	Active    bool        `json:"active"`
	CreatedAt string      `json:"created_at"`
	Seats     []AdminSeat `json:"seats"`
}

// AdminUser is the booker, shown to the site admin only (the clubs admin convention: id, name, Telegram username).
type AdminUser struct {
	ID       int64   `json:"id"`
	Name     *string `json:"name"`
	Username *string `json:"username"`
}

type AdminBooking struct {
	Booking
	User        AdminUser `json:"user"`
	CreatedAt   string    `json:"created_at"`
	CancelledAt *string   `json:"cancelled_at"`
}

const adminSpaceCols = `id, slug, name_kk, name_ru, name_en, location, open_hour, close_hour, layout_w, layout_h, active, created_at`
const adminSeatCols = `id, space_id, label, capacity, x, y, w, h, has_socket, qr_token, active`

func scanSpace(x pgx.Row) (*AdminSpace, error) {
	var s AdminSpace
	var created time.Time
	err := x.Scan(&s.ID, &s.Slug, &s.NameKK, &s.NameRU, &s.NameEN, &s.Location, &s.OpenHour, &s.CloseHour, &s.LayoutW, &s.LayoutH, &s.Active, &created)
	s.CreatedAt = stamp(created)
	s.Seats = []AdminSeat{}
	return &s, err
}

func scanSeat(x pgx.Row) (AdminSeat, error) {
	var s AdminSeat
	err := x.Scan(&s.ID, &s.SpaceID, &s.Label, &s.Capacity, &s.X, &s.Y, &s.W, &s.H, &s.HasSocket, &s.QRToken, &s.Active)
	return s, err
}

func loadSpace(ctx context.Context, tx pgx.Tx, id int64) (*AdminSpace, error) {
	s, err := scanSpace(tx.QueryRow(ctx, "select "+adminSpaceCols+" from coworking_spaces where id = $1", id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "select "+adminSeatCols+" from coworking_seats where space_id = $1 order by id", id)
	if err != nil {
		return nil, err
	}
	s.Seats, err = pgx.CollectRows(rows, func(x pgx.CollectableRow) (AdminSeat, error) { return scanSeat(x) })
	return s, err
}

func loadSeat(ctx context.Context, tx pgx.Tx, id int64) (AdminSeat, error) {
	return scanSeat(tx.QueryRow(ctx, "select "+adminSeatCols+" from coworking_seats where id = $1", id))
}

func audit(ctx context.Context, tx pgx.Tx, actor int64, action string, target *int64, meta map[string]any) error {
	raw, _ := json.Marshal(meta)
	_, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, meta) values ($1, $2, $3, $4::jsonb)`, actor, action, target, string(raw))
	return err
}

// newToken is a sticker token: 128 random bits, base64url without padding (22 characters).
func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ---------- validation ----------

var reSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,47}$`)

// cleanText trims s and checks its length in runes; control characters are refused.
func cleanText(s string, min, max int) (string, bool) {
	s = strings.TrimSpace(s)
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", false
	}
	n := utf8.RuneCountInString(s)
	return s, n >= min && n <= max
}

func invalid(w http.ResponseWriter, r *http.Request, field string) {
	msg := MsgInvalid.KK
	if httpx.Lang(r) == "ru" {
		msg = MsgInvalid.RU
	}
	httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "invalid_input", "field": field, "message": msg}})
}

type spaceIn struct {
	Slug      *string `json:"slug"`
	NameKK    *string `json:"name_kk"`
	NameRU    *string `json:"name_ru"`
	NameEN    *string `json:"name_en"`
	Location  *string `json:"location"`
	OpenHour  *int    `json:"open_hour"`
	CloseHour *int    `json:"close_hour"`
	LayoutW   *int    `json:"layout_w"`
	LayoutH   *int    `json:"layout_h"`
	Active    *bool   `json:"active"`
}

// apply overlays the given fields on s and validates the result; it returns the first bad field.
func (in *spaceIn) apply(s *AdminSpace) string {
	if in.Slug != nil {
		v := strings.TrimSpace(*in.Slug)
		if !reSlug.MatchString(v) {
			return "slug"
		}
		s.Slug = v
	}
	text := func(p *string, dst *string, field string, min, max int) string {
		if p == nil {
			return ""
		}
		v, ok := cleanText(*p, min, max)
		if !ok {
			return field
		}
		*dst = v
		return ""
	}
	if f := text(in.NameKK, &s.NameKK, "name_kk", 2, 120); f != "" {
		return f
	}
	if f := text(in.NameRU, &s.NameRU, "name_ru", 2, 120); f != "" {
		return f
	}
	if f := text(in.Location, &s.Location, "location", 0, 200); f != "" {
		return f
	}
	if in.NameEN != nil {
		v, ok := cleanText(*in.NameEN, 0, 120)
		if !ok || utf8.RuneCountInString(v) == 1 {
			return "name_en"
		}
		if v == "" {
			s.NameEN = nil
		} else {
			s.NameEN = &v
		}
	}
	if in.OpenHour != nil {
		s.OpenHour = *in.OpenHour
	}
	if in.CloseHour != nil {
		s.CloseHour = *in.CloseHour
	}
	if in.LayoutW != nil {
		s.LayoutW = *in.LayoutW
	}
	if in.LayoutH != nil {
		s.LayoutH = *in.LayoutH
	}
	if in.Active != nil {
		s.Active = *in.Active
	}
	switch {
	case s.Slug == "":
		return "slug"
	case s.NameKK == "":
		return "name_kk"
	case s.NameRU == "":
		return "name_ru"
	case s.OpenHour < 0 || s.OpenHour > 23:
		return "open_hour"
	case s.CloseHour < 1 || s.CloseHour > 24 || s.CloseHour <= s.OpenHour:
		return "close_hour"
	case s.LayoutW < 100 || s.LayoutW > 5000:
		return "layout_w"
	case s.LayoutH < 100 || s.LayoutH > 5000:
		return "layout_h"
	}
	return ""
}

type seatIn struct {
	Label     *string `json:"label"`
	Capacity  *int    `json:"capacity"`
	X         *int    `json:"x"`
	Y         *int    `json:"y"`
	W         *int    `json:"w"`
	H         *int    `json:"h"`
	HasSocket *bool   `json:"has_socket"`
	Active    *bool   `json:"active"`
}

// apply overlays the given fields on s and validates them against the space's canvas.
func (in *seatIn) apply(s *AdminSeat, layoutW, layoutH int) string {
	if in.Label != nil {
		v, ok := cleanText(*in.Label, 1, 20)
		if !ok {
			return "label"
		}
		s.Label = v
	}
	for _, p := range []struct {
		src *int
		dst *int
	}{{in.Capacity, &s.Capacity}, {in.X, &s.X}, {in.Y, &s.Y}, {in.W, &s.W}, {in.H, &s.H}} {
		if p.src != nil {
			*p.dst = *p.src
		}
	}
	if in.HasSocket != nil {
		s.HasSocket = *in.HasSocket
	}
	if in.Active != nil {
		s.Active = *in.Active
	}
	switch {
	case s.Label == "":
		return "label"
	case s.Capacity != 1 && s.Capacity != 2:
		return "capacity"
	case s.W < 1 || s.W > layoutW:
		return "w"
	case s.H < 1 || s.H > layoutH:
		return "h"
	case s.X < 0 || s.X+s.W > layoutW:
		return "x"
	case s.Y < 0 || s.Y+s.H > layoutH:
		return "y"
	}
	return ""
}

// ---------- live bookings on deactivation / hours change ----------

// cancelLive cancels the live bookings (holding the seat and not ended) of one seat (seatID) or a whole space
// (spaceID) that keep rejects (keep nil: all of them), with one audit_log row each (target: the booker), in the
// caller's transaction; it returns how many. The caller holds the seat or space row FOR UPDATE, and createBooking
// reads them FOR SHARE, so no booking slips in between.
func cancelLive(ctx context.Context, tx pgx.Tx, actor int64, now time.Time, seatID, spaceID int64, reason string, keep func(*row) bool) (int, error) {
	where, arg := "b.seat_id = $2", seatID
	if seatID == 0 {
		where, arg = "s.space_id = $2", spaceID
	}
	rows, err := tx.Query(ctx, "select "+bookingCols+bookingFrom+" where b.status in ('booked', 'checked_in') and b.ends_at > $1 and "+
		where+" order by b.id for update of b", now, arg)
	if err != nil {
		return 0, err
	}
	list, err := collectRows(rows)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range list {
		b := &list[i]
		if !b.blocking(now) || (keep != nil && keep(b)) {
			continue
		}
		if _, err := tx.Exec(ctx, `update coworking_bookings set status = 'cancelled', cancelled_at = $2, cancelled_by_admin = true where id = $1`, b.ID, now); err != nil {
			return 0, err
		}
		if err := audit(ctx, tx, actor, "coworking_booking_cancel", &b.UserID, map[string]any{"booking": b.ID, "reason": reason}); err != nil {
			return 0, err
		}
		n++
	}
	return n, nil
}

// fitsHours: the booking lies inside open..close of its own Almaty day.
func fitsHours(openHour, closeHour int) func(*row) bool {
	return func(b *row) bool {
		day := dayStart(b.StartsAt)
		return !b.StartsAt.Before(day.Add(time.Duration(openHour)*time.Hour)) && !b.EndsAt.After(day.Add(time.Duration(closeHour)*time.Hour))
	}
}

func lockSpace(ctx context.Context, tx pgx.Tx, id int64) error {
	var x int64
	return tx.QueryRow(ctx, `select id from coworking_spaces where id = $1 for update`, id).Scan(&x)
}

func lockSeat(ctx context.Context, tx pgx.Tx, id int64) error {
	var x int64
	return tx.QueryRow(ctx, `select id from coworking_seats where id = $1 for update`, id).Scan(&x)
}

// ---------- spaces ----------

func adminSpaces(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	out := []*AdminSpace{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "select "+adminSpaceCols+" from coworking_spaces order by active desc, name_kk, id limit 500")
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(x pgx.CollectableRow) (*AdminSpace, error) { return scanSpace(x) })
		if err != nil {
			return err
		}
		byID := map[int64]*AdminSpace{}
		for _, s := range out {
			byID[s.ID] = s
		}
		rows, err = tx.Query(ctx, "select "+adminSeatCols+" from coworking_seats order by space_id, id")
		if err != nil {
			return err
		}
		seats, err := pgx.CollectRows(rows, func(x pgx.CollectableRow) (AdminSeat, error) { return scanSeat(x) })
		if err != nil {
			return err
		}
		for _, s := range seats {
			if sp := byID[s.SpaceID]; sp != nil {
				sp.Seats = append(sp.Seats, s)
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, "admin spaces", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"spaces": out})
}

func writeSpaceErr(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	code, constraint := pgCode(err)
	switch {
	case err == nil:
		return false
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSpace)
	case code == "23505" && constraint == "coworking_spaces_slug_key":
		httpx.Error(w, r, http.StatusConflict, "slug_taken", MsgSlugTaken)
	case code == "23514" || code == "22001" || code == "23502":
		invalid(w, r, "")
	default:
		fail(w, r, what, err)
	}
	return true
}

func adminCreateSpace(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	var in spaceIn
	if err := httpx.Decode(r, &in, 8<<10); err != nil {
		invalid(w, r, "")
		return
	}
	s := &AdminSpace{LayoutW: 1000, LayoutH: 600, Active: true, OpenHour: -1}
	if in.OpenHour == nil {
		invalid(w, r, "open_hour")
		return
	}
	if in.CloseHour == nil {
		invalid(w, r, "close_hour")
		return
	}
	if bad := in.apply(s); bad != "" {
		invalid(w, r, bad)
		return
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `insert into coworking_spaces (slug, name_kk, name_ru, name_en, location, open_hour, close_hour,
			layout_w, layout_h, active) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) returning id`,
			s.Slug, s.NameKK, s.NameRU, s.NameEN, s.Location, s.OpenHour, s.CloseHour, s.LayoutW, s.LayoutH, s.Active).Scan(&s.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, u.ID, "coworking_space_create", nil, map[string]any{"space": s.ID}); err != nil {
			return err
		}
		var err error
		s, err = loadSpace(ctx, tx, s.ID)
		return err
	})
	if writeSpaceErr(w, r, "admin create space", err) {
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"space": s})
}

func adminEditSpace(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSpace)
		return
	}
	var in spaceIn
	if err := httpx.Decode(r, &in, 8<<10); err != nil {
		invalid(w, r, "")
		return
	}
	now := clock(r)
	var s *AdminSpace
	bad := ""
	cancelled := 0
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockSpace(ctx, tx, id); err != nil {
			return err
		}
		var err error
		if s, err = loadSpace(ctx, tx, id); err != nil {
			return err
		}
		wasOpen, wasClose := s.OpenHour, s.CloseHour
		if bad = in.apply(s); bad != "" {
			return nil
		}
		switch {
		case !s.Active:
			cancelled, err = cancelLive(ctx, tx, u.ID, now, 0, id, "space_inactive", nil)
		case s.OpenHour != wasOpen || s.CloseHour != wasClose:
			cancelled, err = cancelLive(ctx, tx, u.ID, now, 0, id, "hours_changed", fitsHours(s.OpenHour, s.CloseHour))
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update coworking_spaces set slug = $2, name_kk = $3, name_ru = $4, name_en = $5, location = $6,
			open_hour = $7, close_hour = $8, layout_w = $9, layout_h = $10, active = $11 where id = $1`,
			id, s.Slug, s.NameKK, s.NameRU, s.NameEN, s.Location, s.OpenHour, s.CloseHour, s.LayoutW, s.LayoutH, s.Active); err != nil {
			return err
		}
		if err := audit(ctx, tx, u.ID, "coworking_space_edit", nil, map[string]any{"space": id, "cancelled_bookings": cancelled}); err != nil {
			return err
		}
		s, err = loadSpace(ctx, tx, id)
		return err
	})
	if writeSpaceErr(w, r, "admin edit space", err) {
		return
	}
	if bad != "" {
		invalid(w, r, bad)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"space": s, "cancelled_bookings": cancelled})
}

func adminDeleteSpace(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSpace)
		return
	}
	now := clock(r)
	soft := false
	cancelled := 0
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockSpace(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select exists (select 1 from coworking_bookings b join coworking_seats s on s.id = b.seat_id
			where s.space_id = $1)`, id).Scan(&soft); err != nil {
			return err
		}
		if soft {
			var err error
			if cancelled, err = cancelLive(ctx, tx, u.ID, now, 0, id, "space_deleted", nil); err != nil {
				return err
			}
		}
		q := `delete from coworking_spaces where id = $1`
		if soft {
			q = `update coworking_spaces set active = false where id = $1`
		}
		tag, err := tx.Exec(ctx, q, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return audit(ctx, tx, u.ID, "coworking_space_delete", nil, map[string]any{"space": id, "soft": soft, "cancelled_bookings": cancelled})
	})
	if writeSpaceErr(w, r, "admin delete space", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "soft": soft, "cancelled_bookings": cancelled})
}

// ---------- seats ----------

func writeSeatErr(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	code, constraint := pgCode(err)
	switch {
	case err == nil:
		return false
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSeat)
	case code == "23505" && constraint == "coworking_seats_space_id_label_key":
		httpx.Error(w, r, http.StatusConflict, "label_taken", MsgLabelTaken)
	case code == "23514" || code == "22001" || code == "23502":
		invalid(w, r, "")
	default:
		fail(w, r, what, err)
	}
	return true
}

func adminCreateSeat(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	spaceID, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSpace)
		return
	}
	var in seatIn
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		invalid(w, r, "")
		return
	}
	for field, v := range map[string]*int{"capacity": in.Capacity, "x": in.X, "y": in.Y, "w": in.W, "h": in.H} {
		if v == nil {
			invalid(w, r, field)
			return
		}
	}
	token, err := newToken()
	if err != nil {
		fail(w, r, "token", err)
		return
	}
	s := AdminSeat{SpaceID: spaceID, Active: true, QRToken: token}
	bad := ""
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var lw, lh int
		if err := tx.QueryRow(ctx, `select layout_w, layout_h from coworking_spaces where id = $1`, spaceID).Scan(&lw, &lh); err != nil {
			return errNoSpace
		}
		if bad = in.apply(&s, lw, lh); bad != "" {
			return nil
		}
		if err := tx.QueryRow(ctx, `insert into coworking_seats (space_id, label, capacity, x, y, w, h, has_socket, qr_token, active)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) returning id`,
			spaceID, s.Label, s.Capacity, s.X, s.Y, s.W, s.H, s.HasSocket, s.QRToken, s.Active).Scan(&s.ID); err != nil {
			return err
		}
		return audit(ctx, tx, u.ID, "coworking_seat_create", nil, map[string]any{"space": spaceID, "seat": s.ID})
	})
	if errors.Is(err, errNoSpace) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSpace)
		return
	}
	if writeSeatErr(w, r, "admin create seat", err) {
		return
	}
	if bad != "" {
		invalid(w, r, bad)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"seat": s})
}

var (
	errNoSpace  = errors.New("coworking: space not found")
	errHasParty = errors.New("coworking: future bookings for two")
)

func adminEditSeat(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSeat)
		return
	}
	var in seatIn
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		invalid(w, r, "")
		return
	}
	now := clock(r)
	var s AdminSeat
	bad := ""
	cancelled := 0
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// FOR UPDATE: a booking (FOR SHARE on the seat) cannot interleave with a capacity change or a deactivation
		if err := lockSeat(ctx, tx, id); err != nil {
			return err
		}
		var err error
		if s, err = loadSeat(ctx, tx, id); err != nil {
			return err
		}
		var lw, lh int
		if err := tx.QueryRow(ctx, `select layout_w, layout_h from coworking_spaces where id = $1`, s.SpaceID).Scan(&lw, &lh); err != nil {
			return err
		}
		if bad = in.apply(&s, lw, lh); bad != "" {
			return nil
		}
		if s.Capacity == 1 {
			var two bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from coworking_bookings where seat_id = $1 and party_size = 2
				and status in ('booked', 'checked_in') and ends_at > $2)`, id, now).Scan(&two); err != nil {
				return err
			}
			if two {
				return errHasParty
			}
		}
		if !s.Active {
			if cancelled, err = cancelLive(ctx, tx, u.ID, now, id, 0, "seat_inactive", nil); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `update coworking_seats set label = $2, capacity = $3, x = $4, y = $5, w = $6, h = $7,
			has_socket = $8, active = $9 where id = $1`, id, s.Label, s.Capacity, s.X, s.Y, s.W, s.H, s.HasSocket, s.Active); err != nil {
			return err
		}
		return audit(ctx, tx, u.ID, "coworking_seat_edit", nil, map[string]any{"seat": id, "cancelled_bookings": cancelled})
	})
	if errors.Is(err, errHasParty) {
		httpx.Error(w, r, http.StatusConflict, "seat_has_bookings", MsgHasParty)
		return
	}
	if writeSeatErr(w, r, "admin edit seat", err) {
		return
	}
	if bad != "" {
		invalid(w, r, bad)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"seat": s, "cancelled_bookings": cancelled})
}

func adminDeleteSeat(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSeat)
		return
	}
	now := clock(r)
	soft := false
	cancelled := 0
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockSeat(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select exists (select 1 from coworking_bookings where seat_id = $1)`, id).Scan(&soft); err != nil {
			return err
		}
		if soft {
			var err error
			if cancelled, err = cancelLive(ctx, tx, u.ID, now, id, 0, "seat_deleted", nil); err != nil {
				return err
			}
		}
		q := `delete from coworking_seats where id = $1`
		if soft {
			q = `update coworking_seats set active = false where id = $1`
		}
		tag, err := tx.Exec(ctx, q, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return audit(ctx, tx, u.ID, "coworking_seat_delete", nil, map[string]any{"seat": id, "soft": soft, "cancelled_bookings": cancelled})
	})
	if writeSeatErr(w, r, "admin delete seat", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "soft": soft, "cancelled_bookings": cancelled})
}

func adminRotateQR(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSeat)
		return
	}
	token, err := newToken()
	if err != nil {
		fail(w, r, "token", err)
		return
	}
	now := clock(r)
	var s AdminSeat
	cancelled := 0
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockSeat(ctx, tx, id); err != nil {
			return err
		}
		// the old sticker stops working: a booking not yet confirmed could no longer be checked in (and would end as
		// a no-show), so it is cancelled by the admin; checked-in ones stay
		var err error
		cancelled, err = cancelLive(ctx, tx, u.ID, now, id, 0, "qr_rotated", func(b *row) bool { return b.effective(now) == "checked_in" })
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update coworking_seats set qr_token = $2 where id = $1`, id, token)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		if err := audit(ctx, tx, u.ID, "coworking_seat_rotate_qr", nil, map[string]any{"seat": id, "cancelled_bookings": cancelled}); err != nil {
			return err
		}
		s, err = loadSeat(ctx, tx, id)
		return err
	})
	if writeSeatErr(w, r, "admin rotate qr", err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"qr_token": s.QRToken, "seat": s, "cancelled_bookings": cancelled})
}

// ---------- bookings ----------

func adminBookings(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	ctx := r.Context()
	now := clock(r)
	q := r.URL.Query()
	spaceID, err := strconv.ParseInt(q.Get("space_id"), 10, 64)
	ok := err == nil && spaceID > 0
	if !ok {
		invalid(w, r, "space_id")
		return
	}
	day, ok := parseAdminDate(q.Get("date"), now)
	if !ok {
		invalid(w, r, "date")
		return
	}
	out := []AdminBooking{}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "select "+bookingCols+", u.name, u.tg_username"+bookingFrom+` join users u on u.id = b.user_id
			where s.space_id = $1 and b.booking_date = $2::date order by b.starts_at, s.label, b.id limit 2000`, spaceID, dateStr(day))
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(x pgx.CollectableRow) (AdminBooking, error) {
			var b row
			var a AdminBooking
			err := x.Scan(&b.ID, &b.SeatID, &b.UserID, &b.StartsAt, &b.EndsAt, &b.Party, &b.Status, &b.Deadline,
				&b.CheckedInAt, &b.CancelledAt, &b.CreatedAt, &b.SeatLabel, &b.SpaceSlug, &b.NameKK, &b.NameRU, &b.NameEN,
				&a.User.Name, &a.User.Username)
			a.Booking, a.User.ID, a.CreatedAt, a.CancelledAt = b.api(now), b.UserID, stamp(b.CreatedAt), stampPtr(b.CancelledAt)
			return a, err
		})
		return err
	})
	if err != nil {
		fail(w, r, "admin bookings", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"date": dateStr(day), "bookings": out})
}

// parseAdminDate: ?date= (default today), any real date within a year either way.
func parseAdminDate(raw string, now time.Time) (time.Time, bool) {
	today := dayStart(now)
	if raw == "" {
		return today, true
	}
	d, err := time.ParseInLocation("2006-01-02", raw, Almaty)
	if err != nil || d.Before(today.AddDate(-1, 0, 0)) || d.After(today.AddDate(1, 0, 0)) {
		return time.Time{}, false
	}
	return d, true
}

func adminCancelBooking(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoBooking)
		return
	}
	now := clock(r)
	var b row
	cancellable := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		b, err = scanRow(tx.QueryRow(ctx, "select "+bookingCols+bookingFrom+" where b.id = $1 for update of b", id))
		if err != nil {
			return err
		}
		st := b.effective(now)
		if (st != "booked" && st != "checked_in") || !now.Before(b.EndsAt) {
			return nil
		}
		cancellable = true
		if _, err := tx.Exec(ctx, `update coworking_bookings set status = 'cancelled', cancelled_at = $2, cancelled_by_admin = true where id = $1`, id, now); err != nil {
			return err
		}
		b.Status, b.CancelledAt = "cancelled", &now
		return audit(ctx, tx, u.ID, "coworking_booking_cancel", &b.UserID, map[string]any{"booking": id})
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoBooking)
		return
	case err != nil:
		fail(w, r, "admin cancel", err)
		return
	case !cancellable:
		httpx.Error(w, r, http.StatusConflict, "not_cancellable", MsgNotCancel)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"booking": b.api(now)})
}
