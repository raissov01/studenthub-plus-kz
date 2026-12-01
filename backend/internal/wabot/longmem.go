package wabot

// Durable conversation memory (docs/WA_MEMORY.md): the history of one chat in Postgres, encrypted, with a folded
// summary of the older part, plus the prompt window built from it. It is independent of memory.go (the in-process
// cache), group_context.go (the group's 30-minute prompt window) and wa_agent_threads (the agent's checkpoint).

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// MemKind separates the two kinds of chat. They never share rows, hashes or facts.
type MemKind string

const (
	MemPrivate MemKind = "private"
	MemGroup   MemKind = "group"
)

var (
	ErrMemKey      = errors.New("wabot memory: no data key")
	ErrMemScope    = errors.New("wabot memory: bad chat for this kind")
	ErrMemConflict = errors.New("wabot memory: summary changed concurrently")
	ErrFactLimit   = errors.New("wabot memory: fact limit reached")
	ErrFactInvalid = errors.New("wabot memory: invalid fact")
)

// ChatRef names a chat by its WhatsApp id; only a keyed hash of it is stored.
type ChatRef struct {
	Kind    MemKind
	Address string
}

func PrivateChat(address string) ChatRef { return ChatRef{MemPrivate, address} }
func GroupChat(address string) ChatRef   { return ChatRef{MemGroup, address} }

// MemoryConfig: every bound is a field, the retention is an environment setting.
type MemoryConfig struct {
	PrivateRetention time.Duration // WA_MEMORY_PRIVATE_DAYS, 30
	GroupRetention   time.Duration // WA_MEMORY_GROUP_DAYS, 7
	MaxPrivate       int           // WA_MEMORY_MAX_PRIVATE_MESSAGES, 200 rows per chat
	MaxGroup         int           // WA_MEMORY_MAX_GROUP_MESSAGES, 100 rows per chat
	MaxMessageRunes  int           // longer messages are cut
	RecentTokens     int           // the verbatim window Compact leaves unfolded
	MinFold          int           // Compact folds nothing below this many old messages
	SummaryRunes     int
	MaxFacts         int // per user
	MaxFactRunes     int
}

func LoadMemoryConfig() MemoryConfig {
	return MemoryConfig{
		PrivateRetention: time.Duration(max(1, config.Int("WA_MEMORY_PRIVATE_DAYS", 30))) * 24 * time.Hour,
		GroupRetention:   time.Duration(max(1, config.Int("WA_MEMORY_GROUP_DAYS", 7))) * 24 * time.Hour,
		MaxPrivate:       max(10, config.Int("WA_MEMORY_MAX_PRIVATE_MESSAGES", 200)),
		MaxGroup:         max(10, config.Int("WA_MEMORY_MAX_GROUP_MESSAGES", 100)),
		MaxMessageRunes:  4000,
		RecentTokens:     1200,
		MinFold:          6,
		SummaryRunes:     2000,
		MaxFacts:         50,
		MaxFactRunes:     300,
	}
}

// Summarizer folds messages into a summary. The first message may be a «system» one carrying the previous summary.
// It is the only place a model would be called; this package never imports one.
type Summarizer func(ctx context.Context, msgs []chat.Msg) (string, error)

type Memory struct {
	S   Settings
	Cfg MemoryConfig
	Now func() time.Time
}

func NewMemory(s Settings) *Memory { return &Memory{S: s, Cfg: LoadMemoryConfig(), Now: time.Now} }

// MemTokens is the cheap token estimate used for every budget. It is deliberately pessimistic: Kazakh Cyrillic runs
// about 2 characters per token, so the estimate never undercounts it.
func MemTokens(s string) int { return (utf8.RuneCountInString(s)+1)/2 + 4 }

func (m *Memory) scope(ref ChatRef) (string, error) {
	if len(m.S.Key) != 32 {
		return "", ErrMemKey
	}
	a := NormalizeChat(ref.Address)
	group := strings.HasSuffix(a, "@g.us")
	switch {
	case a == "", ref.Kind == MemPrivate && group, ref.Kind == MemGroup && !group:
		return "", ErrMemScope
	case ref.Kind == MemGroup:
		return m.S.HashHex("mem-group", a), nil
	case ref.Kind == MemPrivate:
		return m.S.HashHex("chat", a), nil // the same 24 hex as wa_links.agent_chat_hash
	}
	return "", ErrMemScope
}

func (m *Memory) retention(k MemKind) time.Duration {
	if k == MemGroup {
		return m.Cfg.GroupRetention
	}
	return m.Cfg.PrivateRetention
}

