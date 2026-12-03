package social

// «Сен үшін»: the personalized tab of the feed (FEATURE_SOCIAL_REC; docs/SOCIAL_REC.md explains the algorithm and how
// to tune it). This file is the pure part: the weights, the features of one (student, post) pair and the log-linear
// score. rec_rank.go filters, explores and orders; rec_http.go reads the state and serves the pages; rec_rollup.go
// is the 5-minute job that turns the logged signals into the numbers scored here.

import (
	"encoding/json"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// RecFeature is the switch name (FEATURE_SOCIAL_REC). Off: topic=foryou is 404 and nothing is logged.
const RecFeature = "social_rec"

// MinCohort is the k of k-anonymity: a cohort (faculty, course, university) influences a ranking and may be named
// in an explanation only when at least this many of its students saw the post. Not tunable below 5.
const MinCohort = 5

func recOn() bool { return features.Enabled(Feature) && features.Enabled(RecFeature) }

// RecWeights is everything tunable in one place. SOCIAL_REC_WEIGHTS (a JSON object with any of these keys)
// overrides the defaults without a new build: {"deadline":0.9,"explore_slots":1}.
type RecWeights struct {
	// score = Σ weight·feature − gamma·ln(1 + age_hours/tau); +0.7 doubles a post's weight against the others
	Follow       float64 `json:"follow"`        // the topic is followed (0/1)
	TopicAff     float64 `json:"topic_aff"`     // tanh(topic affinity / 3), −1…1
	AuthorAff    float64 `json:"author_aff"`    // tanh(author or channel affinity / 3), −1…1
	Faculty      float64 `json:"faculty"`       // the audience names my faculty, or a student of my faculty wrote it
	Course       float64 `json:"course"`        // my course is in the audience's range, or a coursemate wrote it
	Uni          float64 `json:"uni"`           // a student of my university wrote it
	Cohort       float64 `json:"cohort"`        // my faculty / course engages more than everyone (0…1, k ≥ 5)
	Quality      float64 `json:"quality"`       // Beta-smoothed engaged rate against the topic's mean (−1…1, minus hides)
	QualityCold  float64 `json:"quality_cold"`  // the same for a student we know nothing about yet
	Deadline     float64 `json:"deadline"`      // the deadline window (0…1): 2–14 days left is the top
	Academic     float64 `json:"academic"`      // grants, exams, ubt, materials: academic help first
	Discussion   float64 `json:"discussion"`    // ln(1 + comments by others) / ln(21), 0…1
	LangMismatch float64 `json:"lang_mismatch"` // a student post in the other language (penalty, 0/1)
	SeenOnce     float64 `json:"seen_once"`     // shown once before without any action (penalty, 0/1)

	StudentGamma float64 `json:"student_gamma"`
	StudentTauH  float64 `json:"student_tau_h"`
	ChannelGamma float64 `json:"channel_gamma"`
	ChannelTauH  float64 `json:"channel_tau_h"`

	PriorK      float64 `json:"prior_k"`      // strength of the Beta prior, in impressions
	DefaultRate float64 `json:"default_rate"` // engaged rate assumed for a topic nobody has seen yet

	AuthorRepeat  float64 `json:"author_repeat"`  // re-rank: each earlier post of the same author on the page costs this
	MaxPerAuthor  int     `json:"max_per_author"` // per page
	TopicShare    float64 `json:"topic_share"`    // one topic takes at most this share of a page
	LifehackShare float64 `json:"lifehack_share"` // and lifehacks this

	ExploreSlots     int     `json:"explore_slots"`      // of every 10 positions
	ExploreSlotsCold int     `json:"explore_slots_cold"` // for a student with fewer than ColdImpressions impressions
	ColdImpressions  int     `json:"cold_impressions"`
	NewPostHours     float64 `json:"new_post_hours"` // a post this young with fewer than NewPostViews viewers goes first
	NewPostViews     int     `json:"new_post_views"` // into the exploration slots (its guaranteed first impressions)

	StudentMaxAgeDays int `json:"student_max_age_days"` // candidates: student posts younger than this
	ChannelMaxAgeDays int `json:"channel_max_age_days"` // and channel posts without a deadline younger than this
	HalfLifeDays      int `json:"half_life_days"`       // of the learned affinity
	SnapshotSize      int `json:"snapshot_size"`        // posts ranked into one feed session
}

// DefaultRecWeights: the hand-tuned starting point of the design (feed-study/03, section 3.5).
func DefaultRecWeights() RecWeights {
	return RecWeights{
		Follow: 1.0, TopicAff: 1.2, AuthorAff: 0.5, Faculty: 0.8, Course: 0.4, Uni: 0.5, Cohort: 0.6,
		Quality: 0.8, QualityCold: 1.2, Deadline: 0.7, Academic: 0.4, Discussion: 0.3, LangMismatch: 1.0, SeenOnce: 0.5,
		StudentGamma: 1.0, StudentTauH: 6, ChannelGamma: 0.5, ChannelTauH: 24,
		PriorK: 20, DefaultRate: 0.15,
		AuthorRepeat: 0.5, MaxPerAuthor: 2, TopicShare: 0.35, LifehackShare: 0.25,
		ExploreSlots: 2, ExploreSlotsCold: 3, ColdImpressions: 20, NewPostHours: 24, NewPostViews: 30,
		StudentMaxAgeDays: 30, ChannelMaxAgeDays: 21, HalfLifeDays: 21, SnapshotSize: 200,
	}
}

func (w RecWeights) sane() RecWeights {
	d := DefaultRecWeights()
	if w.StudentTauH <= 0 {
		w.StudentTauH = d.StudentTauH
	}
	if w.ChannelTauH <= 0 {
		w.ChannelTauH = d.ChannelTauH
	}
	if w.PriorK <= 0 {
		w.PriorK = d.PriorK
	}
	if w.DefaultRate <= 0 || w.DefaultRate >= 1 {
		w.DefaultRate = d.DefaultRate
	}
	if w.MaxPerAuthor < 1 {
		w.MaxPerAuthor = d.MaxPerAuthor
	}
	if w.TopicShare <= 0 || w.TopicShare > 1 {
		w.TopicShare = d.TopicShare
	}
	if w.LifehackShare <= 0 || w.LifehackShare > 1 {
		w.LifehackShare = d.LifehackShare
	}
	w.ExploreSlots = min(max(w.ExploreSlots, 0), 5)
	w.ExploreSlotsCold = min(max(w.ExploreSlotsCold, 0), 5)
	if w.StudentMaxAgeDays < 1 {
		w.StudentMaxAgeDays = d.StudentMaxAgeDays
	}
	if w.ChannelMaxAgeDays < 1 {
		w.ChannelMaxAgeDays = d.ChannelMaxAgeDays
	}
	if w.HalfLifeDays < 1 {
		w.HalfLifeDays = d.HalfLifeDays
	}
	if w.SnapshotSize < 20 || w.SnapshotSize > 500 {
		w.SnapshotSize = d.SnapshotSize
	}
	return w
}

var weightsCache struct {
	sync.Mutex
	raw string
	w   RecWeights
	ok  bool
}

// Weights are the defaults with SOCIAL_REC_WEIGHTS laid over them. A value that is not a JSON object is logged
// once and ignored.
func Weights() RecWeights {
	raw := strings.TrimSpace(config.Str("SOCIAL_REC_WEIGHTS", ""))
	weightsCache.Lock()
	defer weightsCache.Unlock()
	if weightsCache.ok && weightsCache.raw == raw {
		return weightsCache.w
	}
	w := DefaultRecWeights()
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &w); err != nil {
			log.Printf("social rec: SOCIAL_REC_WEIGHTS ignored: %v", err)
			w = DefaultRecWeights()
		}
	}
	weightsCache.raw, weightsCache.w, weightsCache.ok = raw, w.sane(), true
	return weightsCache.w
}

