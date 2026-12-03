package social

// «Сен үшін», the ordering: filters → score → exploration slots (Thompson sampling) → diversity re-rank. Pure: the
// same state, time and random source always give the same list.

import (
	"math"
	"math/rand"
	"sort"
	"time"
)

// Candidate sources, logged with every impression (for the offline replay of a later policy).
const (
	srcFollow   = "follow_topic"
	srcCohort   = "cohort"
	srcUni      = "uni_trend"
	srcOpp      = "opp_match"
	srcGlobal   = "global"
	srcExplore  = "explore"
	srcBackfill = "backfill"
)

// rankedPost is one position of a feed session.
type rankedPost struct {
	P          *recPost
	Score      float64
	Contrib    map[string]float64
	Source     string
	Why        *Why
	Propensity float64 // probability the exploration slot picked this post (1 for a ranked position)
	Explore    bool
}

// ---------- filters ----------

// isMuted: the student muted the author or the channel.
// TODO(social-mutes): the mute table is built on another branch; fill recUser.Muted in loadMutes (rec_http.go)
// and this filter works as is.
func isMuted(u *recUser, p *recPost) bool { return u.Muted[p.AuthorKey] }

// isDuplicate: the post repeats another one (social_posts.dup_of, built on another branch; see recDupColumn).
func isDuplicate(p *recPost) bool { return p.DupOf != "" }

// dropReason says why a post can never be recommended to this student now ("" = it can).
func dropReason(w RecWeights, u *recUser, p *recPost, now time.Time) string {
	switch {
	case p.AuthorID != 0 && p.AuthorID == u.ID:
		return "own"
	case u.Hidden[p.ID]:
		return "hidden"
	case isMuted(u, p):
		return "muted"
	case isDuplicate(p):
		return "duplicate"
	}
	if d, ok := daysLeft(p.Deadline, now); ok {
		if d < 0 {
			return "expired"
		}
		return "" // an opportunity lives until its deadline
	}
	age := now.Sub(p.Created)
	if p.Kind == "student" && age > time.Duration(w.StudentMaxAgeDays)*24*time.Hour {
		return "old"
	}
	if p.Kind == "channel" && age > time.Duration(w.ChannelMaxAgeDays)*24*time.Hour {
		return "old"
	}
	return ""
}

// isStale: the student has already dealt with the post, so it leaves the ranked part of the feed. Seen and acted on
// (opened, reacted, saved, commented); shown twice; shown once less than 48 hours ago; or sent on a page of an
// earlier session. Stale posts are not lost: they follow the fresh ones, so the feed never ends early.
func isStale(u *recUser, p *recPost, now time.Time) bool {
	if u.Served[p.ID] {
		return true
	}
	s, ok := u.Seen[p.ID]
	if !ok {
		return false
	}
	return s.Acted || s.Views >= 2 || now.Sub(s.Last) < 48*time.Hour
}

// ---------- exploration ----------

// gammaSample draws Gamma(shape, 1) (Marsaglia and Tsang).
func gammaSample(rng *rand.Rand, shape float64) float64 {
	if shape < 1 {
		return gammaSample(rng, shape+1) * math.Pow(1-rng.Float64(), 1/shape)
	}
	d := shape - 1.0/3
	c := 1 / math.Sqrt(9*d)
	for {
		x := rng.NormFloat64()
		v := 1 + c*x
		if v <= 0 {
			continue
		}
		v = v * v * v
		u := 1 - rng.Float64()
		if math.Log(u) < 0.5*x*x+d-d*v+d*math.Log(v) {
			return d * v
		}
	}
}

func betaSample(rng *rand.Rand, a, b float64) float64 {
	x, y := gammaSample(rng, math.Max(a, 1e-3)), gammaSample(rng, math.Max(b, 1e-3))
	if x+y == 0 {
		return 0.5
	}
	return x / (x + y)
}

