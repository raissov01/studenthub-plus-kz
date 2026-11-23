package client

import (
	"context"
	"net/http"
)

// Mark is one aggregated mark (percentage, GPA points, letter, traditional).
type Mark struct {
	Percentage         float64
	GPA                float64
	Letter             string
	Traditional        string
	TraditionalNumeric int
}

// TermMark is the per-term GPA breakdown from the student card.
type TermMark struct {
	Year, Term int
	Integral   Mark
	Social     Mark
	Scientific Mark
	Academic   Mark
}

// StudentCard is the student's own card (profile ids + GPA).
type StudentCard struct {
	StudentID        int64
	Name             string
	Status           string
	Course           int
	FacultyID        int
	CafedraID        int
	ProfessionID     int
	SpecializationID int
	GroupID          int
	DegreeID         int
	StudyFormID      int
	AcademicGPA      float64
	ScientificGPA    float64
	SocialGPA        float64
	IntegralGPA      float64
	TermMarks        []TermMark
}

type rawMark struct {
	PercentageMark     float64 `json:"percentageMark"`
	GPAMark            float64 `json:"gpaMark"`
	LetterMark         string  `json:"letterMark"`
	TraditionalMark    string  `json:"traditionalMark"`
	TraditionalNumeric int     `json:"traditionalNumeric"`
}

func (m rawMark) mark() Mark {
	return Mark{m.PercentageMark, m.GPAMark, m.LetterMark, m.TraditionalMark, m.TraditionalNumeric}
}

// StudentCard calls GET /rest/integralGpa/selfStudentCard/{lang}.
func (c *Client) StudentCard(ctx context.Context) (*StudentCard, error) {
	var v struct {
		StudentID        int64   `json:"studentID"`
		StudentName      string  `json:"studentName"`
		StatusName       string  `json:"studentStatusName"`
		CourseNumber     int     `json:"courseNumber"`
		FacultyID        int     `json:"facultyID"`
		CafedraID        int     `json:"cafedraID"`
		ProfessionID     int     `json:"professionID"`
		SpecializationID int     `json:"specializationID"`
		GroupID          int     `json:"groupID"`
		DegreeID         int     `json:"degreeID"`
		StudyFormID      int     `json:"studyFormID"`
		AcademicGpa      float64 `json:"academicGpa"`
		ScientificGpa    float64 `json:"scientificGpa"`
		SocialGpa        float64 `json:"socialGpa"`
		IntegralGpa      float64 `json:"integralGpa"`
		TermMarks        []struct {
			Year         int     `json:"year"`
			Term         int     `json:"term"`
			IntegralMark rawMark `json:"integralMark"`
			SocialMark   rawMark `json:"socialMark"`
			Scientific   rawMark `json:"scientificMark"`
			AcademicMark rawMark `json:"academicMark"`
		} `json:"termMarks"`
	}
	if err := c.getJSON(ctx, http.MethodGet, "/rest/integralGpa/selfStudentCard/"+c.lang(), nil, &v); err != nil {
		return nil, err
	}
	out := &StudentCard{
		StudentID: v.StudentID, Name: v.StudentName, Status: v.StatusName, Course: v.CourseNumber,
		FacultyID: v.FacultyID, CafedraID: v.CafedraID, ProfessionID: v.ProfessionID,
		SpecializationID: v.SpecializationID, GroupID: v.GroupID, DegreeID: v.DegreeID, StudyFormID: v.StudyFormID,
		AcademicGPA: v.AcademicGpa, ScientificGPA: v.ScientificGpa, SocialGPA: v.SocialGpa, IntegralGPA: v.IntegralGpa,
	}
	for _, t := range v.TermMarks {
		out.TermMarks = append(out.TermMarks, TermMark{
			Year: t.Year, Term: t.Term,
			Integral: t.IntegralMark.mark(), Social: t.SocialMark.mark(),
			Scientific: t.Scientific.mark(), Academic: t.AcademicMark.mark(),
		})
	}
	return out, nil
}
