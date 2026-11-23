package client

import (
	"context"
	"fmt"
	"net/http"
)

// TranscriptSubject is one subject line of a term.
type TranscriptSubject struct {
	Name        string
	Code        string
	Credits     float64 // national credits
	ECTS        float64
	Percentage  *float64 // nil when the subject has no mark yet ("-")
	Numeric     *float64 // GPA points (digitalMark)
	Letter      string
	Traditional string
	Retake      bool
	ReExamCount int
	Passed      bool
}

type TranscriptTerm struct {
	Name     string
	GPA      float64
	Credits  float64
	Sequence float64
	Subjects []TranscriptSubject
}

type TranscriptCourse struct {
	Number int
	Name   string
	GPA    float64
	Terms  []TranscriptTerm
}

type Transcript struct {
	GPA           float64
	CreditsTotal  float64 // generalCreditsCount (national)
	CreditsEarned float64 // dialedCreditsCount (national)
	ECTSEarned    float64 // getEctsCredits
	ECTSTotal     float64 // generalEctsCredits
	CurrentCourse int
	Courses       []TranscriptCourse
}

// Transcript calls GET /rest/api/studentTranscript/{lang}.
func (c *Client) Transcript(ctx context.Context) (*Transcript, error) {
	var v struct {
		T *struct {
			GeneralGPA           float64 `json:"generalGPA"`
			GeneralCredits       float64 `json:"generalCreditsCount"`
			DialedCredits        float64 `json:"dialedCreditsCount"`
			GetEcts              float64 `json:"getEctsCredits"`
			GeneralEcts          float64 `json:"generalEctsCredits"`
			StudentCurrentCourse int     `json:"studentCurrentCourse"`
			Courses              []struct {
				Name         string  `json:"name"`
				GPA          float64 `json:"gpa"`
				CourseNumber int     `json:"courseNumber"`
				Terms        []struct {
					TermName string  `json:"termName"`
					GPA      float64 `json:"gpa"`
					Credits  float64 `json:"credits"`
					Sequence float64 `json:"sequence"`
					Subjects []struct {
						SubjectName     string    `json:"subjectName"`
						SubjectCode     string    `json:"subjectCode"`
						Credits         float64   `json:"credits"`
						ECTS            float64   `json:"ects"`
						TotalMark       flexFloat `json:"totalMark"`
						DigitalMark     flexFloat `json:"digitalMark"`
						AlphaMark       string    `json:"alphaMark"`
						TraditionalMark string    `json:"traditionalMark"`
						Retake          int       `json:"retake"`
						WasRetaken      bool      `json:"wasRetaken"`
						ReExamCount     int       `json:"reExamCount"`
						Passed          bool      `json:"passed"`
					} `json:"subjects"`
				} `json:"terms"`
			} `json:"courses"`
		} `json:"studentTranscript"`
	}
	if err := c.getJSON(ctx, http.MethodGet, "/rest/api/studentTranscript/"+c.lang(), nil, &v); err != nil {
		return nil, err
	}
	if v.T == nil {
		return nil, fmt.Errorf("%w: studentTranscript missing", ErrUnexpected)
	}
	out := &Transcript{
		GPA: v.T.GeneralGPA, CreditsTotal: v.T.GeneralCredits, CreditsEarned: v.T.DialedCredits,
		ECTSEarned: v.T.GetEcts, ECTSTotal: v.T.GeneralEcts, CurrentCourse: v.T.StudentCurrentCourse,
	}
	for _, rc := range v.T.Courses {
		tc := TranscriptCourse{Number: rc.CourseNumber, Name: rc.Name, GPA: rc.GPA}
		for _, rt := range rc.Terms {
			tt := TranscriptTerm{Name: rt.TermName, GPA: rt.GPA, Credits: rt.Credits, Sequence: rt.Sequence}
			for _, s := range rt.Subjects {
				tt.Subjects = append(tt.Subjects, TranscriptSubject{
					Name: s.SubjectName, Code: s.SubjectCode, Credits: s.Credits, ECTS: s.ECTS,
					Percentage: s.TotalMark.ptr(), Numeric: s.DigitalMark.ptr(),
					Letter: s.AlphaMark, Traditional: s.TraditionalMark,
					Retake: s.Retake != 0 || s.WasRetaken, ReExamCount: s.ReExamCount, Passed: s.Passed,
				})
			}
			tc.Terms = append(tc.Terms, tt)
		}
		out.Courses = append(out.Courses, tc)
	}
	return out, nil
}
