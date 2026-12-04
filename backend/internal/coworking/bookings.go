package coworking

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

var (
	errNoSeat   = errors.New("coworking: seat not found")
	errTime     = errors.New("coworking: invalid time")
	errParty    = errors.New("coworking: invalid party")
	errDaily    = errors.New("coworking: daily limit")
	errNoShow   = errors.New("coworking: no-show that day")
	errNotFound = errors.New("coworking: booking not found")
)

func loadBooking(ctx context.Context, tx pgx.Tx, id int64) (row, error) {
	return scanRow(tx.QueryRow(ctx, "select "+bookingCols+bookingFrom+" where b.id = $1", id))
}

// validSlot checks a requested start against the space's hours and the booking window: whole Almaty hour, inside
// open_hour..close_hour, today .. today+6 days, and the first hour not over yet (the running hour is a walk-in).
func validSlot(start time.Time, hours, openHour, closeHour int, now time.Time) bool {
	st := start.In(Almaty)
	if st.Minute() != 0 || st.Second() != 0 || st.Nanosecond() != 0 || (hours != 1 && hours != 2) {
		return false
	}
	day := dayStart(st)
	if st.Hour() < openHour || st.Hour()+hours > closeHour {
		return false
	}
	today := dayStart(now)
	if day.Before(today) || day.After(today.AddDate(0, 0, daysAhead)) {
		return false
	}
	return st.Add(time.Hour).After(now)
}

