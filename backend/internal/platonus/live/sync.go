package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/client"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/legacy"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

// Mode says what a run fetches.
type Mode int

const (
	// ModeInitial: right after the student connects: everything, no «new mark» message (nothing to compare with).
	ModeInitial Mode = iota
	// ModeDaily: the cron: the daily kinds, plus IUP and the calendar when the semester changed or they are old.
	ModeDaily
	// ModeManual: «Жаңарту»: like the daily run (the semester kinds only when due or missing).
	ModeManual
)

var (
	// Pause between two Platonus calls of one student (polite; tests set 0).
	Pause = 400 * time.Millisecond
	// SemesterMaxAge: IUP and the calendar are fetched again after this even when the term looks the same.
	SemesterMaxAge = 120 * 24 * time.Hour
	// Now is the clock; tests move it.
	Now = time.Now
	// platonusLang: the parsers read Russian headers and labels.
	platonusLang = "ru"
)

// Notify sends the grouped «new marks» message; tests replace it. Category «grades» («Жаңа бағалар» in the
// settings, on by default): quiet hours and the daily cap apply, a browser push goes first (docs/PUSH.md).
var Notify = func(ctx context.Context, link syncLink, text, key string) error {
	_, err := notify.Send(ctx, link.userID, notify.CatGrades, text, notify.Opts{
		Key: key, Link: "/grades?t=platonus", AcceptGuard: link.acceptNotice,
	})
	return err
}

// Result is what one run did.
type Result struct {
	Status   string   `json:"status"` // ok | partial | expired | error
	Fetched  []string `json:"fetched"`
	Errors   []string `json:"errors,omitempty"`
	NewMarks int      `json:"newMarks"`
}

// Sync fetches the student's data per the mode and stores it. ErrExpired: Platonus rejected the session (the link
// is now expired); errBusy: a run of this student is already going; auth.ErrPlatonusNotConnected: no link.
// errSyncSuperseded means the link was disconnected or replaced during the run.
func Sync(ctx context.Context, userID int64, mode Mode) (result *Result, runErr error) {
	link, err := claim(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, auth.ErrPlatonusNotConnected
		}
		return nil, err
	}
	res := &Result{Status: "ok", Fetched: []string{}}
	daily, semKey := false, ""
	defer func() {
		if errors.Is(runErr, errSyncSuperseded) {
			return
		}
		err := link.finish(ctx, res.Status, res.Errors, daily, semKey)
		if errors.Is(err, errSyncSuperseded) {
			result, runErr = nil, err
		} else if err != nil && runErr == nil {
			res.Status, runErr = "error", err
		}
	}()

	t, err := track(openSyncSession(ctx, link))
	if err != nil {
		res.Status = "error"
		if errors.Is(err, ErrExpired) {
			res.Status = "expired"
			return res, ErrExpired
		}
		res.Errors = []string{"open"}
		return res, err
	}
	run := &runner{ctx: ctx, link: link, t: t, res: res}
	daily, semKey, err = run.all(mode)
	if errors.Is(err, errSyncSuperseded) {
		return nil, err
	}
	if errors.Is(err, ErrExpired) || t.expired.Load() {
		res.Status, daily, semKey = "expired", false, ""
		return res, ErrExpired
	}
	if err != nil {
		res.Status = "error"
		return res, err
	}
	if len(res.Errors) > 0 {
		res.Status = "partial"
	}
	return res, nil
}

type runner struct {
	ctx   context.Context
	link  syncLink
	t     *tracked
	res   *Result
	calls int
}

func (r *runner) prepare() error {
	if r.calls > 0 && Pause > 0 {
		select {
		case <-r.ctx.Done():
		case <-time.After(Pause):
		}
	}
	r.calls++
	return r.link.check(r.ctx)
}