// exploreKind: why a post may take an exploration slot ("" = it may not). A new post (young, few viewers) gets its
// first impressions here; otherwise a post of a topic the student neither follows nor has any history with.
func exploreKind(w RecWeights, u *recUser, p *recPost, now time.Time) string {
	if now.Sub(p.Created).Hours() < w.NewPostHours && p.Viewers < w.NewPostViews {
		return WhyExploreNew
	}
	if !u.Follows[p.Topic] && math.Abs(u.TopicAff[p.Topic]) < 0.25 {
		return WhyExploreTopic
	}
	return ""
}

const (
	explorePool    = 50  // the best candidates by relevance that compete for one slot
	exploreSamples = 100 // Monte Carlo draws behind the logged propensity
)

// thompson picks one of cands for an exploration slot: θ ~ Beta(prior + engaged, prior + not engaged) times the
// relevance without the popularity term (exploring is exactly about not trusting popularity yet). The first draw
// decides; the share of all draws the winner took is its propensity.
func thompson(w RecWeights, rng *rand.Rand, cands []*rankedPost) (*rankedPost, float64) {
	if len(cands) == 0 {
		return nil, 0
	}
	wins := make([]int, len(cands))
	first := -1
	for s := 0; s < exploreSamples; s++ {
		best, at := math.Inf(-1), 0
		for i, c := range cands {
			mu := c.P.topicMean(w)
			a := mu*w.PriorK + float64(c.P.Engaged)
			b := (1-mu)*w.PriorK + float64(max(c.P.Viewers-c.P.Engaged, 0))
			v := math.Log(math.Max(betaSample(rng, a, b), 1e-9)) + c.Score - c.Contrib[fQuality]
			if v > best {
				best, at = v, i
			}
		}
		wins[at]++
		if first < 0 {
			first = at
		}
	}
	return cands[first], float64(wins[first]) / exploreSamples
}

// ---------- ranking ----------

func sourceOf(u *recUser, c *rankedPost, now time.Time) string {
	switch {
	case c.Contrib[fFollow] > 0:
		return srcFollow
	case c.Contrib[fCohort] > 0:
		return srcCohort
	case c.Contrib[fUni] > 0:
		return srcUni
	}
	if d, ok := daysLeft(c.P.Deadline, now); ok && c.P.Kind == "channel" && d >= 0 && d <= 45 {
		return srcOpp
	}
	return srcGlobal
}

// pageCaps counts what one page already holds, for the diversity limits.
type pageCaps struct {
	authors, topics map[string]int
	last            string // author of the previous position (across pages too)
}

func (c *pageCaps) reset() { c.authors, c.topics = map[string]int{}, map[string]int{} }

func (c *pageCaps) take(p *recPost) {
	c.authors[p.AuthorKey]++
	c.topics[p.Topic]++
	c.last = p.AuthorKey
}

// fits: level 0 = every limit; 1 = without the topic shares; 2 = without the per-author count; 3 = anything (a
// feed that only has one author left still fills its pages).
func (c *pageCaps) fits(w RecWeights, p *recPost, pageSize, level int) bool {
	if level >= 3 {
		return true
	}
	if p.AuthorKey == c.last {
		return false
	}
	if level >= 2 {
		return true
	}
	if c.authors[p.AuthorKey] >= w.MaxPerAuthor {
		return false
	}
	if level >= 1 {
		return true
	}
	share := w.TopicShare
	if p.Topic == capTopic {
		share = math.Min(share, w.LifehackShare)
	}
	return c.topics[p.Topic] < max(int(share*float64(pageSize)), 1)
}

// exploreOffsets: which positions of a block of ten are exploration slots: n of the offsets 2…8 (never the top two
// and never the last, so a page starts with what the student most likely wants).
func exploreOffsets(rng *rand.Rand, n int) map[int]bool {
	out := map[int]bool{}
	for _, i := range rng.Perm(7)[:min(max(n, 0), 7)] {
		out[i+2] = true
	}
	return out
}

