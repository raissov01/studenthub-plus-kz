package wabot

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quizjob"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

const (
	maxAgentAttempts = 3
	agentLease       = "90 seconds"
	activeLease      = "status='running' and lease_token=$2::uuid and lease_until>clock_timestamp() and expires_at>clock_timestamp()"
)

var (
	errAgentQueueBusy   = errors.New("agent queue busy")
	errAgentJobDaily    = errors.New("agent daily job limit")
	errAgentLease       = errors.New("agent job no longer active")
	errAgentJobInactive = errors.New("selected agent job is not running")
)

type agentQuizJob struct {
	UserID   int64
	Action   chat.WAAction
	Request  QuizRequest
	ChatHash string
}

type claimedAgentJob struct {
	ID, Token, Idem, ChatHash, ChatEnc, RequestEnc, CheckpointEnc string
	UserID                                                        int64
	Attempts                                                      int
	Exhausted                                                     bool // The final attempt died before recording its outcome.
}

type agentJobData[T any] struct {
	Ref   string
	Chat  string
	Value T
}

func sealAgentData[T any](s Settings, ref, key string, value T, limit int) (string, error) {
	if len(s.Key) != 32 {
		return "", errCipher
	}
	raw, err := json.Marshal(agentJobData[T]{ref, key, value})
	if err != nil {
		return "", err
	}
	enc, err := s.Seal(0, string(raw))
	if err == nil && len(enc) > limit {
		return "", errors.New("agent job payload too large")
	}
	return enc, err
}

func openAgentData[T any](s Settings, ref, key, enc string) (T, error) {
	var v agentJobData[T]
	if len(s.Key) != 32 {
		return v.Value, errCipher
	}
	raw, err := s.Open(0, enc)
	if err != nil {
		return v.Value, err
	}
	if json.Unmarshal([]byte(raw), &v) != nil || v.Ref != ref || v.Chat != key {
		var zero T
		return zero, errCipher
	}
	return v.Value, nil
}

func agentQuizIdem(key string, owner int64, eventID string, index int) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s\x00%d", key, owner, eventID, index))))
}

func queueAgentQuiz(ctx context.Context, s Settings, in Incoming, index int, u *auth.User, a chat.WAAction, request QuizRequest) (string, error) {
	key := s.HashHex("chat", in.Chat)
	if in.ID == "" || request.OwnerKey != key {
		return "", errors.New("missing agent job identity")
	}
	job := agentQuizJob{Action: a, Request: request, ChatHash: key}
	if u != nil {
		job.UserID = u.ID
	}
	idem := agentQuizIdem(key, job.UserID, in.ID, index)
	sealed, err := sealAgentData(s, "request/"+idem, key, job, 9<<20)
	if err != nil {
		return "", err
	}
	chatEnc, err := s.Seal(0, in.Chat)
	if err != nil || len(chatEnc) > 512 {
		return "", errCipher
	}
	empty, err := sealAgentData(s, "checkpoint/"+idem, key, map[int]json.RawMessage{}, 16<<20)
	if err != nil {
		return "", err
	}
	var id string
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		// Serialize admission across replicas. This also serializes concurrent
		// requests for the same chat. No external calls run under the lock.
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtext('wabot:agent:job-quota'))"); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `select id::text from wa_agent_jobs where idem=$1 and chat_hash=$2 and expires_at>now()`, idem, key).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// Allow an old transport ID to be reused once its original record has expired,
		// including in the minute before the next retention sweep.
		if _, err := tx.Exec(ctx, `delete from wa_agent_jobs where idem=$1 and expires_at<=now()`, idem); err != nil {
			return err
		}
		var active, chatActive, total, chatTotal int
		err = tx.QueryRow(ctx, `select count(*) filter(where status in ('queued','running')),
			count(*) filter(where chat_hash=$1 and status in ('queued','running')),
			count(*), count(*) filter(where chat_hash=$1)
			from wa_agent_jobs where expires_at>now()`, key).Scan(&active, &chatActive, &total, &chatTotal)
		if err != nil {
			return err
		}
		if chatTotal >= 10 || total >= 200 {
			return errAgentJobDaily
		}
		if chatActive >= 2 || active >= 128 {
			return errAgentQueueBusy
		}
		return tx.QueryRow(ctx, `insert into wa_agent_jobs(idem,chat_hash,user_id,chat_enc,request_enc,checkpoint_enc)
			values($1,$2,nullif($3::bigint,0),$4,$5,$6) returning id::text`, idem, key, job.UserID, chatEnc, sealed, empty).Scan(&id)
	})
	return id, err
}

