// Command load simulates the 9:00 rush on SIVA's hot read endpoints: N students open the app within a short window
// (config, feed, account, own groups, then a group timetable or the campus feed), come back a few times, and the
// tool reports p50/p95/p99 and errors per endpoint. LOCAL ONLY: it refuses any base URL that is not a loopback
// address and any database whose name does not start with "studenthub_load". See docs/PWA.md → «Жүктеме».
//
//	go run . seed -dsn postgres://postgres:dev@127.0.0.1:54329/studenthub_load -users 2000
//	go run . run  -dsn ... -base http://127.0.0.1:18110 -secret "$SESSION_SECRET" -users 2000 -ramp 60s -opens 3 -pid <api pid>
//	go run . count -dsn ... -base ... -secret ...   # database transactions per request, per endpoint
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	university = "Load Test University"
	tgBase     = 7_000_000_000 // telegram ids of the seeded students
	perGroup   = 25
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: load seed|run [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "seed":
		err = seed(os.Args[2:])
	case "run":
		err = run(os.Args[2:])
	case "count":
		err = count(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "load:", err)
		os.Exit(1)
	}
}

func connect(ctx context.Context, dsn string) (*pgx.Conn, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "studenthub_load") || !loopback(u.Hostname()) {
		return nil, fmt.Errorf("refusing %s: only a local database named studenthub_load*", u.Redacted())
	}
	return pgx.Connect(ctx, dsn)
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

/* ---------- seed ---------- */

func seed(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	dsn := fs.String("dsn", "", "local load database (name must start with studenthub_load)")
	n := fs.Int("users", 2000, "students")
	posts := fs.Int("posts", 300, "campus posts")
	_ = fs.Parse(args)
	ctx := context.Background()
	c, err := connect(ctx, *dsn)
	if err != nil {
		return err
	}
	defer c.Close(ctx)
	return pgx.BeginFunc(ctx, c, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from users where telegram_id >= $1`, tgBase); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from study_groups where university = $1`, university); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `insert into users (telegram_id, name, role, university, consent_at, is_adult, bot_inactive)
			select $1::bigint + g, 'Load student ' || g, 'student', $2, now(), true, true from generate_series(1, $3) g returning id`, tgBase, university, *n)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		const letters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
		for g := 0; g*perGroup < len(ids); g++ {
			code := make([]byte, 8)
			for i := range code {
				code[i] = letters[rand.IntN(len(letters))]
			}
			var gid int64
			if err := tx.QueryRow(ctx, `insert into study_groups (university, name, join_code, semester_start, created_by)
				values ($1, $2, $3, current_date - 30, $4) returning id`, university, fmt.Sprintf("LT-%03d", g), string(code), ids[g*perGroup]).Scan(&gid); err != nil {
				return err
			}
			members := ids[g*perGroup:min(len(ids), (g+1)*perGroup)]
			if _, err := tx.Exec(ctx, `insert into study_group_members (group_id, user_id, role)
				select $1, m, case when m = $2 then 'starosta' else 'member' end from unnest($3::bigint[]) m`, gid, members[0], members); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, room, kind)
				select $1, wd, t::time, t::time + interval '50 minutes', 'Subject ' || wd || '-' || k, '4-' || (100 + k), 'lecture'
				from generate_series(0, 4) wd, unnest(array['09:00','10:50','13:00']) with ordinality as x(t, k)`, gid); err != nil {
				return err
			}
			// today's change (a moved room) and an announcement, like the morning of a midterm
			if _, err := tx.Exec(ctx, `insert into group_timetable_overrides (entry_id, group_id, on_date, room, note)
				select id, group_id, current_date, '5-201', 'Rubezhka' from group_timetable_entries where group_id = $1 order by id limit 1`, gid); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into group_broadcasts (group_id, author_id, body) values ($1, $2, 'Midterm at 9:00, room 5-201')`, gid, members[0]); err != nil {
				return err
			}
		}
		if *posts > 0 {
			if _, err := tx.Exec(ctx, `insert into campus_posts (user_id, university, kind, topic, title, body)
				select ($2::bigint[])[1 + (g % array_length($2::bigint[], 1))], $1, 'question', (array['teachers','schedule','dorm','study'])[1 + g % 4],
				       'Load question number ' || g, 'Body of question ' || g from generate_series(1, $3) g`, university, ids, *posts); err != nil {
				return err
			}
		}
		fmt.Printf("seeded %d students, %d groups, %d campus posts\n", len(ids), (len(ids)+perGroup-1)/perGroup, *posts)
		return nil
	})
}

/* ---------- run ---------- */

type student struct {
	id, group int64
	cookie    string
}

type sample struct {
	name   string
	status int // 0 = no answer (timeout, refused)
	took   time.Duration
}

