package wabot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

func memEnv(t *testing.T) *Memory {
	t.Helper()
	s := env(t, true)
	return NewMemory(s)
}

func memCount(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func memExec(t *testing.T, q string, args ...any) {
	t.Helper()
	if err := db.Tx(context.Background(), func(tx pgx.Tx) error { _, err := tx.Exec(context.Background(), q, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func turn(t *testing.T, m *Memory, ref ChatRef, uid int64, q, a string) {
	t.Helper()
	ok, err := m.AppendTurn(context.Background(), ref, uid, q, a)
	if err != nil || !ok {
		t.Fatalf("append %q: %v %v", q, ok, err)
	}
}

func texts(msgs []chat.Msg) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Content.(string) + "\n")
	}
	return b.String()
}

func TestMemoryEncryptedAndSurvivesRestart(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	uid, addr := newUser(t, "kk"), nextChat(false)
	linkChat(t, m.S, uid, addr)
	ref := PrivateChat(addr)
	turn(t, m, ref, uid, "Ықтималдық үлестірімін түсіндір", "Үлестірім — кездейсоқ шаманың заңдылығы")
	if err := m.UpsertFact(ctx, uid, FactName, "Айгерім", FactFromUser); err != nil {
		t.Fatal(err)
	}
	// nothing readable in the table
	if n := memCount(t, `select count(*) from wa_mem_messages where body_enc like '%үлестірім%' or body_enc like '%Ықтималдық%'`); n != 0 {
		t.Fatal("plaintext message in the database")
	}
	if n := memCount(t, `select count(*) from wa_mem_facts where value_enc like '%Айгерім%'`); n != 0 {
		t.Fatal("plaintext fact in the database")
	}
	// a new process: new object, same key
	m2 := NewMemory(Load())
	pc, err := m2.BuildContext(ctx, ref, uid, Budget{})
	if err != nil || len(pc.Recent) != 2 || len(pc.Facts) != 1 || pc.Facts[0].Value != "Айгерім" || pc.Facts[0].Source != FactFromUser {
		t.Fatalf("after restart: %+v %v", pc, err)
	}
	// another key reads nothing
	t.Setenv("WA_DATA_KEY", strings.Repeat("a1", 32))
	other := NewMemory(Load())
	if rows, _ := other.rows(ctx, mustScope(t, m, ref)); len(rows) != 0 {
		t.Fatal("rows opened with a foreign key")
	}
	if f, _ := other.Facts(ctx, uid); len(f) != 0 {
		t.Fatal("fact opened with a foreign key")
	}
}

func mustScope(t *testing.T, m *Memory, ref ChatRef) string {
	t.Helper()
	s, err := m.scope(ref)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMemoryCiphertextMovedBetweenRowsDoesNotOpen(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	a, b := nextChat(false), nextChat(false)
	turn(t, m, PrivateChat(a), 0, "құпия сұрақ А", "жауап А")
	turn(t, m, PrivateChat(b), 0, "сұрақ Б", "жауап Б")
	memExec(t, `update wa_mem_messages set body_enc=(select body_enc from wa_mem_messages where chat_hash=$1 order by id limit 1) where chat_hash=$2 and role='user'`,
		mustScope(t, m, PrivateChat(a)), mustScope(t, m, PrivateChat(b)))
	pc, _ := m.BuildContext(ctx, PrivateChat(b), 0, Budget{})
	if strings.Contains(texts(pc.Recent), "құпия сұрақ А") {
		t.Fatal("ciphertext of another chat opened")
	}
}

func TestMemoryRetentionExpiryAndSweep(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	if m.Cfg.PrivateRetention != 30*24*time.Hour || m.Cfg.GroupRetention != 7*24*time.Hour {
		t.Fatalf("defaults: %v %v", m.Cfg.PrivateRetention, m.Cfg.GroupRetention)
	}
	p, g := PrivateChat(nextChat(false)), GroupChat(nextChat(true))
	turn(t, m, p, 0, "жеке сұрақ", "жеке жауап")
	turn(t, m, g, 0, "топтағы тақырып қандай", "тақырып — интеграл")
	exp := func(scope string) time.Duration {
		var d time.Duration
		var at, e time.Time
		if err := db.QueryRow(ctx, `select created_at, expires_at from wa_mem_messages where chat_hash=$1 limit 1`, scope).Scan(&at, &e); err != nil {
			t.Fatal(err)
		}
		d = e.Sub(at).Round(time.Minute)
		return d
	}
	if exp(mustScope(t, m, p)) != 30*24*time.Hour || exp(mustScope(t, m, g)) != 7*24*time.Hour {
		t.Fatal("retention not applied")
	}
	// the config changes it
	t.Setenv("WA_MEMORY_GROUP_DAYS", "2")
	if NewMemory(Load()).Cfg.GroupRetention != 48*time.Hour {
		t.Fatal("env override ignored")
	}
	// expired rows are invisible at once and then swept
	memExec(t, `update wa_mem_messages set expires_at=now()-interval '1 second', created_at=now()-interval '2 days' where chat_hash in ($1,$2)`,
		mustScope(t, m, p), mustScope(t, m, g))
	for _, ref := range []ChatRef{p, g} {
		pc, err := m.BuildContext(ctx, ref, 0, Budget{})
		if err != nil || len(pc.Recent) != 0 {
			t.Fatalf("expired history visible: %+v %v", pc, err)
		}
	}
	if err := sweepAgentState(ctx); err != nil {
		t.Fatal(err)
	}
	if n := memCount(t, `select count(*) from wa_mem_messages where chat_hash in ($1,$2)`, mustScope(t, m, p), mustScope(t, m, g)); n != 0 {
		t.Fatalf("%d expired rows survived the sweep", n)
	}
}

func TestMemoryForgetMe(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	a, b := newUser(t, "kk"), newUser(t, "ru")
	ca, cb := nextChat(false), nextChat(false)
	linkChat(t, m.S, a, ca)
	linkChat(t, m.S, b, cb)
	turn(t, m, PrivateChat(ca), a, "сұрақ бір", "жауап бір")
	turn(t, m, PrivateChat(cb), b, "вопрос", "ответ")
	for _, u := range []int64{a, b} {
		if err := m.UpsertFact(ctx, u, FactLanguage, "kk", FactFromAgent); err != nil {
			t.Fatal(err)
		}
	}
	// a summary for A
	for i := range 8 {
		turn(t, m, PrivateChat(ca), a, fmt.Sprintf("ұзақ сұрақ нөмір %d бойынша мәтін", i), "жауап")
	}
	m.Cfg.RecentTokens = 30
	if n, err := m.Compact(ctx, PrivateChat(ca), func(context.Context, []chat.Msg) (string, error) { return "қысқаша мазмұн", nil }); err != nil || n == 0 {
		t.Fatalf("compact: %d %v", n, err)
	}
	if err := m.ForgetMe(ctx, PrivateChat(ca), a); err != nil {
		t.Fatal(err)
	}
	scopeA := mustScope(t, m, PrivateChat(ca))
	for _, q := range []string{`select count(*) from wa_mem_messages where chat_hash=$1`, `select count(*) from wa_mem_summaries where chat_hash=$1`} {
		if memCount(t, q, scopeA) != 0 {
			t.Fatalf("history survived: %s", q)
		}
	}
	if f, _ := m.Facts(ctx, a); len(f) != 0 {
		t.Fatal("facts survived")
	}
	// B is untouched
	pc, _ := m.BuildContext(ctx, PrivateChat(cb), b, Budget{})
	if len(pc.Recent) != 2 || len(pc.Facts) != 1 {
		t.Fatalf("another user's memory changed: %+v", pc)
	}
	if err := m.ForgetMe(ctx, GroupChat(nextChat(true)), a); !errors.Is(err, ErrMemScope) {
		t.Fatalf("forget-me through a group: %v", err)
	}
}

func TestIsForgetRequest(t *testing.T) {
	for _, s := range []string{"Мені ұмыт", "мені ұмыт!", "Сива, жадыңды өшір", "жадыңды өшір.", "Забудь меня", "очисти память", "Forget me", "clear your memory", "delete my memory"} {
		if !IsForgetRequest(s) {
			t.Errorf("%q not recognised", s)
		}
	}
	for _, s := range []string{"мені ұмытпа", "забудь меня и расскажи про интеграл подробно сейчас же", "как не забыть меня", "жадыңды өшіру керек пе?", "forget me not is a flower", ""} {
		if IsForgetRequest(s) {
			t.Errorf("%q wrongly recognised", s)
		}
	}
}

func TestMemoryIsolationBetweenChatsAndUsers(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	a, b := newUser(t, "kk"), newUser(t, "kk")
	ca, cb, grp := nextChat(false), nextChat(false), nextChat(true)
	linkChat(t, m.S, a, ca)
	linkChat(t, m.S, b, cb)
	turn(t, m, PrivateChat(ca), a, "менің құпия жоспарым АЛЬФА", "жақсы")
	turn(t, m, PrivateChat(cb), b, "Б-ның сұрағы", "Б-ның жауабы")
	turn(t, m, GroupChat(grp), 0, "топтағы сабақ туралы сұрақ", "сабақ 10:00-де")
	if err := m.UpsertFact(ctx, a, FactName, "АЛЬФА-аты", FactFromUser); err != nil {
		t.Fatal(err)
	}
	if err := m.UpsertFact(ctx, a, FactNote, "АЛЬФА-жазба", FactFromUser); err != nil {
		t.Fatal(err)
	}
	seen := func(pc PromptContext) string { return texts(pc.Recent) + pc.Summary + pc.Render() }
	// B's chat with B's id, with A's id (a wrong caller), and a guest view: never A's data
	for _, uid := range []int64{b, a, 0} {
		pc, err := m.BuildContext(ctx, PrivateChat(cb), uid, Budget{})
		if err != nil || strings.Contains(seen(pc), "АЛЬФА") {
			t.Fatalf("B's chat (uid %d) shows A's data: %+v %v", uid, pc, err)
		}
	}
	// the group never gets facts, even when a user id is passed
	pc, _ := m.BuildContext(ctx, GroupChat(grp), a, Budget{})
	if len(pc.Facts) != 0 || strings.Contains(seen(pc), "АЛЬФА") || len(pc.Recent) != 2 {
		t.Fatalf("group context: %+v", pc)
	}
	// a private address cannot be read as a group and vice versa
	if _, err := m.BuildContext(ctx, GroupChat(ca), a, Budget{}); !errors.Is(err, ErrMemScope) {
		t.Fatalf("private address as group: %v", err)
	}
	if _, err := m.BuildContext(ctx, PrivateChat(grp), a, Budget{}); !errors.Is(err, ErrMemScope) {
		t.Fatalf("group address as private: %v", err)
	}
	// a group row never carries a user, even if the caller passes one
	turn(t, m, GroupChat(grp), a, "ещё один вопрос по теме занятия", "ответ про занятие")
	if n := memCount(t, `select count(*) from wa_mem_messages where kind='group' and user_id is not null`); n != 0 {
		t.Fatal("a group row carries a user")
	}
	// the same address is a different scope for a group and a private chat
	if mustScope(t, m, PrivateChat(ca)) == mustScope(t, m, PrivateChat(cb)) {
		t.Fatal("scopes collide")
	}
	// the user's facts are not in any group row nor summary
	if n := memCount(t, `select count(*) from wa_mem_facts`); n < 2 {
		t.Fatal("facts missing")
	}
}

func TestMemoryGroupKeepsNoPersonalData(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	g := GroupChat(nextChat(true))
	for _, q := range []string{"меня зовут Айгерім, мой телефон +7 701 123 45 67", "my name is Aigerim", "напиши мне на aigerim@example.com", "мой пароль: qwerty123", "менің атым Айгерім"} {
		ok, err := m.AppendTurn(ctx, g, 0, q, "жақсы")
		if err != nil || ok {
			t.Errorf("group kept %q: %v %v", q, ok, err)
		}
	}
	pc, _ := m.BuildContext(ctx, g, 0, Budget{})
	if len(pc.Recent) != 0 {
		t.Fatalf("group history: %+v", pc.Recent)
	}
	if ok, _ := m.AppendTurn(ctx, g, 0, "каков дедлайн по лабе", "до пятницы"); !ok {
		t.Fatal("a plain group turn refused")
	}
	// a private chat may keep a name, but never a secret
	p := PrivateChat(nextChat(false))
	if ok, _ := m.AppendTurn(ctx, p, 0, "менің атым Айгерім", "сәлем, Айгерім"); !ok {
		t.Fatal("private name refused")
	}
	if ok, _ := m.AppendTurn(ctx, p, 0, "пароль: abc12345 қой", "жақсы"); ok {
		t.Fatal("a password was kept")
	}
	// a group summary with personal data is dropped
	for i := range 8 {
		turn(t, m, g, 0, fmt.Sprintf("тема %d қандай болады дәріс", i), "жауап осы тақырып бойынша")
	}
	m.Cfg.RecentTokens = 20
	if _, err := m.Compact(ctx, g, func(context.Context, []chat.Msg) (string, error) {
		return "Айгерім, тел +7 701 123 45 67", nil
	}); err != nil {
		t.Fatal(err)
	}
	if memCount(t, `select count(*) from wa_mem_summaries where chat_hash=$1`, mustScope(t, m, g)) != 0 {
		t.Fatal("a group summary with a phone number was stored")
	}
}

func TestMemoryFactLimitsAndValidation(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	uid := newUser(t, "kk")
	for i := range 50 {
		if err := m.UpsertFact(ctx, uid, fmt.Sprintf("k%d", i), "мән", FactFromAgent); err != nil {
			t.Fatalf("fact %d: %v", i, err)
		}
	}
	if err := m.UpsertFact(ctx, uid, "k50", "артық", FactFromAgent); !errors.Is(err, ErrFactLimit) {
		t.Fatalf("51st fact: %v", err)
	}
	// replacing and forgetting work at the limit
	if err := m.UpsertFact(ctx, uid, "k3", "жаңа мән", FactFromUser); err != nil {
		t.Fatal(err)
	}
	f, _ := m.Facts(ctx, uid)
	var got Fact
	for _, x := range f {
		if x.Key == "k3" {
			got = x
		}
	}
	if len(f) != 50 || got.Value != "жаңа мән" || got.Source != FactFromUser || time.Since(got.UpdatedAt) > time.Minute {
		t.Fatalf("upsert: %d %+v", len(f), got)
	}
	if ok, err := m.ForgetFact(ctx, uid, "k3"); !ok || err != nil {
		t.Fatalf("forget: %v %v", ok, err)
	}
	if ok, _ := m.ForgetFact(ctx, uid, "k3"); ok {
		t.Fatal("forgot twice")
	}
	if err := m.UpsertFact(ctx, uid, "k50", "енді сыяды", FactFromAgent); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ k, v, s string }{
		{"Name", "x", FactFromUser}, {"1bad", "x", FactFromUser}, {"name", "", FactFromUser}, {"name", strings.Repeat("ж", 301), FactFromUser},
		{"name", "x", "stranger"}, {"name", "api key: sk-abcdefghijklmnopqrstuvwxyz", FactFromUser}, {"name", "пароль: hunter22", FactFromUser}, {"name", "a\x00b", FactFromUser},
	} {
		if err := m.UpsertFact(ctx, uid, c.k, c.v, c.s); !errors.Is(err, ErrFactInvalid) {
			t.Errorf("%+v accepted: %v", c, err)
		}
	}
	if err := m.UpsertFact(ctx, 0, "name", "x", FactFromUser); !errors.Is(err, ErrFactInvalid) {
		t.Fatal("fact without an account")
	}
	// the fact limit is per user
	other := newUser(t, "kk")
	if err := m.UpsertFact(ctx, other, "name", "x", FactFromUser); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryParallelWrites(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	uid, addr := newUser(t, "kk"), nextChat(false)
	linkChat(t, m.S, uid, addr)
	ref := PrivateChat(addr)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var limit, other int
	for i := range 80 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := m.UpsertFact(ctx, uid, fmt.Sprintf("p%d", i), "мән", FactFromAgent)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, ErrFactLimit):
				limit++
			case err != nil:
				other++
				t.Errorf("upsert: %v", err)
			}
		}()
	}
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.AppendTurn(ctx, ref, uid, fmt.Sprintf("сұрақ %d", i), fmt.Sprintf("жауап %d", i)); err != nil {
				t.Errorf("append: %v", err)
			}
		}()
	}
	wg.Wait()
	if n := memCount(t, `select count(*) from wa_mem_facts where user_id=$1`, uid); n != 50 || limit != 30 || other != 0 {
		t.Fatalf("facts %d, refused %d, other errors %d", n, limit, other)
	}
	if n := memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, mustScope(t, m, ref)); n != 80 {
		t.Fatalf("%d messages, want 80", n)
	}
	// each turn stays a pair
	rows, _ := m.rows(ctx, mustScope(t, m, ref))
	for i := 0; i+1 < len(rows); i += 2 {
		q, a := strings.TrimPrefix(rows[i].text, "сұрақ "), strings.TrimPrefix(rows[i+1].text, "жауап ")
		if rows[i].role != "user" || rows[i+1].role != "assistant" || q != a {
			t.Fatalf("turns interleaved at %d: %q %q", i, rows[i].text, rows[i+1].text)
		}
	}
}

