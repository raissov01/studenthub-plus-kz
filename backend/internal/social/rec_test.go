package social

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"testing"
	"time"
)

var recNow = time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC) // 12:00 in Almaty

func ymdIn(days int) string {
	return recNow.Add(5*time.Hour + time.Duration(days)*24*time.Hour).Format(time.DateOnly)
}

func basePost() *recPost {
	return &recPost{ID: "p", Kind: "student", AuthorKey: "u:9", AuthorID: 9, Topic: "general", TitleKK: "Жалпы", TitleRU: "Общее",
		Created: recNow.Add(-2 * time.Hour), Lang: "kk", AuthorUni: "other"}
}

func baseUser() *recUser {
	return &recUser{ID: 1, Personalize: true, Lang: "kk", Uni: "katu", Faculty: "agro", Course: 2, Follows: map[string]bool{},
		TopicAff: map[string]float64{}, AuthorAff: map[string]float64{}, Seen: map[string]seenInfo{}, Served: map[string]bool{},
		Hidden: map[string]bool{}, Muted: map[string]bool{}, Impressions: 100}
}

func TestScoreEachFeatureMovesTheRightWay(t *testing.T) {
	w := DefaultRecWeights()
	base, _ := scorePost(w, baseUser(), basePost(), recNow)
	cases := []struct {
		name    string
		feature string
		up      bool
		change  func(u *recUser, p *recPost)
	}{
		{"followed topic", fFollow, true, func(u *recUser, p *recPost) { u.Follows["general"] = true }},
		{"topic affinity", fTopicAff, true, func(u *recUser, p *recPost) { u.TopicAff["general"] = 4 }},
		{"negative topic affinity", fTopicAff, false, func(u *recUser, p *recPost) { u.TopicAff["general"] = -4 }},
		{"author affinity", fAuthorAff, true, func(u *recUser, p *recPost) { u.AuthorAff["u:9"] = 3 }},
		{"negative author affinity", fAuthorAff, false, func(u *recUser, p *recPost) { u.AuthorAff["u:9"] = -3 }},
		{"same faculty author", fFaculty, true, func(u *recUser, p *recPost) { p.AuthorUni, p.AuthorFaculty = "katu", "agro" }},
		{"audience faculty", fFaculty, true, func(u *recUser, p *recPost) {
			p.Kind, p.AuthorKey, p.AuthorID, p.Audience = "channel", "ch:1", 0, audience{Faculties: []string{"vet", "agro"}}
		}},
		{"same course author", fCourse, true, func(u *recUser, p *recPost) { p.AuthorUni, p.AuthorCourse = "katu", 2 }},
		{"same university", fUni, true, func(u *recUser, p *recPost) { p.AuthorUni = "katu" }},
		{"cohort engages more", fCohort, true, func(u *recUser, p *recPost) {
			p.Viewers, p.Engaged = 40, 4
			p.Cohorts = map[string]cohortStat{"fac:katu/agro": {Viewers: 10, Engaged: 9}}
		}},
		{"high engaged rate", fQuality, true, func(u *recUser, p *recPost) { p.Viewers, p.Engaged = 30, 15 }},
		{"low engaged rate", fQuality, false, func(u *recUser, p *recPost) { p.Viewers, p.Engaged = 200, 1 }},
		{"hidden by many", fQuality, false, func(u *recUser, p *recPost) { p.Viewers, p.Engaged, p.Hides = 20, 3, 5 }},
		{"deadline in a week", fDeadline, true, func(u *recUser, p *recPost) { p.Deadline = ymdIn(7) }},
		{"academic topic", fAcademic, true, func(u *recUser, p *recPost) { p.Topic = "grants" }},
		{"discussion", fDiscussion, true, func(u *recUser, p *recPost) { p.OtherComments = 8 }},
		{"other language", fLang, false, func(u *recUser, p *recPost) { p.Lang = "ru" }},
		{"seen once", fSeenOnce, false, func(u *recUser, p *recPost) { u.Seen["p"] = seenInfo{Views: 1, Last: recNow.Add(-72 * time.Hour)} }},
		{"older", fAge, false, func(u *recUser, p *recPost) { p.Created = recNow.Add(-48 * time.Hour) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u, p := baseUser(), basePost()
			c.change(u, p)
			// the same post without the change: a case may turn the post into a channel post, whose decay differs
			q := *p
			u0 := baseUser()
			q.Cohorts, q.Deadline, q.OtherComments, q.Audience, q.Hides = nil, "", 0, audience{}, 0
			if c.feature == fQuality {
				q.Viewers, q.Engaged = 0, 0
			}
			if c.feature == fFaculty || c.feature == fCourse || c.feature == fUni {
				q.AuthorUni, q.AuthorFaculty, q.AuthorCourse = "other", "", 0
			}
			if c.feature == fAcademic {
				q.Topic = "general"
			}
			if c.feature == fLang {
				q.Lang = "kk"
			}
			if c.feature == fAge {
				q.Created = basePost().Created
			}
			ref, _ := scorePost(w, u0, &q, recNow)
			got, x := scorePost(w, u, p, recNow)
			if c.up && !(got > ref && x[c.feature] > 0) {
				t.Fatalf("score %.3f, want above %.3f; %s = %.3f", got, ref, c.feature, x[c.feature])
			}
			if !c.up && !(got < ref) {
				t.Fatalf("score %.3f, want below %.3f; %s = %.3f", got, ref, c.feature, x[c.feature])
			}
		})
	}
	// the contributions add up to the score, and a new post is neutral in quality
	s, x := scorePost(w, baseUser(), basePost(), recNow)
	sum := 0.0
	for _, v := range x {
		sum += v
	}
	if math.Abs(sum-s) > 1e-9 || s != base || x[fQuality] != 0 {
		t.Fatalf("sum %.6f score %.6f quality %.3f", sum, s, x[fQuality])
	}
	// a cohort below MinCohort viewers never counts, whatever its rate
	p := basePost()
	p.Viewers, p.Engaged, p.Cohorts = 40, 4, map[string]cohortStat{"fac:katu/agro": {Viewers: MinCohort - 1, Engaged: MinCohort - 1}}
	if _, x := scorePost(w, baseUser(), p, recNow); x[fCohort] != 0 {
		t.Fatalf("a cohort of %d moved the score: %.3f", MinCohort-1, x[fCohort])
	}
	// channel posts age slower than student posts
	st, ch := basePost(), basePost()
	st.Created, ch.Created, ch.Kind = recNow.Add(-48*time.Hour), recNow.Add(-48*time.Hour), "channel"
	_, xs := scorePost(w, baseUser(), st, recNow)
	_, xc := scorePost(w, baseUser(), ch, recNow)
	if !(xc[fAge] > xs[fAge]) || math.Abs(xs[fAge]+math.Log1p(8)) > 1e-9 || math.Abs(xc[fAge]+0.5*math.Log1p(2)) > 1e-9 {
		t.Fatalf("decay student %.3f channel %.3f", xs[fAge], xc[fAge])
	}
	// a student we know nothing about leans on quality more
	cold := baseUser()
	cold.Impressions = 0
	good := basePost()
	good.Viewers, good.Engaged = 30, 15
	_, xw := scorePost(w, baseUser(), good, recNow)
	_, xcold := scorePost(w, cold, good, recNow)
	if !(xcold[fQuality] > xw[fQuality]) {
		t.Fatalf("cold quality %.3f warm %.3f", xcold[fQuality], xw[fQuality])
	}
}