func formatAgentQuiz(r QuizResult, a chat.WAAction) string {
	lang := a.Lang
	if r.Error != "" {
		return r.Error
	}
	link := config.SiteURL() + r.URL
	if strings.HasPrefix(r.URL, "/quiz/new?import=") || strings.HasSuffix(r.URL, "/edit") {
		return tr(lang, fmt.Sprintf("%d сұрақ дайын. Алдын ала қарап, сақтаңыз:\n%s", r.Count, link), fmt.Sprintf("Подготовлено вопросов: %d. Проверьте и сохраните:\n%s", r.Count, link), fmt.Sprintf("Prepared %d questions. Review and save:\n%s", r.Count, link))
	}
	parts := a.Parts
	if a.PerPart > 0 {
		parts = (r.Count + a.PerPart - 1) / a.PerPart
	}
	if parts <= 1 || parts > r.Count {
		return tr(lang, fmt.Sprintf("%d сұрақтық квиз дайын:\n%s\nТіркелмей ойнай аласыз. Сілтеме 24 сағатқа жарамды.", r.Count, link), fmt.Sprintf("Квиз готов. Количество вопросов: %d.\n%s\nМожно играть без регистрации. Ссылка действует 24 часа.", r.Count, link), fmt.Sprintf("Your %d-question quiz is ready:\n%s\nNo account required. The link is valid for 24 hours.", r.Count, link))
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	var rows []string
	start := 1
	for i := 0; i < parts; i++ {
		count := min(a.PerPart, r.Count-start+1)
		if a.PerPart == 0 {
			count = r.Count / parts
			if i < r.Count%parts {
				count++
			}
		}
		q := u.Query()
		q.Set("from", fmt.Sprint(start))
		q.Set("limit", fmt.Sprint(count))
		u.RawQuery = q.Encode()
		rows = append(rows, fmt.Sprintf("%d–%d\n%s", start, start+count-1, u.String()))
		start += count
	}
	return tr(lang, fmt.Sprintf("Барлығы %d сұрақ, %d бөлік:\n\n", r.Count, parts), fmt.Sprintf("Вопросов: %d. Частей: %d.\n\n", r.Count, parts), fmt.Sprintf("%d questions in %d parts:\n\n", r.Count, parts)) + strings.Join(rows, "\n\n") + tr(lang, "\n\nӘр сілтеме өз бөлігін ашады және 24 сағатқа жарамды.", "\n\nКаждая ссылка открывает свою часть. Ссылки действуют 24 часа.", "\n\nEach link opens its own part and is valid for 24 hours.")
}

func claimAgentJob(ctx context.Context) (claimedAgentJob, error) {
	var j claimedAgentJob
	err := db.QueryRow(ctx, `with candidate as (
		select id, attempts from wa_agent_jobs where expires_at>now() and (user_id is null or $3) and
		((status='queued' and next_at<=now()) or (status='running' and lease_until<=now()))
		order by created_at, id limit 1 for update skip locked
	) update wa_agent_jobs j set status='running', attempts=least(candidate.attempts+1,$1),
		lease_token=gen_random_uuid(), lease_until=now()+$2::interval, updated_at=now()
		from candidate where j.id=candidate.id
		returning j.id::text,j.lease_token::text,j.attempts,candidate.attempts >= $1`, maxAgentAttempts, agentLease, privateOn()).Scan(&j.ID, &j.Token, &j.Attempts, &j.Exhausted)
	return j, err
}

// Rotate the claim token before any provider work. Replaying even a concurrently
// executing claim cannot start generation twice. Read the payload from this row.
func startAgentAttempt(ctx context.Context, j *claimedAgentJob) error {
	return db.QueryRow(ctx, `update wa_agent_jobs set lease_token=gen_random_uuid(), lease_until=now()+$3::interval
		where id=$1::uuid and `+activeLease+`
		returning lease_token::text,idem,chat_hash,coalesce(user_id,0),chat_enc,request_enc,checkpoint_enc,attempts`,
		j.ID, j.Token, agentLease).Scan(&j.Token, &j.Idem, &j.ChatHash, &j.UserID, &j.ChatEnc, &j.RequestEnc, &j.CheckpointEnc, &j.Attempts)
}

func renewAgentLease(ctx context.Context, j claimedAgentJob, checkpoint string) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var active bool
	err := db.QueryRow(ctx, `update wa_agent_jobs set lease_until=now()+$3::interval,
		checkpoint_enc=case when $4='' then checkpoint_enc else $4 end,updated_at=now()
		where id=$1::uuid and `+activeLease+` returning true`, j.ID, j.Token, agentLease, checkpoint).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return errAgentLease
	}
	return err
}