// step runs a fetch. A changed link or expired session stops the run. Other fetch errors keep the old snapshot.
func (r *runner) step(kind string, fn func() error) error {
	if err := r.prepare(); err != nil {
		return err
	}
	err := fn()
	if err != nil && !errors.Is(err, errSyncSuperseded) && r.ctx.Err() == nil {
		if err := r.link.check(r.ctx); err != nil {
			return err
		}
	}
	switch {
	case err == nil:
		r.res.Fetched = append(r.res.Fetched, kind)
		return nil
	case errors.Is(err, errSyncSuperseded):
		return err
	case r.t.isExpired(err):
		return ErrExpired
	case errors.Is(err, legacy.ErrSessionExpired):
		// the JSP page showed the login form: expired only when the REST session is rejected too (sessions stored
		// before the cookies were kept have no JSP cookies; that is a per-kind failure, not an expired link)
		if herr := r.t.health(r.ctx); errors.Is(herr, ErrExpired) {
			return ErrExpired
		}
		r.res.Errors = append(r.res.Errors, kind+"_login")
		return nil
	case r.ctx.Err() != nil:
		return r.ctx.Err()
	}
	log.Printf("platonus live: user %d: %s: %s", r.link.userID, kind, errClass(err))
	r.res.Errors = append(r.res.Errors, kind)
	return nil
}

// errClass: a short class of a client error for the log (never the body or a Platonus message).
func errClass(err error) string {
	for _, e := range []error{client.ErrNotFound, client.ErrForbidden, client.ErrUnexpected, client.ErrUnavailable, legacy.ErrUnrecognizedPage, ssc.ErrNotPDF} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	var he *legacy.HTTPError
	if errors.As(err, &he) {
		return "legacy HTTP " + strconv.Itoa(he.Status)
	}
	var se *ssc.HTTPError
	if errors.As(err, &se) {
		return "ssc HTTP " + strconv.Itoa(se.Status)
	}
	var pe *ssc.PlatonusError
	switch {
	case errors.As(err, &pe):
		return "platonus message"
	case errors.Is(err, ErrDown):
		return ErrDown.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return "db " + pg.Code
	}
	if strings.HasPrefix(err.Error(), "platonus") {
		return "platonus other" // its text may quote a Platonus message: never logged
	}
	return "error"
}

// ErrDown: Platonus did not answer the first call of a run (network, 5xx, 429, timeout); the cron counts these for
// its circuit breaker.
var ErrDown = errors.New("platonus: unavailable")

// isDown classifies a transport-level failure.
func isDown(err error) bool {
	var se *ssc.HTTPError
	return errors.Is(err, client.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &se) && (se.Status >= 500 || se.Status == 429))
}