// A row's key depends on its chat and its own revision, so ciphertext moved to another row or chat does not open.
func (m *Memory) rowCipher(label, scope, rev string) Settings {
	return Settings{Key: m.S.Hash(label, scope+"\x00"+rev)}
}

func memLock(ctx context.Context, tx pgx.Tx, name string) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,0))`, name)
	return err
}

func clip(s string, runes int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	return string([]rune(s)[:runes])
}

// memSecret: text that must never be kept, whatever the chat: passwords, keys and tokens (also the bot's own configured
// ones), phone numbers and card numbers.
func memSecret(text string) bool {
	if !utf8.ValidString(text) || HasControl(text) {
		return true
	}
	t := Normalize(text)
	return disclosesSecret(t) || MentionsPassword(t) || groupContextCredential.MatchString(t) || memToken.MatchString(t) ||
		memPhone(t) || memCard(t)
}

var memToken = regexp.MustCompile(`\b(?:ghp|gho|ghs|github_pat)_[A-Za-z0-9_]{20,}|\bAIza[0-9A-Za-z_-]{30,}|\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}` +
	`|\bxox[abp]-[A-Za-z0-9-]{10,}|\bAKIA[0-9A-Z]{16}\b|(?i:\b(?:token|secret|bearer)\s*[:=]\s*[A-Za-z0-9._-]{8,})`)

// A Kazakh number: +7 / 8 / 7, then 10 digits grouped like a phone («701 123 45 67», «(701) 123-45-67», «7011234567»);
// separators are spaces, dashes and the brackets, never dots. Any «+» number of 10-15 digits is a phone too.
// Dates («7.12.2026»), lists of times («8 30 9 20») and room numbers («8-210 9-101») do not group like this.
var memPhoneKZ = regexp.MustCompile(`(?:\+7|\b[78])[ -]?(?:\(\d{3}\)|\d{3})[ -]?\d{3}[ -]?\d{2}[ -]?\d{2}\b`)
var memPhonePlus = regexp.MustCompile(`\+\d[\d ()-]{8,}\d`)

func memPhone(t string) bool {
	if memPhoneKZ.MatchString(t) {
		return true
	}
	for _, m := range memPhonePlus.FindAllString(t, -1) {
		n := 0
		for _, r := range m {
			if r >= '0' && r <= '9' {
				n++
			}
		}
		if n >= 10 && n <= 15 {
			return true
		}
	}
	return false
}

// A card number is one whole group: 4-4-4-4 or 4-6-5 with spaces or dashes, or 13-19 digits without separators,
// and it passes Luhn. A list of small numbers separated by spaces is never one; neither is a list of years.
var memCardRe = regexp.MustCompile(`\b(?:\d{4}(?:[ -]\d{4}){3}|\d{4}[ -]\d{6}[ -]\d{5}|\d{13,19})\b`)

func memCard(t string) bool {
	for _, m := range memCardRe.FindAllString(t, -1) {
		var d []int
		years := true
		for _, r := range m {
			if r >= '0' && r <= '9' {
				d = append(d, int(r-'0'))
			}
		}
		for _, g := range strings.FieldsFunc(m, func(r rune) bool { return r == ' ' || r == '-' }) {
			if len(g) != 4 || (g[:2] != "19" && g[:2] != "20") {
				years = false
			}
		}
		if years {
			continue
		}
		sum := 0
		for i := range d {
			v := d[len(d)-1-i]
			if i%2 == 1 {
				if v *= 2; v > 9 {
					v -= 9
				}
			}
			sum += v
		}
		if sum%10 == 0 {
			return true
		}
	}
	return false
}

type memRow struct {
	id     int64
	userID int64
	role   string
	text   string
	tokens int
}

// AppendTurn stores a question and its answer. userID is the linked account of a private chat (0: a guest); a group
// row never carries a user. Text that must not be kept is skipped (stored false), not an error.
func (m *Memory) AppendTurn(ctx context.Context, ref ChatRef, userID int64, question, answer string) (stored bool, err error) {
	return m.append(ctx, ref, userID, []chat.Msg{{Role: "user", Content: question}, {Role: "assistant", Content: answer}})
}

// AppendMessage stores one message of the given role («user» or «assistant»).
func (m *Memory) AppendMessage(ctx context.Context, ref ChatRef, userID int64, role, text string) (bool, error) {
	return m.append(ctx, ref, userID, []chat.Msg{{Role: role, Content: text}})
}

func (m *Memory) append(ctx context.Context, ref ChatRef, userID int64, msgs []chat.Msg) (bool, error) {
	scope, err := m.scope(ref)
	if err != nil {
		return false, err
	}
	if ref.Kind == MemGroup || userID < 0 {
		userID = 0
	}
	type item struct {
		role, text string
	}
	var items []item
	for _, msg := range msgs {
		text, _ := msg.Content.(string)
		text = clip(text, m.Cfg.MaxMessageRunes)
		if (msg.Role != "user" && msg.Role != "assistant") || text == "" || memSecret(text) {
			return false, nil
		}
		// A group keeps only what the group may read about itself: no identifiers, contacts or other people's data.
		if ref.Kind == MemGroup && (!groupContextTextOK(text) || (msg.Role == "assistant" && groupContextRefusal.MatchString(Normalize(text)))) {
			return false, nil
		}
		items = append(items, item{msg.Role, text})
	}
	if len(items) == 0 {
		return false, nil
	}
	now := m.Now()
	expires := now.Add(m.retention(ref.Kind))
	limit := m.Cfg.MaxPrivate
	if ref.Kind == MemGroup {
		limit = m.Cfg.MaxGroup
	}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if err := memLock(ctx, tx, "wa-mem:"+scope); err != nil {
			return err
		}
		for _, it := range items {
			rev := rand.Text()
			sealed, err := m.rowCipher("wa-mem-msg", scope, rev).Seal(userID, it.text)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into wa_mem_messages(kind,chat_hash,user_id,role,rev,body_enc,tokens,created_at,expires_at)
				values ($1,$2,nullif($3::bigint,0),$4,$5,$6,$7,$8,$9)`,
				string(ref.Kind), scope, userID, it.role, rev, sealed, min(MemTokens(it.text), 10000), now, expires); err != nil {
				return err
			}
		}
		// A chat that was never compacted is bounded anyway: the oldest rows go first.
		_, err := tx.Exec(ctx, `delete from wa_mem_messages where id in
			(select id from wa_mem_messages where chat_hash=$1 order by id desc offset $2)`, scope, limit)
		return err
	})
	return err == nil, err
}