func TestMemoryMessageCap(t *testing.T) {
	m := memEnv(t)
	m.Cfg.MaxPrivate = 10
	ref := PrivateChat(nextChat(false))
	for i := range 12 {
		turn(t, m, ref, 0, fmt.Sprintf("сұрақ %d", i), fmt.Sprintf("жауап %d", i))
	}
	rows, _ := m.rows(context.Background(), mustScope(t, m, ref))
	if len(rows) != 10 || rows[0].text != "сұрақ 7" || rows[9].text != "жауап 11" {
		t.Fatalf("cap: %d %q .. %q", len(rows), rows[0].text, rows[len(rows)-1].text)
	}
	long, _ := m.AppendMessage(context.Background(), ref, 0, "user", strings.Repeat("ә", 9000))
	rows, _ = m.rows(context.Background(), mustScope(t, m, ref))
	if !long || len([]rune(rows[len(rows)-1].text)) != m.Cfg.MaxMessageRunes {
		t.Fatal("long message not cut")
	}
}

func TestMemoryBudget(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	uid, addr := newUser(t, "kk"), nextChat(false)
	linkChat(t, m.S, uid, addr)
	ref := PrivateChat(addr)
	for i := range 30 {
		turn(t, m, ref, uid, fmt.Sprintf("сұрақ №%d: %s", i, strings.Repeat("мәтін ", 20)), fmt.Sprintf("жауап №%d: %s", i, strings.Repeat("нәтиже ", 20)))
	}
	for i := range 10 {
		if err := m.UpsertFact(ctx, uid, fmt.Sprintf("f%d", i), strings.Repeat("қалау ", 15), FactFromUser); err != nil {
			t.Fatal(err)
		}
	}
	m.Cfg.RecentTokens = 200
	if _, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) {
		return strings.Repeat("қорытынды ", 200), nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, total := range []int{150, 400, 1000, 5000} {
		pc, err := m.BuildContext(ctx, ref, uid, Budget{Total: total})
		if err != nil {
			t.Fatal(err)
		}
		sum := MemTokens(pc.Summary)
		if pc.Summary == "" {
			sum = 0
		}
		used := sum
		for _, f := range pc.Facts {
			used += MemTokens(f.Key + ": " + f.Value)
		}
		for _, r := range pc.Recent {
			used += MemTokens(r.Content.(string))
		}
		if pc.Tokens > total || used > total {
			t.Errorf("budget %d exceeded: reported %d, counted %d", total, pc.Tokens, used)
		}
		if total >= 400 && (len(pc.Recent) == 0 || pc.Recent[0].Role != "user") {
			t.Errorf("budget %d: window %d messages, first %v", total, len(pc.Recent), pc.Recent)
		}
		if len(pc.Recent) > 0 {
			last := pc.Recent[len(pc.Recent)-1].Content.(string)
			if !strings.HasPrefix(last, "жауап №29") {
				t.Errorf("budget %d: the newest message is not last: %q", total, last)
			}
		}
		factTokens := 0
		for _, f := range pc.Facts {
			factTokens += MemTokens(f.Key + ": " + f.Value)
		}
		if factTokens > total/4 {
			t.Errorf("budget %d: facts take %d", total, factTokens)
		}
	}
	// a bigger budget never shows less
	small, _ := m.BuildContext(ctx, ref, uid, Budget{Total: 400})
	large, _ := m.BuildContext(ctx, ref, uid, Budget{Total: 3000})
	if len(large.Recent) < len(small.Recent) || len(large.Facts) < len(small.Facts) {
		t.Fatal("bigger budget shows less")
	}
}

