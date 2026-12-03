package social

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/feeds"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/moderation"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func mirror(t *testing.T) MirrorReport {
	t.Helper()
	var rep MirrorReport
	if err := db.Tx(ctx(), func(tx pgx.Tx) error {
		var err error
		rep, err = MirrorFeed(ctx(), tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return rep
}

// feedItem stores one item of the opportunity pipeline and returns its id.
func feedItem(t *testing.T, source, status string, r feeds.Result) int64 {
	t.Helper()
	data, _ := json.Marshal(r)
	n := seq.Add(1)
	return scalar[int64](t, `with p as (insert into feed_posts (source_id, external_id, url, text) values ($1, $2, $3, 'raw') returning id)
		insert into feed_items (post_id, source_id, status, category, data, title_norm, published_at)
		select p.id, $1, $4, $5, $6::jsonb, 'norm', now() - interval '2 hours' from p returning id`,
		source, n, r.SourceURL, status, r.Category, string(data))
}

func TestTopicMapping(t *testing.T) {
	for cat, topic := range map[string]string{
		"grant": "grants", "scholarship": "grants", "mobility": "grants", "exchange": "grants", "research": "grants",
		"internship": "internships", "job": "internships",
		"hackathon": "events", "competition": "events", "olympiad": "events", "conference": "events", "summit": "events",
		"event": "events", "volunteer": "events", "camp": "events", "summer": "events",
		"course": "materials", "other": "general", "startup": "general", "": "general", "Grant ": "grants",
	} {
		if got := TopicOf(cat); got != topic {
			t.Errorf("%q → %s, want %s", cat, got, topic)
		}
	}
}

// every pipeline category maps to a topic that the migration seeded
func TestEveryCategoryHasATopic(t *testing.T) {
	testdb.Need(t)
	for _, cat := range feeds.Categories {
		if n := scalar[int](t, `select count(*) from social_topics where slug = $1`, TopicOf(cat)); n != 1 {
			t.Errorf("category %s maps to a missing topic %s", cat, TopicOf(cat))
		}
	}
}

func TestBridgeMirrorsPublishedItemsOnce(t *testing.T) {
	reset(t)
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('tg-studygrants', 'tg_public', 'StudyGrants', 'Study Grants'), ('web-uni', 'html', '', 'University site')`)
	grant := feedItem(t, "tg-studygrants", "published", feeds.Result{Category: "scholarship", TitleKK: "Болашақ стипендиясы", TitleRU: "Стипендия Болашак",
		SummaryKK: "Магистратураға толық стипендия.", SummaryRU: "Полная стипендия.", Organizer: "Bolashak", Deadline: "2027-02-01",
		ApplyURL: "https://bolashak.gov.kz/apply", SourceURL: "https://t.me/studygrants/100"})
	hack := feedItem(t, "web-uni", "published", feeds.Result{Category: "hackathon", TitleRU: "Хакатон", SummaryRU: "Хакатон для студентов.", SourceURL: "https://uni.example/hack"})
	feedItem(t, "web-uni", "pending", feeds.Result{Category: "grant", TitleKK: "Кезекте", SummaryKK: "Әлі қаралмаған.", SourceURL: "https://uni.example/pending"})
	feedItem(t, "web-uni", "expired", feeds.Result{Category: "grant", TitleKK: "Өткен", SummaryKK: "Мерзімі өткен.", SourceURL: "https://uni.example/old"})

	if rep := mirror(t); rep.Added != 2 || rep.Removed != 0 {
		t.Fatalf("first pass: %+v", rep)
	}
	for i := 0; i < 3; i++ {
		if rep := mirror(t); rep.Added != 0 || rep.Removed != 0 {
			t.Fatalf("pass %d is not idempotent: %+v", i+2, rep)
		}
	}
	if n := scalar[int](t, `select count(*) from social_posts`); n != 2 {
		t.Fatalf("%d posts", n)
	}
	if n := scalar[int](t, `select count(*) from social_channels`); n != 2 {
		t.Fatalf("%d channels", n)
	}

	posts := want(t, do(t, "GET", "/api/social/feed?sort=new&topic=grants", 0, nil), 200).json(t)["posts"].([]any)
	if len(posts) != 1 {
		t.Fatalf("grants: %v", posts)
	}
	p := posts[0].(M)
	if p["kind"] != "channel" || p["title"] != "Болашақ стипендиясы" || p["body"] != "Магистратураға толық стипендия." || p["deadline"] != "2027-02-01" ||
		p["source_url"] != "https://t.me/studygrants/100" || p["status"] != "published" || p["my"].(M)["is_author"] != false {
		t.Fatalf("mirrored post: %v", p)
	}
	if a := p["author"].(M); a["type"] != "channel" || a["name"] != "Study Grants" || a["handle"] != "StudyGrants" || a["verified"] != true {
		t.Fatalf("author: %v", a)
	}
	if l := p["link"].(M); l["url"] != "https://bolashak.gov.kz/apply" || l["domain"] != "bolashak.gov.kz" || l["title"] != "Bolashak" {
		t.Fatalf("link: %v", l)
	}
	// a source without a handle, Russian text only, no apply link
	e := want(t, do(t, "GET", "/api/social/feed?topic=events", 0, nil), 200).json(t)["posts"].([]any)[0].(M)
	if e["title"] != "Хакатон" || e["author"].(M)["handle"] != nil || e["author"].(M)["name"] != "University site" || e["link"] != nil {
		t.Fatalf("event post: %v", e)
	}

	// students react to a channel post like to any other
	u := newUser(t, "student")
	want(t, do(t, "POST", "/api/social/posts/"+p["id"].(string)+"/like", u, M{"liked": true}), 200)
	want(t, do(t, "POST", "/api/social/posts/"+p["id"].(string)+"/comments", u, M{"body": "Рақмет!"}), 201)
	want(t, do(t, "DELETE", "/api/social/posts/"+p["id"].(string), u, nil), 403)

	// an item taken down in the pipeline takes its post down; an expired one keeps it
	exec(t, `update feed_items set status = 'rejected' where id = $1`, hack)
	exec(t, `update feed_items set status = 'expired' where id = $1`, grant)
	if rep := mirror(t); rep.Added != 0 || rep.Removed != 1 {
		t.Fatalf("after unpublish: %+v", rep)
	}
	if rep := mirror(t); rep.Removed != 0 {
		t.Fatalf("removal repeated: %+v", rep)
	}
	if s := scalar[string](t, `select string_agg(status, ',' order by source_key) from social_posts`); s != "published,removed" && s != "removed,published" {
		t.Fatalf("statuses: %s", s)
	}
	if got := scalar[string](t, `select status from social_posts where source_key = 'feed:' || $1::text`, grant); got != "published" {
		t.Fatalf("expired item's post: %s", got)
	}
	// a post a moderator removed is not brought back by the next pass
	exec(t, `update feed_items set status = 'published' where id = $1`, hack)
	if rep := mirror(t); rep.Added != 0 {
		t.Fatalf("removed post re-created: %+v", rep)
	}
}

// The approval of a pending item in the moderation queue publishes it and, through feeds.OnChange, mirrors it in
// the same transaction; with the switch off nothing is mirrored.
func TestBridgeFollowsApproval(t *testing.T) {
	reset(t)
	admin := newUser(t, "admin")
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('tg-jobs', 'tg_public', 'jobs_kz', 'Jobs KZ')`)
	approve := func(title string) {
		t.Helper()
		id := feedItem(t, "tg-jobs", "pending", feeds.Result{Category: "internship", TitleKK: title, SummaryKK: "Тағылымдама туралы.", SourceURL: "https://t.me/jobs_kz/" + title})
		err := db.Tx(ctx(), func(tx pgx.Tx) error {
			sub, err := moderation.Submit(ctx(), tx, feeds.SubmissionKind, map[string]any{"feed_item_id": id, "category": "internship", "title_kk": title}, nil, "")
			if err != nil {
				return err
			}
			_, err = moderation.Review(ctx(), tx, sub, admin, true, "")
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FEATURE_SOCIAL_FEED", "false")
	approve("off")
	if n := scalar[int](t, `select count(*) from social_posts`); n != 0 {
		t.Fatalf("mirrored with the switch off: %d", n)
	}
	t.Setenv("FEATURE_SOCIAL_FEED", "true")
	approve("on")
	// the pass is pull-based: the item approved while the switch was off is caught up too
	if n := scalar[int](t, `select count(*) from social_posts p join social_topics t on t.id = p.topic_id where t.slug = 'internships' and p.kind = 'channel'`); n != 2 {
		t.Fatalf("%d mirrored posts after approval", n)
	}
}

func TestSeedImport(t *testing.T) {
	reset(t)
	raw, err := os.ReadFile("testdata/social_seed.example.json")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := ImportSeed(ctx(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Channels != 2 || rep.Added != 2 || rep.Updated != 0 || len(rep.Skipped) != 2 {
		t.Fatalf("first import: %+v", rep)
	}
	if !strings.Contains(strings.Join(rep.Skipped, "|"), "unknown channel nobody") || !strings.Contains(strings.Join(rep.Skipped, "|"), "unknown topic nope") {
		t.Fatalf("skipped: %v", rep.Skipped)
	}
	// a student reacts; the second import keeps the post, its id and its counters
	u := newUser(t, "student")
	p := want(t, do(t, "GET", "/api/social/feed?topic=grants", 0, nil), 200).json(t)["posts"].([]any)[0].(M)
	if p["title"] != "Мысал грант" || p["deadline"] != "2027-01-10" || p["source_url"] != "https://t.me/studygrants/7673" || p["link"].(M)["domain"] != "example.org" ||
		!strings.HasPrefix(p["created_at"].(string), "2026-11-20T") || p["author"].(M)["handle"] != "studygrants" || p["author"].(M)["name"] != "StudyGrants" {
		t.Fatalf("seed post: %v", p)
	}
	want(t, do(t, "POST", "/api/social/posts/"+p["id"].(string)+"/vote", u, M{"value": 1}), 200)
	rep, err = ImportSeed(ctx(), raw)
	if err != nil || rep.Added != 0 || rep.Updated != 2 {
		t.Fatalf("second import: %+v %v", rep, err)
	}
	if n := scalar[int](t, `select count(*) from social_posts`); n != 2 {
		t.Fatalf("%d posts after two imports", n)
	}
	again := do(t, "GET", "/api/social/posts/"+p["id"].(string), 0, nil).json(t)["post"].(M)
	if again["counts"].(M)["up"].(float64) != 1 {
		t.Fatalf("counters lost: %v", again["counts"])
	}
	k := want(t, do(t, "GET", "/api/social/feed?topic=katu", 0, nil), 200).json(t)["posts"].([]any)[0].(M)
	if k["title"] != nil || k["created_at"] != "2026-11-21T04:30:00Z" || k["author"].(M)["avatar_url"] != "https://example.org/katu.png" || k["author"].(M)["handle"] != "katunews" {
		t.Fatalf("katu post: %v", k)
	}

	// the pipeline does not mirror an original post the seed already has, and shares the seed's channel row
	exec(t, `insert into feed_sources (id, kind, handle, name) values ('tg-studygrants', 'tg_public', 'studygrants', 'Study Grants feed')`)
	feedItem(t, "tg-studygrants", "published", feeds.Result{Category: "grant", TitleKK: "Сол жазба", SummaryKK: "Сол жазба.", SourceURL: "https://t.me/studygrants/7673"})
	feedItem(t, "tg-studygrants", "published", feeds.Result{Category: "grant", TitleKK: "Жаңа жазба", SummaryKK: "Жаңа жазба.", SourceURL: "https://t.me/studygrants/7700"})
	if rep := mirror(t); rep.Added != 1 {
		t.Fatalf("mirror next to the seed: %+v", rep)
	}
	if n := scalar[int](t, `select count(*) from social_channels`); n != 2 {
		t.Fatalf("%d channels: the pipeline did not reuse the seed's", n)
	}
	if name := scalar[string](t, `select name from social_channels where key = 'tg:studygrants'`); name != "StudyGrants" {
		t.Fatalf("curated channel name overwritten: %s", name)
	}

	if _, err := ImportSeed(ctx(), []byte(`{"channels": [`)); err == nil {
		t.Fatal("broken JSON imported")
	}
	if _, err := ImportSeed(ctx(), []byte(`{"channels": [{"handle": "", "name": "x"}], "posts": []}`)); err == nil {
		t.Fatal("a channel without a handle imported")
	}
}