func (m *Memory) rows(ctx context.Context, scope string) ([]memRow, error) {
	pool, err := db.Pool(ctx)
	if err != nil {
		return nil, err
	}
	r, err := pool.Query(ctx, `select id, coalesce(user_id,0), role, rev, body_enc, tokens from wa_mem_messages
		where chat_hash=$1 and expires_at > now() order by id`, scope)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []memRow
	for r.Next() {
		var row memRow
		var rev, sealed string
		if err := r.Scan(&row.id, &row.userID, &row.role, &rev, &sealed, &row.tokens); err != nil {
			return nil, err
		}
		text, err := m.rowCipher("wa-mem-msg", scope, rev).Open(row.userID, sealed)
		if err != nil {
			continue // a row that does not open is never shown
		}
		row.text = text
		out = append(out, row)
	}
	return out, r.Err()
}

type memSummary struct {
	text, rev string
	through   int64
	userID    int64
}

func (m *Memory) summary(ctx context.Context, scope string) (memSummary, error) {
	var s memSummary
	var sealed string
	err := db.QueryRow(ctx, `select rev, summary_enc, covered_through, coalesce(user_id,0) from wa_mem_summaries
		where chat_hash=$1 and expires_at > now()`, scope).Scan(&s.rev, &sealed, &s.through, &s.userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return memSummary{}, nil
	}
	if err != nil {
		return memSummary{}, err
	}
	text, err := m.rowCipher("wa-mem-sum", scope, s.rev).Open(s.userID, sealed)
	if err != nil {
		return memSummary{rev: s.rev}, nil
	}
	s.text = text
	return s, nil
}