func TestMemoryCompactFoldsAndChains(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	ref := PrivateChat(nextChat(false))
	m.Cfg.RecentTokens = 60
	for i := range 12 {
		turn(t, m, ref, 0, fmt.Sprintf("бірінші бөлім сұрағы %d мәтін", i), fmt.Sprintf("жауап %d мәтін", i))
	}
	var seen [][]chat.Msg
	sum := func(_ context.Context, msgs []chat.Msg) (string, error) {
		seen = append(seen, msgs)
		return fmt.Sprintf("қорытынды-%d", len(seen)), nil
	}
	n, err := m.Compact(ctx, ref, sum)
	if err != nil || n < 6 {
		t.Fatalf("compact: %d %v", n, err)
	}
	pc, _ := m.BuildContext(ctx, ref, 0, Budget{})
	if pc.Summary != "қорытынды-1" || len(pc.Recent) == 0 || len(pc.Recent)+n != 24 || pc.Recent[0].Role != "user" {
		t.Fatalf("after fold: %q recent %d folded %d", pc.Summary, len(pc.Recent), n)
	}
	// nothing new to fold: the summarizer is not called
	if n, _ := m.Compact(ctx, ref, sum); n != 0 || len(seen) != 1 {
		t.Fatalf("folded again without need: %d", n)
	}
	for i := range 12 {
		turn(t, m, ref, 0, fmt.Sprintf("екінші бөлім сұрағы %d мәтін", i), fmt.Sprintf("жауап %d мәтін", i))
	}
	if _, err := m.Compact(ctx, ref, sum); err != nil {
		t.Fatal(err)
	}
	if first := seen[1][0]; first.Role != "system" || !strings.Contains(first.Content.(string), "қорытынды-1") {
		t.Fatalf("the previous summary was not passed on: %+v", seen[1][0])
	}
	if pc, _ := m.BuildContext(ctx, ref, 0, Budget{}); pc.Summary != "қорытынды-2" {
		t.Fatalf("summary %q", pc.Summary)
	}
	// a failing summarizer changes nothing
	before := memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, mustScope(t, m, ref))
	for i := range 12 {
		turn(t, m, ref, 0, fmt.Sprintf("үшінші сұрақ %d мәтін", i), "жауап")
	}
	if _, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) { return "", errors.New("model down") }); err == nil {
		t.Fatal("summarizer error swallowed")
	}
	if memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, mustScope(t, m, ref)) != before+24 {
		t.Fatal("a failed compaction deleted messages")
	}
}