func createBooking(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	var in struct {
		SeatID    int64  `json:"seat_id"`
		StartsAt  string `json:"starts_at"`
		Hours     int    `json:"hours"`
		PartySize int    `json:"party_size"`
	}
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if limited(w, r, "w:"+itoa(u.ID), writesPerHour(), time.Hour) {
		return
	}
	if in.SeatID < 1 {
		httpx.Error(w, r, http.StatusNotFound, "seat_not_found", MsgNoSeat)
		return
	}
	start, err := time.Parse(time.RFC3339, in.StartsAt)
	if err != nil || (in.Hours != 1 && in.Hours != 2) {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_time", MsgTime)
		return
	}
	if in.PartySize == 0 {
		in.PartySize = 1
	}
	now := clock(r)
	var id int64
	create := func(tx pgx.Tx) error {
		var capacity, openHour, closeHour int
		// Lock order is seat, then student+day, then booking rows (check-in takes the seat first too). The seat row
		// FOR NO KEY UPDATE serialises every writer on one seat: with a self-compatible lock two creators both insert
		// and each waits on the other's uncommitted row in the exclusion check (deadlock). The space row FOR SHARE: an
		// admin edit (FOR UPDATE) of the seat or space cannot interleave with this booking.
		err := tx.QueryRow(ctx, `select s.capacity, sp.open_hour, sp.close_hour from coworking_seats s
			join coworking_spaces sp on sp.id = s.space_id where s.id = $1 and s.active and sp.active
			for no key update of s for share of sp`, in.SeatID).Scan(&capacity, &openHour, &closeHour)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoSeat
		}
		if err != nil {
			return err
		}
		if !validSlot(start, in.Hours, openHour, closeHour, now) {
			return errTime
		}
		if in.PartySize < 1 || in.PartySize > capacity {
			return errParty
		}
		start = start.In(Almaty)
		ends := start.Add(time.Duration(in.Hours) * time.Hour)
		date := dateStr(start)
		// one student's bookings for one day are decided one at a time (the per-day count below is race-safe)
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('coworking:' || $1::text || ':' || $2, 0))`, u.ID, date); err != nil {
			return err
		}
		// release unconfirmed bookings past their deadline that would block this seat or this student's day
		if _, err := tx.Exec(ctx, `update coworking_bookings set status = 'no_show'
			where status = 'booked' and (checkin_deadline < $1 or ends_at <= $1) and (seat_id = $2 or user_id = $3)`,
			now, in.SeatID, u.ID); err != nil {
			return err
		}
		var noShow bool
		var made, active int
		// admin-cancelled bookings do not count against the student's 3 a day
		if err := tx.QueryRow(ctx, `select coalesce(bool_or(status = 'no_show'), false), count(*) filter (where not cancelled_by_admin),
			count(*) filter (where status in ('booked', 'checked_in'))
			from coworking_bookings where user_id = $1 and booking_date = $2::date`, u.ID, date).Scan(&noShow, &made, &active); err != nil {
			return err
		}
		switch {
		case noShow:
			return errNoShow
		case made >= maxPerDay || active > 0:
			return errDaily
		}
		base := start
		if now.After(base) {
			base = now
		}
		return tx.QueryRow(ctx, `insert into coworking_bookings (seat_id, user_id, starts_at, ends_at, booking_date, party_size,
			checkin_deadline, created_at) values ($1, $2, $3, $4, $5::date, $6, $7, $8) returning id`,
			in.SeatID, u.ID, start, ends, date, in.PartySize, base.Add(checkinGrace), now).Scan(&id)
	}
	err = db.Tx(ctx, create)
	if code, _ := pgCode(err); code == "40P01" { // defence in depth: one retry, then the seat counts as taken
		err = db.Tx(ctx, create)
		if code, _ := pgCode(err); code == "40P01" {
			log.Printf("coworking: create: deadlock twice on seat %d", in.SeatID)
			httpx.Error(w, r, http.StatusConflict, "seat_taken", MsgSeatTaken)
			return
		}
	}
	code, constraint := pgCode(err)
	switch {
	case errors.Is(err, errNoSeat):
		httpx.Error(w, r, http.StatusNotFound, "seat_not_found", MsgNoSeat)
		return
	case errors.Is(err, errTime):
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_time", MsgTime)
		return
	case errors.Is(err, errParty):
		httpx.Error(w, r, http.StatusUnprocessableEntity, "invalid_party", MsgParty)
		return
	case errors.Is(err, errNoShow):
		httpx.Error(w, r, http.StatusConflict, "no_show_limit", MsgNoShow)
		return
	case errors.Is(err, errDaily) || (code == "23505" && constraint == "coworking_bookings_one_per_day"):
		httpx.Error(w, r, http.StatusConflict, "daily_limit", MsgDaily)
		return
	case code == "23P01":
		httpx.Error(w, r, http.StatusConflict, "seat_taken", MsgSeatTaken)
		return
	case err != nil:
		fail(w, r, "create", err)
		return
	}
	var b row
	if err := db.Tx(ctx, func(tx pgx.Tx) error { var e error; b, e = loadBooking(ctx, tx, id); return e }); err != nil {
		fail(w, r, "create load", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"booking": b.api(now)})
}

// activeSQL: the booking still matters (unconfirmed and inside its deadline, or checked in), $1 = now.
const activeSQL = `b.ends_at > $1 and ((b.status = 'booked' and b.checkin_deadline >= $1) or b.status = 'checked_in')`

func myBookings(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	now := clock(r)
	out := []Booking{}
	// RLS: own rows only (coworking_bookings_own_read)
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "select "+bookingCols+bookingFrom+" where b.user_id = app_user_id() and "+activeSQL+
			" order by b.starts_at, b.id limit 20", now)
		if err != nil {
			return err
		}
		active, err := collectRows(rows)
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, "select "+bookingCols+bookingFrom+" where b.user_id = app_user_id() and not ("+activeSQL+
			") order by b.starts_at desc, b.id desc limit 10", now)
		if err != nil {
			return err
		}
		past, err := collectRows(rows)
		if err != nil {
			return err
		}
		for _, b := range append(active, past...) {
			out = append(out, b.api(now))
		}
		return nil
	})
	if err != nil {
		fail(w, r, "mine", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bookings": out, "now": stamp(now)})
}

func cancelBooking(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoBooking)
		return
	}
	if limited(w, r, "w:"+itoa(u.ID), writesPerHour(), time.Hour) {
		return
	}
	now := clock(r)
	var b row
	cancellable := false
	// RLS: another student's booking is invisible, so it is a 404
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		var err error
		b, err = scanRow(tx.QueryRow(ctx, "select "+bookingCols+bookingFrom+" where b.id = $1 and b.user_id = app_user_id() for update of b", id))
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		st := b.effective(now)
		if (st != "booked" && st != "checked_in") || !now.Before(b.EndsAt) {
			return nil
		}
		cancellable = true
		if _, err := tx.Exec(ctx, `update coworking_bookings set status = 'cancelled', cancelled_at = $2 where id = $1`, id, now); err != nil {
			return err
		}
		b.Status, b.CancelledAt = "cancelled", &now
		return nil
	})
	switch {
	case errors.Is(err, errNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoBooking)
		return
	case err != nil:
		fail(w, r, "cancel", err)
		return
	case !cancellable:
		httpx.Error(w, r, http.StatusConflict, "not_cancellable", MsgNotCancel)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"booking": b.api(now)})
}

// ---------- QR sticker ----------

type qrSeat struct {
	ID        int64  `json:"id"`
	Label     string `json:"label"`
	Capacity  int    `json:"capacity"`
	HasSocket bool   `json:"has_socket"`
}

type qrSpace struct {
	Slug      string  `json:"slug"`
	NameKK    string  `json:"name_kk"`
	NameRU    string  `json:"name_ru"`
	NameEN    *string `json:"name_en"`
	Location  string  `json:"location"`
	OpenHour  int     `json:"open_hour"`
	CloseHour int     `json:"close_hour"`
}

// seatByToken finds an active seat of an active space by its sticker token.
func seatByToken(ctx context.Context, tx pgx.Tx, token string) (qrSeat, qrSpace, error) {
	var s qrSeat
	var sp qrSpace
	err := tx.QueryRow(ctx, `select s.id, s.label, s.capacity, s.has_socket, sp.slug, sp.name_kk, sp.name_ru, sp.name_en,
		sp.location, sp.open_hour, sp.close_hour from coworking_seats s join coworking_spaces sp on sp.id = s.space_id
		where s.qr_token = $1 and s.active and sp.active`, token).Scan(&s.ID, &s.Label, &s.Capacity, &s.HasSocket,
		&sp.Slug, &sp.NameKK, &sp.NameRU, &sp.NameEN, &sp.Location, &sp.OpenHour, &sp.CloseHour)
	return s, sp, err
}

// canCheckIn: an unconfirmed booking inside its check-in window.
func canCheckIn(b *row, now time.Time) bool {
	return b.effective(now) == "booked" && !now.Before(b.StartsAt.Add(-checkinEarly)) && !now.After(b.Deadline)
}

func seatByQR(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	token := r.PathValue("token")
	if limited(w, r, "qr:"+httpx.ClientIP(r), qrPerMinute(), time.Minute) {
		return
	}
	if !reToken.MatchString(token) {
		httpx.Error(w, r, http.StatusNotFound, "seat_not_found", MsgNoSeat)
		return
	}
	now := clock(r)
	var uid int64
	if u := auth.Current(r); u != nil {
		uid = u.ID
	}
	var seat qrSeat
	var space qrSpace
	var today []row
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if seat, space, err = seatByToken(ctx, tx, token); err != nil {
			return err
		}
		today, err = dayRows(ctx, tx, []int64{seat.ID}, dateStr(now))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, r, http.StatusNotFound, "seat_not_found", MsgNoSeat)
		return
	}
	if err != nil {
		fail(w, r, "seat", err)
		return
	}
	day := dayStart(now)
	openT, closeT := day.Add(time.Duration(space.OpenHour)*time.Hour), day.Add(time.Duration(space.CloseHour)*time.Hour)
	state := "free"
	var freeUntil, busyUntil *string
	var cover *row
	for i := range today {
		b := &today[i]
		if b.blocking(now) && !b.StartsAt.After(now) && b.EndsAt.After(now) {
			cover = b
		}
	}
	switch {
	case now.Before(openT) || !now.Before(closeT):
		state = "closed"
	case cover != nil:
		state = "booked"
		if cover.effective(now) == "checked_in" {
			state = "occupied"
		}
		// back-to-back bookings keep the seat busy
		until := cover.EndsAt
		for changed := true; changed; {
			changed = false
			for i := range today {
				if b := &today[i]; b.blocking(now) && b.StartsAt.Equal(until) {
					until, changed = b.EndsAt, true
				}
			}
		}
		s := stamp(until)
		busyUntil = &s
	default:
		until := closeT
		for i := range today {
			if b := &today[i]; b.blocking(now) && b.StartsAt.After(now) && b.StartsAt.Before(until) {
				until = b.StartsAt
			}
		}
		s := stamp(until)
		freeUntil = &s
	}
	var mine *Booking
	can := false
	if uid != 0 {
		for i := range today {
			if b := &today[i]; b.UserID == uid && b.blocking(now) {
				v := b.api(now)
				mine, can = &v, canCheckIn(b, now)
				break
			}
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"seat": seat, "space": space, "now": stamp(now), "state": state,
		"free_until": freeUntil, "busy_until": busyUntil, "busy": busyOf(today, now, uid), "my_booking": mine, "can_check_in": can})
}

func checkIn(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	token := r.PathValue("token")
	if limited(w, r, "w:"+itoa(u.ID), writesPerHour(), time.Hour) {
		return
	}
	if !reToken.MatchString(token) {
		httpx.Error(w, r, http.StatusNotFound, "no_booking", MsgNoBooking)
		return
	}
	now := clock(r)
	var b row
	outcome := "" // "" ok | no_booking | too_early | expired
	// One transaction as the connection owner, scoped to the caller's user_id. The seat row is locked first (FOR NO
	// KEY UPDATE; createBooking holds FOR SHARE): turning booked into checked_in re-checks the exclusion constraint,
	// and without this order a check-in and an overlapping new booking on the same seat could deadlock.
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var seatID int64
		err := tx.QueryRow(ctx, `select s.id from coworking_seats s join coworking_spaces sp on sp.id = s.space_id
			where s.qr_token = $1 and s.active and sp.active for no key update of s`, token).Scan(&seatID)
		if errors.Is(err, pgx.ErrNoRows) {
			outcome = "no_booking"
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "select "+bookingCols+bookingFrom+` where b.seat_id = $1 and b.user_id = $3
			and b.booking_date = $2::date and b.status in ('booked', 'checked_in', 'no_show') order by b.starts_at for update of b`,
			seatID, dateStr(now), u.ID)
		if err != nil {
			return err
		}
		list, err := collectRows(rows)
		if err != nil {
			return err
		}
		var pick, expired *row
		for i := range list {
			c := &list[i]
			switch st := c.effective(now); {
			case st == "checked_in" && c.EndsAt.After(now):
				b = *c // already confirmed: answer it again
				return nil
			case st == "booked" && pick == nil:
				pick = c
			case st == "no_show":
				expired = c
			}
		}
		switch {
		case pick != nil && now.Before(pick.StartsAt.Add(-checkinEarly)):
			outcome = "too_early"
			return nil
		case pick != nil:
			b = *pick
			b.Status, b.CheckedInAt = "checked_in", &now
			_, err := tx.Exec(ctx, `update coworking_bookings set status = 'checked_in', checked_in_at = $2 where id = $1`, b.ID, now)
			return err
		case expired != nil:
			outcome = "expired"
			if expired.Status == "booked" {
				_, err := tx.Exec(ctx, `update coworking_bookings set status = 'no_show' where id = $1 and status = 'booked'`, expired.ID)
				return err
			}
			return nil
		}
		outcome = "no_booking"
		return nil
	})
	if err != nil {
		fail(w, r, "check-in", err)
		return
	}
	switch outcome {
	case "no_booking":
		httpx.Error(w, r, http.StatusNotFound, "no_booking", MsgNoBooking)
	case "too_early":
		httpx.Error(w, r, http.StatusConflict, "too_early", MsgTooEarly)
	case "expired":
		httpx.Error(w, r, http.StatusConflict, "expired", MsgExpired)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"booking": b.api(now)})
	}
}
