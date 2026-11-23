package client

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
)

// LessonHour is one bell slot.
type LessonHour struct {
	Number int // Platonus internal slot id (702, 703, ...), key of timetable lessons
	Index  int // display number 1..N
	Shift  int
	Start  string // HH:MM
	Finish string // HH:MM
}

// Lesson is one class in the week grid.
type Lesson struct {
	Weekday      int // 1 = Monday ... 7 = Sunday
	HourNumber   int // LessonHour.Number
	HourIndex    int // LessonHour.Index (0 when the hour is unknown)
	Start        string
	Finish       string
	SubNumber    int // 0 = whole slot, 1/2 = first/second half (sub-groups)
	Subject      string
	Teacher      string
	TeacherShort string
	Auditory     string
	Building     string
	Group        string
	StudyGroup   string
	Type         string // full type name (lecture, lab...)
	TypeShort    string
	Online       bool
	WebinarLink  string
	LessonID     int64
}

// Schedule is one week of a student's timetable.
type Schedule struct {
	StudyYear     int
	Term          int
	Week          int
	ActiveWeek    int
	SemesterStart string // YYYY-MM-DD
	SemesterEnd   string
	Weeks         []int
	Hours         []LessonHour
	Lessons       []Lesson // sorted by weekday, hour
}

type rawLesson struct {
	Number       int    `json:"number"`
	SubNumber    int    `json:"subNumber"`
	StudyGroupID int64  `json:"studyGroupID"`
	StudyGroup   string `json:"studyGroupName"`
	TutorName    string `json:"tutorName"`
	TutorShort   string `json:"tutorShortName"`
	Auditory     string `json:"auditory"`
	Building     string `json:"building"`
	LessonID     int64  `json:"lessonID"`
	Groups       string `json:"groups"`
	TypeShort    string `json:"groupTypeShortName"`
	TypeFull     string `json:"groupTypeFullName"`
	LessonType   string `json:"lessonTypeName"` // not seen in the bundle; harmless fallback
	SubjectName  string `json:"subjectName"`
	OnlineClass  bool   `json:"onlineClass"`
	WebinarLink  string `json:"webinarLink"`
}

type rawSchedule struct {
	SelectedTerm     int    `json:"selectedTerm"`
	SelectedYear     int    `json:"selectedStudyYear"`
	SelectedWeek     int    `json:"selectedWeek"`
	ActiveWeekNumber int    `json:"activeWeekNumber"`
	StartSemester    string `json:"startSemesterPeriod"`
	FinishSemester   string `json:"finishSemesterPeriod"`
	WeekList         []int  `json:"weekList"`
	LessonHours      []struct {
		Number        int    `json:"number"`
		Start         string `json:"start"`
		Finish        string `json:"finish"`
		ShiftNumber   int    `json:"shiftNumber"`
		DisplayNumber int    `json:"displayNumber"`
	} `json:"lessonHours"`
	Timetable *struct {
		Days map[string]struct {
			Lessons map[string]struct {
				Lessons []rawLesson `json:"lessons"`
			} `json:"lessons"`
		} `json:"days"`
	} `json:"timetable"`
}

// Schedule returns the student's timetable. With year, term and week all zero
// it fetches the current week (POST .../student/initial/{personID}/{lang},
// body {}); otherwise it asks for that week (POST .../student/calculate/...,
// body {studyYear, term, week}).
func (c *Client) Schedule(ctx context.Context, personID int64, year, term, week int) (*Schedule, error) {
	var v rawSchedule
	base := "/rest/schedule/userSchedule/student/"
	var err error
	if year == 0 && term == 0 && week == 0 {
		err = c.getJSON(ctx, http.MethodPost, fmt.Sprintf("%sinitial/%d/%s", base, personID, c.lang()), map[string]any{}, &v)
	} else {
		body := map[string]any{"studyYear": year, "term": term, "week": week}
		err = c.getJSON(ctx, http.MethodPost, fmt.Sprintf("%scalculate/%d/%s", base, personID, c.lang()), body, &v)
	}
	if err != nil {
		return nil, err
	}
	if v.Timetable == nil {
		return nil, fmt.Errorf("%w: timetable missing", ErrUnexpected)
	}
	out := &Schedule{
		StudyYear: v.SelectedYear, Term: v.SelectedTerm, Week: v.SelectedWeek, ActiveWeek: v.ActiveWeekNumber,
		SemesterStart: v.StartSemester, SemesterEnd: v.FinishSemester, Weeks: v.WeekList,
	}
	byNum := map[int]LessonHour{}
	order := map[int]int{}
	for i, h := range v.LessonHours {
		lh := LessonHour{Number: h.Number, Index: h.DisplayNumber, Shift: h.ShiftNumber, Start: hhmm(h.Start), Finish: hhmm(h.Finish)}
		out.Hours = append(out.Hours, lh)
		byNum[h.Number] = lh
		order[h.Number] = i
	}
	for dk, day := range v.Timetable.Days {
		wd, err := strconv.Atoi(dk)
		if err != nil {
			continue
		}
		for hk, slot := range day.Lessons {
			hn, err := strconv.Atoi(hk)
			if err != nil {
				continue
			}
			for _, l := range slot.Lessons {
				typ := l.TypeFull
				if typ == "" {
					typ = l.LessonType
				}
				h := byNum[hn]
				out.Lessons = append(out.Lessons, Lesson{
					Weekday: wd, HourNumber: hn, HourIndex: h.Index, Start: h.Start, Finish: h.Finish,
					SubNumber: l.SubNumber, Subject: l.SubjectName, Teacher: l.TutorName, TeacherShort: l.TutorShort,
					Auditory: l.Auditory, Building: l.Building, Group: l.Groups, StudyGroup: l.StudyGroup,
					Type: typ, TypeShort: l.TypeShort, Online: l.OnlineClass, WebinarLink: l.WebinarLink, LessonID: l.LessonID,
				})
			}
		}
	}
	sort.SliceStable(out.Lessons, func(i, j int) bool {
		a, b := out.Lessons[i], out.Lessons[j]
		if a.Weekday != b.Weekday {
			return a.Weekday < b.Weekday
		}
		oa, oka := order[a.HourNumber]
		ob, okb := order[b.HourNumber]
		if oka && okb && oa != ob {
			return oa < ob
		}
		if a.HourNumber != b.HourNumber {
			return a.HourNumber < b.HourNumber
		}
		return a.SubNumber < b.SubNumber
	})
	return out, nil
}