func TestDeadlineWindowAndBetaMean(t *testing.T) {
	for days, want := range map[int]float64{-1: 0, 0: 0.5, 1: 0.5, 2: 1, 14: 1, 15: 0.5, 45: 0.5, 46: 0.2} {
		if got := deadlineWindow(ymdIn(days), recNow); got != want {
			t.Errorf("%d days left: %.1f, want %.1f", days, got, want)
		}
	}
	if deadlineWindow("", recNow) != 0 || deadlineWindow("soon", recNow) != 0 {
		t.Error("no deadline must be 0")
	}
	// the design's example: mean 0.2, 30 viewers, 15 engaged → (4 + 15) / 50 = 0.38, Q = ln(1.9) = 0.64
	w := DefaultRecWeights()
	p := &recPost{Viewers: 30, Engaged: 15, TopicMean: 0.2}
	if m := p.betaMean(w); math.Abs(m-0.38) > 1e-9 || math.Abs(p.quality(w)-math.Log(1.9)) > 1e-9 {
		t.Fatalf("mean %.3f quality %.3f", m, p.quality(w))
	}
	if q := (&recPost{TopicMean: 0.2}).quality(w); q != 0 {
		t.Fatalf("a new post must be neutral: %.3f", q)
	}
}

func TestFilters(t *testing.T) {
	w := DefaultRecWeights()
	u := baseUser()
	u.Hidden["hid"], u.Muted["u:66"] = true, true
	mk := func(f func(p *recPost)) *recPost { p := basePost(); f(p); return p }
	for want, p := range map[string]*recPost{
		"":          basePost(),
		"own":       mk(func(p *recPost) { p.AuthorID = 1 }),
		"hidden":    mk(func(p *recPost) { p.ID = "hid" }),
		"muted":     mk(func(p *recPost) { p.AuthorKey = "u:66" }),
		"duplicate": mk(func(p *recPost) { p.DupOf = "x" }),
		"expired":   mk(func(p *recPost) { p.Kind, p.Deadline = "channel", ymdIn(-1) }),
		"old":       mk(func(p *recPost) { p.Created = recNow.Add(-31 * 24 * time.Hour) }),
	} {
		if got := dropReason(w, u, p, recNow); got != want {
			t.Errorf("drop reason %q, want %q", got, want)
		}
	}
	// a channel post without a deadline ages out after 21 days; with a deadline ahead it lives on
	ch := mk(func(p *recPost) { p.Kind, p.Created = "channel", recNow.Add(-22*24*time.Hour) })
	if dropReason(w, u, ch, recNow) != "old" {
		t.Error("an old channel post without a deadline must go")
	}
	ch.Deadline = ymdIn(0)
	if dropReason(w, u, ch, recNow) != "" {
		t.Error("an opportunity whose deadline is today must stay")
	}

	// seen: acted on, shown twice or shown within 48 hours → stale; shown once long ago → a second chance
	u.Seen = map[string]seenInfo{
		"acted":  {Views: 1, Acted: true, Last: recNow.Add(-100 * time.Hour)},
		"twice":  {Views: 2, Last: recNow.Add(-100 * time.Hour)},
		"recent": {Views: 1, Last: recNow.Add(-time.Hour)},
		"once":   {Views: 1, Last: recNow.Add(-49 * time.Hour)},
	}
	u.Served["served"] = true
	for id, want := range map[string]bool{"acted": true, "twice": true, "recent": true, "once": false, "served": true, "new": false} {
		if got := isStale(u, mk(func(p *recPost) { p.ID = id }), recNow); got != want {
			t.Errorf("stale(%s) = %v, want %v", id, got, want)
		}
	}
	// stale posts are not in the ranked part: they follow the fresh ones, without an explanation
	pool := []*recPost{}
	for _, id := range []string{"acted", "twice", "recent", "once", "served", "new", "hid"} {
		pool = append(pool, mk(func(p *recPost) { p.ID, p.AuthorKey = id, "u:"+id }))
	}
	w.ExploreSlots = 0
	out := rankForYou(w, u, pool, recNow, rand.New(rand.NewSource(1)), 20)
	var order []string
	for _, r := range out {
		order = append(order, r.P.ID+":"+r.Source)
	}
	if len(out) != 6 || out[0].P.ID != "new" || out[1].P.ID != "once" || out[2].Source != srcBackfill || out[5].Source != srcBackfill || out[0].Source == srcBackfill {
		t.Fatalf("order %v", order)
	}
}