func sign(secret []byte, uid int64, version int, now time.Time) string {
	body, _ := json.Marshal(map[string]any{"u": uid, "v": version, "e": now.Add(24 * time.Hour).Unix(), "i": now.Unix(), "a": now.Unix(), "s": fmt.Sprintf("load-%d", uid)})
	p := base64.RawURLEncoding.EncodeToString(body)
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func students(ctx context.Context, dsn string, n int, secret []byte) ([]student, error) {
	c, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer c.Close(ctx)
	rows, err := c.Query(ctx, `select u.id, u.session_version, coalesce(m.group_id, 0) from users u
		left join study_group_members m on m.user_id = u.id where u.telegram_id >= $1 order by u.id limit $2`, tgBase, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	var out []student
	for rows.Next() {
		var s student
		var v int
		if err := rows.Scan(&s.id, &v, &s.group); err != nil {
			return nil, err
		}
		s.cookie = "sh_session=" + sign(secret, s.id, v, now)
		out = append(out, s)
	}
	if len(out) < n {
		return nil, fmt.Errorf("only %d seeded students, run seed with -users %d", len(out), n)
	}
	return out, rows.Err()
}

func run(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dsn := fs.String("dsn", "", "the same local load database (to read the students)")
	base := fs.String("base", "http://127.0.0.1:18110", "local API (loopback only)")
	secretFlag := fs.String("secret", os.Getenv("SESSION_SECRET"), "the API's SESSION_SECRET")
	n := fs.Int("users", 2000, "students")
	ramp := fs.Duration("ramp", 60*time.Second, "everyone opens the app within this window")
	opens := fs.Int("opens", 3, "times each student opens the app (first one in the ramp)")
	think := fs.Duration("think", 20*time.Second, "mean pause between opens")
	timeout := fs.Duration("timeout", 15*time.Second, "client timeout (the app gives up after 15 s)")
	pid := fs.Int("pid", 0, "API process id: sample its RSS")
	out := fs.String("json", "", "also write the summary here")
	_ = fs.Parse(args)
	bu, err := url.Parse(*base)
	if err != nil || !loopback(bu.Hostname()) {
		return fmt.Errorf("refusing base %q: local API only, never production", *base)
	}
	if len(*secretFlag) < 32 {
		return errors.New("-secret (SESSION_SECRET, 32+ bytes) is required")
	}
	ctx := context.Background()
	ss, err := students(ctx, *dsn, *n, []byte(*secretFlag))
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: *timeout, Transport: &http.Transport{MaxIdleConns: 4096, MaxIdleConnsPerHost: 4096, IdleConnTimeout: 30 * time.Second}}
	results := make(chan sample, 4096)
	var all []sample
	done := make(chan struct{})
	go func() {
		for s := range results {
			all = append(all, s)
		}
		close(done)
	}()
	var peakRSS int64
	stopRSS := make(chan struct{})
	if *pid > 0 {
		go func() {
			t := time.NewTicker(250 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stopRSS:
					return
				case <-t.C:
					if kb := rssKB(*pid); kb > peakRSS {
						peakRSS = kb
					}
				}
			}
		}()
	}
	get := func(s student, name, path string) {
		req, _ := http.NewRequest("GET", *base+path, nil)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Language", "kk")
		if s.cookie != "" && name != "config" && name != "content" {
			req.Header.Set("Cookie", s.cookie)
		}
		start := time.Now()
		res, err := client.Do(req)
		took := time.Since(start)
		status := 0
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			status = res.StatusCode
			took = time.Since(start)
		}
		results <- sample{name, status, took}
	}
	open := func(s student, r *rand.Rand) {
		// the app shell asks for these in parallel on start (config, feed, account), then the screen's data
		var wg sync.WaitGroup
		for _, e := range [][2]string{{"config", "/api/config"}, {"content", "/api/content"}, {"me", "/api/me"}} {
			wg.Add(1)
			go func() { defer wg.Done(); get(s, e[0], e[1]) }()
		}
		wg.Wait()
		get(s, "groups/mine", "/api/groups/mine")
		if r.IntN(2) == 0 && s.group != 0 {
			get(s, "groups/{id}", "/api/groups/"+strconv.FormatInt(s.group, 10))
		} else {
			get(s, "campus/posts", "/api/campus/posts")
		}
	}
	start := time.Now()
	var wg sync.WaitGroup
	for i, s := range ss {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(i), 9))
			time.Sleep(time.Duration(r.Int64N(int64(*ramp))))
			for k := 0; k < *opens; k++ {
				if k > 0 {
					time.Sleep(time.Duration(r.ExpFloat64() * float64(*think)))
				}
				open(s, r)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	close(results)
	<-done
	close(stopRSS)
	return report(all, elapsed, *n, *ramp, *opens, peakRSS, *out)
}

