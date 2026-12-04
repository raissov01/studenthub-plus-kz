package wabot

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

const (
	maxThreadRows     = 2048
	maxThreadBytes    = 128 << 20
	maxArtifactRows   = 128
	maxArtifactBytes  = 64 << 20
	maxOwnerArtifacts = 30 // same 24-hour guest creation allowance as the quiz service
)

var (
	errAgentConflict = errors.New("agent checkpoint conflict")
	errAgentLimit    = errors.New("agent storage limit")
	agentCapability  = regexp.MustCompile(`^[A-Za-z0-9]{32}$`)
)

type agentQueueIntent struct {
	BindingOwnerID int64         `json:"bindingOwnerId,omitempty"`
	Address        string        `json:"address,omitempty"`
	EventID        string        `json:"eventId"`
	Index          int           `json:"index"`
	Action         chat.WAAction `json:"action"`
	Request        QuizRequest   `json:"request"`
}

func (p *agentQueueIntent) matchesOwner(userID int64) bool {
	if p == nil {
		return true
	}
	// When private features are off, even a linked chat creates a guest task.
	return p.BindingOwnerID >= 0 && (p.Address == "" || userID == 0 || p.BindingOwnerID == userID)
}

func (p *agentQueueIntent) matchesChat(s Settings, key string) bool {
	if p == nil || p.Address == "" {
		return true // older checkpoints can resume when that chat sends the message again
	}
	return len(p.Address) <= 128 && NormalizeChat(p.Address) == p.Address &&
		!strings.HasSuffix(p.Address, "@g.us") && s.HashHex("chat", p.Address) == key
}

type agentEvent struct {
	Pending bool      `json:"pending,omitempty"`
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Replies []Reply   `json:"replies,omitempty"`
}

type agentThread struct {
	PendingQueue    *agentQueueIntent `json:"pendingQueue,omitempty"`
	TrainingOwnerID int64             `json:"trainingOwnerId,omitempty"`
	TrainingChoice  string            `json:"trainingChoice,omitempty"`
	TrainingAskedAt int64             `json:"trainingAskedAt,omitempty"`
	Events          []agentEvent      `json:"events,omitempty"`
	AttachmentNotes bool              `json:"attachmentNotes,omitempty"`

	LastAsked   string        `json:"lastAsked"`
	History     []chat.Msg    `json:"history"`
	Task        chat.WAAction `json:"task"`
	Waiting     string        `json:"waiting"`
	Source      string        `json:"source"`
	Attachment  *Document     `json:"attachment,omitempty"`
	FirstAnswer bool          `json:"firstAnswer"`
	JobID       string        `json:"jobId"`
	ReadyFails  int           `json:"readyFails,omitempty"`
	LastID      string        `json:"lastId"`
	LastReplies []Reply       `json:"lastReplies,omitempty"`
	Exam        examState     `json:"exam,omitzero"` // the exam schedule's pending code question and known group code
	UserID      int64         `json:"-"`
	// examPending: Exam had a pending code question when this turn began (the marker itself is cleared at once; a turn
	// that asks again sets it again).
	examPending bool
	Revision    string `json:"-"`
}

// Each row gets a purpose- and identity-specific encryption key. The GCM AAD also
// binds linked state to its account. A new revision invalidates earlier ciphertext.
func threadCipher(s Settings, key, revision string) Settings {
	return Settings{Key: s.Hash("agent-thread", key+"\x00"+revision)}
}

func loadAgentThread(ctx context.Context, s Settings, key string, owner ...int64) (agentThread, error) {
	var userID int64
	if len(owner) == 1 {
		userID = owner[0]
	}
	if len(owner) > 1 || userID < 0 || !reGroupHash.MatchString(key) || len(s.Key) != 32 {
		return agentThread{}, errCipher
	}
	var sealed, revision string
	err := db.QueryRow(ctx, `select payload_enc, revision from wa_agent_threads
		where chat_hash = $1 and scope_id = $2 and expires_at > clock_timestamp()`, key, userID).Scan(&sealed, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentThread{UserID: userID}, nil
	}
	if err != nil {
		return agentThread{}, err
	}
	plain, err := threadCipher(s, key, revision).Open(userID, sealed)
	if err != nil {
		return agentThread{}, err
	}
	var result agentThread
	if err := json.Unmarshal([]byte(plain), &result); err != nil || !result.PendingQueue.matchesChat(s, key) || !result.PendingQueue.matchesOwner(userID) {
		return agentThread{}, errCipher
	}
	result.UserID, result.Revision = userID, revision
	return result, nil
}