// Compact folds everything older than the verbatim window into the summary, through sum, and deletes the folded
// rows. It returns how many messages were folded. A concurrent compaction of the same chat gets ErrMemConflict
// and changes nothing; messages appended meanwhile are never touched.
func (m *Memory) Compact(ctx context.Context, ref ChatRef, sum Summarizer) (int, error) {
	scope, err := m.scope(ref)
	if err != nil {
		return 0, err
	}
	rows, err := m.rows(ctx, scope)
	if err != nil {
		return 0, err
	}
	prev, err := m.summary(ctx, scope)
	if err != nil {
		return 0, err
	}
	keep, tokens := len(rows), 0
	for keep > 0 && tokens+rows[keep-1].tokens <= m.Cfg.RecentTokens {
		keep--
		tokens += rows[keep].tokens
	}
	for keep < len(rows) && rows[keep].role != "user" { // the window starts with a question
		keep++
	}
	// the newest exchange always stays verbatim
	lastUser := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].role == "user" {
			lastUser = i
			break
		}
	}
	keep = min(keep, lastUser)
	if keep < m.Cfg.MinFold || keep <= 0 {
		return 0, nil
	}
	fold := rows[:keep]
	var in []chat.Msg
	if prev.text != "" {
		in = append(in, chat.Msg{Role: "system", Content: "Previous summary:\n" + prev.text})
	}
	for _, r := range fold {
		in = append(in, chat.Msg{Role: r.role, Content: r.text})
	}
	out, err := sum(ctx, in)
	if err != nil {
		return 0, err
	}
	out = clip(out, m.Cfg.SummaryRunes)
	if out != "" && (memSecret(out) || (ref.Kind == MemGroup && !groupContextTextOK(out))) {
		out = "" // an unsafe summary is dropped; the folded rows still go
	}
	lastID, userID := fold[len(fold)-1].id, fold[0].userID
	foldIDs := make([]int64, len(fold))
	for i, r := range fold {
		foldIDs[i] = r.id
	}
	if ref.Kind == MemGroup {
		userID = 0
	}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if err := memLock(ctx, tx, "wa-mem:"+scope); err != nil {
			return err
		}
		var rev string
		err := tx.QueryRow(ctx, `select rev from wa_mem_summaries where chat_hash=$1`, scope).Scan(&rev)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if rev != prev.rev {
			return ErrMemConflict
		}
		// A forget, an expiry or another compaction removed rows while the summarizer ran: the summary would
		// preserve text that no longer exists. Write nothing.
		var alive int
		if err := tx.QueryRow(ctx, `select count(*) from wa_mem_messages where chat_hash=$1 and id = any($2::bigint[])`, scope, foldIDs).Scan(&alive); err != nil {
			return err
		}
		if alive != len(foldIDs) {
			return ErrMemConflict
		}
		if out == "" {
			if _, err := tx.Exec(ctx, `delete from wa_mem_summaries where chat_hash=$1`, scope); err != nil {
				return err
			}
		} else {
			nrev := rand.Text()
			sealed, err := m.rowCipher("wa-mem-sum", scope, nrev).Seal(userID, out)
			if err != nil {
				return err
			}
			now := m.Now()
			if _, err := tx.Exec(ctx, `insert into wa_mem_summaries(chat_hash,kind,user_id,rev,summary_enc,covered_through,folded,updated_at,expires_at)
				values ($1,$2,nullif($3::bigint,0),$4,$5,$6,$7,$8,$9)
				on conflict (chat_hash) do update set kind=excluded.kind, user_id=excluded.user_id, rev=excluded.rev, summary_enc=excluded.summary_enc,
				covered_through=excluded.covered_through, folded=wa_mem_summaries.folded+excluded.folded,
				updated_at=excluded.updated_at, expires_at=excluded.expires_at`,
				scope, string(ref.Kind), userID, nrev, sealed, lastID, len(fold), now, now.Add(m.retention(ref.Kind))); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `delete from wa_mem_messages where chat_hash=$1 and id <= $2`, scope, lastID)
		return err
	})
	if err != nil {
		return 0, err
	}
	return len(fold), nil
}

// Budget is the token allowance of the memory part of a prompt. Facts take at most a quarter, the summary at most
// a third; the rest holds the newest messages that fit whole.
type Budget struct{ Total int }

const DefaultMemoryBudget = 2000

// PromptContext is what a planner puts into the prompt.
type PromptContext struct {
	Summary string
	Recent  []chat.Msg
	Facts   []Fact
	Tokens  int // estimated size of all three parts
}