// pool of n posts by the given author and topic generators, newest first
func recPool(n int, author func(i int) string, topic func(i int) string) []*recPost {
	out := make([]*recPost, n)
	for i := range out {
		out[i] = &recPost{ID: fmt.Sprintf("p%03d", i), Kind: "student", AuthorKey: author(i), AuthorID: 1000 + int64(i), Topic: topic(i),
			TitleKK: topic(i), TitleRU: topic(i), Created: recNow.Add(-time.Duration(i) * time.Minute), Lang: "kk", Viewers: 100, Engaged: 15}
	}
	return out
}

func TestDiversityCaps(t *testing.T) {
	w := DefaultRecWeights()
	w.ExploreSlots, w.ExploreSlotsCold = 0, 0
	u := baseUser()
	topics := []string{"grants", "events", "qa", "general", "exams"}
	// the 30 newest (best) posts are all by one author and all lifehacks; 90 more by 30 authors over 5 topics
	pool := recPool(120, func(i int) string {
		if i < 30 {
			return "u:1"
		}
		return fmt.Sprintf("u:%d", 2+i%30)
	}, func(i int) string {
		if i < 30 {
			return "lifehacks"
		}
		return topics[i%len(topics)]
	})
	const page = 20
	out := rankForYou(w, u, pool, recNow, rand.New(rand.NewSource(7)), page)
	if len(out) != 120 {
		t.Fatalf("ranked %d of 120", len(out))
	}
	seen := map[string]bool{}
	for _, r := range out {
		if seen[r.P.ID] {
			t.Fatalf("post %s twice", r.P.ID)
		}
		seen[r.P.ID] = true
	}
	// while other posts remain (the first 4 pages), every limit holds
	for pg := 0; pg < 4; pg++ {
		authors, tp := map[string]int{}, map[string]int{}
		for i := pg * page; i < (pg+1)*page; i++ {
			authors[out[i].P.AuthorKey]++
			tp[out[i].P.Topic]++
			if i > 0 && out[i].P.AuthorKey == out[i-1].P.AuthorKey {
				t.Fatalf("page %d: author %s twice in a row at %d", pg, out[i].P.AuthorKey, i)
			}
		}
		for a, n := range authors {
			if n > 2 {
				t.Fatalf("page %d: author %s has %d posts", pg, a, n)
			}
		}
		for topic, n := range tp {
			limit := 7 // 35% of 20
			if topic == "lifehacks" {
				limit = 5 // 25% of 20
			}
			if n > limit {
				t.Fatalf("page %d: topic %s has %d posts (limit %d)", pg, topic, n, limit)
			}
		}
	}
	// the prolific author's newest posts are on the first page: twice, not more
	first := 0
	for _, r := range out[:page] {
		if r.P.AuthorKey == "u:1" {
			first++
		}
	}
	if first < 1 || first > 2 {
		t.Fatalf("the prolific author has %d posts on the first page", first)
	}
	// once only that author is left the pages still fill (limits relax instead of ending the feed)
	if out[119].P.AuthorKey != "u:1" {
		t.Fatalf("tail is %s", out[119].P.AuthorKey)
	}
}

