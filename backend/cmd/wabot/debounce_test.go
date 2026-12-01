package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type enq struct {
	in Incoming
	wk *work
}

type enqLog struct {
	mu  sync.Mutex
	got []enq
}

func (l *enqLog) add(in Incoming, wk *work) {
	l.mu.Lock()
	l.got = append(l.got, enq{in, wk})
	l.mu.Unlock()
}
func (l *enqLog) all() []enq {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]enq(nil), l.got...)
}

func testDebouncer(hard time.Duration, l *enqLog) *debouncer {
	return newDebouncer(hard, l.add, func(Incoming) *work { return noWork }, func(*work, Incoming) {})
}

func priv(id, text string) Incoming {
	return Incoming{ID: id, Chat: "1@s.whatsapp.net", Sender: "1@s.whatsapp.net", Text: text}
}

func TestDebounceMergesBurstInOrder(t *testing.T) {
	l := &enqLog{}
	d := testDebouncer(250*time.Millisecond, l) // initial window = 120ms
	d.Add(priv("1", "сәлем"))
	time.Sleep(40 * time.Millisecond)
	d.Add(priv("2", "ертең сабақ"))
	time.Sleep(40 * time.Millisecond)
	d.Add(priv("3", "неше сағатта?"))
	if len(l.all()) != 0 {
		t.Fatal("flushed before the window closed")
	}
	time.Sleep(300 * time.Millisecond)
	got := l.all()
	if len(got) != 1 || got[0].in.Text != "сәлем\nертең сабақ\nнеше сағатта?" || got[0].in.ID != "3" {
		t.Fatalf("%+v", got)
	}
}

func TestDebounceSingleMessageWaitsOnlyInitialWindow(t *testing.T) {
	l := &enqLog{}
	d := testDebouncer(1000*time.Millisecond, l) // initial 480ms
	start := time.Now()
	d.Add(priv("1", "көмектесші"))
	for len(l.all()) == 0 && time.Since(start) < 2*time.Second {
		time.Sleep(5 * time.Millisecond)
	}
	if el := time.Since(start); el < 400*time.Millisecond || el > 700*time.Millisecond {
		t.Fatalf("single message delayed %v", el)
	}
}

func TestDebounceHardCapBoundsAStream(t *testing.T) {
	l := &enqLog{}
	d := testDebouncer(250*time.Millisecond, l)
	start := time.Now()
	for i := 0; time.Since(start) < 600*time.Millisecond; i++ {
		d.Add(priv(string(rune('a'+i)), "жол"))
		time.Sleep(50 * time.Millisecond) // always inside the quiet window
	}
	time.Sleep(300 * time.Millisecond)
	got := l.all()
	if len(got) < 2 {
		t.Fatalf("a continuous stream was never flushed at the hard cap: %d", len(got))
	}
}

func TestDebounceNonMergeableClosesWindowAndKeepsOrder(t *testing.T) {
	l := &enqLog{}
	d := testDebouncer(2*time.Second, l)
	d.Add(priv("1", "міне құжат"))
	d.Add(priv("2", "тағы"))
	doc := priv("3", "")
	doc.Document = &Document{FileName: "a.pdf"}
	d.Add(doc)
	quoted := priv("4", "бұған жауап")
	quoted.quoted = true
	d.Add(quoted)
	d.Add(priv("5", "кейін"))
	d.FlushAll()
	got := l.all()
	if len(got) != 4 || got[0].in.Text != "міне құжат\nтағы" || got[1].in.ID != "3" || got[2].in.ID != "4" || got[3].in.Text != "кейін" {
		t.Fatalf("%+v", got)
	}
}