// ---------- what is scored ----------

// audience of a channel post (social_posts.audience): empty fields mean «for everyone».
type audience struct {
	University string   `json:"university"`
	Faculties  []string `json:"faculties"`
	CourseMin  int      `json:"course_min"`
	CourseMax  int      `json:"course_max"`
}

type cohortStat struct{ Viewers, Engaged int }

// recPost is one live candidate with its aggregates. Shared between requests (the pool cache): read-only.
type recPost struct {
	ID        string
	Kind      string // channel | student
	AuthorKey string // ch:<id> | u:<id>
	AuthorID  int64  // the student who wrote it (0 for a channel)
	Topic     string
	TitleKK   string // of the topic, for the explanation
	TitleRU   string
	Created   time.Time
	Deadline  string // YYYY-MM-DD or ""
	Lang      string // kk | ru | "" (unknown or other)
	// public profile fields of the author of a student post, normalised (lower case); "" / 0 when not set
	AuthorUni, AuthorFaculty string
	AuthorCourse             int
	Audience                 audience
	OtherComments            int // published comments not by the author
	Viewers, Engaged, Hides  int
	Cohorts                  map[string]cohortStat // only cohorts with at least MinCohort viewers
	TopicMean                float64               // mean engaged rate of the topic × kind (the Beta prior)
	DupOf                    string                // the post this one repeats ("" = original); see recDupColumn
}

