package wabot

import (
	"context"
	"crypto/rand"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// The keys the assistant is expected to use; any other key of the same shape is a free one. «note» is the short
// free-text entry.
const (
	FactName      = "name"
	FactGroup     = "group"
	FactLanguage  = "language"
	FactSubjects  = "subjects"
	FactPrefs     = "preferences"
	FactNote      = "note"
	FactFromUser  = "user"    // the student said it
	FactFromAgent = "agent"   // the assistant inferred it
	FactFromAcct  = "account" // copied from the SIVA account
	FactFromImp   = "import"
)

var reFactKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// Fact is one remembered thing about an account. Source says where it came from, UpdatedAt when.
type Fact struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Source    string    `json:"source"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (m *Memory) factCipher(userID int64, key, rev string) Settings {
	return m.rowCipher("wa-mem-fact", fmt.Sprintf("%d:%s", userID, key), rev)
}

// UpsertFact stores or replaces one fact of an account. The 51st distinct key is refused with ErrFactLimit; the
// check and the insert run under one lock per user, so parallel writers cannot overshoot.
func (m *Memory) UpsertFact(ctx context.Context, userID int64, key, value, source string) error {
	if len(m.S.Key) != 32 {
		return ErrMemKey
	}
	value = strings.TrimSpace(Normalize(value))
	switch source {
	case FactFromUser, FactFromAgent, FactFromAcct, FactFromImp:
	default:
		return ErrFactInvalid
	}
	if userID <= 0 || !reFactKey.MatchString(key) || value == "" || utf8.RuneCountInString(value) > m.Cfg.MaxFactRunes ||
		memSecret(value) || strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) && r != ' ' }) >= 0 {
		return ErrFactInvalid
	}
	rev := rand.Text()
	sealed, err := m.factCipher(userID, key, rev).Seal(userID, value)
	if err != nil {
		return err
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if err := memLock(ctx, tx, fmt.Sprintf("wa-mem-facts:%d", userID)); err != nil {
			return err
		}
		var exists bool
		var n int
		if err := tx.QueryRow(ctx, `select exists(select 1 from wa_mem_facts where user_id=$1 and key=$2), count(*) from wa_mem_facts where user_id=$1`,
			userID, key).Scan(&exists, &n); err != nil {
			return err
		}
		if !exists && n >= m.Cfg.MaxFacts {
			return ErrFactLimit
		}
		_, err := tx.Exec(ctx, `insert into wa_mem_facts(user_id,key,rev,value_enc,source) values ($1,$2,$3,$4,$5)
			on conflict (user_id,key) do update set rev=excluded.rev, value_enc=excluded.value_enc, source=excluded.source, updated_at=now()`,
			userID, key, rev, sealed, source)
		return err
	})
}

// Facts lists the account's facts by key. A row that does not open is left out.
func (m *Memory) Facts(ctx context.Context, userID int64) ([]Fact, error) {
	if len(m.S.Key) != 32 {
		return nil, ErrMemKey
	}
	pool, err := db.Pool(ctx)
	if err != nil {
		return nil, err
	}
	r, err := pool.Query(ctx, `select key, rev, value_enc, source, updated_at from wa_mem_facts where user_id=$1 order by key`, userID)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []Fact
	for r.Next() {
		var f Fact
		var rev, sealed string
		if err := r.Scan(&f.Key, &rev, &sealed, &f.Source, &f.UpdatedAt); err != nil {
			return nil, err
		}
		if f.Value, err = m.factCipher(userID, f.Key, rev).Open(userID, sealed); err == nil {
			out = append(out, f)
		}
	}
	return out, r.Err()
}

// ForgetFact removes one fact; false when there was none.
func (m *Memory) ForgetFact(ctx context.Context, userID int64, key string) (bool, error) {
	var n int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, `delete from wa_mem_facts where user_id=$1 and key=$2`, userID, key)
		n = t.RowsAffected()
		return err
	})
	return n > 0, err
}

var reForgetMe = regexp.MustCompile(`^(?:сива|siva)?[\s,:.!-]*(?:` +
	`мені\s+ұмыт(?:шы|ші|ыңыз|ыңызшы)?(?:\s+кет)?|ұмыт\s+мені|мені\s+ұмытып\s+кет|жадың(?:ды)?\s+өшір(?:ші|шы)?|жадыңды\s+тазала|есіңнен\s+шығар|менің\s+деректерімді\s+ұмыт|` +
	`забудь\s+меня|удали\s+(?:мою\s+|свою\s+)?память|очисти\s+(?:свою\s+|мою\s+)?память|сотри\s+(?:свою\s+|мою\s+)?память|забудь\s+(?:всё|все)(?:\s+обо\s+мне)?|` +
	`(?:please\s+)?forget\s+me(?:\s+please)?|forget\s+everything(?:\s+about\s+me)?|(?:clear|erase|wipe|delete)\s+(?:your|my)\s+memory)` +
	`(?:\s+(?:please|pls|пожалуйста|пжл|пж|рахмет|өтінемін))?[\s.!?…]*$`)

// IsForgetRequest: the whole message is a request to forget the user («Мені ұмыт», «жадыңды өшір», «забудь меня»,
// «forget me»). A sentence that merely contains such words is not one.
func IsForgetRequest(text string) bool {
	t := strings.ToLower(strings.TrimSpace(Normalize(text)))
	return utf8.RuneCountInString(t) <= 60 && reForgetMe.MatchString(t)
}

func init() {
	// GET /api/me/export: the account's memory, decrypted for its owner (server key). Without the key only counts.
	me.RegisterExport("whatsappMemory", exportMemory)
}

func exportMemory(ctx context.Context, tx pgx.Tx, uid int64) (any, error) {
	m := NewMemory(Load())
	out := map[string]any{"retentionDays": map[string]int{"private": int(m.Cfg.PrivateRetention.Hours() / 24), "group": int(m.Cfg.GroupRetention.Hours() / 24)}}
	var facts []Fact
	var msgs []map[string]any
	var summaries []map[string]any
	fr, err := tx.Query(ctx, `select key, rev, value_enc, source, updated_at from wa_mem_facts where user_id=app_user_id() order by key`)
	if err != nil {
		return nil, err
	}
	for fr.Next() {
		var f Fact
		var rev, sealed string
		if err := fr.Scan(&f.Key, &rev, &sealed, &f.Source, &f.UpdatedAt); err != nil {
			fr.Close()
			return nil, err
		}
		if len(m.S.Key) == 32 {
			if v, err := m.factCipher(uid, f.Key, rev).Open(uid, sealed); err == nil {
				f.Value = v
			}
		}
		facts = append(facts, f)
	}
	fr.Close()
	if err := fr.Err(); err != nil {
		return nil, err
	}
	mr, err := tx.Query(ctx, `select chat_hash, role, rev, body_enc, created_at, expires_at from wa_mem_messages where user_id=app_user_id() order by id`)
	if err != nil {
		return nil, err
	}
	for mr.Next() {
		var scope, role, rev, sealed string
		var at, exp time.Time
		if err := mr.Scan(&scope, &role, &rev, &sealed, &at, &exp); err != nil {
			mr.Close()
			return nil, err
		}
		e := map[string]any{"role": role, "createdAt": at, "expiresAt": exp}
		if len(m.S.Key) == 32 {
			if v, err := m.rowCipher("wa-mem-msg", scope, rev).Open(uid, sealed); err == nil {
				e["text"] = v
			}
		}
		msgs = append(msgs, e)
	}
	mr.Close()
	if err := mr.Err(); err != nil {
		return nil, err
	}
	sr, err := tx.Query(ctx, `select chat_hash, rev, summary_enc, updated_at, expires_at from wa_mem_summaries where user_id=app_user_id()`)
	if err != nil {
		return nil, err
	}
	for sr.Next() {
		var scope, rev, sealed string
		var at, exp time.Time
		if err := sr.Scan(&scope, &rev, &sealed, &at, &exp); err != nil {
			sr.Close()
			return nil, err
		}
		e := map[string]any{"updatedAt": at, "expiresAt": exp}
		if len(m.S.Key) == 32 {
			if v, err := m.rowCipher("wa-mem-sum", scope, rev).Open(uid, sealed); err == nil {
				e["text"] = v
			}
		}
		summaries = append(summaries, e)
	}
	sr.Close()
	if err := sr.Err(); err != nil {
		return nil, err
	}
	out["facts"], out["messages"], out["summaries"] = nonNil(facts), nonNil(msgs), nonNil(summaries)
	return out, nil
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}
