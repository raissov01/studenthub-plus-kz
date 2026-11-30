package wabot

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

const (
	trainingPolicyVersion = 1
	trainingAgentVersion  = "siva-wa-agent-2026-11-30-v1"
	maxTrainingGrants     = 8192
	maxTrainingPerGrant   = 64
	maxTrainingRows       = 8192
	maxTrainingBytes      = 64 << 20
)

var errTrainingScope = errors.New("invalid training consent scope")

// TrainingConsent is a snapshot taken before the turn. Revocation followed by
// immediate re-enrollment cannot authorize an answer still in flight on the old grant.
type TrainingConsent struct {
	id      string
	subject []byte
	userID  int64
}

func (c TrainingConsent) Enabled() bool { return c.id != "" }

func trainingScope(s Settings, address string, userID int64) (string, []byte, error) {
	if len(address) > 128 {
		return "", nil, errTrainingScope
	}
	address = NormalizeChat(address)
	if len(s.Key) != 32 || userID < 0 || address == "" || strings.HasSuffix(address, "@g.us") {
		return "", nil, errTrainingScope
	}
	return s.HashHex("chat", address), s.Hash("training-subject", strconv.FormatInt(userID, 10)+"\x00"+address), nil
}

func GetTrainingConsent(ctx context.Context, s Settings, address string, userID int64) (TrainingConsent, error) {
	_, subject, err := trainingScope(s, address, userID)
	if err != nil {
		return TrainingConsent{}, err
	}
	var id string
	err = db.QueryRow(ctx, `select id::text from wa_training_consents
		where subject_hash=$1 and policy_version=$2 and expires_at>clock_timestamp()`, subject, trainingPolicyVersion).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return TrainingConsent{}, nil
	}
	if err != nil {
		return TrainingConsent{}, err
	}
	return TrainingConsent{id: id, subject: subject, userID: userID}, nil
}

// SetTrainingConsent requires the user's explicit choice. Turning capture off removes
// the grant and its pending, rejected, and approved examples in the same transaction.
func SetTrainingConsent(ctx context.Context, s Settings, address string, userID int64, enabled bool) error {
	key, subject, err := trainingScope(s, address, userID)
	if err != nil {
		return err
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('wabot:training:grant-quota'))`); err != nil {
			return err
		}
		if !enabled {
			_, err := tx.Exec(ctx, `delete from wa_training_consents where subject_hash=$1`, subject)
			return err
		}
		if userID == 0 {
			if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('wa_training_guest:' || $1,0))`, key); err != nil {
				return err
			}
			var linked bool
			if err := tx.QueryRow(ctx, `select exists(select 1 from wa_links where agent_chat_hash=$1)`, key).Scan(&linked); err != nil {
				return err
			}
			if linked {
				return errTrainingScope
			}
		}
		if _, err := tx.Exec(ctx, `delete from wa_training_consents where subject_hash=$1 and (expires_at<=clock_timestamp() or policy_version<>$2)`, subject, trainingPolicyVersion); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from wa_training_consents where subject_hash=$1)`, subject).Scan(&exists); err != nil || exists {
			return err
		}
		tag, err := tx.Exec(ctx, `insert into wa_training_consents(subject_hash,chat_hash,user_id,policy_version)
			select $1,$2,nullif($3::bigint,0),$4 from wa_training_consents having count(*) < $5`,
			subject, key, userID, trainingPolicyVersion, maxTrainingGrants)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errAgentLimit
		}
		return nil
	})
}

// TrainingTurn contains only fields explicitly supplied by the conversational handler.
// No thread history, tool payload, file contents or provider transcript is accepted.
type TrainingTurn struct {
	Reply   string
	Actions []string
	Lang    string
	Result  string
	Model   string
}

type TrainingMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type TrainingSample struct {
	Messages []TrainingMessage `json:"messages"`
	Actions  []string          `json:"actions"`
	Lang     string            `json:"language"`
	Result   string            `json:"result"`
	Model    string            `json:"model"`
	Version  string            `json:"agentVersion"`
}

var (
	trainingContact    = regexp.MustCompile(`(?i)@|(?:\p{Nd}[\s()./+–—-]*){6}|(?:https?://|www\.|wa\.me|t\.me|/quiz/|[\p{L}0-9-]+\.(?:com|net|org|kz|edu|io|ru|dev|app|ai)(?:$|[/\s?]))`)
	trainingSecret     = regexp.MustCompile(`(?i)парол|құпия\s*сөз|құпиясөз|password|passcode|passphrase|credential|(?:api|private|secret|access)[_ -]?(?:key|token)|authorization|bearer|токен|код из смс|смс.?код|растау коды|одноразов|\botp\b|sk[-_]|gh[pousr]_|akia[A-Z0-9]{12}|-----begin|[a-z0-9_-]{12,}\.[a-z0-9_-]{8,}\.[a-z0-9_-]{8,}|[a-z0-9+/=_-]{26,}`)
	trainingPersonal   = regexp.MustCompile(`(?i)\b(?:iin|ssn|gpa|grades?|transcript|timetable|schedule|certificate|passport|salary|diagnosis|address|birthdate)\b|оценк|расписан|справк|жсн|иин|паспорт|удостоверен|прописан|мекенжай|туған кү|бағалар|анықтама|сабақ кесте|менің атым|мені .* деп атайды|меня зовут|моя фамил|мо[ейя] адрес|my name is|my surname|i live at|живу (?:в|на)|отчество|аты.?жөн|фамили|мой логин|student\s*(?:id|number)|студенческий номер|\p{Nd}{1,2}:\p{Nd}{2}|\p{Nd}+[./-]\p{Nd}+[./-]\p{Nd}+`)
	trainingNamePair   = regexp.MustCompile(`(?:^|[^\p{L}])\p{Lu}\p{Ll}{1,}(?:[-']\p{L}+)?\s+\p{Lu}\p{Ll}{1,}(?:$|[^\p{L}])`)
	trainingIdentity   = regexp.MustCompile(`(?i)\b(?:token|secret|login|pin|cookie|ssn|username)\b|session[_ -]?id|my (?:first|last) name|i (?:was born|am called)|по адресу|прожива|зовут|личная почт|мой телефон|мой номер|my number|нөмірім|(?:key|код|кілт)\s*[:=]|тұрамын|күні туған|поштама|аккаунтым|менің есімім`)
	trainingInlineName = regexp.MustCompile(`[\p{Ll}\p{Nd}][ \t]+\p{Lu}\p{Ll}{1,}`)
	trainingModel      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/_.:-]{0,79}$`)
	trainingQuizCount  = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{Nd}])[0-9]{1,3}\s*(?:questions?|parts?|items?|paragraphs?|сұрақ\p{L}*|бөлік\p{L}*|вопрос\p{L}*|част\p{L}*)(?:$|[^\p{L}\p{Nd}])`)
)

