package live

// The shapes kept in platonus_snapshots.data and returned by GET /api/me/platonus/data (camelCase, only what the
// app shows). They are built from the client structs right after a fetch, so the stored JSON does not depend on
// the clients' Go field names. The gradebook converts back (toLegacy) for legacy.DiffGradebook.

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/client"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/legacy"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

/* ---------- card ---------- */

// Card: the ids the certificate needs and the GPA tiles. The student's name, IIN and address are never kept.
type Card struct {
	StudentID     int64      `json:"studentId"`
	Status        string     `json:"status"`
	Course        int        `json:"course"` // KATU answers 0; the transcript's current course is used instead
	FacultyID     int        `json:"facultyId"`
	CafedraID     int        `json:"cafedraId"`
	ProfessionID  int        `json:"professionId"`
	GroupID       int        `json:"groupId"`
	AcademicGPA   float64    `json:"academicGpa"`
	IntegralGPA   float64    `json:"integralGpa"`
	ScientificGPA float64    `json:"scientificGpa"`
	SocialGPA     float64    `json:"socialGpa"`
	Terms         []CardTerm `json:"terms"`
	// From the student service centre application wrapper (the card's ids are 0 at KATU); empty/0/null until the
	// student has an application (the first certificate request brings them).
	SpecializationID int           `json:"specializationId"`
	GroupName        string        `json:"groupName"`
	Programme        *ProgrammeRef `json:"programme"`
	// Institute key Platonus implies and how: "certificate" (an own 72-78 application), "programme"
	// (professionID -> KATU programme list), "faculty" (facultyID learned from other students); "" when unknown.
	Institute       string `json:"institute"`
	InstituteSource string `json:"instituteSource"`
}

// ProgrammeRef: the programme of professionID in the KATU list (names are in the frontend data, by platonusId).
type ProgrammeRef struct {
	PlatonusID int    `json:"platonusId"`
	Code       string `json:"code"`
	Institute  string `json:"institute"`
	Level      string `json:"level"`
}

type CardTerm struct {
	Year     int     `json:"year"`
	Term     int     `json:"term"`
	Academic float64 `json:"academic"`
	Integral float64 `json:"integral"`
}

func cardView(c *client.StudentCard) Card {
	out := Card{StudentID: c.StudentID, Status: c.Status, Course: c.Course, FacultyID: c.FacultyID, CafedraID: c.CafedraID,
		ProfessionID: c.ProfessionID, GroupID: c.GroupID, AcademicGPA: c.AcademicGPA, IntegralGPA: c.IntegralGPA,
		ScientificGPA: c.ScientificGPA, SocialGPA: c.SocialGPA, Terms: []CardTerm{}}
	for _, t := range c.TermMarks {
		out.Terms = append(out.Terms, CardTerm{Year: t.Year, Term: t.Term, Academic: t.Academic.GPA, Integral: t.Integral.GPA})
	}
	return out
}

/* ---------- transcript ---------- */

type Transcript struct {
	GPA           float64            `json:"gpa"`
	CreditsTotal  float64            `json:"creditsTotal"`
	CreditsEarned float64            `json:"creditsEarned"`
	ECTSEarned    float64            `json:"ectsEarned"`
	ECTSTotal     float64            `json:"ectsTotal"`
	CurrentCourse int                `json:"currentCourse"`
	Courses       []TranscriptCourse `json:"courses"`
}

type TranscriptCourse struct {
	Number int              `json:"number"`
	Name   string           `json:"name"`
	GPA    float64          `json:"gpa"`
	Terms  []TranscriptTerm `json:"terms"`
}

type TranscriptTerm struct {
	Name     string              `json:"name"`
	GPA      float64             `json:"gpa"`
	Credits  float64             `json:"credits"`
	Sequence float64             `json:"sequence"`
	Subjects []TranscriptSubject `json:"subjects"`
}

type TranscriptSubject struct {
	Name        string   `json:"name"`
	Code        string   `json:"code"`
	Credits     float64  `json:"credits"`
	ECTS        float64  `json:"ects"`
	Percentage  *float64 `json:"percentage"`
	Points      *float64 `json:"points"`
	Letter      string   `json:"letter"`
	Traditional string   `json:"traditional"`
	Retake      bool     `json:"retake"`
	Passed      bool     `json:"passed"`
}

