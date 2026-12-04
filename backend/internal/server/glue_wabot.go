package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/lessonremind"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/wabot"
)

// WhatsApp bot × the web's own code: the timetable is lessonremind.Classes (official group + subgroup choice, study
// groups, device copy), grades are the Platonus snapshots, and «справка» runs the web form's handlers in-process
// (live.WA*), so every gate and limit of the web applies to the chat too.
func init() {
	wabot.Certs = waCerts{}
	wabot.Timetable = func(ctx context.Context, uid int64, day time.Time) ([]wabot.Class, bool, error) {
		list, holiday, err := lessonremind.Classes(ctx, uid, day)
		if err != nil || holiday {
			return nil, holiday, err
		}
		out := make([]wabot.Class, 0, len(list))
		for _, o := range list {
			out = append(out, wabot.Class{Starts: o.Starts, Ends: o.Ends, Subject: o.Title(), Room: o.Room, Teacher: o.Teacher, Note: o.Note, Cancelled: o.Cancelled, Changed: o.Changed})
		}
		return out, false, nil
	}
	wabot.GroupDay = func(ctx context.Context, gid int64, day time.Time) ([]wabot.Class, bool, error) {
		d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		if lessonremind.Holiday(d, nil) {
			return nil, true, nil
		}
		list, err := groups.OfficialDay(ctx, gid, d)
		if err != nil {
			return nil, false, err
		}
		out := make([]wabot.Class, 0, len(list))
		for _, o := range list {
			out = append(out, wabot.Class{Starts: o.Starts, Ends: o.Ends, Subject: o.Title(), Room: o.Room, Teacher: o.Teacher, Kind: o.Kind, Note: o.Note, Cancelled: o.Cancelled, Changed: o.Changed})
		}
		return out, false, nil
	}
	wabot.DueLessons = func(ctx context.Context, uid int64, now time.Time) ([]wabot.Lesson, error) {
		list, holiday, err := lessonremind.Classes(ctx, uid, now)
		if err != nil || holiday {
			return nil, err
		}
		var out []wabot.Lesson
		for _, r := range lessonremind.Due(list, now, lessonremind.DefaultMinutes) {
			out = append(out, wabot.Lesson{Date: r.Date, Starts: r.Starts, Subject: r.Subject, Room: r.Room, Left: r.Left})
		}
		return out, nil
	}
	wabot.GradesHistory = func(ctx context.Context, uid int64, year, term int, day time.Time) (wabot.GradeHistorySummary, error) {
		if !live.On() {
			return wabot.GradeHistorySummary{}, wabot.ErrPlatonusOff // audit 2026-12-04 M3: no stored marks while switched off
		}
		changes, since, err := live.WAGradeHistory(ctx, uid, year, term, day, day.AddDate(0, 0, 1))
		out := wabot.GradeHistorySummary{Since: since}
		for _, c := range changes {
			out.Entries = append(out.Entries, wabot.GradeChange{Subject: c.Subject, Kind: wabot.GradeLessonKind(c.Group), Column: c.Column, Old: c.Old, New: c.New, At: c.ObservedAt})
		}
		return out, err
	}
	wabot.Grades = func(ctx context.Context, uid int64) (wabot.GradesSummary, error) {
		var g wabot.GradesSummary
		if !live.On() {
			return g, wabot.ErrPlatonusOff // audit 2026-12-04 M3: no stored marks while switched off
		}
		st, err := live.WALinkState(ctx, uid)
		if err != nil || st == "none" {
			return g, err
		}
		g.Linked = true
		book, card, fetchedAt, stale, err := live.WAReadGradebook(ctx, uid)
		if err != nil {
			return g, err
		}
		g.FetchedAt, g.Stale = fetchedAt, stale
		if card != nil && card.AcademicGPA > 0 {
			g.GPA, g.HasGPA = card.AcademicGPA, true
		}
		if book != nil {
			g.Synced, g.Year, g.Term = true, book.Year, book.Term
			for _, s := range book.Subjects {
				line := wabot.GradeLine{Name: s.Name, R1: s.R1, R2: s.R2, Final: s.FinalPercent, Letter: s.FinalLetter}
				for _, group := range s.Groups {
					line.Groups = append(line.Groups, wabot.GradeLesson{Kind: wabot.GradeLessonKind(group.Code), Code: group.Code, Weeks: group.Weeks, TK1: group.TK1, TK2: group.TK2})
				}
				g.Subjects = append(g.Subjects, line)
			}
		}
		return g, nil
	}
}

type waCerts struct{}

func (waCerts) Ready() bool         { return live.WAReady() }
func (waCerts) PlatonusURL() string { return live.PlatonusWeb }
func (waCerts) LinkState(ctx context.Context, uid int64) (string, error) {
	return live.WALinkState(ctx, uid)
}

// Services: the certificate family (72-78) as one item, the other allowlisted services with their tier and online
// state, the denied (tier 3) ones last.
func (waCerts) Services() []wabot.CertService {
	var out []wabot.CertService
	family := false
	for _, s := range live.Services {
		if ssc.IsCertificateService(s.ID) || s.Family == "region" {
			if !family {
				family = true
				out = append(out, wabot.CertService{ID: 0, Tier: 1, Name: [3]string{s.Name.KK, s.Name.RU, s.Name.EN}, NeedRegion: true, Online: true})
			}
			continue
		}
		out = append(out, wabot.CertService{ID: s.ID, Tier: s.Tier, Name: [3]string{s.Name.KK, s.Name.RU, s.Name.EN},
			NeedRegion: slices.Contains(s.Fields, live.FieldRegion), Online: s.Online && !s.NeedsDocs && s.Closed == ""})
	}
	for _, id := range []int{45, 15, 17, 19, 21, 27} {
		if n, ok := live.Denied[id]; ok {
			out = append(out, wabot.CertService{ID: id, Tier: 3, Name: [3]string{n.KK, n.RU, n.EN}, Denied: true})
		}
	}
	return out
}

func (waCerts) Regions(ctx context.Context, u *auth.User, q, lang string) ([]wabot.Region, error) {
	res := live.WARegions(ctx, u, q, lang)
	if res.Status != 200 {
		return nil, errWA
	}
	var v struct {
		Items []wabot.Region `json:"items"`
	}
	if err := jsonUnmarshal(res.Body, &v); err != nil {
		return nil, err
	}
	return v.Items, nil
}

func (waCerts) Submit(ctx context.Context, u *auth.User, r wabot.CertRequest, idem, lang string) wabot.SubmitResult {
	if !r.Confirm || !r.Agree {
		return wabot.SubmitResult{Status: 400} // never sent without the student's explicit confirmation
	}
	res := live.WASubmitCertificate(ctx, u, live.WACert{ServiceID: r.ServiceID, Languages: r.Languages, RegionID: r.Region.ID,
		RegionName: r.Region.Name, RegionNameRu: r.Region.NameRu, RegionNameKz: r.Region.NameKz, OrgType: live.OrgTypeOther,
		OrgName: r.OrgName, Confirm: true, ConfirmImportant: r.ConfirmImportant, Agree: true}, idem, lang)
	return wabot.ReadSubmit(res.Status, res.Body)
}

func (waCerts) PDF(ctx context.Context, u *auth.User, appID int, langCode, trackingRef string) ([]byte, string, int) {
	res := live.WACertificatePDF(ctx, u, appID, langCode, trackingRef)
	if res.Status != 200 || res.Type != "application/pdf" {
		return nil, res.LinkGeneration, res.Status
	}
	return res.Body, res.LinkGeneration, 200
}

var errWA = errors.New("wabot: platonus call failed")

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
