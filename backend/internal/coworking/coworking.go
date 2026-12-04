// Package coworking serves coworking seat booking (FEATURE_COWORKING): a student books one seat of a university
// coworking for 1 or 2 whole hours (Asia/Almaty), today or one of the next 6 days; every seat has a QR sticker that
// anyone may scan to see the seat's state, and the booker scans it to confirm arrival. A booking not confirmed within
// 15 minutes of its start is a no-show and stops blocking the seat. No notifications are sent.
//
// Overlaps and the one-booking-per-day rule are enforced by the database (exclusion constraint and partial unique
// index, migration 20261210000100_coworking.sql). Docs: docs/COWORKING.md, API: docs/api/coworking.md.
package coworking

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

const Feature = "coworking"

// Now is replaced by tests.
var Now = time.Now

// clock is the request's moment; tests may give two concurrent requests different clocks.
var clock = func(*http.Request) time.Time { return Now() }

// Almaty is the wall clock of every coworking.
var Almaty = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return loc
	}
	return time.FixedZone("Asia/Almaty", 5*3600)
}()

const (
	maxPerDay    = 3                // bookings a student may create for one Almaty day, any status
	checkinGrace = 15 * time.Minute // a booking is released this long after max(starts_at, created_at)
	checkinEarly = 10 * time.Minute // check-in opens this long before starts_at
	daysAhead    = 6                // today plus 6 days
)

// Limits (env, docs/COWORKING.md).
func writesPerHour() int { return config.Int("COWORKING_WRITES_PER_HOUR", 30) }
func qrPerMinute() int   { return config.Int("COWORKING_QR_PER_MIN", 60) }

var (
	MsgNoSpace    = httpx.Msg{KK: "Коворкинг табылмады.", RU: "Коворкинг не найден."}
	MsgNoSeat     = httpx.Msg{KK: "Орын табылмады.", RU: "Место не найдено."}
	MsgSeatTaken  = httpx.Msg{KK: "Бұл орын осы уақытқа бос емес.", RU: "Это место на это время уже занято."}
	MsgDaily      = httpx.Msg{KK: "Бір күнге бір белсенді бронь және ең көбі 3 брондау әрекеті.", RU: "На один день — одна активная бронь и не больше 3 попыток брони."}
	MsgNoShow     = httpx.Msg{KK: "Бүгін броньға келмедіңіз: бұл күнге қайта брондауға болмайды.", RU: "Вы не пришли на бронь в этот день: повторно забронировать на этот день нельзя."}
	MsgTime       = httpx.Msg{KK: "Уақыт дұрыс емес: толық сағат, жұмыс уақыты ішінде, бүгін не алдағы 6 күн.", RU: "Неверное время: целый час, в часы работы, сегодня или в ближайшие 6 дней."}
	MsgParty      = httpx.Msg{KK: "Адам саны орынның сыйымдылығынан аспауы керек.", RU: "Число людей не должно превышать вместимость места."}
	MsgNoBooking  = httpx.Msg{KK: "Бронь табылмады.", RU: "Бронь не найдена."}
	MsgNotCancel  = httpx.Msg{KK: "Бұл броньды енді болдырмауға болмайды.", RU: "Эту бронь уже нельзя отменить."}
	MsgTooEarly   = httpx.Msg{KK: "Келгеніңізді брондың басталуына 10 минут қалғанда растауға болады.", RU: "Подтвердить приход можно за 10 минут до начала брони."}
	MsgExpired    = httpx.Msg{KK: "Растау уақыты өтіп кетті, бронь босатылды.", RU: "Время подтверждения прошло, бронь снята."}
	MsgInvalid    = httpx.Msg{KK: "Деректер толық емес не қате.", RU: "Данные неполные или неверные."}
	MsgSlugTaken  = httpx.Msg{KK: "Бұл slug бос емес.", RU: "Этот slug уже занят."}
	MsgLabelTaken = httpx.Msg{KK: "Бұл коворкингте мұндай белгілі орын бар.", RU: "В этом коворкинге уже есть место с такой меткой."}
	MsgHasParty   = httpx.Msg{KK: "Алдағы броньдарда 2 адам көрсетілген: сыйымдылықты азайтуға болмайды.", RU: "В будущих бронях указано 2 человека: вместимость нельзя уменьшить."}
)