func transcriptView(t *client.Transcript) Transcript {
	out := Transcript{GPA: t.GPA, CreditsTotal: t.CreditsTotal, CreditsEarned: t.CreditsEarned, ECTSEarned: t.ECTSEarned,
		ECTSTotal: t.ECTSTotal, CurrentCourse: t.CurrentCourse, Courses: []TranscriptCourse{}}
	for _, c := range t.Courses {
		vc := TranscriptCourse{Number: c.Number, Name: c.Name, GPA: c.GPA, Terms: []TranscriptTerm{}}
		for _, tm := range c.Terms {
			vt := TranscriptTerm{Name: tm.Name, GPA: tm.GPA, Credits: tm.Credits, Sequence: tm.Sequence, Subjects: []TranscriptSubject{}}
			for _, s := range tm.Subjects {
				vt.Subjects = append(vt.Subjects, TranscriptSubject{Name: s.Name, Code: s.Code, Credits: s.Credits, ECTS: s.ECTS,
					Percentage: s.Percentage, Points: s.Numeric, Letter: s.Letter, Traditional: s.Traditional, Retake: s.Retake, Passed: s.Passed})
			}
			vc.Terms = append(vc.Terms, vt)
		}
		out.Courses = append(out.Courses, vc)
	}
	return out
}

/* ---------- exams ---------- */

type Exams struct {
	Year  int    `json:"year"`
	Term  int    `json:"term"`
	Exams []Exam `json:"exams"`
}

type Exam struct {
	Subject     string     `json:"subject"`
	Code        string     `json:"code"`
	Examiner    string     `json:"examiner"`
	Building    string     `json:"building"`
	Room        string     `json:"room"`
	Group       string     `json:"group"`
	Type        string     `json:"type"`
	When        string     `json:"when"`        // as Platonus shows it
	StartsAt    *time.Time `json:"startsAt"`    // nil when the text was not understood
	DurationMin int        `json:"durationMin"` //
	Online      bool       `json:"online"`      //
	Additional  bool       `json:"additional"`  //
}

func examsView(e *client.ExamSchedule) Exams {
	out := Exams{Year: e.Year, Term: e.Term, Exams: []Exam{}}
	for _, x := range e.Exams {
		v := Exam{Subject: x.Subject, Code: x.SubjectCode, Examiner: x.Examiner, Building: x.Building, Room: x.Room, Group: x.Group, Type: x.Type,
			When: x.DateTimeRaw, DurationMin: x.DurationMin, Online: x.Online, Additional: x.Additional}
		if !x.StartsAt.IsZero() {
			t := x.StartsAt
			v.StartsAt = &t
		}
		out.Exams = append(out.Exams, v)
	}
	sort.SliceStable(out.Exams, func(i, j int) bool {
		a, b := out.Exams[i].StartsAt, out.Exams[j].StartsAt
		switch {
		case a == nil:
			return false
		case b == nil:
			return true
		}
		return a.Before(*b)
	})
	return out
}

/* ---------- gradebook ---------- */

type Gradebook struct {
	Year     int            `json:"year"`
	Term     int            `json:"term"`
	Subjects []GradeSubject `json:"subjects"`
	// the page's own pickers (start years of academic years; terms 1, 2, -1, -2 = additional periods), for
	// GET /api/me/platonus/gradebook?year=&term=
	Years []TermOption `json:"years"`
	Terms []TermOption `json:"terms"`
}

// TermOption is one option of the gradebook's year / term picker as Platonus offers it.
type TermOption struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	Selected bool   `json:"selected,omitempty"`
}

func termOptions(in []legacy.Option) []TermOption {
	out := []TermOption{}
	for _, o := range in {
		if strings.TrimSpace(o.Value) == "" {
			continue
		}
		out = append(out, TermOption{Value: strings.TrimSpace(o.Value), Label: strings.TrimSpace(o.Label), Selected: o.Selected})
	}
	return out
}