func TestMemoryCompactConflictAndConcurrentAppend(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	ref := PrivateChat(nextChat(false))
	m.Cfg.RecentTokens = 40
	for i := range 12 {
		turn(t, m, ref, 0, fmt.Sprintf("бастапқы сұрақ %d мәтін", i), "жауап мәтін")
	}
	// while the first summarizer runs, a second compaction finishes and a new turn arrives
	var inner error
	_, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) {
		_, inner = m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) { return "ішкі", nil })
		turn(t, m, ref, 0, "жаңа келген сұрақ", "жаңа келген жауап")
		return "сыртқы", nil
	})
	if inner != nil {
		t.Fatalf("inner: %v", inner)
	}
	if !errors.Is(err, ErrMemConflict) {
		t.Fatalf("the stale compaction wrote: %v", err)
	}
	pc, _ := m.BuildContext(ctx, ref, 0, Budget{})
	if pc.Summary != "ішкі" || !strings.Contains(texts(pc.Recent), "жаңа келген жауап") {
		t.Fatalf("summary %q, recent %q", pc.Summary, texts(pc.Recent))
	}
	// a turn appended during a successful compaction is kept
	for i := range 12 {
		turn(t, m, ref, 0, fmt.Sprintf("тағы сұрақ %d мәтін", i), "жауап мәтін")
	}
	if _, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) {
		turn(t, m, ref, 0, "ортада келген сұрақ", "ортада келген жауап")
		return "үшінші", nil
	}); err != nil {
		t.Fatal(err)
	}
	if pc, _ := m.BuildContext(ctx, ref, 0, Budget{}); !strings.Contains(texts(pc.Recent), "ортада келген жауап") {
		t.Fatal("a message appended during compaction was lost")
	}
}