func (t *agentThread) replay(id string) ([]Reply, bool) {
	if id == "" {
		return nil, false
	}
	for i := len(t.Events) - 1; i >= 0; i-- {
		e := t.Events[i]
		if e.ID == id && time.Since(e.At) < 24*time.Hour {
			return e.Replies, !e.Pending
		}
	}
	// Older checkpoints cached personal responses without a sensitivity marker.
	if t.LastID == id {
		return nil, true
	}
	return nil, false
}

func (t *agentThread) record(id string, replies []Reply) {
	if id == "" {
		return
	}
	var replay []Reply
	for _, r := range replies {
		if r.Text != "" && r.Audio == nil && r.Document == nil && r.Video == nil {
			replay = append(replay, Reply{Text: r.Text, Quote: r.Quote})
		}
	}
	for i := len(t.Events) - 1; i >= 0; i-- {
		if t.Events[i].ID == id {
			t.Events[i].Replies = replay
			t.Events[i].Pending = false
			return
		}
	}
	t.Events = append(t.Events, agentEvent{ID: id, At: time.Now().UTC(), Replies: replay})
}

func (t *agentThread) reserve(id string) {
	if id == "" {
		return
	}
	t.record(id, nil)
	for i := len(t.Events) - 1; i >= 0; i-- {
		if t.Events[i].ID == id {
			t.Events[i].Pending = true
			return
		}
	}
}

// clearStalePending forgets pending events (other than id) older than age: their turn will never finish. It returns how
// many were cleared.
func (t *agentThread) clearStalePending(id string, age time.Duration) int {
	n := 0
	for i := range t.Events {
		e := &t.Events[i]
		if e.Pending && e.ID != id && time.Since(e.At) > age {
			e.Pending, e.Replies = false, nil
			n++
		}
	}
	return n
}

func (t *agentThread) interrupted(id string) bool {
	for i := len(t.Events) - 1; i >= 0; i-- {
		e := t.Events[i]
		if e.ID == id && e.Pending && time.Since(e.At) < 24*time.Hour {
			return true
		}
	}
	return false
}

func (t *agentThread) bound() error {
	if p := t.PendingQueue; p != nil && (p.EventID == "" || len(p.EventID) > 512 || p.Index < 0 || p.Index > 2 || p.Action.Kind != "quiz" || p.Request.Count < 40 || p.Request.Count > 300 || p.Request.Source != "" || len(p.Request.Data) != 0) {
		return errAgentLimit
	}

	if (t.TrainingChoice != "enable" && t.TrainingChoice != "disable") || time.Since(time.Unix(t.TrainingAskedAt, 0)) > 10*time.Minute {
		t.TrainingChoice, t.TrainingAskedAt, t.TrainingOwnerID = "", 0, 0
	}
	// Keep recent IDs even if an older response body no longer fits the replay budget.
	cutoff := time.Now().Add(-24 * time.Hour)
	var events []agentEvent
	replayBudget := 64 << 10
	for i := len(t.Events) - 1; i >= 0 && len(events) < 128; i-- {
		e := t.Events[i]
		if e.At.Before(cutoff) || e.ID == "" || len(e.ID) > 512 {
			continue
		}
		var safe []Reply
		for _, r := range e.Replies {
			if r.Audio == nil && r.Document == nil && r.Video == nil && r.Text != "" && len(safe) < 16 && len(r.Text) <= replayBudget {
				safe = append(safe, Reply{Text: r.Text, Quote: r.Quote})
				replayBudget -= len(r.Text)
			}
		}
		e.Replies = safe
		events = append(events, e)
	}
	slices.Reverse(events)
	t.Events = events
	if t.Attachment != nil && (len(t.Attachment.Data) > 4<<20 || len(t.Attachment.FileName) > 1024 || len(t.Attachment.Mime) > 128 || t.Attachment.Error != "") {
		return errAgentLimit
	}
	if len(t.LastID) > 512 || len(t.JobID) > 64 || len(t.Waiting) > 64 || len(t.LastAsked) > 64 || len(t.Exam.Code) > 32 || len(t.Exam.Lang) > 8 {
		return errAgentLimit
	}
	t.Source = clipRunes(t.Source, 8000)
	if t.Task.Kind == "quiz" {
		// Only validated quiz slots are needed for follow-ups.
		if len(t.Task.Source) > 64 || len(t.Task.Lang) > 16 {
			return errAgentLimit
		}
		t.Task.Request = ""
		t.Task.Topic = clipRunes(t.Task.Topic, 500)
	} else {
		t.Task = chat.WAAction{}
	}

	// Keep only user/assistant pairs containing text. Model tool messages, multimodal
	// data and malformed pairs must never become part of persisted planner history.
	history := make([]chat.Msg, 0, 16)
	runes := 0
	for i := max(0, len(t.History)-16); i+1 < len(t.History); i++ {
		user, assistant := t.History[i], t.History[i+1]
		q, userText := user.Content.(string)
		a, assistantText := assistant.Content.(string)
		if user.Role != "user" || assistant.Role != "assistant" || !userText || !assistantText {
			continue
		}
		q, a = clipRunes(q, 8000), clipRunes(a, 2000)
		history = append(history, chat.Msg{Role: "user", Content: q}, chat.Msg{Role: "assistant", Content: a})
		runes += utf8.RuneCountInString(q) + utf8.RuneCountInString(a)
		for runes > 12000 {
			runes -= utf8.RuneCountInString(history[0].Content.(string)) + utf8.RuneCountInString(history[1].Content.(string))
			history = history[2:]
		}
		i++
	}
	t.History = history
	var replies []Reply
	replayBytes := 0
	for _, r := range t.LastReplies {
		if r.Audio != nil || r.Document != nil || r.Video != nil || r.Text == "" {
			continue
		}
		replayBytes += len(r.Text)
		if replayBytes > 64<<10 || len(replies) == 16 {
			return errAgentLimit
		}
		replies = append(replies, Reply{Text: r.Text, Quote: r.Quote})
	}
	t.LastReplies = replies
	return nil
}