// GradeSubject: the subject-level marks by role, every subject-level column by its label (Columns, for the
// columns the role list does not name) and the study groups with their weekly marks. A mark is the text shown
// in Platonus ("85", "н.п.", "недоп."); "" when empty.
type GradeSubject struct {
	Name         string            `json:"name"`
	Groups       []GradeGroup      `json:"groups"`
	TK1          string            `json:"tk1"`
	RK1          string            `json:"rk1"`
	R1           string            `json:"r1"`
	TK2          string            `json:"tk2"`
	RK2          string            `json:"rk2"`
	R2           string            `json:"r2"`
	Admission    string            `json:"admission"`
	FinalControl string            `json:"finalControl"`
	FinalPercent string            `json:"finalPercent"`
	FinalLetter  string            `json:"finalLetter"`
	Coursework   string            `json:"coursework"`
	Practice     string            `json:"practice"`
	Research     string            `json:"research"`
	Columns      map[string]string `json:"columns"`
}

type GradeGroup struct {
	Code    string            `json:"code"`
	Teacher string            `json:"teacher"`
	Weeks   map[string]string `json:"weeks"` // week number -> mark
	TK1     string            `json:"tk1"`
	TK2     string            `json:"tk2"`
}

func gradebookView(g *legacy.Gradebook) Gradebook {
	out := Gradebook{Year: g.Year, Term: g.Term, Subjects: []GradeSubject{}, Years: termOptions(g.Years), Terms: termOptions(g.Terms)}
	for _, s := range g.Subjects {
		v := GradeSubject{Name: s.Name, Groups: []GradeGroup{}, TK1: s.TK1Total.Raw, RK1: s.RK1.Raw, R1: s.R1.Raw, TK2: s.TK2Total.Raw,
			RK2: s.RK2.Raw, R2: s.R2.Raw, Admission: s.AdmissionRating.Raw, FinalControl: s.FinalControl.Raw,
			FinalPercent: s.FinalPercent.Raw, FinalLetter: s.FinalLetter.Raw, Coursework: s.Coursework.Raw, Practice: s.Practice.Raw,
			Research: s.Research.Raw, Columns: map[string]string{}}
		for k, m := range s.Columns {
			v.Columns[k] = m.Raw
		}
		for _, gr := range s.Groups {
			vg := GradeGroup{Code: gr.Code, Teacher: gr.Teacher, Weeks: map[string]string{}, TK1: gr.TK1.Raw, TK2: gr.TK2.Raw}
			for w, m := range gr.Weeks {
				vg.Weeks[strconv.Itoa(w)] = m.Raw
			}
			v.Groups = append(v.Groups, vg)
		}
		out.Subjects = append(out.Subjects, v)
	}
	return out
}

// toLegacy rebuilds the parsed gradebook from the stored shape, for legacy.DiffGradebook. A mark's kind is
// recomputed from its text by reparsing a one-cell table would be overkill: DiffGradebook compares Raw values and
// Set(), so number/text is enough (number when it parses).
func (g Gradebook) toLegacy() *legacy.Gradebook {
	mk := func(raw string) legacy.Mark { return markOf(raw) }
	out := &legacy.Gradebook{Year: g.Year, Term: g.Term}
	for _, s := range g.Subjects {
		ls := legacy.Subject{Name: s.Name, TK1Total: mk(s.TK1), RK1: mk(s.RK1), R1: mk(s.R1), TK2Total: mk(s.TK2), RK2: mk(s.RK2),
			R2: mk(s.R2), AdmissionRating: mk(s.Admission), FinalControl: mk(s.FinalControl), FinalPercent: mk(s.FinalPercent),
			FinalLetter: mk(s.FinalLetter), Coursework: mk(s.Coursework), Practice: mk(s.Practice), Research: mk(s.Research),
			Columns: map[string]legacy.Mark{}}
		for k, v := range s.Columns {
			ls.Columns[k] = mk(v)
		}
		for _, gr := range s.Groups {
			lg := legacy.StudyGroup{Code: gr.Code, Teacher: gr.Teacher, Weeks: map[int]legacy.Mark{}, TK1: mk(gr.TK1), TK2: mk(gr.TK2)}
			for w, v := range gr.Weeks {
				if n, err := strconv.Atoi(w); err == nil {
					lg.Weeks[n] = mk(v)
				}
			}
			ls.Groups = append(ls.Groups, lg)
		}
		out.Subjects = append(out.Subjects, ls)
	}
	return out
}