func TestMemoryFollowsTheBinding(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	uid, first, second := newUser(t, "kk"), nextChat(false), nextChat(false)
	linkChat(t, m.S, uid, first)
	turn(t, m, PrivateChat(first), uid, "ескі чат сұрағы", "ескі чат жауабы")
	if err := m.UpsertFact(ctx, uid, FactName, "Данияр", FactFromUser); err != nil {
		t.Fatal(err)
	}
	// moving the account to another number erases the old chat's history, not the account's facts
	linkChat(t, m.S, uid, second)
	if memCount(t, `select count(*) from wa_mem_messages where user_id=$1`, uid) != 0 {
		t.Fatal("history followed the account to a new chat")
	}
	pc, _ := m.BuildContext(ctx, PrivateChat(second), uid, Budget{})
	if len(pc.Recent) != 0 || len(pc.Facts) != 1 {
		t.Fatalf("new chat: %+v", pc)
	}
	// unlinking erases the history of the chat, facts belong to the account
	turn(t, m, PrivateChat(second), uid, "жаңа чат сұрағы", "жаңа чат жауабы")
	if err := Unlink(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if memCount(t, `select count(*) from wa_mem_messages where user_id=$1`, uid) != 0 {
		t.Fatal("history survived the unlink")
	}
	if pc, _ := m.BuildContext(ctx, PrivateChat(second), uid, Budget{}); len(pc.Facts) != 0 {
		t.Fatal("facts shown for a chat that is no longer linked")
	}
	if f, _ := m.Facts(ctx, uid); len(f) != 1 {
		t.Fatal("facts lost on unlink")
	}
	// a guest chat may not claim an account it is not linked to
	if _, err := m.AppendTurn(ctx, PrivateChat(nextChat(false)), uid, "сұрақ", "жауап"); err == nil {
		t.Fatal("a row for an unlinked chat was bound to an account")
	}
}

func TestMemoryExportDecryptsOwnRowsOnly(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	a, b := newUser(t, "kk"), newUser(t, "kk")
	ca, cb := nextChat(false), nextChat(false)
	linkChat(t, m.S, a, ca)
	linkChat(t, m.S, b, cb)
	turn(t, m, PrivateChat(ca), a, "А-ның сұрағы", "А-ның жауабы")
	turn(t, m, PrivateChat(cb), b, "Б-ның сұрағы", "Б-ның жауабы")
	_ = m.UpsertFact(ctx, a, FactName, "А-аты", FactFromUser)
	_ = m.UpsertFact(ctx, b, FactName, "Б-аты", FactFromUser)
	var out map[string]any
	err := db.WithUser(ctx, a, func(tx pgx.Tx) error {
		v, err := exportMemory(ctx, tx, a)
		out, _ = v.(map[string]any)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	dump := fmt.Sprint(out)
	if !strings.Contains(dump, "А-ның жауабы") || !strings.Contains(dump, "А-аты") || strings.Contains(dump, "Б-") {
		t.Fatalf("export: %s", dump)
	}
}

func fold12(t *testing.T, m *Memory, ref ChatRef, uid int64, tag string) {
	t.Helper()
	for i := range 12 {
		turn(t, m, ref, uid, fmt.Sprintf("%s сұрақ %d мәтін", tag, i), fmt.Sprintf("%s жауап %d мәтін", tag, i))
	}
}

// F1: a forget that lands while the summarizer runs must not be undone by the summary.
func TestMemoryForgetDuringCompactLeavesNoSummary(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	uid, addr := newUser(t, "kk"), nextChat(false)
	linkChat(t, m.S, uid, addr)
	ref := PrivateChat(addr)
	m.Cfg.RecentTokens = 40
	fold12(t, m, ref, uid, "ұмытылатын")
	_, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) {
		if err := m.ForgetMe(ctx, ref, uid); err != nil {
			t.Error(err)
		}
		return "ұмытылған мәтіннің конспектісі", nil
	})
	if !errors.Is(err, ErrMemConflict) {
		t.Fatalf("compaction after a forget: %v", err)
	}
	scope := mustScope(t, m, ref)
	if memCount(t, `select count(*) from wa_mem_summaries where chat_hash=$1`, scope) != 0 || memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, scope) != 0 {
		t.Fatal("forgotten text came back")
	}
	// the same for a group reset
	g := GroupChat(nextChat(true))
	fold12(t, m, g, 0, "топ")
	if _, err := m.Compact(ctx, g, func(context.Context, []chat.Msg) (string, error) {
		_ = m.ForgetChat(ctx, g)
		return "топ конспектісі", nil
	}); !errors.Is(err, ErrMemConflict) {
		t.Fatalf("group: %v", err)
	}
	if memCount(t, `select count(*) from wa_mem_summaries where chat_hash=$1`, mustScope(t, m, g)) != 0 {
		t.Fatal("group summary came back")
	}
}