func saveAgentThread(ctx context.Context, s Settings, key string, t *agentThread) error {
	if t == nil || t.UserID < 0 || len(s.Key) != 32 || !reGroupHash.MatchString(key) || !t.PendingQueue.matchesChat(s, key) || !t.PendingQueue.matchesOwner(t.UserID) {
		return errCipher
	}
	next := *t
	if err := next.bound(); err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil || len(raw) > 6<<20 {
		return errAgentLimit
	}
	next.Revision = rand.Text()
	sealed, err := threadCipher(s, key, next.Revision).Seal(next.UserID, string(raw))
	if err != nil {
		return err
	}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('wabot:agent:thread-quota'))`); err != nil {
			return err
		}
		var fits bool
		if err := tx.QueryRow(ctx, `select count(*) < $3 and coalesce(sum(octet_length(payload_enc)),0) + $4 <= $5
			from wa_agent_threads where (chat_hash, scope_id) <> ($1, $2)`, key, next.UserID, maxThreadRows, len(sealed), maxThreadBytes).Scan(&fits); err != nil {
			return err
		}
		if !fits {
			return errAgentLimit
		}
		if t.Revision == "" {
			// Only a new reader can replace an expired row. A stale update cannot
			// insert or overwrite a fresh incarnation of the same chat.
			if _, err := tx.Exec(ctx, `delete from wa_agent_threads
				where chat_hash = $1 and scope_id = $2 and expires_at <= clock_timestamp()`, key, next.UserID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `insert into wa_agent_threads(chat_hash,user_id,revision,payload_enc,queue_recover_at)
				values ($1,nullif($2::bigint,0),$3,$4,case when $5 then clock_timestamp()+interval '10 seconds' end)
				on conflict (chat_hash,scope_id) do nothing`,
				key, next.UserID, next.Revision, sealed, next.PendingQueue != nil)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errAgentConflict
			}
			return nil
		}
		tag, err := tx.Exec(ctx, `update wa_agent_threads set revision = $4, payload_enc = $5,
			queue_recover_at=case when $6 then clock_timestamp()+interval '10 seconds' end,queue_recoveries=0
			where chat_hash = $1 and scope_id = $2 and revision = $3 and expires_at > clock_timestamp()`,
			key, next.UserID, t.Revision, next.Revision, sealed, next.PendingQueue != nil)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errAgentConflict
		}
		return nil
	})
	if err == nil {
		*t = next
	}
	return err
}

func (t *agentThread) add(q, answer string) {
	t.History = append(t.History, chat.Msg{Role: "user", Content: clipRunes(q, 8000)}, chat.Msg{Role: "assistant", Content: clipRunes(answer, 2000)})
}

func SaveQuizArtifact(owner, code string, data []byte, expires time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return db.Tx(ctx, func(tx pgx.Tx) error {
		return SaveQuizArtifactTx(ctx, tx, owner, code, data, expires)
	})
}

// SaveQuizArtifactTx writes a guest capability inside its caller's transaction.
func SaveQuizArtifactTx(ctx context.Context, tx pgx.Tx, owner, code string, data []byte, expires time.Time) error {
	s := Load()
	if len(s.Key) != 32 || !reGroupHash.MatchString(owner) || !agentCapability.MatchString(code) {
		return errCipher
	}
	if len(data) > (8<<20)+(32<<10) || !json.Valid(data) || !expires.After(time.Now()) {
		return errAgentLimit
	}
	// Bind the opaque bytes to the secret capability and the quota owner.
	cipher := Settings{Key: s.Hash("agent-artifact-payload", code+"\x00"+owner)}
	sealed, err := cipher.Seal(0, string(data))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('wabot:agent:artifact-quota'))`); err != nil {
		return err
	}
	// Preserve previously issued links until their advertised expiry. Refuse
	// excess work instead of evicting a quiz someone is currently playing.
	tag, err := tx.Exec(ctx, `insert into wa_agent_artifacts(code_hash,owner_hash,payload_enc,expires_at)
		select $1,$2,$3,least($4::timestamptz, now() + interval '24 hours')
		from wa_agent_artifacts having $4::timestamptz > clock_timestamp()
		and count(*) filter (where owner_hash = $2) < $5 and count(*) < $6
		and coalesce(sum(octet_length(payload_enc)),0) + $7 <= $8
		on conflict do nothing`, s.Hash("agent-artifact", code), owner, sealed, expires, maxOwnerArtifacts, maxArtifactRows, len(sealed), maxArtifactBytes)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errAgentLimit
	}
	return nil
}

