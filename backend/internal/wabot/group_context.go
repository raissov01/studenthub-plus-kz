package wabot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

const (
	groupContextTimeout = 400 * time.Millisecond
	groupContextLock    = `select pg_advisory_xact_lock(hashtext('wabot:group-context'))`
)

var errGroupContextConflict = errors.New("group context revision changed")

var groupContexts = newGroupContextStore()

type groupContextStripe struct {
	sync.Mutex
	generation uint64
}

type groupContextStore struct {
	cache   *conversationMemory
	stripes [64]groupContextStripe
}

func newGroupContextStore() *groupContextStore {
	return &groupContextStore{cache: newGroupConversations()}
}

type groupContextSnapshot struct {
	key             string
	revision        string
	turns           []chat.Msg
	updated         time.Time
	generation      int64
	localGeneration uint64
	fallback        bool
}

func groupContextKey(s Settings, group string) string {
	return hex.EncodeToString(s.Hash("group-context-scope", group))
}

func groupContextCipher(s Settings, key, revision string) Settings {
	return Settings{Key: s.Hash("group-context-payload", key+"\x00"+revision)}
}

func (m *groupContextStore) stripe(key string) *groupContextStripe {
	return &m.stripes[(int(key[0])*31+int(key[1]))%len(m.stripes)]
}

func (m *groupContextStore) load(ctx context.Context, s Settings, group string) groupContextSnapshot {
	if len(s.Key) != 32 {
		return groupContextSnapshot{}
	}
	key := groupContextKey(s, group)
	stripe := m.stripe(key)
	stripe.Lock()
	defer stripe.Unlock()
	ctx, cancel := context.WithTimeout(ctx, groupContextTimeout)
	defer cancel()
	v, err := readGroupContext(ctx, s, key)
	v.localGeneration = stripe.generation
	if err != nil {
		v.turns, v.fallback = m.cache.load(key), true
	} else {
		m.cache.replace(key, v.turns, v.updated)
	}
	return v
}

func readGroupContext(ctx context.Context, s Settings, key string) (groupContextSnapshot, error) {
	v := groupContextSnapshot{key: key}
	var sealed string
	var updated *time.Time
	err := db.QueryRow(ctx, `select g.generation, coalesce(c.revision,''), coalesce(c.payload_enc,''), c.updated_at
		from wa_group_context_generation g left join wa_group_context c
		on c.group_hash = $1 and c.expires_at > statement_timestamp()
		where g.singleton`, key).Scan(&v.generation, &v.revision, &sealed, &updated)
	if err != nil || updated == nil {
		return v, err
	}
	v.updated = *updated
	pl, err := groupContextCipher(s, key, v.revision).Open(0, sealed)
	if err == nil {
		var turns []chat.Msg
		if json.Unmarshal([]byte(pl), &turns) == nil && validGroupContext(turns) {
			v.turns = turns
		}
	}
	// Corrupt or foreign ciphertext never falls back to a cached copy. Keep the
	// revision so a new safe exchange can replace the unreadable row by CAS.
	return v, nil
}

func validGroupContext(turns []chat.Msg) bool {
	if len(turns) == 0 || len(turns) > conversationMessages || len(turns)%2 != 0 {
		return false
	}
	size := 0
	for i, turn := range turns {
		wantRole := "user"
		if i%2 == 1 {
			wantRole = "assistant"
		}
		text, isText := turn.Content.(string)
		if turn.Role != wantRole || !isText || text == "" {
			return false
		}
		size += utf8.RuneCountInString(text)
	}
	return size <= conversationRunes
}

var groupContextDisclosure = regexp.MustCompile(`(?i)\b(?:i live at|my (?:home address|address|(?:first|last|full) name|e-?mail|phone(?: number)?|student (?:id|number)|passport(?: number)?|username|login|date of birth)|my name is)\b` +
	`|\b(?:your|his|her|their) (?:home address|address|full name|e-?mail|phone(?: number)?|student (?:id|number)|passport(?: number)?|gpa|grades?|timetable|transcript)\s*(?:is\b|are\b|[:=])` +
	`|мой (?:домашний адрес|адрес|телефон|номер|логин|паспорт)|моя (?:почта|фамилия)|меня зовут|я живу (?:по адресу|на улице|в доме|в квартире)` +
	`|(?:ваш|твой|его|её|их) (?:домашний адрес|адрес|телефон|номер паспорта)\s*[:=—]` +
	`|менің (?:мекенжайым|мекен-жайым|нөмірім|телефоным|поштам|аты-жөнім|атым|есімім|логинім)|(?:мекенжайым|нөмірім|поштам)\s*[:=]`)

var groupContextCredential = regexp.MustCompile(`(?i)\b(?:passcode|otp|pin|api[ _-]?key|access[ _-]?token|secret[ _-]?key|session[ _-]?id)\s*(?:[:=]|is\b)\s*\S|\bbearer\s+[a-z0-9._-]{8,}` +
	`|(?:код из смс|смс[ -]?код|код подтверждения|токен|растау коды|смс коды|құпия кілт)\s*[:=]\s*\S`)