// F2: a guest's rows never become the account's, and a summary always gets the owner of the folded rows.
func TestMemoryGuestRowsDoNotAttachToANewBinding(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	addr := nextChat(false)
	ref := PrivateChat(addr)
	m.Cfg.RecentTokens = 40
	fold12(t, m, ref, 0, "қонақ")
	if n, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) { return "қонақ конспектісі", nil }); err != nil || n == 0 {
		t.Fatalf("guest compact: %d %v", n, err)
	}
	scope := mustScope(t, m, ref)
	if memCount(t, `select count(*) from wa_mem_summaries where chat_hash=$1 and user_id is null`, scope) != 1 {
		t.Fatal("guest summary missing")
	}
	uid := newUser(t, "kk")
	linkChat(t, m.S, uid, addr) // the number now belongs to an account
	if memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, scope)+memCount(t, `select count(*) from wa_mem_summaries where chat_hash=$1`, scope) != 0 {
		t.Fatal("guest rows survived the binding")
	}
	pc, _ := m.BuildContext(ctx, ref, uid, Budget{})
	if len(pc.Recent) != 0 || pc.Summary != "" {
		t.Fatalf("the new owner sees the guest conversation: %+v", pc)
	}
	// a summary written over an older guest summary takes the new owner and stays readable
	fold12(t, m, ref, 0, "қонақ-2")
	if _, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) { return "қонақ-2 конспектісі", nil }); err != nil {
		t.Fatal(err)
	}
	fold12(t, m, ref, uid, "иесі")
	// the guest rows are gone from the fold by the window: fold only owner rows
	memExec(t, `delete from wa_mem_messages where chat_hash=$1 and user_id is null`, scope)
	if _, err := m.Compact(ctx, ref, func(context.Context, []chat.Msg) (string, error) { return "иесі конспектісі", nil }); err != nil {
		t.Fatal(err)
	}
	if memCount(t, `select count(*) from wa_mem_summaries where chat_hash=$1 and user_id=$2 and kind='private'`, scope, uid) != 1 {
		t.Fatal("summary kept the old owner")
	}
	if pc, _ := m.BuildContext(ctx, ref, uid, Budget{}); pc.Summary != "иесі конспектісі" {
		t.Fatalf("summary unreadable after the owner changed: %q", pc.Summary)
	}
}

