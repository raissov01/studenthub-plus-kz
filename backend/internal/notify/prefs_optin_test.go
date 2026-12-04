package notify

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// «New opportunities» is a mass mailing: off until the student asks for it; every other category keeps its default.
func TestDigestIsOffByDefault(t *testing.T) {
	p := Defaults()
	if p.Allows(CatDigest) {
		t.Fatal("the new-opportunities digest must be off by default")
	}
	for _, c := range Categories {
		if c != CatDigest && !p.Allows(c) {
			t.Errorf("%s should stay on by default", c)
		}
	}
	// the social feed's replies are an explicit exception to opt-in: a personal answer, on until switched off
	if !p.Allows(CatSocial) {
		t.Error("social replies must be on by default")
	}
	// a student with no preferences row is read with the same defaults
	uid, _ := newUser(t)
	err := db.WithUser(ctx(), uid, func(tx pgx.Tx) error {
		got, err := LoadPrefs(ctx(), tx, uid)
		if err != nil {
			return err
		}
		if got.Allows(CatDigest) {
			t.Error("no row: digest allowed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEnableCategoryKeepsTheRest(t *testing.T) {
	uid, _ := newUser(t)
	err := db.WithUser(ctx(), uid, func(tx pgx.Tx) error {
		p := Defaults()
		p.On[CatMarket] = false
		p.DailyCap = 2
		if err := SavePrefs(ctx(), tx, uid, p); err != nil {
			return err
		}
		if err := EnableCategory(ctx(), tx, uid, CatDigest); err != nil {
			return err
		}
		got, err := LoadPrefs(ctx(), tx, uid)
		if err != nil {
			return err
		}
		if !got.Allows(CatDigest) || got.Allows(CatMarket) || got.DailyCap != 2 {
			t.Errorf("after enabling: digest=%v market=%v cap=%d", got.Allows(CatDigest), got.Allows(CatMarket), got.DailyCap)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A stored preferences row (saved before the column existed, or with other switches changed) keeps social replies on;
// switching them off is remembered.
func TestSocialRepliesOnUntilSwitchedOff(t *testing.T) {
	uid, _ := newUser(t)
	err := db.WithUser(ctx(), uid, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx(), `insert into notify_prefs (user_id, market) values ($1, false)`, uid); err != nil {
			return err
		}
		got, err := LoadPrefs(ctx(), tx, uid)
		if err != nil {
			return err
		}
		if !got.Allows(CatSocial) || got.Allows(CatMarket) {
			t.Errorf("stored row: social=%v market=%v", got.Allows(CatSocial), got.Allows(CatMarket))
		}
		got.On[CatSocial] = false
		if err := SavePrefs(ctx(), tx, uid, got); err != nil {
			return err
		}
		if got, err = LoadPrefs(ctx(), tx, uid); err != nil {
			return err
		}
		if got.Allows(CatSocial) {
			t.Error("switched off, still on")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The social feed's reply category is offered per student: only while the feed is on, and while a preview list is
// set only to the students on it (the settings API leaves the key out for everyone else).
func TestShownForFollowsThePreviewList(t *testing.T) {
	has := func(list []Category) bool {
		for _, c := range list {
			if c == CatSocial {
				return true
			}
		}
		return false
	}
	t.Setenv("FEATURE_SOCIAL_FEED", "false")
	t.Setenv("SOCIAL_FEED_PREVIEW_USERS", "")
	if has(ShownFor(5)) {
		t.Fatal("feed off: social shown")
	}
	t.Setenv("FEATURE_SOCIAL_FEED", "true")
	if !has(ShownFor(5)) || !has(ShownFor(6)) {
		t.Fatal("open feed: social hidden")
	}
	t.Setenv("SOCIAL_FEED_PREVIEW_USERS", " 5 , 7")
	if !has(ShownFor(5)) || has(ShownFor(6)) {
		t.Fatalf("preview: in=%v out=%v", has(ShownFor(5)), has(ShownFor(6)))
	}
	if _, ok := Defaults().JSON(6).Categories[CatSocial]; ok {
		t.Fatal("prefs API shows social outside the preview")
	}
	if _, ok := Defaults().JSON(5).Categories[CatSocial]; !ok {
		t.Fatal("prefs API hides social from a preview user")
	}
	if len(ShownFor(6)) != len(Categories)-1 {
		t.Fatalf("only social is hidden: %v", ShownFor(6))
	}
}