// rankForYou orders the pool for one student: up to SnapshotSize positions. Posts the student has not dealt with
// come first — scored, with exploration slots and the diversity limits of a page (pageSize positions); then the
// stale ones (srcBackfill, no explanation) under the same limits.
func rankForYou(w RecWeights, u *recUser, pool []*recPost, now time.Time, rng *rand.Rand, pageSize int) []rankedPost {
	pageSize = max(pageSize, 1)
	var fresh, stale []*rankedPost
	for _, p := range pool {
		if dropReason(w, u, p, now) != "" {
			continue
		}
		s, x := scorePost(w, u, p, now)
		c := &rankedPost{P: p, Score: s, Contrib: x, Propensity: 1}
		if isStale(u, p, now) {
			c.Source = srcBackfill
			stale = append(stale, c)
		} else {
			fresh = append(fresh, c)
		}
	}
	byScore := func(l []*rankedPost) {
		sort.SliceStable(l, func(i, j int) bool {
			if l[i].Score != l[j].Score {
				return l[i].Score > l[j].Score
			}
			return l[i].P.ID > l[j].P.ID
		})
	}
	// the pool comes from a map-free query, but its order is not part of the contract: fix it before sorting
	sort.Slice(fresh, func(i, j int) bool { return fresh[i].P.ID < fresh[j].P.ID })
	sort.Slice(stale, func(i, j int) bool { return stale[i].P.ID < stale[j].P.ID })
	byScore(fresh)
	byScore(stale)

	slots := w.ExploreSlots
	if u.cold(w) {
		slots = w.ExploreSlotsCold
	}
	used := map[string]bool{}
	caps := &pageCaps{}
	caps.reset()
	out := make([]rankedPost, 0, min(w.SnapshotSize, len(fresh)+len(stale)))

	// best of list under the limits, relaxing them only when nothing fits
	pick := func(list []*rankedPost) *rankedPost {
		for level := 0; level <= 3; level++ {
			var best *rankedPost
			bestAdj := math.Inf(-1)
			for _, c := range list {
				if used[c.P.ID] || !caps.fits(w, c.P, pageSize, level) {
					continue
				}
				adj := c.Score - w.AuthorRepeat*float64(caps.authors[c.P.AuthorKey])
				if adj > bestAdj {
					best, bestAdj = c, adj
				}
				// the list is by score and the penalty is never positive: nothing later can beat an unpenalised post
				if caps.authors[c.P.AuthorKey] == 0 {
					break
				}
			}
			if best != nil {
				return best
			}
		}
		return nil
	}
	explore := func() *rankedPost {
		var fresher, topical []*rankedPost
		for _, c := range fresh {
			if used[c.P.ID] || !caps.fits(w, c.P, pageSize, 0) {
				continue
			}
			switch exploreKind(w, u, c.P, now) {
			case WhyExploreNew:
				if len(fresher) < explorePool {
					fresher = append(fresher, c)
				}
			case WhyExploreTopic:
				if len(topical) < explorePool {
					topical = append(topical, c)
				}
			}
		}
		// new posts first: their guaranteed first impressions
		cands, code := fresher, WhyExploreNew
		if len(cands) == 0 {
			cands, code = topical, WhyExploreTopic
		}
		c, prob := thompson(w, rng, cands)
		if c == nil {
			return nil
		}
		c.Explore, c.Source, c.Propensity, c.Why = true, srcExplore, prob, whyText(code, c.P, now)
		return c
	}

	var offsets map[int]bool
	for i := 0; len(out) < w.SnapshotSize; i++ {
		if i%pageSize == 0 {
			caps.reset()
		}
		if i%10 == 0 {
			offsets = exploreOffsets(rng, slots)
		}
		var c *rankedPost
		if offsets[i%10] {
			c = explore()
		}
		if c == nil {
			if c = pick(fresh); c != nil {
				c.Source, c.Why = sourceOf(u, c, now), whyOf(w, u, c.P, c.Contrib, now)
			}
		}
		if c == nil {
			c = pick(stale)
		}
		if c == nil {
			break
		}
		used[c.P.ID] = true
		caps.take(c.P)
		out = append(out, *c)
	}
	return out
}