var groupContextRefusal = regexp.MustCompile(`(?i)^(?:sorry,?\s+)?i (?:cannot|can['’]t|won['’]t) (?:help with|answer|comply with) (?:this|that)\b` +
	`|^(?:извините,?\s+)?(?:я )?не могу (?:помочь с этим запросом|ответить на этот вопрос|выполнить этот запрос)` +
	`|^(?:кешіріңіз,?\s+)?бұл (?:сұраққа жауап бере|сұрауға көмектесе|өтінішті орындай) алмаймын`)

// Retention excludes identifiers and secrets even when the visible response passed
// its own guards. For example, an addressed question can mention another account.
func groupContextTextOK(text string) bool {
	if !utf8.ValidString(text) || HasControl(text) {
		return false
	}
	text = Normalize(text)
	return strings.TrimSpace(text) != "" &&
		!strings.ContainsRune(text, '@') && !AsksContact(text) && !OthersData(text) &&
		!MentionsPassword(text) && !outgoingSecret.MatchString(text) && !outgoingPhone.MatchString(text) &&
		!groupContextDisclosure.MatchString(text) && !groupContextCredential.MatchString(text)
}

func (m *groupContextStore) add(ctx context.Context, s Settings, v groupContextSnapshot, question, answer string) {
	if v.key == "" || ctx.Err() != nil || !groupContextTextOK(question) || !groupContextTextOK(answer) ||
		groupContextRefusal.MatchString(strings.TrimSpace(Normalize(answer))) {
		return
	}
	stripe := m.stripe(v.key)
	stripe.Lock()
	defer stripe.Unlock()
	if stripe.generation != v.localGeneration {
		return
	}
	// A trimmed question can reference the full request body. Retain only the
	// bytes in the bounded exchange, including when persistence is unavailable.
	question, answer = strings.Clone(question), strings.Clone(answer)
	if v.fallback {
		m.cache.add(v.key, question, answer)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, groupContextTimeout)
	defer cancel()
	for range 3 {
		turns := appendConversation(v.turns, question, answer, conversationRunes)
		if len(turns) == 0 {
			return
		}
		updated, err := writeGroupContext(ctx, s, v, turns)
		if err == nil {
			m.cache.replace(v.key, turns, updated)
			return
		}
		if !errors.Is(err, errGroupContextConflict) {
			// Keep the answer in memory during a storage outage. Healthy reads
			// replace the fallback with the durable snapshot on recovery.
			m.cache.add(v.key, question, answer)
			return
		}
		latest, err := readGroupContext(ctx, s, v.key)
		if err != nil || latest.generation != v.generation {
			return
		}
		m.cache.replace(v.key, latest.turns, latest.updated)
		v = latest
	}
}

func writeGroupContext(ctx context.Context, s Settings, v groupContextSnapshot, turns []chat.Msg) (time.Time, error) {
	var updated time.Time
	raw, err := json.Marshal(turns)
	if err != nil {
		return updated, err
	}
	revision := rand.Text()
	sealed, err := groupContextCipher(s, v.key, revision).Seal(0, string(raw))
	if err != nil {
		return updated, err
	}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, groupContextLock); err != nil {
			return err
		}
		var err error
		if v.revision != "" {
			err = tx.QueryRow(ctx, `update wa_group_context set revision=$3, payload_enc=$4,
				updated_at=statement_timestamp(), expires_at=statement_timestamp()+interval '30 minutes'
				where group_hash=$1 and revision=$2 and expires_at > statement_timestamp() returning updated_at`,
				v.key, v.revision, revision, sealed).Scan(&updated)
		} else {
			// Admission cannot evict beyond the oldest rows needed for the bound.
			// Any eviction rolls back if a concurrent insert made this snapshot stale.
			if _, err := tx.Exec(ctx, `delete from wa_group_context where group_hash in (
				select group_hash from wa_group_context where group_hash <> $1
				order by expires_at desc, group_hash offset $2)`, v.key, conversationGroups-1); err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `insert into wa_group_context(group_hash,revision,payload_enc)
				select $1,$2,$3 from wa_group_context_generation where singleton and generation=$4
				on conflict(group_hash) do update set revision=excluded.revision, payload_enc=excluded.payload_enc,
				updated_at=excluded.updated_at, expires_at=excluded.expires_at
				where wa_group_context.expires_at <= statement_timestamp() returning updated_at`,
				v.key, revision, sealed, v.generation).Scan(&updated)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return errGroupContextConflict
		}
		return err
	})
	return updated, err
}

func (m *groupContextStore) forget(ctx context.Context, s Settings, group string) error {
	key := groupContextKey(s, group)
	stripe := m.stripe(key)
	stripe.Lock()
	defer stripe.Unlock()
	stripe.generation++
	m.cache.forget(key)
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, groupContextLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update wa_group_context_generation set generation=generation+1 where singleton`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `delete from wa_group_context where group_hash=$1`, key)
		return err
	})
}