func (r *runner) all(mode Mode) (daily bool, semKey string, err error) {
	ctx, uid := r.ctx, r.link.userID
	rest, err := r.t.restClient(platonusLang)
	if err != nil {
		return false, "", err
	}
	// The student card first: it needs a valid token (401 → the connection signs in again with the stored password),
	// while /rest/api/person/personID answers 200 {} without one (Platonus 6.26.11, 2026-11-26), which hid expiry.
	var personID int64
	if err := r.prepare(); err != nil {
		return false, "", err
	}
	firstCard, err := rest.StudentCard(ctx)
	if err != nil {
		if r.t.isExpired(err) {
			return false, "", ErrExpired
		}
		r.res.Errors = append(r.res.Errors, "person")
		if isDown(err) {
			return false, "", ErrDown
		}
		return false, "", fmt.Errorf("platonus: person id: %s", errClass(err))
	}
	personID = firstCard.StudentID
	if personID <= 0 {
		if err := r.link.check(ctx); err != nil {
			return false, "", err
		}
		if personID, err = rest.PersonID(ctx); err != nil || personID <= 0 {
			r.res.Errors = append(r.res.Errors, "person")
			return false, "", fmt.Errorf("platonus: person id: missing")
		}
	}

	var card *client.StudentCard
	var cv Card
	if err := r.step(KindCard, func() error {
		card, cv = firstCard, cardView(firstCard)
		return r.link.saveSnapshot(ctx, KindCard, cv, "")
	}); err != nil {
		return false, "", err
	}
	var tr *client.Transcript
	if err := r.step(KindTranscript, func() error {
		t, err := rest.Transcript(ctx)
		if err != nil {
			return err
		}
		tr = t
		return r.link.saveSnapshot(ctx, KindTranscript, transcriptView(t), "")
	}); err != nil {
		return false, "", err
	}
	// the same transcript in the other two Platonus languages: names only (the UI switches language instantly)
	var trKZ, trEN *client.Transcript
	for _, l := range []string{"kz", "en"} {
		if err := r.step("transcript_"+l, func() error {
			c, err := r.t.restClient(l)
			if err != nil {
				return err
			}
			t, err := c.Transcript(ctx)
			if err != nil {
				return err
			}
			if l == "kz" {
				trKZ = t
			} else {
				trEN = t
			}
			return nil
		}); err != nil {
			return false, "", err
		}
	}
	var exams *client.ExamSchedule
	if err := r.step(KindExams, func() error {
		e, err := rest.ExamSchedule(ctx, personID)
		if err != nil {
			return err
		}
		exams = e
		return r.link.saveSnapshot(ctx, KindExams, examsView(e), "")
	}); err != nil {
		return false, "", err
	}
	var studentOpt []legacy.FetchOption
	if card != nil && card.StudentID > 0 {
		studentOpt = append(studentOpt, legacy.WithStudentID(strconv.FormatInt(card.StudentID, 10)))
	}
	var gb *legacy.Gradebook
	if err := r.step(KindGradebook, func() error {
		var g *legacy.Gradebook
		err := legacyRetry(ctx, r.t, func() (e error) { g, e = legacy.FetchGradebook(ctx, r.t, r.t.Base(), 0, 0, studentOpt...); return e })
		if err != nil {
			return err
		}
		gb = g
		var old Gradebook
		var had bool
		next := gradebookView(g)
		if err := r.link.tx(ctx, func(tx pgx.Tx) error {
			var err error
			had, err = loadOneTx(ctx, tx, uid, KindGradebook, &old)
			if err != nil {
				return err
			}
			if err := observeGradebookTx(ctx, tx, uid, next); err != nil {
				return err
			}
			return saveSnapshotTx(ctx, tx, uid, KindGradebook, next, "")
		}); err != nil {
			return err
		}
		if had && mode != ModeInitial {
			var err error
			r.res.NewMarks, err = announce(ctx, r.link, old, next, g)
			return err
		}
		return nil
	}); err != nil {
		return false, "", err
	}
	var apps []ssc.Application
	if err := r.step(KindApplications, func() error {
		a, err := r.t.sscClient(platonusLang).ListApplications(ctx)
		if err != nil {
			return err
		}
		apps = a
		var old Applications
		var had bool
		next := applicationsView(a)
		if err := r.link.tx(ctx, func(tx pgx.Tx) error {
			var err error
			had, err = loadOneTx(ctx, tx, uid, KindApplications, &old)
			if err != nil {
				return err
			}
			return saveSnapshotTx(ctx, tx, uid, KindApplications, next, "")
		}); err != nil {
			return err
		}
		if had && mode != ModeInitial {
			_, err := announceStatuses(ctx, r.link, old, next)
			return err
		}
		return nil
	}); err != nil {
		return false, "", err
	}

	// the ids the card leaves at 0: from the newest application's wrapper (one call a day, only with an application)
	var stu *ssc.StudentBrief
	if card != nil && len(apps) > 0 {
		if err := r.step("student", func() error {
			newest := apps[0]
			for _, a := range apps {
				if a.ID > newest.ID {
					newest = a
				}
			}
			d, err := r.t.sscClient(platonusLang).GetApplication(ctx, newest.ID)
			if err != nil {
				return err
			}
			stu = &d.Student
			return nil
		}); err != nil {
			return false, "", err
		}
	}
	f := r.enrich(&cv, stu, tr, exams, apps)
	f.name = firstCard.Name
	if card != nil {
		if err := r.link.saveSnapshot(ctx, KindCard, cv, ""); errors.Is(err, errSyncSuperseded) {
			return false, "", err
		} else if err != nil {
			r.res.Errors = append(r.res.Errors, "card")
		}
	}
	if cv.InstituteSource == "certificate" {
		if err := learnFaculty(ctx, r.link, hostOf(r.t.Base()), cv.FacultyID, cv.Institute); errors.Is(err, errSyncSuperseded) {
			return false, "", err
		}
	}

	key := semesterKey(gb, exams, Now())
	due, err := semesterDue(ctx, uid, key, mode)
	if err != nil {
		return true, "", err
	}
	semDone := false
	if due {
		okIUP, okCal := false, false
		if err := r.step(KindIUP, func() error {
			var p *legacy.IUP
			err := legacyRetry(ctx, r.t, func() (e error) { p, e = legacy.FetchIUP(ctx, r.t, r.t.Base(), studentOpt...); return e })
			if err != nil {
				return err
			}
			okIUP = true
			return r.link.saveSnapshot(ctx, KindIUP, iupView(p), key)
		}); err != nil {
			return true, "", err
		}
		if err := r.step(KindCalendar, func() error {
			var c *legacy.Calendar
			err := legacyRetry(ctx, r.t, func() (e error) { c, e = legacy.FetchCalendar(ctx, r.t, r.t.Base()); return e })
			if err != nil {
				return err
			}
			okCal = true
			return r.link.saveSnapshot(ctx, KindCalendar, calendarView(c), key)
		}); err != nil {
			return true, "", err
		}
		semDone = okIUP && okCal
	}
	// subject names by code in kk/ru/en + the Russian name -> code map (IUP and exams add their codes)
	var pairs [][2]string
	var iupNow IUP
	if ok, _ := loadOne(ctx, uid, KindIUP, &iupNow); ok {
		for _, p := range iupNow.Periods {
			for _, s := range p.Subjects {
				pairs = append(pairs, [2]string{s.Code, s.Name})
			}
		}
	}
	if exams != nil {
		for _, e := range exams.Exams {
			pairs = append(pairs, [2]string{e.SubjectCode, e.Subject})
		}
	}
	if tr != nil {
		if err := r.link.check(ctx); err != nil {
			return true, "", err
		}
		names := buildNames(tr, trKZ, trEN, pairs)
		applyShortNames(ctx, &names) // never fails the sync: a model that is down leaves the rule-based short names
		if err := r.link.saveSnapshot(ctx, KindNames, names, ""); errors.Is(err, errSyncSuperseded) {
			return true, "", err
		} else if err != nil {
			r.res.Errors = append(r.res.Errors, "names")
		}
	}
	if err := fillProfile(ctx, r.link, f); errors.Is(err, errSyncSuperseded) {
		return true, "", err
	}
	if semDone {
		return true, key, nil
	}
	return true, "", nil
}