func trainingSafeText(raw string, limit int) (string, bool) {
	if len(raw) > 4*limit || !utf8.ValidString(raw) {
		return "", false
	}
	v := strings.TrimSpace(Normalize(raw))
	if v == "" || utf8.RuneCountInString(v) > limit || HasControl(v) || Personal(v) || OthersData(v) || AsksContact(v) || MentionsPassword(v) || Crisis(v) || Sensitive(v) || Injection(v) || ForeignLinks(v) ||
		trainingContact.MatchString(v) || trainingSecret.MatchString(v) || trainingPersonal.MatchString(v) || trainingIdentity.MatchString(v) || trainingNamePair.MatchString(v) || trainingInlineName.MatchString(v) {
		return "", false
	}
	// A standalone link code or a pasted mixed alphanumeric credential need no labels.
	if _, ok := NormalizeCode(v); ok {
		return "", false
	}
	// An otherwise unlabeled subject and score, time, date or student number can
	// look like ordinary prose. Retain only numbers explicitly attached to quiz counts.
	if strings.IndexFunc(trainingQuizCount.ReplaceAllString(v, " "), unicode.IsDigit) >= 0 {
		return "", false
	}
	return v, true
}

func sanitizeTrainingTurn(in Incoming, t TrainingTurn) (TrainingSample, bool) {
	if in.Group || in.Joined || in.FromMe || in.Forwarded || in.Document != nil || in.ID == "" || len(in.ID) > 512 ||
		(in.Sender != "" && NormalizeChat(in.Sender) != NormalizeChat(in.Chat)) || len(t.Actions) > 3 ||
		(t.Lang != "kk" && t.Lang != "ru" && t.Lang != "en") || !trainingModel.MatchString(t.Model) || trainingSecret.MatchString(t.Model) {
		return TrainingSample{}, false
	}
	switch t.Result {
	case "answered", "clarification", "completed", "queued":
	default:
		return TrainingSample{}, false
	}
	for _, a := range t.Actions {
		switch a {
		case "chat", "quiz", "status", "cancel":
		default:
			return TrainingSample{}, false
		}
	}
	q, ok := trainingSafeText(in.Text, 2000)
	if !ok {
		return TrainingSample{}, false
	}
	a, ok := trainingSafeText(t.Reply, 4000)
	if !ok {
		return TrainingSample{}, false
	}
	return TrainingSample{
		Messages: []TrainingMessage{{"user", q}, {"assistant", a}},
		Actions:  append([]string{}, t.Actions...), Lang: t.Lang, Result: t.Result, Model: t.Model, Version: trainingAgentVersion,
	}, true
}