type seenInfo struct {
	Views int
	Acted bool // opened, reacted, saved or commented
	Last  time.Time
}

// recUser is what a ranking knows about the student: public profile fields, follows, learned affinity (already
// decayed to «now») and what they have seen, been served, hidden or muted.
type recUser struct {
	ID          int64
	Personalize bool
	Lang        string
	Uni         string
	Faculty     string
	Course      int
	Follows     map[string]bool
	TopicAff    map[string]float64
	AuthorAff   map[string]float64
	Seen        map[string]seenInfo
	Served      map[string]bool
	Hidden      map[string]bool
	Muted       map[string]bool // author keys; see loadMuteKeys
	Impressions int
}

func (u *recUser) cold(w RecWeights) bool { return u.Impressions < w.ColdImpressions }

func (u *recUser) cohortKeys() (fac, course, uni string) {
	if u.Uni == "" {
		return "", "", ""
	}
	uni = "uni:" + u.Uni
	if u.Faculty != "" {
		fac = "fac:" + u.Uni + "/" + u.Faculty
	}
	if u.Course > 0 {
		course = "course:" + u.Uni + "/" + strconv.Itoa(u.Course)
	}
	return fac, course, uni
}

// academicTopics get the product's «academic help first» bonus.
var academicTopics = map[string]bool{"grants": true, "exams": true, "ubt": true, "materials": true}

func clamp(v, lo, hi float64) float64 { return math.Min(math.Max(v, lo), hi) }

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// almatyDay is the calendar day in Asia/Almaty (UTC+5) as a day number.
func almatyDay(t time.Time) int64 { return t.UTC().Add(5*time.Hour).Unix() / 86400 }

// daysLeft: Almaty days until the deadline (0 = today, negative = passed); ok is false without a deadline.
func daysLeft(deadline string, now time.Time) (int, bool) {
	d, err := time.Parse(time.DateOnly, deadline)
	if err != nil {
		return 0, false
	}
	return int(d.Unix()/86400 - almatyDay(now)), true
}

// deadlineWindow: an opportunity is worth most while there is time to apply and little time to forget.
func deadlineWindow(deadline string, now time.Time) float64 {
	d, ok := daysLeft(deadline, now)
	switch {
	case !ok || d < 0:
		return 0
	case d <= 1:
		return 0.5
	case d <= 14:
		return 1
	case d <= 45:
		return 0.5
	}
	return 0.2
}

// betaMean is the engaged rate of the post smoothed towards its topic's mean: a new post starts exactly at the mean.
func (p *recPost) betaMean(w RecWeights) float64 {
	mu := p.topicMean(w)
	return (mu*w.PriorK + float64(p.Engaged)) / (w.PriorK + float64(max(p.Viewers, p.Engaged)))
}

func (p *recPost) topicMean(w RecWeights) float64 {
	if p.TopicMean > 0 && p.TopicMean < 1 {
		return p.TopicMean
	}
	return w.DefaultRate
}

// quality = clip(ln(post rate / topic mean), −1, 1), less the share of viewers who hid it (×3, up to 1).
func (p *recPost) quality(w RecWeights) float64 {
	q := clamp(math.Log(p.betaMean(w)/p.topicMean(w)), -1, 1)
	if p.Viewers > 0 && p.Hides > 0 {
		q -= clamp(3*float64(p.Hides)/float64(p.Viewers), 0, 1)
	}
	return q
}

// cohortLift: how much better the post does in the student's faculty or course than overall (0…1), and which of
// the two it was. A cohort below MinCohort viewers is never used.
func cohortLift(w RecWeights, u *recUser, p *recPost) (lift float64, which string) {
	fac, course, _ := u.cohortKeys()
	mu, mean := p.topicMean(w), p.betaMean(w)
	for _, c := range [][2]string{{fac, "cohort_fac"}, {course, "cohort_course"}} {
		s, ok := p.Cohorts[c[0]]
		if c[0] == "" || !ok || s.Viewers < MinCohort {
			continue
		}
		rate := (mu*w.PriorK + float64(s.Engaged)) / (w.PriorK + float64(max(s.Viewers, s.Engaged)))
		if l := clamp(math.Log(rate/mean), 0, 1); l > lift {
			lift, which = l, c[1]
		}
	}
	return lift, which
}