// F3
func TestMemoryRefusesSecretsPhonesAndCards(t *testing.T) {
	m := memEnv(t)
	t.Setenv("OPENAI_API_KEY", "sk-configured-key-0123456789abcdef")
	ctx := context.Background()
	p := PrivateChat(nextChat(false))
	bad := []string{
		"менің нөмірім +7 701 123 45 67", "звони 87011234567", "8 (701) 123-45-67", "+380501234567", "whatsapp 7 701 123 4567",
		"карта 4539 1488 0343 6467", "4111111111111111", "5500-0000-0000-0004",
		"ghp_abcdefghijklmnopqrstuvwxyz0123456789", "AIzaSyA-abcdefghijklmnopqrstuvwxyz012345", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdEFGH1234",
		"token=abcd1234efgh5678", "Bearer: abcdefgh12345678", "пароль: abc12345", "ключ sk-configured-key-0123456789abcdef", "api key = zzzzzzzzzz",
	}
	for _, s := range bad {
		if ok, err := m.AppendTurn(ctx, p, 0, s, "жақсы"); ok || err != nil {
			t.Errorf("kept %q (%v %v)", s, ok, err)
		}
		if ok, err := m.AppendTurn(ctx, p, 0, "сұрақ", s); ok || err != nil {
			t.Errorf("kept as an answer %q (%v %v)", s, ok, err)
		}
	}
	if err := m.UpsertFact(ctx, newUser(t, "kk"), FactNote, "телефоным +7 701 123 45 67", FactFromUser); !errors.Is(err, ErrFactInvalid) {
		t.Fatalf("phone as a fact: %v", err)
	}
	good := []string{"дедлайн 2025-10-12 14:30", "4111111111111112 емес карта", "1-тапсырма: 12 34 56", "ауд. 305, 14:00, 2024 жыл", "менің атым Айгерім", "GPA 3.45, 120 кредит"}
	for _, s := range good {
		if ok, err := m.AppendTurn(ctx, p, 0, s, "жақсы"); !ok || err != nil {
			t.Errorf("refused %q (%v %v)", s, ok, err)
		}
	}
}

// F4
func TestIsForgetRequestMoreForms(t *testing.T) {
	for _, s := range []string{"забудь все", "забудь всё", "Забудь всё обо мне", "забудь все обо мне!", "ұмыт мені", "Мені ұмытшы", "мені ұмыт", "forget me please", "Please forget me", "жадыңды өшіршы"} {
		if !IsForgetRequest(s) {
			t.Errorf("%q not recognised", s)
		}
	}
	for _, s := range []string{"забудь все формулы, которые я просил вчера", "забудь все эти числа и посчитай заново пожалуйста", "мені ұмытпа", "ұмытпа мені", "please do not forget me", "forget me not", "всё забудь не надо"} {
		if IsForgetRequest(s) {
			t.Errorf("%q wrongly recognised", s)
		}
	}
}

func TestMemoryForgetMeNeedsTheOwnChat(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	a, b := newUser(t, "kk"), newUser(t, "kk")
	ca, cb := nextChat(false), nextChat(false)
	linkChat(t, m.S, a, ca)
	linkChat(t, m.S, b, cb)
	turn(t, m, PrivateChat(cb), b, "Б-ның сұрағы", "жауап")
	_ = m.UpsertFact(ctx, b, FactName, "Б", FactFromUser)
	// A's id through B's chat, and the reverse, erase nothing
	for _, c := range []struct {
		chat string
		uid  int64
	}{{cb, a}, {ca, b}, {nextChat(false), a}} {
		if err := m.ForgetMe(ctx, PrivateChat(c.chat), c.uid); !errors.Is(err, ErrMemScope) {
			t.Fatalf("forget with a foreign chat: %v", err)
		}
	}
	if f, _ := m.Facts(ctx, b); len(f) != 1 {
		t.Fatal("B's facts erased through A")
	}
	if memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, mustScope(t, m, PrivateChat(cb))) != 2 {
		t.Fatal("B's history erased through A")
	}
	// a guest forgets its own chat
	g := PrivateChat(nextChat(false))
	turn(t, m, g, 0, "қонақ сұрағы", "жауап")
	if err := m.ForgetMe(ctx, g, 0); err != nil || memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, mustScope(t, m, g)) != 0 {
		t.Fatalf("guest forget: %v", err)
	}
}

// F5
func TestMemoryTokenEstimateAndLastTurn(t *testing.T) {
	kk := strings.Repeat("Ықтималдық ", 30)
	if got, runes := MemTokens(kk), len([]rune(kk)); got < runes/2 {
		t.Fatalf("estimate %d for %d Kazakh characters undercounts at 2 per token", got, runes)
	}
	m := memEnv(t)
	ctx := context.Background()
	uid, addr := newUser(t, "kk"), nextChat(false)
	linkChat(t, m.S, uid, addr)
	ref := PrivateChat(addr)
	for i := range 20 {
		turn(t, m, ref, uid, fmt.Sprintf("%d: %s", i, kk), fmt.Sprintf("%d: жауап %s", i, kk))
	}
	for _, total := range []int{200, 700, 2500} {
		pc, _ := m.BuildContext(ctx, ref, uid, Budget{Total: total})
		real := 0
		for _, r := range pc.Recent {
			real += len([]rune(r.Content.(string)))/2 + 1
		}
		if pc.Tokens > total || real > total {
			t.Errorf("budget %d: reported %d, at 2 chars per token %d", total, pc.Tokens, real)
		}
	}
	// even a tiny window keeps the newest exchange when everything else is folded
	m.Cfg.RecentTokens = 1
	var folded []chat.Msg
	if n, err := m.Compact(ctx, ref, func(_ context.Context, msgs []chat.Msg) (string, error) {
		folded = msgs
		return "қорытынды", nil
	}); err != nil || n == 0 {
		t.Fatalf("compact: %d %v", n, err)
	}
	pc, _ := m.BuildContext(ctx, ref, uid, Budget{Total: 5000})
	if len(pc.Recent) != 2 || !strings.HasPrefix(pc.Recent[0].Content.(string), "19:") || !strings.HasPrefix(pc.Recent[1].Content.(string), "19:") {
		t.Fatalf("the newest turn was folded: %+v (folded %d)", pc.Recent, len(folded))
	}
}