func TestDebounceGroupOnlyAddressedAndNeverAcrossSenders(t *testing.T) {
	l := &enqLog{}
	d := testDebouncer(2*time.Second, l)
	g := func(id, sender, text string, mention bool) Incoming {
		return Incoming{ID: id, Chat: "g@g.us", Group: true, Sender: sender, Text: text, Mentioned: mention}
	}
	d.Add(g("1", "a@s.whatsapp.net", "@bot бір", true))
	d.Add(g("2", "b@s.whatsapp.net", "@bot екі", true))
	d.Add(g("3", "a@s.whatsapp.net", "ортадағы әңгіме", false)) // unaddressed: passes through, window of a stays open
	d.Add(g("4", "a@s.whatsapp.net", "@bot үш", true))
	d.Add(Incoming{ID: "5", Chat: "g@g.us", Group: true, Sender: "a@s.whatsapp.net", Text: "жауап", ReplyToBot: true})
	d.FlushAll()
	got := l.all()
	byID := map[string]string{}
	for _, e := range got {
		byID[e.in.ID] = e.in.Text
	}
	if byID["4"] != "@bot бір\n@bot үш" || byID["2"] != "@bot екі" || byID["3"] != "ортадағы әңгіме" || byID["5"] != "жауап" {
		t.Fatalf("%+v", byID)
	}
	// ReplyToBot closed a's window, so the merged text was released before "5"
	order := map[string]int{}
	for i, e := range got {
		order[e.in.ID] = i
	}
	if order["4"] > order["5"] {
		t.Fatal("reply overtook the earlier merged message")
	}
}

func TestDebounceOffAndCaps(t *testing.T) {
	l := &enqLog{}
	d := testDebouncer(0, l)
	d.Add(priv("1", "a"))
	d.Add(priv("2", "b"))
	if len(l.all()) != 2 {
		t.Fatal("debounce off must pass messages straight through")
	}
	l = &enqLog{}
	d = testDebouncer(5*time.Second, l)
	for i := 0; i < debounceMaxParts; i++ {
		d.Add(priv("x", "бөлік"))
	}
	if len(l.all()) != 1 {
		t.Fatal("part cap did not flush")
	}
}

func TestDebounceEndToEndThroughWorkerWithPresence(t *testing.T) {
	// realistic order: three messages arrive one after another; typing shows at the first, one API call is made
	withOpts(t, transportOpts{Typing: true, Read: true, TypingEvery: time.Hour, TypingMax: time.Hour})
	var mu sync.Mutex
	var bodies []Incoming
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in Incoming
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		bodies = append(bodies, in)
		mu.Unlock()
		w.Write([]byte(`{"replies":[{"text":"жауап"}]}`))
	}))
	defer srv.Close()
	tr := &uxTransport{}
	api := NewAPI(srv.URL, testSecret)
	done := make(chan struct{})
	var d *debouncer
	d = newDebouncer(300*time.Millisecond,
		func(in Incoming, wk *work) {
			go func() { handleQueued(context.Background(), quietLog, api, tr, in, wk); close(done) }()
		},
		func(in Incoming) *work { return startWork(context.Background(), quietLog, tr, in) },
		func(wk *work, in Incoming) { wk.Extra(context.Background(), in) })
	d.Add(priv("1", "сәлем"))
	if c := tr.snapshot(); len(c) < 2 || c[0] != "read" || c[1] != "typing:on" {
		// presence goroutine is asynchronous; give it a moment
		time.Sleep(30 * time.Millisecond)
		if c = tr.snapshot(); len(c) < 2 || c[1] != "typing:on" {
			t.Fatalf("typing not shown at the first message: %v", c)
		}
	}
	time.Sleep(30 * time.Millisecond)
	d.Add(priv("2", "бір сұрағым бар"))
	time.Sleep(30 * time.Millisecond)
	d.Add(priv("3", "сабақ қашан?"))
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("never handled")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 || bodies[0].Text != "сәлем\nбір сұрағым бар\nсабақ қашан?" {
		t.Fatalf("api calls: %+v", bodies)
	}
	if c := tr.snapshot(); count(c, "read") != 3 || count(c, "typing:off") != 1 || count(c, "send") != 1 {
		t.Fatalf("presence/sends: %v", c)
	}
}