func (p *recPost) facultyMatch(u *recUser) (match, byAudience bool) {
	if u.Faculty == "" {
		return false, false
	}
	if p.Kind == "channel" {
		if p.Audience.University != "" && p.Audience.University != u.Uni {
			return false, false
		}
		for _, f := range p.Audience.Faculties {
			if strings.EqualFold(strings.TrimSpace(f), u.Faculty) {
				return true, true
			}
		}
		return false, false
	}
	return u.Uni != "" && p.AuthorUni == u.Uni && p.AuthorFaculty == u.Faculty, false
}

func (p *recPost) courseMatch(u *recUser) bool {
	if u.Course <= 0 {
		return false
	}
	if p.Kind == "channel" {
		a := p.Audience
		if a.CourseMin <= 0 && a.CourseMax <= 0 {
			return false
		}
		if a.University != "" && a.University != u.Uni {
			return false
		}
		return u.Course >= a.CourseMin && (a.CourseMax <= 0 || u.Course <= a.CourseMax)
	}
	return u.Uni != "" && p.AuthorUni == u.Uni && p.AuthorCourse == u.Course
}

func langMismatch(post, user string) bool {
	return (post == "kk" || post == "ru") && (user == "kk" || user == "ru") && post != user
}

// Feature names of a score's contributions (also the keys tests and the explanation read).
const (
	fFollow     = "follow"
	fTopicAff   = "topic_aff"
	fAuthorAff  = "author_aff"
	fFaculty    = "faculty"
	fCourse     = "course"
	fUni        = "uni"
	fCohort     = "cohort"
	fQuality    = "quality"
	fDeadline   = "deadline"
	fAcademic   = "academic"
	fDiscussion = "discussion"
	fLang       = "lang"
	fSeenOnce   = "seen_once"
	fAge        = "age"
)

// scorePost is the log-linear score of the design: every feature's weighted contribution, summed. The map is what
// the explanation is chosen from.
func scorePost(w RecWeights, u *recUser, p *recPost, now time.Time) (float64, map[string]float64) {
	wq := w.Quality
	if u.cold(w) {
		wq = w.QualityCold
	}
	fac, _ := p.facultyMatch(u)
	lift, _ := cohortLift(w, u, p)
	seen := u.Seen[p.ID]
	gamma, tau := w.StudentGamma, w.StudentTauH
	if p.Kind == "channel" {
		gamma, tau = w.ChannelGamma, w.ChannelTauH
	}
	age := math.Max(now.Sub(p.Created).Hours(), 0)
	x := map[string]float64{
		fFollow:     w.Follow * b2f(u.Follows[p.Topic]),
		fTopicAff:   w.TopicAff * math.Tanh(u.TopicAff[p.Topic]/3),
		fAuthorAff:  w.AuthorAff * math.Tanh(u.AuthorAff[p.AuthorKey]/3),
		fFaculty:    w.Faculty * b2f(fac),
		fCourse:     w.Course * b2f(p.courseMatch(u)),
		fUni:        w.Uni * b2f(p.Kind == "student" && u.Uni != "" && p.AuthorUni == u.Uni),
		fCohort:     w.Cohort * lift,
		fQuality:    wq * p.quality(w),
		fDeadline:   w.Deadline * deadlineWindow(p.Deadline, now),
		fAcademic:   w.Academic * b2f(academicTopics[p.Topic]),
		fDiscussion: w.Discussion * math.Min(1, math.Log1p(float64(max(p.OtherComments, 0)))/math.Log(21)),
		fLang:       -w.LangMismatch * b2f(p.Kind == "student" && langMismatch(p.Lang, u.Lang)),
		fSeenOnce:   -w.SeenOnce * b2f(seen.Views == 1 && !seen.Acted),
		fAge:        -gamma * math.Log1p(age/tau),
	}
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s, x
}

// ---------- the explanation ----------

// Why is the one-line «Неге көрсетілді» of a recommended post. It is chosen from what actually moved the score and
// never names a person or a small group.
type Why struct {
	Code   string `json:"code"`
	TextKK string `json:"text_kk"`
	TextRU string `json:"text_ru"`
}

// The 11 explanation codes.
const (
	WhyFollowTopic    = "follow_topic"
	WhyAffinityTopic  = "affinity_topic"
	WhyAffinityAuthor = "affinity_author"
	WhyOppFaculty     = "opp_faculty"
	WhyOppDeadline    = "opp_deadline"
	WhyCohortFac      = "cohort_fac"
	WhyCohortCourse   = "cohort_course"
	WhyUniTrend       = "uni_trend"
	WhyPopular        = "popular"
	WhyExploreNew     = "explore_new"
	WhyExploreTopic   = "explore_topic"
)