// enrich completes the card with the wrapper's student block and the institute, and returns the profile facts.
func (r *runner) enrich(cv *Card, stu *ssc.StudentBrief, tr *client.Transcript, ex *client.ExamSchedule, apps []ssc.Application) facts {
	host := hostOf(r.t.Base())
	if stu != nil {
		if cv.FacultyID <= 0 {
			cv.FacultyID = stu.FacultyID
		}
		if cv.CafedraID <= 0 {
			cv.CafedraID = stu.CafedraID
		}
		if cv.ProfessionID <= 0 {
			cv.ProfessionID = stu.ProfessionID
		}
		if cv.Course <= 0 {
			cv.Course = stu.Course
		}
		cv.SpecializationID = stu.SpecializationID
		cv.GroupName = strings.TrimSpace(stu.GroupName)
	}
	var f facts
	if p, ok := Programmes[cv.ProfessionID]; ok {
		cv.Programme = &ProgrammeRef{PlatonusID: cv.ProfessionID, Code: p.Code, Institute: p.Institute, Level: p.Level}
		f.programme = p.Code
	}
	switch k := certInstituteOf(apps); {
	case k != "":
		cv.Institute, cv.InstituteSource = k, "certificate"
	case cv.Programme != nil && InstituteService[cv.Programme.Institute] != 0:
		cv.Institute, cv.InstituteSource = cv.Programme.Institute, "programme"
	default:
		if k := facultyInstitute(r.ctx, host, cv.FacultyID); k != "" {
			cv.Institute, cv.InstituteSource = k, "faculty"
		}
	}
	f.institute = cv.Institute
	switch {
	case tr != nil && tr.CurrentCourse >= 1:
		f.course = tr.CurrentCourse
	default:
		f.course = cv.Course
	}
	f.group = cv.GroupName
	if f.group == "" {
		f.group = examGroup(ex)
	}
	return f
}

func hostOf(base string) string {
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return strings.ToLower(u.Host)
	}
	return base
}