// markOf mirrors legacy.parseMark for already collapsed text.
func markOf(raw string) legacy.Mark {
	m := legacy.Mark{Raw: raw}
	switch {
	case raw == "":
		m.Kind = legacy.MarkEmpty
	case raw == "н.п." || raw == "Н.П." || raw == "н. п.":
		m.Kind = legacy.MarkNotHeld
	default:
		if v, err := strconv.ParseFloat(commaDot(raw), 64); err == nil {
			m.Kind, m.Value = legacy.MarkNumber, v
		} else {
			m.Kind = legacy.MarkText
		}
	}
	return m
}

func commaDot(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] == ',' {
			b[i] = '.'
		}
	}
	return string(b)
}

/* ---------- IUP ---------- */

type IUP struct {
	Warnings []string    `json:"warnings"`
	Periods  []IUPPeriod `json:"periods"`
}

type IUPPeriod struct {
	Course       int          `json:"course"`
	StudyYear    string       `json:"studyYear"`
	Period       int          `json:"period"`
	Term         int          `json:"term"`
	Additional   bool         `json:"additional"`
	TotalCredits float64      `json:"totalCredits"`
	Subjects     []IUPSubject `json:"subjects"`
}

type IUPSubject struct {
	Category string  `json:"category"`
	Elective bool    `json:"elective"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Credits  float64 `json:"credits"`
	Control  string  `json:"control"`
	Mark     string  `json:"mark"`
}

func iupView(p *legacy.IUP) IUP {
	out := IUP{Warnings: append([]string{}, p.Warnings...), Periods: []IUPPeriod{}}
	for _, pr := range p.Periods {
		v := IUPPeriod{Course: pr.Course, StudyYear: pr.StudyYear, Period: pr.Period, Term: pr.Term, Additional: pr.Additional,
			TotalCredits: pr.TotalCredits, Subjects: []IUPSubject{}}
		for _, s := range pr.Subjects {
			v.Subjects = append(v.Subjects, IUPSubject{Category: s.Category, Elective: s.Elective, Code: s.Code, Name: s.Name,
				Credits: s.Credits, Control: s.Control, Mark: s.Mark})
		}
		out.Periods = append(out.Periods, v)
	}
	return out
}

/* ---------- calendar ---------- */

type Calendar struct {
	Title    string          `json:"title"`
	YearFrom int             `json:"yearFrom"`
	YearTo   int             `json:"yearTo"`
	Events   []CalendarEvent `json:"events"`
}

type CalendarEvent struct {
	Semester string `json:"semester"`
	Section  string `json:"section"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Number   int    `json:"number,omitempty"`
	Raw      string `json:"raw"`
	Start    string `json:"start,omitempty"` // YYYY-MM-DD, empty when the date text was not understood
	End      string `json:"end,omitempty"`
	Weeks    int    `json:"weeks,omitempty"`
}

func calendarView(c *legacy.Calendar) Calendar {
	out := Calendar{Title: c.Title, YearFrom: c.YearFrom, YearTo: c.YearTo, Events: []CalendarEvent{}}
	for _, e := range c.Events {
		v := CalendarEvent{Semester: e.Semester, Section: e.Section, Name: e.Name, Kind: string(e.Kind), Number: e.Number, Raw: e.Raw, Weeks: e.Weeks}
		if e.HasDates() {
			v.Start, v.End = e.Start.Format("2006-01-02"), e.End.Format("2006-01-02")
		}
		out.Events = append(out.Events, v)
	}
	return out
}

/* ---------- applications (ЦОО) ---------- */

type Applications struct {
	Items []Application `json:"items"`
}