func openAgentOutboxText(s Settings, jobID, address, enc string) (string, error) {
	return openAgentData[string](s, "delivery/"+jobID, s.HashHex("chat", address), enc)
}

// Each paragraph contains one complete question range and link. Split long
// lists on paragraph boundaries to fit the transport's message limit.
func agentQuizReplies(msg string) []Reply {
	var out []Reply
	current := ""
	for _, p := range strings.Split(msg, "\n\n") {
		if current == "" {
			current = p
		} else if utf8.RuneCountInString(current)+2+utf8.RuneCountInString(p) > 4000 {
			out = append(out, Reply{Text: current})
			current = p
		} else {
			current += "\n\n" + p
		}
	}
	if current != "" {
		out = append(out, Reply{Text: current})
	}
	return out
}

func retryAgentJob(ctx context.Context, j claimedAgentJob) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update wa_agent_jobs set status='queued',lease_until=null,lease_token=null,
			next_at=now()+($3 * interval '15 seconds'),updated_at=now()
			where id=$1::uuid and `+activeLease+` and attempts < $4`, j.ID, j.Token, j.Attempts, maxAgentAttempts)
		return err
	})
}

func agentJobFailure(lang string) string {
	return tr(lang, "Квизді аяқтай алмадым. Өтінішті қайта жіберіңіз.", "Не удалось закончить квиз. Отправьте запрос ещё раз.", "I couldn’t finish the quiz. Please send the request again.")
}

func processAgentJob(ctx context.Context, s Settings, j claimedAgentJob) (err error) {
	ctx, stop := context.WithTimeout(ctx, 8*time.Minute)
	defer stop()
	err = startAgentAttempt(ctx, &j)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	address, decryptErr := s.Open(0, j.ChatEnc)
	addressOK := decryptErr == nil && address != "" && j.ChatHash == s.HashHex("chat", address)
	lang := ""
	// Every failed execution, including a malformed ciphertext or provider panic,
	// goes through the same bounded retry/terminal transition.
	defer func() {
		if recover() != nil {
			err = errors.New("agent quiz panic")
		}
		if err == nil || ctx.Err() != nil {
			return
		}
		if errors.Is(err, errAgentLease) {
			err = nil
		} else if j.Attempts < maxAgentAttempts {
			err = retryAgentJob(ctx, j)
		} else {
			var replies []Reply
			if addressOK {
				replies = text(agentJobFailure(lang))
			}
			err = finishAgentJob(ctx, s, j, replies, "failed")
		}
	}()
	if !addressOK {
		return errCipher
	}
	job, err := openAgentData[agentQuizJob](s, "request/"+j.Idem, j.ChatHash, j.RequestEnc)
	if err != nil || job.ChatHash != j.ChatHash || job.Request.OwnerKey != j.ChatHash || job.UserID != j.UserID {
		return errCipher
	}
	lang = job.Action.Lang
	if j.Exhausted {
		return errors.New("agent quiz attempts exhausted")
	}
	var u *auth.User
	if j.UserID != 0 {
		var blocked bool
		u, blocked, err = loadUser(ctx, job.UserID)
		if err != nil {
			return err
		}
		if u == nil || blocked || u.NeedsConsent() {
			return finishAgentJob(ctx, s, j, text(agentJobFailure(lang)), "failed")
		}
	}
	checkpoints, err := openAgentData[map[int]json.RawMessage](s, "checkpoint/"+j.Idem, j.ChatHash, j.CheckpointEnc)
	if err != nil || checkpoints == nil {
		return errCipher
	}
	if CreateQuiz == nil {
		return errors.New("agent quiz service unavailable")
	}
	cctx, cancel := context.WithTimeout(ctx, 7*time.Minute)
	defer cancel()
	var mu sync.Mutex
	job.Request.Resume = make(map[int]json.RawMessage, len(checkpoints))
	for k, v := range checkpoints {
		job.Request.Resume[k] = v
	}
	job.Request.BudgetReserved = true
	job.Request.Checkpoint = func(index int, data json.RawMessage) error {
		mu.Lock()
		defer mu.Unlock()
		checkpoints[index] = data
		sealed, err := sealAgentData(s, "checkpoint/"+j.Idem, j.ChatHash, checkpoints, 16<<20)
		if err == nil {
			err = renewAgentLease(cctx, j, sealed)
		}
		if err != nil {
			cancel()
		}
		return err
	}
	if err := renewAgentLease(cctx, j, ""); err != nil {
		return err
	}
	// Some provider calls take longer than the lease without producing a batch.
	// Renew independently and stop waiting/running work when the row is revoked.
	heartbeat, stopHeartbeat := context.WithCancel(cctx)
	stopped := make(chan struct{})
	safego.Go("wabot: agent job heartbeat", func() {
		defer close(stopped)
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeat.Done():
				return
			case <-ticker.C:
				if err := renewAgentLease(heartbeat, j, ""); err != nil {
					if heartbeat.Err() == nil {
						cancel()
					}
					return
				}
			}
		}
	})
	defer func() { stopHeartbeat(); <-stopped }()
	// A quiz adapter can only publish a result by committing its durable writes
	// alongside this job. The returned in-memory URL cannot complete a job.
	var committed atomic.Bool
	run := quizjob.WithCommit(cctx, func(writeCtx context.Context, write quizjob.Write) (quizjob.Result, error) {
		// The final transaction holds the job row lock. Its own heartbeat must
		// not wait on that same lock and cancel a healthy, slow commit.
		stopHeartbeat()
		<-stopped
		if err := cctx.Err(); err != nil {
			return quizjob.Result{}, err
		}
		result, err := commitAgentQuiz(writeCtx, s, j, job, write)
		if err == nil {
			committed.Store(true)
		}
		return result, err
	})
	CreateQuiz(run, u, job.Request)
	if committed.Load() {
		return nil
	}
	if err := cctx.Err(); err != nil {
		return err
	}
	return errors.New("agent quiz did not commit")
}

func sweepAgentJobs(ctx context.Context) error {
	return db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from wa_agent_jobs where id in (
			select id from wa_agent_jobs where expires_at<=now() order by expires_at limit 256 for update skip locked)`)
		return err
	})
}

