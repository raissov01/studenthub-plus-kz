package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// almaty is Kazakhstan's unified UTC+5 zone (since 2024-03-01).
var almaty = time.FixedZone("UTC+5", 5*3600)

// Exam is one exam-schedule row.
type Exam struct {
	ID          int64
	Subject     string
	SubjectCode string
	Examiner    string
	Building    string
	Room        string
	Group       string
	Type        string // exam type name as Platonus sends it
	DateTimeRaw string
	StartsAt    time.Time // zero when DateTimeRaw could not be parsed
	DurationMin int
	Online      bool
	Additional  bool
}

// ExamSchedule is the exam listing for one study year and term.
type ExamSchedule struct {
	Year     int
	Term     int
	ExamType int // 0 = default (final exams)
	Years    []int
	Terms    []int
	Exams    []Exam
}

type rawExam struct {
	ID          int64           `json:"examTimetableID"`
	Duration    int             `json:"examTime"`
	SubjectName string          `json:"subjectName"`
	SubjectCode string          `json:"subjectCode"`
	MainTutor   string          `json:"mainStudyGroupTutorName"`
	TutorName   string          `json:"tutorName"`
	Building    string          `json:"buildingName"`
	Auditory    string          `json:"auditoryName"`
	GroupName   string          `json:"groupName"`
	StudyGroup  string          `json:"studyGroupName"`
	ExamType    string          `json:"examType"`
	Additional  bool            `json:"additional"`
	Online      bool            `json:"onlineExam"`
	DateTime    json.RawMessage `json:"examDateTime"`
}

type rawExamSchedule struct {
	SelectedYear int   `json:"selectedYear"`
	SelectedTerm int   `json:"selectedTerm"`
	SelectedType int   `json:"selectedExamType"`
	YearList     []int `json:"yearList"`
	TermList     []struct {
		ID int `json:"ID"`
	} `json:"termList"`
	Exams []rawExam `json:"examSchedules"`
}

func (r rawExamSchedule) convert() *ExamSchedule {
	out := &ExamSchedule{Year: r.SelectedYear, Term: r.SelectedTerm, ExamType: r.SelectedType, Years: r.YearList}
	for _, t := range r.TermList {
		out.Terms = append(out.Terms, t.ID)
	}
	for _, e := range r.Exams {
		raw, at := parseExamTime(e.DateTime)
		examiner := e.TutorName
		if examiner == "" {
			examiner = e.MainTutor
		}
		group := e.GroupName
		if group == "" {
			group = e.StudyGroup
		}
		out.Exams = append(out.Exams, Exam{
			ID: e.ID, Subject: e.SubjectName, SubjectCode: e.SubjectCode, Examiner: examiner,
			Building: e.Building, Room: e.Auditory, Group: group, Type: e.ExamType,
			DateTimeRaw: raw, StartsAt: at, DurationMin: e.Duration, Online: e.Online, Additional: e.Additional,
		})
	}
	return out
}

// parseExamTime accepts a string in a few layouts or epoch milliseconds
// (the exact Platonus format is not verified: the sample had no exams).
func parseExamTime(b json.RawMessage) (string, time.Time) {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		return "", time.Time{}
	}
	if s[0] == '"' {
		var str string
		if json.Unmarshal(b, &str) != nil {
			return "", time.Time{}
		}
		for _, l := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "02.01.2006 15:04:05", "02.01.2006 15:04"} {
			if t, err := time.ParseInLocation(l, str, almaty); err == nil {
				return str, t
			}
		}
		return str, time.Time{}
	}
	if ms, err := strconv.ParseInt(s, 10, 64); err == nil && ms > 0 {
		return s, time.UnixMilli(ms).In(almaty)
	}
	return s, time.Time{}
}

// ExamSchedule calls GET /rest/schedule/userSchedule/student/exam/initial/{personID}/{lang}.
func (c *Client) ExamSchedule(ctx context.Context, personID int64) (*ExamSchedule, error) {
	var v rawExamSchedule
	p := fmt.Sprintf("/rest/schedule/userSchedule/student/exam/initial/%d/%s", personID, c.lang())
	if err := c.getJSON(ctx, http.MethodGet, p, nil, &v); err != nil {
		return nil, err
	}
	return v.convert(), nil
}

// ExamScheduleFor calls GET .../student/exam/calculate/{personID}/{year}/{term}/{examType}/{lang}
// (path taken from the v7 bundle; response shape assumed to match initial).
func (c *Client) ExamScheduleFor(ctx context.Context, personID int64, year, term, examType int) (*ExamSchedule, error) {
	var v rawExamSchedule
	p := fmt.Sprintf("/rest/schedule/userSchedule/student/exam/calculate/%d/%d/%d/%d/%s", personID, year, term, examType, c.lang())
	if err := c.getJSON(ctx, http.MethodGet, p, nil, &v); err != nil {
		return nil, err
	}
	out := v.convert()
	if out.Year == 0 {
		out.Year, out.Term, out.ExamType = year, term, examType
	}
	return out, nil
}