// Application: one student service centre application (any service); certificate ones can be downloaded.
type Application struct {
	ID           int    `json:"id"`
	ServiceID    int    `json:"serviceId"`
	Service      string `json:"service"`
	Created      string `json:"created"`
	StatusID     int    `json:"statusId"`
	Status       string `json:"status"`
	State        string `json:"state"` // unknown | pending | ready | failed
	Languages    []int  `json:"languages"`
	Certificate  bool   `json:"certificate"` // a «справка по месту требования» (services 72-78)
	Downloadable bool   `json:"downloadable"`
	// PlannedDate: Platonus' planned ready date ("dd-mm-yyyy HH:MM", UTC+5); "" when none
	PlannedDate string `json:"plannedDate,omitempty"`
	// Delivery: "pdf" (download in SIVA when ready) | "office" (collect at ЦОО) | "unknown"
	Delivery string `json:"delivery"`
	Tier     int    `json:"tier"`
	Group    string `json:"group"`
}

func applicationsView(list []ssc.Application) Applications {
	out := Applications{Items: []Application{}}
	for _, a := range list {
		if !Allowed(a.ServiceID) { // contracts, заявления etc. outside the allowlist are never shown
			continue
		}
		out.Items = append(out.Items, applicationView(a))
	}
	sort.SliceStable(out.Items, func(i, j int) bool { return out.Items[i].ID > out.Items[j].ID })
	return out
}

func applicationView(a ssc.Application) Application {
	st := "unknown"
	switch {
	case a.Done():
		st = "ready"
	case a.Failed():
		st = "failed"
	case ssc.SubmittedStatus(a.StatusID):
		st = "pending"
	}
	langs := append([]int{}, a.Languages...)
	cert := ssc.IsCertificateService(a.ServiceID)
	svc, _ := ServiceInfo(a.ServiceID)
	delivery := svc.Delivery
	if delivery == "" || delivery == "unknown" {
		if a.OnlineDownloadAllowed && cert {
			delivery = "pdf"
		} else {
			delivery = "unknown"
		}
	}
	return Application{ID: a.ID, ServiceID: a.ServiceID, Service: a.ServiceName, Created: a.Created, StatusID: a.StatusID,
		Status: a.Status, State: st, Languages: langs, Certificate: cert, Downloadable: PDFService(a.ServiceID) && a.Done(),
		PlannedDate: a.PlannedDate, Delivery: delivery, Tier: svc.Tier, Group: svc.Group}
}

/* ---------- subject names in three languages ---------- */

// Names: what the UI needs to show a subject in its own language without fetching again: the names by subject code
// (from the transcript in kz, ru and en) and the Russian name -> code map for the pages without a code per row
// (the JSP gradebook). The UI picks requested -> ru -> kk -> the raw name.
type Names struct {
	ByCode map[string]SubjectName `json:"byCode"`
	ByName map[string]string      `json:"byName"`
}

// SubjectName is one subject's name per UI language (kk = Platonus kz) and its code in each language: Platonus
// localises the code too (ru ASDP 1201 / kz ADKB 1201 / en ADSAP 1201), the map key is the Russian one.
type SubjectName struct {
	KK     string `json:"kk,omitempty"`
	RU     string `json:"ru,omitempty"`
	EN     string `json:"en,omitempty"`
	CodeKK string `json:"codeKk,omitempty"`
	CodeRU string `json:"codeRu,omitempty"`
	CodeEN string `json:"codeEn,omitempty"`
	// short display names (≤ ~22 characters, only where they differ from the full name), see shortnames.go
	ShortKK string `json:"shortKk,omitempty"`
	ShortRU string `json:"shortRu,omitempty"`
	ShortEN string `json:"shortEn,omitempty"`
}

// NameKey normalises a name for the name -> code map: collapsed whitespace, lower case, ё as е.
func NameKey(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "ё", "е"))
}

// codeSuffix: the language-independent tail of a subject code, from the first digit of its last word
// («ASDP 1201» / «ADKB 1201» / «ADSAP1201» -> 1201).
func codeSuffix(code string) string {
	f := strings.Fields(code)
	if len(f) == 0 {
		return ""
	}
	w := f[len(f)-1]
	if i := strings.IndexAny(w, "0123456789"); i >= 0 {
		return w[i:]
	}
	return ""
}