// semesterKey is "<start year>-<term>" of the term the student is in: the gradebook's selection, else the exam
// schedule's, else the date (September to January = term 1 of that academic year).
func semesterKey(gb *legacy.Gradebook, ex *client.ExamSchedule, now time.Time) string {
	switch {
	case gb != nil && gb.Year > 1900 && gb.Term != 0:
		return fmt.Sprintf("%d-%d", gb.Year, gb.Term)
	case ex != nil && ex.Year > 1900 && ex.Term != 0:
		return fmt.Sprintf("%d-%d", ex.Year, ex.Term)
	}
	now = now.In(time.FixedZone("UTC+5", 5*3600))
	y, m := now.Year(), now.Month()
	switch {
	case m >= time.September:
		return fmt.Sprintf("%d-1", y)
	case m == time.January:
		return fmt.Sprintf("%d-1", y-1)
	}
	return fmt.Sprintf("%d-2", y-1)
}

// semesterDue: IUP and the calendar are fetched on the first run, when the term changed, when either is missing or
// older than SemesterMaxAge.
func semesterDue(ctx context.Context, userID int64, key string, mode Mode) (bool, error) {
	if mode == ModeInitial {
		return true, nil
	}
	var n int
	var oldest *time.Time
	var mismatch bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*), min(fetched_at), coalesce(bool_or(semester_key is distinct from $2), true)
			from platonus_snapshots where user_id = $1 and kind in ('iup', 'calendar')`, userID, key).Scan(&n, &oldest, &mismatch)
	})
	if err != nil {
		return false, err
	}
	return n < 2 || mismatch || oldest == nil || Now().Sub(*oldest) > SemesterMaxAge, nil
}

/* ---------- «Жаңа баға» ---------- */

// announce sends one grouped message for the new and changed marks that a student enters (not the computed
// aggregates, legacy.Change.Derived). A different term on the page is not a change of marks: nothing is sent.
func announce(ctx context.Context, link syncLink, old, next Gradebook, parsed *legacy.Gradebook) (int, error) {
	if old.Year != next.Year || old.Term != next.Term {
		return 0, nil
	}
	changes := legacy.DiffGradebook(old.toLegacy(), parsed)
	var picked []legacy.Change
	for _, c := range changes {
		if c.Derived || !markOf(c.New).Set() {
			continue
		}
		picked = append(picked, c)
	}
	if len(picked) == 0 {
		return 0, nil
	}
	userID := link.userID
	lang := userLang(ctx, userID)
	text := gradesText(lang, picked)
	h := sha256.New()
	for _, c := range picked {
		fmt.Fprintf(h, "%s|%s|%s|%s\n", c.Subject, c.Group, c.Column, c.New)
	}
	key := fmt.Sprintf("platonus-grades:%d:%s", userID, hex.EncodeToString(h.Sum(nil))[:16])
	if err := Notify(ctx, link, text, key); errors.Is(err, errSyncSuperseded) {
		return 0, err
	} else if err != nil {
		log.Printf("platonus live: user %d: notify new marks: %v", userID, err)
	}
	return len(picked), nil
}

// gradesText: «Жаңа баға: <b>Математика — 90</b>», several «Жаңа бағалар: <b>Математика — 90, Физика (РК1) — 85</b>»
// (at most 4 listed, then «тағы N»). Telegram HTML: the bold part is also the browser push title (notify.PushText).
func gradesText(lang string, cs []legacy.Change) string {
	var parts []string
	for i, c := range cs {
		if i == 4 {
			more := map[string]string{"kk": "тағы %d", "ru": "ещё %d", "en": "%d more"}[lang]
			parts = append(parts, fmt.Sprintf(more, len(cs)-4))
			break
		}
		name := strings.TrimSpace(c.Subject)
		if col := strings.TrimSpace(c.Column); col != "" && !isWeek(col) {
			name += " (" + col + ")"
		}
		parts = append(parts, html.EscapeString(name+" — "+c.New))
	}
	head := map[string][2]string{"kk": {"Жаңа баға", "Жаңа бағалар"}, "ru": {"Новая оценка", "Новые оценки"}, "en": {"New mark", "New marks"}}[lang]
	if head[0] == "" {
		head = [2]string{"Жаңа баға", "Жаңа бағалар"}
	}
	h := head[0]
	if len(cs) > 1 {
		h = head[1]
	}
	return h + ": <b>" + strings.Join(parts, ", ") + "</b>"
}

// isWeek: a weekly column of the gradebook is its week number («5»), not worth showing next to the mark
func isWeek(col string) bool {
	for _, r := range col {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func userLang(ctx context.Context, userID int64) string {
	lang := "kk"
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select lang from users where id = $1`, userID).Scan(&lang)
	})
	if lang != "ru" && lang != "en" {
		lang = "kk"
	}
	return lang
}