// minAffinity: «you often …» is said only after a few real actions (about two likes, or a save).
const minAffinity = 2.0

func whyText(code string, p *recPost, now time.Time) *Why {
	y := &Why{Code: code}
	switch code {
	case WhyFollowTopic:
		y.TextKK, y.TextRU = "сен «"+p.TitleKK+"» тақырыбына жазылғансың", "вы подписаны на тему «"+p.TitleRU+"»"
	case WhyAffinityTopic:
		y.TextKK, y.TextRU = "сен «"+p.TitleKK+"» туралы жазбаларға жиі көңіл бөлесің", "вам часто интересны посты про «"+p.TitleRU+"»"
	case WhyAffinityAuthor:
		if p.Kind == "channel" {
			y.TextKK, y.TextRU = "саған бұл арнаның жазбалары жиі ұнайды", "вам часто интересны посты этого канала"
		} else {
			y.TextKK, y.TextRU = "саған бұл автордың жазбалары жиі ұнайды", "вам часто интересны посты этого автора"
		}
	case WhyOppFaculty:
		y.TextKK, y.TextRU = "сенің факультетіңе арналған мүмкіндік", "возможность для вашего факультета"
	case WhyOppDeadline:
		d, _ := daysLeft(p.Deadline, now)
		switch {
		case d <= 0:
			y.TextKK, y.TextRU = "өтінім мерзімі бүгін бітеді", "срок подачи заканчивается сегодня"
		case d == 1:
			y.TextKK, y.TextRU = "өтінім мерзімі ертең бітеді", "срок подачи заканчивается завтра"
		default:
			n := strconv.Itoa(d)
			y.TextKK, y.TextRU = "өтінім мерзімі "+n+" күннен кейін бітеді", "срок подачи заканчивается через "+n+" дн."
		}
	case WhyCohortFac:
		y.TextKK, y.TextRU = "сенің факультетіңде белсенді оқылып жатыр", "активно читают на вашем факультете"
	case WhyCohortCourse:
		y.TextKK, y.TextRU = "курстастарың арасында танымал", "популярно среди студентов вашего курса"
	case WhyUniTrend:
		y.TextKK, y.TextRU = "сенің университетіңнің студенттері арасында танымал", "популярно среди студентов вашего университета"
	case WhyPopular:
		y.TextKK, y.TextRU = "көп оқылып жатыр", "это много читают"
	case WhyExploreNew:
		y.TextKK, y.TextRU = "жаңа жазба — алғашқылардың бірі болып көр", "новый пост — посмотрите одним из первых"
	case WhyExploreTopic:
		y.TextKK = "сен үшін жаңа тақырып: «" + p.TitleKK + "». Ұнамаса — «Қызық емес» деп белгіле"
		y.TextRU = "новая для вас тема: «" + p.TitleRU + "». Не нравится — отметьте «Не интересно»"
	default:
		return nil
	}
	return y
}

// whyOf picks the explanation of a ranked post: the largest positive contribution that has a true sentence. nil
// when nothing personal or popular moved the post (it is simply recent): no line is shown then.
func whyOf(w RecWeights, u *recUser, p *recPost, x map[string]float64, now time.Time) *Why {
	best, code := 0.0, ""
	try := func(c string, v float64, ok bool) {
		if ok && v > best {
			best, code = v, c
		}
	}
	try(WhyFollowTopic, x[fFollow], true)
	try(WhyAffinityTopic, x[fTopicAff], u.TopicAff[p.Topic] >= minAffinity)
	try(WhyAffinityAuthor, x[fAuthorAff], u.AuthorAff[p.AuthorKey] >= minAffinity)
	_, byAudience := p.facultyMatch(u)
	try(WhyOppFaculty, x[fFaculty], byAudience)
	if d, ok := daysLeft(p.Deadline, now); ok && d >= 0 && d <= 45 {
		try(WhyOppDeadline, x[fDeadline], true)
	}
	if _, which := cohortLift(w, u, p); which != "" {
		fac, course, _ := u.cohortKeys()
		key := fac
		if which == WhyCohortCourse {
			key = course
		}
		// «actively read» needs a few people who actually engaged, not only viewers
		try(which, x[fCohort], p.Cohorts[key].Engaged >= 3)
	}
	if _, _, uni := u.cohortKeys(); uni != "" {
		s := p.Cohorts[uni]
		try(WhyUniTrend, x[fUni], s.Viewers >= MinCohort && s.Engaged >= 3)
	}
	try(WhyPopular, x[fQuality], p.Viewers >= MinCohort && p.Engaged >= 3)
	if code == "" {
		return nil
	}
	return whyText(code, p, now)
}