func samePercent(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// sameSubject: the numeric code tail and the total mark agree (a sanity check of the structural alignment).
func sameSubject(a, b client.TranscriptSubject) bool {
	sa, sb := codeSuffix(a.Code), codeSuffix(b.Code)
	return sa != "" && sa == sb && samePercent(a.Percentage, b.Percentage)
}

// alignTerm pairs the subjects of one term in two languages: by index when the counts are equal and every pair
// checks out, else (and only within this term) by code tail + mark, each other-language subject used once and only
// when the match is unambiguous. Returns for every ru subject index the other subject, or nil.
func alignTerm(ru, other []client.TranscriptSubject) []*client.TranscriptSubject {
	out := make([]*client.TranscriptSubject, len(ru))
	if len(ru) == len(other) {
		ok := true
		for i := range ru {
			if !sameSubject(ru[i], other[i]) {
				ok = false
				break
			}
		}
		if ok {
			for i := range other {
				out[i] = &other[i]
			}
			return out
		}
	}
	used := make([]bool, len(other))
	for i := range ru {
		cand := -1
		for j := range other {
			if used[j] || !sameSubject(ru[i], other[j]) {
				continue
			}
			if cand >= 0 {
				cand = -2
				break
			}
			cand = j
		}
		if cand >= 0 {
			used[cand] = true
			out[i] = &other[cand]
		}
	}
	return out
}

// alignTranscripts walks the ru transcript and calls fn for every subject with its counterpart in `other` (nil when
// none): courses by number (else by index when the counts are equal), terms by index (only when the term counts are
// equal), subjects by alignTerm. Nothing is ever matched across terms.
func alignTranscripts(ru, other *client.Transcript, fn func(r client.TranscriptSubject, o *client.TranscriptSubject)) {
	for ci, rc := range ru.Courses {
		var oc *client.TranscriptCourse
		if other != nil {
			for i := range other.Courses {
				if rc.Number != 0 && other.Courses[i].Number == rc.Number {
					oc = &other.Courses[i]
					break
				}
			}
			if oc == nil && len(other.Courses) == len(ru.Courses) {
				oc = &other.Courses[ci]
			}
		}
		for ti, rt := range rc.Terms {
			var m []*client.TranscriptSubject
			if oc != nil && len(oc.Terms) == len(rc.Terms) {
				m = alignTerm(rt.Subjects, oc.Terms[ti].Subjects)
			}
			for si, s := range rt.Subjects {
				var o *client.TranscriptSubject
				if m != nil {
					o = m[si]
				}
				fn(s, o)
			}
		}
	}
}

func cleanName(s string) string { return strings.Join(strings.Fields(s), " ") }

// buildNames joins the transcripts (any may be nil) and the extra (code, Russian name) pairs (IUP, exams). The
// kz and en transcripts carry their own localised codes, so they are aligned to the ru one by structure (see
// alignTranscripts); the map is keyed by the Russian code.
func buildNames(ru, kz, en *client.Transcript, pairs [][2]string) Names {
	n := Names{ByCode: map[string]SubjectName{}, ByName: map[string]string{}}
	if ru != nil {
		alignTranscripts(ru, kz, func(r client.TranscriptSubject, o *client.TranscriptSubject) {
			code, name := strings.TrimSpace(r.Code), cleanName(r.Name)
			if code == "" || name == "" {
				return
			}
			v := n.ByCode[code]
			v.RU, v.CodeRU = name, code
			if o != nil {
				v.KK, v.CodeKK = cleanName(o.Name), strings.TrimSpace(o.Code)
			}
			n.ByCode[code] = v
			n.ByName[NameKey(name)] = code
		})
		alignTranscripts(ru, en, func(r client.TranscriptSubject, o *client.TranscriptSubject) {
			code := strings.TrimSpace(r.Code)
			if code == "" || o == nil || cleanName(r.Name) == "" {
				return
			}
			v := n.ByCode[code]
			v.EN, v.CodeEN = cleanName(o.Name), strings.TrimSpace(o.Code)
			n.ByCode[code] = v
		})
	}
	for _, p := range pairs {
		code, name := strings.TrimSpace(p[0]), cleanName(p[1])
		if code == "" || name == "" {
			continue
		}
		if _, ok := n.ByName[NameKey(name)]; !ok {
			n.ByName[NameKey(name)] = code
		}
		if v, ok := n.ByCode[code]; !ok || v.RU == "" {
			v.RU, v.CodeRU = name, code
			n.ByCode[code] = v
		}
	}
	return n
}