func agentJobsEnabled(ctx context.Context, s Settings) bool {
	return s.Ready() && config.Bool("WA_AGENT_ENABLED", true) && !paused(ctx, s)
}

func pollAgentQueueIntents(ctx context.Context, s Settings) {
	defer func() {
		if recover() != nil {
			log.Printf("wabot: agent intent poll interrupted")
		}
	}()
	if err := recoverAgentQueueIntents(ctx, s); err != nil && ctx.Err() == nil {
		log.Printf("wabot: agent intent recovery unavailable")
	}
}

func runNextAgentJob(ctx context.Context) {
	// The attempt handles provider panics. If an unexpected panic precedes that
	// handler, keep polling and let the uncommitted/expired claim be recovered.
	defer func() {
		if recover() != nil {
			log.Printf("wabot: agent job poll interrupted")
		}
	}()
	s := Load()
	if !agentJobsEnabled(ctx, s) {
		return
	}
	pollAgentQueueIntents(ctx, s)
	claimCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	j, err := claimAgentJob(claimCtx)
	if errors.Is(err, pgx.ErrNoRows) {
		return
	}
	if err != nil {
		log.Printf("wabot: agent job claim unavailable")
		return
	}
	if err := processAgentJob(ctx, s, j); err != nil && ctx.Err() == nil {
		log.Printf("wabot: agent job execution unavailable")
	}
}