func LoadQuizArtifact(code string) ([]byte, error) {
	s := Load()
	if len(s.Key) != 32 || !agentCapability.MatchString(code) {
		return nil, errCipher
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var owner, sealed string
	err := db.QueryRow(ctx, `select owner_hash, payload_enc from wa_agent_artifacts
		where code_hash = $1 and expires_at > clock_timestamp()`, s.Hash("agent-artifact", code)).Scan(&owner, &sealed)
	if err != nil {
		return nil, err
	}
	cipher := Settings{Key: s.Hash("agent-artifact-payload", code+"\x00"+owner)}
	plain, err := cipher.Open(0, sealed)
	if err != nil {
		return nil, err
	}
	return []byte(plain), nil
}

// Called by the server's periodic worker even when WhatsApp is paused or has no key.
// Expired rows are inaccessible immediately. Each pass bounds locks and delete work.
func sweepAgentState(ctx context.Context) error {
	groupContexts.cache.expire()
	// The memory sweep has its own transaction: a failure on either side never blocks the other.
	return errors.Join(sweepAgentRows(ctx), sweepMemory(ctx))
}

func sweepAgentRows(ctx context.Context) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		for _, q := range []string{
			`delete from wa_sessions where chat_hash in
				(select chat_hash from wa_sessions where expires_at <= now() order by expires_at limit 256 for update skip locked)`,
			`delete from wa_agent_threads where (chat_hash,scope_id) in
				(select chat_hash,scope_id from wa_agent_threads where expires_at <= now() order by expires_at limit 256 for update skip locked)`,
			`delete from wa_agent_artifacts where code_hash in
				(select code_hash from wa_agent_artifacts where expires_at <= now() order by expires_at limit 256 for update skip locked)`,
			`delete from wa_group_context where group_hash in
				(select group_hash from wa_group_context where expires_at <= now() order by expires_at limit 256 for update skip locked)`,
			`delete from wa_outbox where id in
				(select id from wa_outbox where created_at <= now() - interval '24 hours' order by created_at limit 256 for update skip locked)`,
		} {
			if _, err := tx.Exec(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
}
