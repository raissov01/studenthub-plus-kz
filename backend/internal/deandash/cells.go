package deandash

import (
	"math"
	"sort"
	"strconv"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/ambassador"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/univoice"
)

// K is the repo-wide privacy floor (univoice.K, ambassador.Count, b2b.Count): a number about 1–4 people is "< 5".
const K = univoice.K

// Hidden is how a suppressed cell reads in JSON and CSV (the same text as ambassador.Count).
const Hidden = "< 5"

func small(n int) bool { return n > 0 && n < K }

// Cell is one aggregate number. It renders like ambassador.Count (1–4 → "< 5") and can also be hidden on
// purpose when showing it would let someone subtract their way to a group under 5 (complementary suppression).
type Cell struct {
	n    int
	hide bool
}

func cell(n int) Cell { return Cell{n: n} }

// Shown reports whether the number itself is visible.
func (c Cell) Shown() bool { return !c.hide && !small(c.n) }

func (c Cell) MarshalJSON() ([]byte, error) {
	if c.hide {
		return []byte(`"` + Hidden + `"`), nil
	}
	return ambassador.Count(c.n).MarshalJSON()
}

func (c Cell) String() string {
	if !c.Shown() {
		return Hidden
	}
	return strconv.Itoa(c.n)
}

// Pair is a share: num out of den. Everything is hidden when any of num, den or den−num is about 1–4 people,
// because each one could be recomputed from the other two.
type Pair struct {
	Num  Cell     `json:"num"`
	Den  Cell     `json:"den"`
	Rate *float64 `json:"rate"` // percent, one decimal; null when hidden or den = 0
}

func pair(num, den int) Pair {
	if num > den { // a survey can outlive a student who answered it
		num = den
	}
	p := Pair{Num: cell(num), Den: cell(den)}
	if small(den) || small(num) || small(den-num) {
		p.Num.hide = true
		return p
	}
	if den > 0 {
		r := math.Round(float64(num)*1000/float64(den)) / 10
		p.Rate = &r
	}
	return p
}

// RateString is the CSV form of a share.
func (p Pair) RateString() string {
	if p.Rate == nil {
		if p.Den.n == 0 {
			return ""
		}
		return Hidden
	}
	return strconv.FormatFloat(*p.Rate, 'f', 1, 64)
}

// Row is one faculty or course: students, those active and those planning in the period.
type Row struct {
	Key      string `json:"key"`
	Students Cell   `json:"students"`
	Active   Cell   `json:"active"`
	Planners Cell   `json:"planners"`
}

type counts struct{ students, active, planners int }

func (c counts) ok() bool {
	for _, n := range []int{c.students, c.active, c.planners, c.students - c.active, c.students - c.planners} {
		if small(n) {
			return false
		}
	}
	return true
}

func (c *counts) add(o counts) {
	c.students += o.students
	c.active += o.active
	c.planners += o.planners
}

// Breakdown names a group only when none of its numbers (nor students minus active/planners) is 1–4. The rest
// fold into ambassador.OtherGroup; when "other" is itself small, the next-smallest named groups fold in too, so
// total − Σ(named) can never isolate fewer than 5 students. If everything ends in "other" and it is still small,
// its small cells are hidden.
func Breakdown(in map[string]counts) []Row {
	type kv struct {
		k string
		c counts
	}
	var named []kv
	var other counts
	for k, c := range in {
		if c.students == 0 {
			continue
		}
		if c.ok() && k != ambassador.OtherGroup {
			named = append(named, kv{k, c})
		} else {
			other.add(c)
		}
	}
	// smallest first, so the cheapest group is folded in when "other" needs company
	sort.Slice(named, func(i, j int) bool {
		if named[i].c.students != named[j].c.students {
			return named[i].c.students < named[j].c.students
		}
		return named[i].k < named[j].k
	})
	for other.students > 0 && !other.ok() && len(named) > 0 {
		other.add(named[0].c)
		named = named[1:]
	}
	out := make([]Row, 0, len(named)+1)
	for i := len(named) - 1; i >= 0; i-- {
		c := named[i].c
		out = append(out, Row{Key: named[i].k, Students: cell(c.students), Active: cell(c.active), Planners: cell(c.planners)})
	}
	if other.students > 0 {
		r := Row{Key: ambassador.OtherGroup, Students: cell(other.students), Active: cell(other.active), Planners: cell(other.planners)}
		if !other.ok() {
			r.Active.hide = small(other.active) || small(other.students-other.active) || small(other.students)
			r.Planners.hide = small(other.planners) || small(other.students-other.planners) || small(other.students)
		}
		out = append(out, r)
	}
	return out
}

// median of xs (hours), one decimal; nil with fewer than K values.
func median(xs []float64) *float64 {
	if len(xs) < K {
		return nil
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	m = math.Round(m*10) / 10
	return &m
}

// SuppressSeries protects a series whose total is shown elsewhere (weekly new students vs the period's new
// students): total − Σ(shown weeks) = Σ(hidden weeks), so while that sum is 1–4 the smallest shown non-zero
// week is hidden too.
func SuppressSeries(cells []*Cell) {
	for {
		hidden := 0
		var next *Cell
		for _, c := range cells {
			if !c.Shown() {
				hidden += c.n
			} else if c.n > 0 && (next == nil || c.n < next.n) {
				next = c
			}
		}
		if !small(hidden) || next == nil {
			return
		}
		next.hide = true
	}
}