// BuildContext reads the window of a chat. Facts come only for a private chat and only when userID is the account
// linked to exactly this chat; a group, a guest or a mismatched user gets none.
func (m *Memory) BuildContext(ctx context.Context, ref ChatRef, userID int64, b Budget) (PromptContext, error) {
	var pc PromptContext
	scope, err := m.scope(ref)
	if err != nil {
		return pc, err
	}
	total := b.Total
	if total <= 0 {
		total = DefaultMemoryBudget
	}
	if ref.Kind == MemPrivate && userID > 0 {
		var ok bool
		if err := db.QueryRow(ctx, `select exists(select 1 from wa_links where user_id=$1 and agent_chat_hash=$2)`, userID, scope).Scan(&ok); err != nil {
			return pc, err
		}
		if ok {
			facts, err := m.Facts(ctx, userID)
			if err != nil {
				return pc, err
			}
			used := 0
			for _, f := range facts {
				t := MemTokens(f.Key + ": " + f.Value)
				if used+t > total/4 {
					break
				}
				used += t
				pc.Facts = append(pc.Facts, f)
			}
			pc.Tokens += used
		}
	}
	if s, err := m.summary(ctx, scope); err != nil {
		return pc, err
	} else if s.text != "" {
		room := min(total/3, total-pc.Tokens)
		if room > 8 {
			text := s.text
			if MemTokens(text) > room {
				text = clip(text, max(0, (room-4)*2))
			}
			pc.Summary = text
			pc.Tokens += MemTokens(text)
		}
	}
	rows, err := m.rows(ctx, scope)
	if err != nil {
		return pc, err
	}
	left := total - pc.Tokens
	start := len(rows)
	for start > 0 && rows[start-1].tokens <= left {
		start--
		left -= rows[start].tokens
	}
	for start < len(rows) && rows[start].role != "user" {
		left += rows[start].tokens
		start++
	}
	for _, r := range rows[start:] {
		pc.Recent = append(pc.Recent, chat.Msg{Role: r.role, Content: r.text})
	}
	pc.Tokens = total - left
	return pc, nil
}

// Render is the plain text of facts and summary for a system prompt (the recent turns go in as messages).
func (p PromptContext) Render() string {
	var b strings.Builder
	if len(p.Facts) > 0 {
		b.WriteString("Known about the user:\n")
		for _, f := range p.Facts {
			fmt.Fprintf(&b, "- %s: %s\n", f.Key, f.Value)
		}
	}
	if p.Summary != "" {
		b.WriteString("Earlier in this chat:\n" + p.Summary + "\n")
	}
	return b.String()
}

// ForgetChat erases the history and summary of one chat (a group admin's reset, a stopped chat).
func (m *Memory) ForgetChat(ctx context.Context, ref ChatRef) error {
	scope, err := m.scope(ref)
	if err != nil {
		return err
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if err := memLock(ctx, tx, "wa-mem:"+scope); err != nil {
			return err
		}
		return forgetScope(ctx, tx, scope, 0)
	})
}

func forgetScope(ctx context.Context, tx pgx.Tx, scope string, userID int64) error {
	for _, q := range []string{`delete from wa_mem_messages where chat_hash=$1 or ($2 > 0 and user_id=$2)`,
		`delete from wa_mem_summaries where chat_hash=$1 or ($2 > 0 and user_id=$2)`} {
		if _, err := tx.Exec(ctx, q, scope, userID); err != nil {
			return err
		}
	}
	return nil
}

// ForgetMe is «мені ұмыт» / «жадыңды өшір» in a private chat: every message and summary of the chat and of the
// account, and every fact. The turn that asked for it must not be appended afterwards.
func (m *Memory) ForgetMe(ctx context.Context, ref ChatRef, userID int64) error {
	if ref.Kind != MemPrivate {
		return ErrMemScope
	}
	scope, err := m.scope(ref)
	if err != nil {
		return err
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if err := memLock(ctx, tx, "wa-mem:"+scope); err != nil {
			return err
		}
		if userID > 0 {
			var linked bool
			if err := tx.QueryRow(ctx, `select exists(select 1 from wa_links where user_id=$1 and agent_chat_hash=$2)`, userID, scope).Scan(&linked); err != nil {
				return err
			}
			if !linked {
				return ErrMemScope // an account may only erase through its own chat
			}
			if err := memLock(ctx, tx, fmt.Sprintf("wa-mem-facts:%d", userID)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `delete from wa_mem_facts where user_id=$1`, userID); err != nil {
				return err
			}
		}
		return forgetScope(ctx, tx, scope, userID)
	})
}

// sweepMemory removes expired rows in bounded passes (called from sweepAgentState).
func sweepMemory(ctx context.Context) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		return sweepMemoryTx(ctx, tx)
	})
}

func sweepMemoryTx(ctx context.Context, tx pgx.Tx) error {
	for _, q := range []string{
		`delete from wa_mem_messages where id in (select id from wa_mem_messages where expires_at <= now() order by expires_at limit 1000 for update skip locked)`,
		`delete from wa_mem_summaries where chat_hash in (select chat_hash from wa_mem_summaries where expires_at <= now() order by expires_at limit 256 for update skip locked)`,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