/* ---------- on connect ---------- */

// initialTimeout bounds the background sync that follows a connect.
const initialTimeout = 3 * time.Minute

// startInitial runs the first full sync in the background (the connect request does not wait for Platonus).
func startInitial(userID int64) {
	RunInBackground(func() {
		ctx, cancel := context.WithTimeout(context.Background(), initialTimeout)
		defer cancel()
		if _, err := Sync(ctx, userID, ModeInitial); err != nil && !errors.Is(err, errBusy) && !errors.Is(err, errSyncSuperseded) {
			log.Printf("platonus live: user %d: initial sync: %s", userID, shortErr(err))
		}
	})
}

func shortErr(err error) string {
	switch {
	case errors.Is(err, ErrExpired):
		return "expired"
	case errors.Is(err, auth.ErrPlatonusNotConnected):
		return "not connected"
	case errors.Is(err, errBusy):
		return "busy"
	}
	return errClass(err)
}

// statusOf is a link's status: "none", "active" or "expired".
func statusOf(ctx context.Context, userID int64) (string, error) {
	st := "none"
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select status from platonus_links where user_id = $1`, userID).Scan(&st)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "none", nil
	}
	return st, err
}

var _ http.RoundTripper = (*tracked)(nil)

// linkState: the link's status, the reason of an expiry and whether a password for the automatic re-login is kept.
func linkState(ctx context.Context, userID int64) (status, reason string, hasPassword bool) {
	var why *string
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select status, expired_reason, password_ciphertext is not null from platonus_links where user_id = $1`, userID).
			Scan(&status, &why, &hasPassword)
	})
	if why != nil && status == "expired" {
		reason = *why
	}
	return status, reason, hasPassword
}

// canRelogin: an expired link the server may still sign in again (a password is kept).
func canRelogin(ctx context.Context, userID int64) bool {
	_, _, ok := linkState(ctx, userID)
	return ok
}

// announceStatuses sends one grouped message when staff-processed applications (every allowlisted service except the
// automatic 72-78 certificates, which the certificate screen follows itself) changed status since the last sync.
func announceStatuses(ctx context.Context, link syncLink, old, next Applications) (int, error) {
	userID := link.userID
	prev := map[int]int{}
	for _, a := range old.Items {
		prev[a.ID] = a.StatusID
	}
	var parts []string
	h := sha256.New()
	for _, a := range next.Items {
		was, ok := prev[a.ID]
		if !ok || was == a.StatusID || ssc.IsCertificateService(a.ServiceID) || strings.TrimSpace(a.Status) == "" {
			continue
		}
		name := strings.TrimSpace(a.Service)
		if svc, ok := ServiceInfo(a.ServiceID); ok {
			name = map[string]string{"ru": svc.Name.RU, "en": svc.Name.EN}[userLang(ctx, userID)]
			if name == "" {
				name = svc.Name.KK
			}
		}
		parts = append(parts, "«"+name+"» — "+strings.TrimSpace(a.Status))
		fmt.Fprintf(h, "%d:%d\n", a.ID, a.StatusID)
	}
	if len(parts) == 0 {
		return 0, nil
	}
	head := map[string]string{"kk": "Platonus ЦОО: өтінім күйі өзгерді — ", "ru": "Platonus ЦОО: статус заявки изменился — ", "en": "Platonus service centre: application status changed — "}[userLang(ctx, userID)]
	key := fmt.Sprintf("platonus-ssc:%d:%s", userID, hex.EncodeToString(h.Sum(nil))[:16])
	if err := NotifyStatus(ctx, link, head+strings.Join(parts, "; "), key); errors.Is(err, errSyncSuperseded) {
		return 0, err
	} else if err != nil {
		log.Printf("platonus live: user %d: notify statuses: %v", userID, err)
	}
	return len(parts), nil
}

// NotifyStatus sends the grouped status message (link: the «Анықтама» screen); tests replace it.
var NotifyStatus = func(ctx context.Context, link syncLink, text, key string) error {
	_, err := notify.Send(ctx, link.userID, notify.CatGroups, text, notify.Opts{
		Key: key, Link: "/certificates", AcceptGuard: link.acceptNotice,
	})
	return err
}