// StartAgentJobs is independent of the HTTP request and resumes expired leases after restart.
func StartAgentJobs(ctx context.Context) {
	safego.Go("wabot: agent job sweeper", func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			safego.Do("wabot: agent job sweep", func() {
				sweepCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				if err := sweepAgentJobs(sweepCtx); err != nil && !errors.Is(err, db.ErrNoDB) && ctx.Err() == nil {
					log.Printf("wabot: agent job cleanup unavailable")
				}
				if err := sweepAgentState(sweepCtx); err != nil && !errors.Is(err, db.ErrNoDB) && ctx.Err() == nil {
					log.Printf("wabot: agent state cleanup unavailable")
				}
				if err := sweepAgentTraining(sweepCtx); err != nil && !errors.Is(err, db.ErrNoDB) && ctx.Err() == nil {
					log.Printf("wabot: agent training cleanup unavailable")
				}
				cancel()
				// A long provider call can occupy the generation worker for minutes.
				// Continue recovering interrupted admissions during that interval.
				if s := Load(); ctx.Err() == nil && agentJobsEnabled(ctx, s) {
					pollAgentQueueIntents(ctx, s)
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
	safego.Go("wabot: agent jobs", func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				safego.Do("wabot: agent job", func() { runNextAgentJob(ctx) })
			}
		}
	})
}

type agentJobReport struct {
	status  string
	saved   int
	replies []Reply
}

// Omitted owner is the anonymous chat scope. Signed-in callers pass the linked user ID.
func agentJobOwner(owner []int64) int64 {
	if len(owner) == 0 {
		return 0
	}
	if len(owner) != 1 || owner[0] < 0 {
		return -1
	}
	return owner[0]
}

func readAgentJobReport(ctx context.Context, s Settings, key, id string, userID int64) (agentJobReport, error) {
	var r agentJobReport
	if id == "" || userID < 0 {
		return r, pgx.ErrNoRows
	}
	var idem, checkpoint, result string
	err := db.QueryRow(ctx, `select status,idem,checkpoint_enc,result_enc from wa_agent_jobs
		where id=$1::uuid and chat_hash=$2 and coalesce(user_id,0)=$3 and expires_at>now()`, id, key, userID).Scan(&r.status, &idem, &checkpoint, &result)
	if err != nil {
		return r, err
	}
	if result != "" {
		r.replies, err = openAgentData[[]Reply](s, "result/"+id, key, result)
		return r, err
	}
	if checkpoint != "" {
		batches, err := openAgentData[map[int]json.RawMessage](s, "checkpoint/"+idem, key, checkpoint)
		if err != nil {
			return r, err
		}
		for _, raw := range batches {
			var batch struct{ Questions []json.RawMessage }
			if err := json.Unmarshal(raw, &batch); err != nil {
				return r, err
			}
			r.saved += len(batch.Questions)
		}
	}
	return r, nil
}

func agentJobStatus(ctx context.Context, key, id string, owner ...int64) (string, int) {
	r, _ := readAgentJobReport(ctx, Load(), key, id, agentJobOwner(owner))
	return r.status, r.saved
}

func agentJobStatusReply(ctx context.Context, s Settings, key, id, lang string, owner ...int64) []Reply {
	r, err := readAgentJobReport(ctx, s, key, id, agentJobOwner(owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return text(tr(lang, "Қазір тапсырма жоқ.", "Сейчас нет задачи.", "There’s no current task."))
	}
	if err != nil {
		return text(agentUnavailable(lang))
	}
	if len(r.replies) != 0 {
		return r.replies
	}
	switch r.status {
	case "queued":
		if r.saved == 0 {
			return text(tr(lang, "Квиз кезекте тұр.", "Квиз в очереди.", "Your quiz is in the queue."))
		}
		fallthrough
	case "running":
		return text(tr(lang, fmt.Sprintf("Квиз дайындалып жатыр. Сақталған сұрақ саны: %d.", r.saved), fmt.Sprintf("Квиз готовится. Сохранено вопросов: %d.", r.saved), fmt.Sprintf("Your quiz is in progress. Questions saved: %d.", r.saved)))
	case "cancelled":
		return text(tr(lang, "Тапсырма тоқтатылды.", "Задача отменена.", "The task was cancelled."))
	case "failed":
		return text(agentJobFailure(lang))
	default:
		return text(agentUnavailable(lang))
	}
}

func cancelAgentJob(ctx context.Context, key, id string, owner int64) error {
	if id == "" {
		return nil
	}
	return db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update wa_agent_jobs set status='cancelled',lease_token=null,lease_until=null,
			request_enc='',checkpoint_enc='',updated_at=now()
			where chat_hash=$1 and coalesce(user_id,0)=$2 and id=$3::uuid and status in ('queued','running') and expires_at>clock_timestamp()`, key, owner, id)
		if err == nil && tag.RowsAffected() == 0 {
			return errAgentJobInactive
		}
		return err
	})
}