// count: database transactions (commits + rollbacks in pg_stat_database) per request, one endpoint at a time.
func count(args []string) error {
	fs := flag.NewFlagSet("count", flag.ExitOnError)
	dsn := fs.String("dsn", "", "local load database")
	base := fs.String("base", "http://127.0.0.1:18110", "local API")
	secretFlag := fs.String("secret", os.Getenv("SESSION_SECRET"), "SESSION_SECRET")
	n := fs.Int("n", 50, "requests per endpoint")
	_ = fs.Parse(args)
	bu, err := url.Parse(*base)
	if err != nil || !loopback(bu.Hostname()) {
		return fmt.Errorf("refusing base %q", *base)
	}
	ctx := context.Background()
	ss, err := students(ctx, *dsn, 1, []byte(*secretFlag))
	if err != nil {
		return err
	}
	c, err := connect(ctx, *dsn)
	if err != nil {
		return err
	}
	defer c.Close(ctx)
	xacts := func() int64 {
		time.Sleep(1500 * time.Millisecond) // backends report their counters about once a second
		var v int64
		_ = c.QueryRow(ctx, `select xact_commit + xact_rollback from pg_stat_database where datname = current_database()`).Scan(&v)
		return v
	}
	s := ss[0]
	for _, e := range [][2]string{{"config", "/api/config"}, {"content", "/api/content"}, {"me", "/api/me"}, {"groups/mine", "/api/groups/mine"},
		{"groups/{id}", "/api/groups/" + strconv.FormatInt(s.group, 10)}, {"campus/posts", "/api/campus/posts"}} {
		before := xacts()
		for i := 0; i < *n; i++ {
			req, _ := http.NewRequest("GET", *base+e[1], nil)
			if e[0] != "config" && e[0] != "content" {
				req.Header.Set("Cookie", s.cookie)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
		after := xacts()
		// the two pg_stat reads are transactions too
		fmt.Printf("%-14s %5.1f transactions / request\n", e[0], float64(after-before-1)/float64(*n))
	}
	return nil
}

func rssKB(pid int) int64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				v, _ := strconv.ParseInt(f[1], 10, 64)
				return v
			}
		}
	}
	return 0
}

type row struct {
	Endpoint string         `json:"endpoint"`
	Count    int            `json:"count"`
	Errors   int            `json:"errors"`
	P50ms    float64        `json:"p50ms"`
	P95ms    float64        `json:"p95ms"`
	P99ms    float64        `json:"p99ms"`
	MaxMs    float64        `json:"maxMs"`
	Statuses map[string]int `json:"statuses"`
}

func pct(d []time.Duration, p float64) float64 {
	if len(d) == 0 {
		return 0
	}
	i := int(float64(len(d)-1) * p)
	return float64(d[i].Microseconds()) / 1000
}

func summarize(name string, ss []sample) row {
	r := row{Endpoint: name, Count: len(ss), Statuses: map[string]int{}}
	d := make([]time.Duration, 0, len(ss))
	for _, s := range ss {
		d = append(d, s.took)
		k := strconv.Itoa(s.status)
		if s.status == 0 {
			k = "no answer"
		}
		r.Statuses[k]++
		if s.status == 0 || s.status >= 500 || s.status == 429 {
			r.Errors++
		}
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	r.P50ms, r.P95ms, r.P99ms = pct(d, .50), pct(d, .95), pct(d, .99)
	if len(d) > 0 {
		r.MaxMs = float64(d[len(d)-1].Microseconds()) / 1000
	}
	return r
}

func report(all []sample, elapsed time.Duration, n int, ramp time.Duration, opens int, peakRSS int64, out string) error {
	by := map[string][]sample{}
	for _, s := range all {
		by[s.name] = append(by[s.name], s)
	}
	names := make([]string, 0, len(by))
	for k := range by {
		names = append(names, k)
	}
	sort.Strings(names)
	rows := []row{summarize("ALL", all)}
	for _, k := range names {
		rows = append(rows, summarize(k, by[k]))
	}
	fmt.Printf("%d students, ramp %s, %d opens each: %d requests in %s (%.0f req/s)", n, ramp, opens, len(all), elapsed.Round(time.Second), float64(len(all))/elapsed.Seconds())
	if peakRSS > 0 {
		fmt.Printf(", API peak RSS %.0f MiB", float64(peakRSS)/1024)
	}
	fmt.Println()
	fmt.Printf("%-14s %7s %6s %9s %9s %9s %9s  %s\n", "endpoint", "count", "errors", "p50 ms", "p95 ms", "p99 ms", "max ms", "statuses")
	for _, r := range rows {
		st, _ := json.Marshal(r.Statuses)
		fmt.Printf("%-14s %7d %6d %9.1f %9.1f %9.1f %9.1f  %s\n", r.Endpoint, r.Count, r.Errors, r.P50ms, r.P95ms, r.P99ms, r.MaxMs, st)
	}
	if out != "" {
		b, _ := json.MarshalIndent(map[string]any{"users": n, "rampSec": ramp.Seconds(), "opens": opens, "elapsedSec": elapsed.Seconds(), "peakRssKiB": peakRSS, "rows": rows}, "", "  ")
		return os.WriteFile(out, b, 0o644)
	}
	return nil
}