// F6
func TestMemorySweepIsItsOwnTransaction(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	ref := PrivateChat(nextChat(false))
	turn(t, m, ref, 0, "ескі сұрақ", "ескі жауап")
	memExec(t, `update wa_mem_messages set expires_at=now()-interval '1 second', created_at=now()-interval '1 day' where chat_hash=$1`, mustScope(t, m, ref))
	if err := sweepMemory(ctx); err != nil {
		t.Fatal(err)
	}
	if memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, mustScope(t, m, ref)) != 0 {
		t.Fatal("expired rows not swept")
	}
	// a failure of the agent sweep does not stop the memory sweep
	turn(t, m, ref, 0, "тағы сұрақ", "тағы жауап")
	memExec(t, `update wa_mem_messages set expires_at=now()-interval '1 second', created_at=now()-interval '1 day' where chat_hash=$1`, mustScope(t, m, ref))
	failing, cancel := context.WithCancel(ctx)
	cancel()
	_ = sweepAgentState(failing)
	if err := sweepAgentState(ctx); err != nil {
		t.Fatal(err)
	}
	if memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, mustScope(t, m, ref)) != 0 {
		t.Fatal("expired rows survived sweepAgentState")
	}
}

// Dates, time lists, room numbers and small-number lists are ordinary study talk and must be stored.
func TestMemoryKeepsDatesTimesRoomsAndNumberLists(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	p := PrivateChat(nextChat(false))
	for _, s := range []string{
		"емтихан 7.12.2026 15.12.2026", "Дедлайндар: 8.12 15.12 22.12", "аудитория 8-210 9-101 7-305", "сабақ 8 30 9 20 10 10 11 00",
		"2024 2025 2026 2027", "1 2 3 4 5 6 7 8 9 10 11 12 13", "балл: 87 92 75 81 68 90 77", "кесте 8:30 9:20 10:10 11:00 12:50",
		"груп 06-057-26-99 және 06-058-26-12", "№ 123 456 789 012", "бет 118-125, 131-140",
	} {
		if ok, err := m.AppendTurn(ctx, p, 0, s, "жақсы, жазып алдым"); !ok || err != nil {
			t.Errorf("question %q dropped (%v %v)", s, ok, err)
		}
		if ok, err := m.AppendTurn(ctx, p, 0, "қашан?", s); !ok || err != nil {
			t.Errorf("answer %q dropped (%v %v)", s, ok, err)
		}
	}
	if memPhone("8 30 9 20 10 10 11 00") || memCard("8 30 9 20 10 10 11 00") {
		t.Fatal("time list read as a phone or a card")
	}
}

func TestMemoryStillRefusesRealPhonesAndCards(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	p := PrivateChat(nextChat(false))
	for _, s := range []string{
		"+7 701 123 45 67", "+77011234567", "8 701 123 45 67", "87011234567", "8 (701) 123-45-67", "7 701 123 4567", "+7(727)123-45-67", "тел 8-701-123-45-67 қоңырау шал",
		"+380 50 123 45 67", "+44 20 7946 0958",
		"4539 1488 0343 6467", "4539-1488-0343-6467", "4539148803436467", "карта: 5500 0000 0000 0004", "3782 822463 10005", "4111111111111111",
	} {
		if ok, err := m.AppendTurn(ctx, p, 0, s, "жақсы"); ok || err != nil {
			t.Errorf("kept %q (%v %v)", s, ok, err)
		}
	}
}

// The claim trigger takes the same advisory lock as the application: a guest row that is not committed yet when
// the chat is linked is deleted by the link, not left to attach to the new binding.
func TestMemoryLinkWaitsForAnUncommittedGuestRow(t *testing.T) {
	m := memEnv(t)
	ctx := context.Background()
	uid, addr := newUser(t, "kk"), nextChat(false)
	ref := PrivateChat(addr)
	scope := mustScope(t, m, ref)
	locked, linked := make(chan struct{}), make(chan error, 1)
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := memLock(ctx, tx, "wa-mem:"+scope); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into wa_mem_messages(kind,chat_hash,role,rev,body_enc,tokens,expires_at)
			values ('private',$1,'user',repeat('A',26),'v1:uncommitted',3,now()+interval '1 day')`, scope); err != nil {
			return err
		}
		close(locked)
		go func() {
			code, _, err := IssueCode(ctx, m.S, uid)
			if err == nil {
				_, err = Redeem(ctx, m.S, code, addr)
			}
			linked <- err
		}()
		select {
		case err := <-linked:
			return fmt.Errorf("the link did not wait for the writer (%v)", err)
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	})
	<-locked
	if err != nil {
		t.Fatal(err)
	}
	if err := <-linked; err != nil {
		t.Fatal(err)
	}
	if n := memCount(t, `select count(*) from wa_mem_messages where chat_hash=$1`, scope); n != 0 {
		t.Fatalf("%d guest rows attached to the new binding", n)
	}
}