// RecordTrainingExample silently skips ineligible turns and capacity overflow.
// Errors may be logged by category only. Capture must not affect the answer.
func RecordTrainingExample(ctx context.Context, s Settings, consent TrainingConsent, in Incoming, t TrainingTurn) (bool, error) {
	if !consent.Enabled() {
		return false, nil
	}
	_, subject, err := trainingScope(s, in.Chat, consent.userID)
	if err != nil || !hmac.Equal(subject, consent.subject) {
		return false, nil
	}
	entry, ok := sanitizeTrainingTurn(in, t)
	if !ok {
		return false, nil
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return false, err
	}
	id := rand.Text()
	cipher := trainingCipher(s, consent.id, id, subject)
	sealed, err := cipher.Seal(consent.userID, string(raw))
	if err != nil {
		return false, err
	}
	if len(sealed) > 32<<10 {
		return false, nil
	}
	event := s.Hash("training-event", consent.id+"\x00"+in.ID)
	inserted := false
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('wabot:training:example-quota'))`); err != nil {
			return err
		}
		// The grant lock serializes this insert with revoke and account deletion.
		var permitted bool
		err := tx.QueryRow(ctx, `select true from wa_training_consents where id=$1::uuid and subject_hash=$2
			and policy_version=$3 and expires_at>clock_timestamp() for share`, consent.id, subject, trainingPolicyVersion).Scan(&permitted)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `insert into wa_training_examples(id,consent_id,event_hash,payload_enc)
			select $1,$2::uuid,$3,$4 from wa_training_examples having
			count(*) filter(where consent_id=$2::uuid)<$5 and count(*)<$6
			and coalesce(sum(octet_length(payload_enc)),0)+$7<=$8
			on conflict (consent_id,event_hash) do nothing`, id, consent.id, event, sealed, maxTrainingPerGrant, maxTrainingRows, len(sealed), maxTrainingBytes)
		if err == nil {
			inserted = tag.RowsAffected() == 1
		}
		return err
	})
	return inserted && err == nil, err
}

func trainingCipher(s Settings, grant, id string, subject []byte) Settings {
	return Settings{Key: s.Hash("training-payload", grant+"\x00"+id+"\x00"+string(subject))}
}

// TrainingReviewItem identifies a sample without exposing its grant or student.
type TrainingReviewItem struct {
	ID     string
	Sample TrainingSample
}

func ReviewTrainingExamples(ctx context.Context, s Settings, after string, limit int) ([]TrainingReviewItem, error) {
	if limit < 1 || limit > 100 {
		return nil, errAgentLimit
	}
	var result []TrainingReviewItem
	err := readTrainingExamples(ctx, s, "pending", after, limit, func(id string, v TrainingSample) error {
		result = append(result, TrainingReviewItem{ID: id, Sample: v})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func SetTrainingQuality(ctx context.Context, id, quality string) error {
	if quality != "approved" && quality != "rejected" {
		return errors.New("invalid training review decision")
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update wa_training_examples e set quality=$2 from wa_training_consents c
			where e.id=$1 and c.id=e.consent_id and e.expires_at>clock_timestamp()
			and c.expires_at>clock_timestamp() and c.policy_version=$3`, id, quality, trainingPolicyVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return nil
	})
}

// ExportApprovedTrainingJSONL writes only reviewed samples whose consent and
// retention are still active. It has no HTTP route, network client, or file path.
func ExportApprovedTrainingJSONL(ctx context.Context, s Settings, w io.Writer) (int, error) {
	if w == nil {
		return 0, errors.New("missing training export writer")
	}
	n := 0
	enc := json.NewEncoder(w)
	err := readTrainingExamples(ctx, s, "approved", "", maxTrainingRows, func(_ string, v TrainingSample) error {
		if err := enc.Encode(v); err != nil {
			return err
		}
		n++
		return nil
	})
	return n, err
}

func readTrainingExamples(ctx context.Context, s Settings, quality, after string, limit int, visit func(string, TrainingSample) error) error {
	if len(s.Key) != 32 {
		return errCipher
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select e.id,e.consent_id::text,c.subject_hash,coalesce(c.user_id,0),e.payload_enc
			from wa_training_examples e join wa_training_consents c on c.id=e.consent_id
			where e.quality=$1 and e.id>$2 and e.expires_at>clock_timestamp() and c.expires_at>clock_timestamp() and c.policy_version=$3
			order by e.id limit $4 for share of c,e`, quality, after, trainingPolicyVersion, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, grant, sealed string
			var subject []byte
			var uid int64
			if err := rows.Scan(&id, &grant, &subject, &uid, &sealed); err != nil {
				return err
			}
			plain, err := trainingCipher(s, grant, id, subject).Open(uid, sealed)
			if err != nil {
				return err
			}
			var v TrainingSample
			if err := json.Unmarshal([]byte(plain), &v); err != nil {
				return errCipher
			}
			if len(v.Messages) != 2 || v.Messages[0].Role != "user" || v.Messages[1].Role != "assistant" {
				return errCipher
			}
			// Apply today's text exclusions even to samples approved under an older filter.
			if _, ok := trainingSafeText(v.Messages[0].Content, 2000); !ok {
				continue
			}
			if _, ok := trainingSafeText(v.Messages[1].Content, 4000); !ok {
				continue
			}
			if err := visit(id, v); err != nil {
				return err
			}
		}
		return rows.Err()
	})
}

func sweepAgentTraining(ctx context.Context) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`delete from wa_training_examples where id in (select id from wa_training_examples where expires_at<=now() order by expires_at limit 256 for update skip locked)`,
			`delete from wa_training_consents where id in (select id from wa_training_consents where expires_at<=now() order by expires_at limit 16 for update skip locked)`,
		} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		return nil
	})
}