func TestExplorationIsDeterministicAndLogged(t *testing.T) {
	w := DefaultRecWeights()
	u := baseUser()
	u.Follows = map[string]bool{"grants": true, "qa": true}
	u.TopicAff = map[string]float64{"events": 3}
	topics := []string{"grants", "qa", "events", "materials"}
	pool := recPool(80, func(i int) string { return fmt.Sprintf("u:%d", i) }, func(i int) string { return topics[i%4] })
	// p070…p079 are brand new and nobody saw them: they must get the exploration slots first
	for i := 70; i < 80; i++ {
		pool[i].Viewers, pool[i].Engaged = 0, 0
	}
	for i := 0; i < 70; i++ {
		pool[i].Created = recNow.Add(-time.Duration(30+i) * time.Hour)
	}
	run := func(seed int64) []rankedPost {
		return rankForYou(w, u, pool, recNow, rand.New(rand.NewSource(seed)), 20)
	}
	a, b, c := run(42), run(42), run(43)
	key := func(l []rankedPost) (ids []string, slots []int) {
		for i, r := range l {
			ids = append(ids, r.P.ID)
			if r.Explore {
				slots = append(slots, i)
			}
		}
		return
	}
	ia, sa := key(a)
	ib, sb := key(b)
	ic, _ := key(c)
	if !reflect.DeepEqual(ia, ib) || !reflect.DeepEqual(sa, sb) {
		t.Fatal("the same seed gave another ranking")
	}
	if reflect.DeepEqual(ia, ic) {
		t.Fatal("another seed gave the same ranking")
	}
	// two slots in each block of ten, at offsets 2…8, with a propensity in (0, 1] and an explore explanation
	perBlock := map[int]int{}
	newFirst := 0
	for _, i := range sa {
		r := a[i]
		perBlock[i/10]++
		if i%10 < 2 || i%10 > 8 {
			t.Fatalf("explore slot at offset %d", i%10)
		}
		if !(r.Propensity > 0 && r.Propensity <= 1) || r.Source != srcExplore || r.Why == nil {
			t.Fatalf("slot %d: propensity %.3f source %s why %v", i, r.Propensity, r.Source, r.Why)
		}
		switch r.Why.Code {
		case WhyExploreNew:
			newFirst++
			if r.P.Viewers != 0 {
				t.Fatalf("explore_new for a post with %d viewers", r.P.Viewers)
			}
		case WhyExploreTopic:
			if r.P.Topic != "materials" {
				t.Fatalf("explore_topic for %s (followed or known)", r.P.Topic)
			}
		default:
			t.Fatalf("explore slot with why %s", r.Why.Code)
		}
	}
	for blk := 0; blk < 5; blk++ {
		if perBlock[blk] != 2 {
			t.Fatalf("block %d has %d explore slots: %v", blk, perBlock[blk], sa)
		}
	}
	// the first slots went to the new posts (their guaranteed first impressions)
	if a[sa[0]].Why.Code != WhyExploreNew || a[sa[1]].Why.Code != WhyExploreNew || newFirst < 2 {
		t.Fatalf("first explore slots: %s %s", a[sa[0]].Why.Code, a[sa[1]].Why.Code)
	}
	// ranked positions are logged with propensity 1
	for i, r := range a {
		if !r.Explore && r.Propensity != 1 {
			t.Fatalf("position %d: propensity %.3f", i, r.Propensity)
		}
	}
	// a student we know nothing about gets three slots of ten
	cold := baseUser()
	cold.Impressions = 0
	n := 0
	for i, r := range rankForYou(w, cold, pool, recNow, rand.New(rand.NewSource(42)), 20) {
		if i < 10 && r.Explore {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("cold start: %d explore slots in the first ten", n)
	}
}

func TestBetaSampleMean(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for _, ab := range [][2]float64{{4, 16}, {0.5, 0.5}, {30, 5}} {
		sum := 0.0
		for i := 0; i < 20000; i++ {
			v := betaSample(rng, ab[0], ab[1])
			if v < 0 || v > 1 {
				t.Fatalf("beta sample %f", v)
			}
			sum += v
		}
		if mean, want := sum/20000, ab[0]/(ab[0]+ab[1]); math.Abs(mean-want) > 0.01 {
			t.Fatalf("Beta(%v, %v): mean %.3f, want %.3f", ab[0], ab[1], mean, want)
		}
	}
}

func TestWhyIsTrueAndNeverNamesASmallGroup(t *testing.T) {
	w := DefaultRecWeights()
	why := func(u *recUser, p *recPost) string {
		_, x := scorePost(w, u, p, recNow)
		if y := whyOf(w, u, p, x, recNow); y != nil {
			if y.TextKK == "" || y.TextRU == "" {
				t.Fatalf("%s without text", y.Code)
			}
			return y.Code
		}
		return ""
	}
	if c := why(baseUser(), basePost()); c != "" {
		t.Fatalf("a plain recent post got %q", c)
	}
	u := baseUser()
	u.Follows["general"] = true
	if c := why(u, basePost()); c != WhyFollowTopic {
		t.Fatalf("%q", c)
	}
	// «you often…» only after real actions
	u = baseUser()
	u.TopicAff["general"] = 0.5
	if c := why(u, basePost()); c != "" {
		t.Fatalf("weak affinity explained as %q", c)
	}
	u.TopicAff["general"] = 5
	if c := why(u, basePost()); c != WhyAffinityTopic {
		t.Fatalf("%q", c)
	}
	u = baseUser()
	u.AuthorAff["u:9"] = 5
	if c := why(u, basePost()); c != WhyAffinityAuthor {
		t.Fatalf("%q", c)
	}
	// an opportunity: by its audience, or by its deadline with the days left
	p := basePost()
	p.Kind, p.AuthorKey, p.AuthorID, p.Deadline = "channel", "ch:1", 0, ymdIn(6)
	y := whyOf(w, baseUser(), p, map[string]float64{fDeadline: 0.7}, recNow)
	if y == nil || y.Code != WhyOppDeadline || y.TextKK != "өтінім мерзімі 6 күннен кейін бітеді" || y.TextRU != "срок подачи заканчивается через 6 дн." {
		t.Fatalf("%+v", y)
	}
	p.Audience = audience{Faculties: []string{"agro"}}
	if c := why(baseUser(), p); c != WhyOppFaculty {
		t.Fatalf("%q", c)
	}
	// a classmate of the faculty wrote it: that moves the score but is not «an opportunity for your faculty»
	p = basePost()
	p.AuthorUni, p.AuthorFaculty = "katu", "agro"
	if c := why(baseUser(), p); c != "" {
		t.Fatalf("%q", c)
	}
	// cohorts: named only with at least MinCohort viewers and a few who engaged
	p = basePost()
	p.Viewers, p.Engaged = 60, 6
	p.Cohorts = map[string]cohortStat{"course:katu/2": {Viewers: 8, Engaged: 7}}
	if c := why(baseUser(), p); c != WhyCohortCourse {
		t.Fatalf("%q", c)
	}
	p.Cohorts = map[string]cohortStat{"fac:katu/agro": {Viewers: 4, Engaged: 4}, "grp:x": {Viewers: 30, Engaged: 30}}
	if c := why(baseUser(), p); c != "" {
		t.Fatalf("a cohort of four was named: %q", c)
	}
	p = basePost()
	p.AuthorUni, p.Viewers, p.Engaged = "katu", 60, 6
	p.Cohorts = map[string]cohortStat{"uni:katu": {Viewers: 12, Engaged: 5}}
	if c := why(baseUser(), p); c != WhyUniTrend {
		t.Fatalf("%q", c)
	}
	p = basePost()
	p.Viewers, p.Engaged = 30, 15
	if c := why(baseUser(), p); c != WhyPopular {
		t.Fatalf("%q", c)
	}
	// every code has both texts
	for _, code := range []string{WhyFollowTopic, WhyAffinityTopic, WhyAffinityAuthor, WhyOppFaculty, WhyOppDeadline, WhyCohortFac,
		WhyCohortCourse, WhyUniTrend, WhyPopular, WhyExploreNew, WhyExploreTopic} {
		if y := whyText(code, basePost(), recNow); y == nil || y.TextKK == "" || y.TextRU == "" {
			t.Errorf("code %s has no text", code)
		}
	}
}

func TestWeightsOverride(t *testing.T) {
	t.Setenv("SOCIAL_REC_WEIGHTS", `{"deadline": 0.9, "explore_slots": 1, "topic_share": 7}`)
	w, d := Weights(), DefaultRecWeights()
	if w.Deadline != 0.9 || w.ExploreSlots != 1 || w.Follow != d.Follow || w.TopicShare != d.TopicShare {
		t.Fatalf("%+v", w)
	}
	t.Setenv("SOCIAL_REC_WEIGHTS", `not json`)
	if Weights() != d {
		t.Fatal("a broken override must fall back to the defaults")
	}
	t.Setenv("SOCIAL_REC_WEIGHTS", "")
	if Weights() != d {
		t.Fatal("defaults")
	}
}