func init() {
	me.RegisterExport("coworkingBookings", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select id, seat_id, starts_at, ends_at, party_size, status, checkin_deadline, checked_in_at,
			cancelled_at, created_at from coworking_bookings where user_id = app_user_id() order by id`)
	})
	cronrun.OnDaily(sweep)
}

// sweep is daily housekeeping (/api/cron): unconfirmed bookings past their deadline become no_show. Reads and new
// bookings already treat them as free; this only keeps the stored status honest.
func sweep(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `update coworking_bookings set status = 'no_show'
		where status = 'booked' and (checkin_deadline < now() or ends_at <= now())`)
	return err
}

// Routes wires /api/coworking/* and /api/admin/coworking/*, all behind the "coworking" switch.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.Require(Feature, fn)) }
	h("GET /api/coworking/spaces", listSpaces)
	h("GET /api/coworking/spaces/{slug}", spaceDetail)
	h("POST /api/coworking/bookings", auth.Write(auth.Need(createBooking)))
	h("GET /api/coworking/bookings/mine", auth.Need(myBookings))
	h("DELETE /api/coworking/bookings/{id}", auth.Write(auth.Need(cancelBooking)))
	h("GET /api/coworking/seat/{token}", seatByQR)
	h("POST /api/coworking/seat/{token}/check-in", auth.Write(auth.Need(checkIn)))
	// site admin
	admin := func(pattern string, fn auth.Handler) { h(pattern, auth.NeedRole(fn, "admin")) }
	adminW := func(pattern string, fn auth.Handler) { h(pattern, auth.Write(auth.NeedRole(fn, "admin"))) }
	admin("GET /api/admin/coworking/spaces", adminSpaces)
	adminW("POST /api/admin/coworking/spaces", adminCreateSpace)
	adminW("PUT /api/admin/coworking/spaces/{id}", adminEditSpace)
	adminW("DELETE /api/admin/coworking/spaces/{id}", adminDeleteSpace)
	adminW("POST /api/admin/coworking/spaces/{id}/seats", adminCreateSeat)
	adminW("PUT /api/admin/coworking/seats/{id}", adminEditSeat)
	adminW("DELETE /api/admin/coworking/seats/{id}", adminDeleteSeat)
	adminW("POST /api/admin/coworking/seats/{id}/rotate-qr", adminRotateQR)
	admin("GET /api/admin/coworking/bookings", adminBookings)
	adminW("POST /api/admin/coworking/bookings/{id}/cancel", adminCancelBooking)
}

// ---------- helpers ----------

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("coworking: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func limited(w http.ResponseWriter, r *http.Request, key string, limit int, window time.Duration) bool {
	ok, retry := ratelimit.Allow(r.Context(), "coworking:"+key, limit, window)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
	}
	return !ok
}

func pgCode(err error) (code, constraint string) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code, pe.ConstraintName
	}
	return "", ""
}

// stamp formats t as RFC 3339 in Almaty time (+05:00), whole seconds.
func stamp(t time.Time) string { return t.In(Almaty).Format(time.RFC3339) }

func stampPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := stamp(*t)
	return &s
}

// dayStart is Almaty midnight of t's day.
func dayStart(t time.Time) time.Time {
	l := t.In(Almaty)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, Almaty)
}

func dateStr(t time.Time) string { return t.In(Almaty).Format("2006-01-02") }

var reToken = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)

// ---------- model ----------

// Space is the public shape. LayoutW/LayoutH only on the space page.
type Space struct {
	ID           int64   `json:"id"`
	Slug         string  `json:"slug"`
	NameKK       string  `json:"name_kk"`
	NameRU       string  `json:"name_ru"`
	NameEN       *string `json:"name_en"`
	Location     string  `json:"location"`
	OpenHour     int     `json:"open_hour"`
	CloseHour    int     `json:"close_hour"`
	SeatsTotal   int     `json:"seats_total"`
	SeatsFreeNow int     `json:"seats_free_now"`
	LayoutW      *int    `json:"layout_w,omitempty"`
	LayoutH      *int    `json:"layout_h,omitempty"`
}

func (s *Space) openAt(now time.Time) bool {
	h := now.In(Almaty).Hour()
	return h >= s.OpenHour && h < s.CloseHour
}

// Busy is one blocking booking on a seat. Nothing in it identifies the booker; Mine is the caller's own.
type Busy struct {
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	State    string `json:"state"` // booked | checked_in
	Mine     bool   `json:"mine"`
}

// Booking is the student-facing booking.
type Booking struct {
	ID              int64   `json:"id"`
	SeatID          int64   `json:"seat_id"`
	SeatLabel       string  `json:"seat_label"`
	SpaceSlug       string  `json:"space_slug"`
	SpaceNameKK     string  `json:"space_name_kk"`
	SpaceNameRU     string  `json:"space_name_ru"`
	SpaceNameEN     *string `json:"space_name_en"`
	StartsAt        string  `json:"starts_at"`
	EndsAt          string  `json:"ends_at"`
	PartySize       int     `json:"party_size"`
	Status          string  `json:"status"`
	CheckinDeadline string  `json:"checkin_deadline"`
	CheckedInAt     *string `json:"checked_in_at"`
}

// row is a stored booking.
type row struct {
	ID, SeatID, UserID int64
	StartsAt, EndsAt   time.Time
	Party              int
	Status             string
	Deadline           time.Time
	CheckedInAt        *time.Time
	CancelledAt        *time.Time
	CreatedAt          time.Time
	SeatLabel          string
	SpaceSlug          string
	NameKK, NameRU     string
	NameEN             *string
}

// effective is the status as of now: a booked row past its check-in deadline (or its end) is a no-show even
// before the stored status catches up.
func (b *row) effective(now time.Time) string {
	if b.Status == "booked" && (now.After(b.Deadline) || !now.Before(b.EndsAt)) {
		return "no_show"
	}
	return b.Status
}

// blocking: the row holds the seat for its time range.
func (b *row) blocking(now time.Time) bool {
	switch b.effective(now) {
	case "booked", "checked_in":
		return true
	}
	return false
}

func (b *row) api(now time.Time) Booking {
	return Booking{ID: b.ID, SeatID: b.SeatID, SeatLabel: b.SeatLabel, SpaceSlug: b.SpaceSlug, SpaceNameKK: b.NameKK,
		SpaceNameRU: b.NameRU, SpaceNameEN: b.NameEN, StartsAt: stamp(b.StartsAt), EndsAt: stamp(b.EndsAt),
		PartySize: b.Party, Status: b.effective(now), CheckinDeadline: stamp(b.Deadline), CheckedInAt: stampPtr(b.CheckedInAt)}
}

const bookingCols = `b.id, b.seat_id, b.user_id, b.starts_at, b.ends_at, b.party_size, b.status, b.checkin_deadline,
	b.checked_in_at, b.cancelled_at, b.created_at, s.label, sp.slug, sp.name_kk, sp.name_ru, sp.name_en`

const bookingFrom = ` from coworking_bookings b join coworking_seats s on s.id = b.seat_id
	join coworking_spaces sp on sp.id = s.space_id`

func scanRow(x pgx.Row) (row, error) {
	var b row
	err := x.Scan(&b.ID, &b.SeatID, &b.UserID, &b.StartsAt, &b.EndsAt, &b.Party, &b.Status, &b.Deadline,
		&b.CheckedInAt, &b.CancelledAt, &b.CreatedAt, &b.SeatLabel, &b.SpaceSlug, &b.NameKK, &b.NameRU, &b.NameEN)
	return b, err
}

func collectRows(rows pgx.Rows) ([]row, error) {
	return pgx.CollectRows(rows, func(x pgx.CollectableRow) (row, error) { return scanRow(x) })
}

// busyOf lists the blocking rows as Busy, sorted by start; uid (0 = anonymous) marks the caller's own.
func busyOf(rows []row, now time.Time, uid int64) []Busy {
	out := []Busy{}
	for i := range rows {
		b := &rows[i]
		if !b.blocking(now) {
			continue
		}
		out = append(out, Busy{StartsAt: stamp(b.StartsAt), EndsAt: stamp(b.EndsAt), State: b.effective(now), Mine: uid != 0 && b.UserID == uid})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt < out[j].StartsAt })
	return out
}

// dayRows loads the booked/checked_in rows of the given seats on an Almaty date, sorted by start.
func dayRows(ctx context.Context, tx pgx.Tx, seatIDs []int64, date string) ([]row, error) {
	rows, err := tx.Query(ctx, "select "+bookingCols+bookingFrom+`
		where b.seat_id = any($1) and b.booking_date = $2::date and b.status in ('booked', 'checked_in')
		order by b.starts_at, b.id`, seatIDs, date)
	if err != nil {
		return nil, err
	}
	return collectRows(rows)
}

// ---------- public: spaces ----------

// freeNowSQL: seat s has no blocking booking covering the moment in placeholder p («$1»).
func freeNowSQL(p string) string {
	return strings.ReplaceAll(`not exists (select 1 from coworking_bookings b where b.seat_id = s.id and b.starts_at <= $T
	and b.ends_at > $T and (b.status = 'checked_in' or (b.status = 'booked' and b.checkin_deadline >= $T)))`, "$T", p)
}

const spaceCols = `sp.id, sp.slug, sp.name_kk, sp.name_ru, sp.name_en, sp.location, sp.open_hour, sp.close_hour, sp.layout_w, sp.layout_h`

func listSpaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := clock(r)
	out := []*Space{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+spaceCols+`,
			(select count(*) from coworking_seats s where s.space_id = sp.id and s.active),
			(select count(*) from coworking_seats s where s.space_id = sp.id and s.active and `+freeNowSQL("$1")+`)
			from coworking_spaces sp where sp.active order by sp.name_kk, sp.id limit 200`, now)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(x pgx.CollectableRow) (*Space, error) {
			var s Space
			var lw, lh int
			err := x.Scan(&s.ID, &s.Slug, &s.NameKK, &s.NameRU, &s.NameEN, &s.Location, &s.OpenHour, &s.CloseHour, &lw, &lh,
				&s.SeatsTotal, &s.SeatsFreeNow)
			if !s.openAt(now) {
				s.SeatsFreeNow = 0
			}
			return &s, err
		})
		return err
	})
	if err != nil {
		fail(w, r, "spaces", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"spaces": out, "now": stamp(now)})
}

// seatView is a seat on the space page.
type seatView struct {
	ID        int64  `json:"id"`
	Label     string `json:"label"`
	Capacity  int    `json:"capacity"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	W         int    `json:"w"`
	H         int    `json:"h"`
	HasSocket bool   `json:"has_socket"`
	Busy      []Busy `json:"busy"`
}

// parseDate reads ?date= (default today): today minus 7 days to today plus daysAhead.
func parseDate(raw string, now time.Time) (time.Time, bool) {
	today := dayStart(now)
	if raw == "" {
		return today, true
	}
	d, err := time.ParseInLocation("2006-01-02", raw, Almaty)
	if err != nil || d.Before(today.AddDate(0, 0, -7)) || d.After(today.AddDate(0, 0, daysAhead)) {
		return time.Time{}, false
	}
	return d, true
}

func spaceDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := clock(r)
	day, ok := parseDate(r.URL.Query().Get("date"), now)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	slug := r.PathValue("slug")
	if len(slug) > 48 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSpace)
		return
	}
	var uid int64
	if u := auth.Current(r); u != nil {
		uid = u.ID
	}
	var sp Space
	seats := []*seatView{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var lw, lh int
		err := tx.QueryRow(ctx, `select `+spaceCols+` from coworking_spaces sp where sp.slug = $1 and sp.active`, slug).Scan(
			&sp.ID, &sp.Slug, &sp.NameKK, &sp.NameRU, &sp.NameEN, &sp.Location, &sp.OpenHour, &sp.CloseHour, &lw, &lh)
		if err != nil {
			return err
		}
		sp.LayoutW, sp.LayoutH = &lw, &lh
		rows, err := tx.Query(ctx, `select id, label, capacity, x, y, w, h, has_socket from coworking_seats
			where space_id = $1 and active order by id`, sp.ID)
		if err != nil {
			return err
		}
		seats, err = pgx.CollectRows(rows, func(x pgx.CollectableRow) (*seatView, error) {
			var s seatView
			return &s, x.Scan(&s.ID, &s.Label, &s.Capacity, &s.X, &s.Y, &s.W, &s.H, &s.HasSocket)
		})
		if err != nil {
			return err
		}
		ids := make([]int64, len(seats))
		for i, s := range seats {
			ids[i] = s.ID
		}
		booked, err := dayRows(ctx, tx, ids, dateStr(day))
		if err != nil {
			return err
		}
		bySeat := map[int64][]row{}
		for _, b := range booked {
			bySeat[b.SeatID] = append(bySeat[b.SeatID], b)
		}
		sp.SeatsTotal = len(seats)
		for _, s := range seats {
			s.Busy = busyOf(bySeat[s.ID], now, uid)
		}
		if sp.openAt(now) {
			return tx.QueryRow(ctx, `select count(*) from coworking_seats s where s.space_id = $1 and s.active and `+freeNowSQL("$2"), sp.ID, now).Scan(&sp.SeatsFreeNow)
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoSpace)
		return
	}
	if err != nil {
		fail(w, r, "space", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"space": sp, "date": dateStr(day), "now": stamp(now), "seats": seats})
}
