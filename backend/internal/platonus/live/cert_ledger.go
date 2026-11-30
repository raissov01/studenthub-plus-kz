package live

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

type certResponse struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

type certRequest struct {
	id            int64
	key           string
	service       int
	languages     []int
	state         string
	appID         int
	started       time.Time
	providerOwner []byte
	fingerprint   []byte
	response      certResponse
}

const certRequestColumns = `id, coalesce(idempotency_key, ''), service_id, languages, state, coalesce(application_id, 0),
	created_at, provider_owner, request_fingerprint, response`

func scanCertRequest(dbRow pgx.Row) (*certRequest, error) {
	var row certRequest
	var body []byte
	err := dbRow.Scan(&row.id, &row.key, &row.service, &row.languages, &row.state, &row.appID,
		&row.started, &row.providerOwner, &row.fingerprint, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if body != nil {
		if err := json.Unmarshal(body, &row.response); err != nil {
			return nil, err
		}
	}
	return &row, nil
}

func certLockKey(userID int64) string { return "platonus-cert:" + strconv.FormatInt(userID, 10) }

func keyedCertRequest(ctx context.Context, uid int64, key string) (*certRequest, error) {
	if key == "" {
		return nil, nil
	}
	return scanCertRequest(db.QueryRow(ctx, `select `+certRequestColumns+
		` from platonus_cert_requests where user_id = $1 and idempotency_key = $2`, uid, key))
}

func unresolvedCertRequest(ctx context.Context, uid int64, service int) (*certRequest, error) {
	return scanCertRequest(db.QueryRow(ctx, `select `+certRequestColumns+`
		from platonus_cert_requests where user_id = $1 and
		((state = 'reserved' and created_at > now() - interval '2 minutes')
		 or (service_id = $2 and (state in ('reserved', 'creating', 'draft', 'submitting', 'unknown')
			or (state = 'failed' and response->>'status' = '0'))))
		order by id limit 1`, uid, service))
}

func (row *certRequest) replay(w http.ResponseWriter) bool {
	if row.state == "unknown" || row.response.Status < 200 || row.response.Status > 599 || len(row.response.Body) == 0 {
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Idempotent-Replay", "true")
	w.WriteHeader(row.response.Status)
	_, _ = w.Write(row.response.Body)
	return true
}

func certFingerprint(uid int64, req ssc.CertificateRequest) []byte {
	body, _ := json.Marshal(req)
	mac := hmac.New(sha256.New, auth.PlatonusSessionKey())
	fmt.Fprintf(mac, "platonus-certificate-v1:%d:", uid)
	mac.Write(body)
	return mac.Sum(nil)
}

// certTrackingReference binds a chat card to one provider account and
// application. It carries no provider account ID and cannot authorize a read.
func certTrackingReference(owner []byte, appID int) string {
	if len(owner) == 0 || appID <= 0 {
		return ""
	}
	mac := hmac.New(sha256.New, owner)
	fmt.Fprintf(mac, "platonus-certificate-tracking-v1:%d", appID)
	return hex.EncodeToString(mac.Sum(nil))
}

// reserveCert writes the audit and the preflight together. A takeover of a
// recovered, still unsubmitted draft uses the original application and moves
// its daily-limit slot to the new key in the same transaction.
func reserveCert(ctx context.Context, uid int64, key string, req ssc.CertificateRequest, fingerprint, providerOwner []byte, take, resume *certRequest, replaced certResponse) (row *certRequest, capped bool, err error) {
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var n int
		var excluding int64
		if take != nil {
			excluding = take.id
		}
		if err := tx.QueryRow(ctx, `select count(*) from platonus_cert_requests where user_id = $1 and id <> $2
			and created_at > now() - interval '24 hours' and `+counted, uid, excluding).Scan(&n); err != nil {
			return err
		}
		if n >= CertPerDay {
			capped = true
			return nil
		}
		var appID int
		state := "preflight"
		if take != nil {
			appID, state = take.appID, "draft"
			if err := writeCertOutcome(ctx, tx, take.id, take.state, "rejected", 0, replaced, 0); err != nil {
				return err
			}
			if resume != nil {
				var err error
				row, err = scanCertRequest(tx.QueryRow(ctx, `update platonus_cert_requests set state = 'draft',
					application_id = $2, created_at = now() where id = $1 and state = 'preflight' and provider_owner = $3 returning `+certRequestColumns,
					resume.id, appID, providerOwner))
				if err == nil && row == nil {
					return pgx.ErrNoRows
				}
				return err
			}
		}
		var err error
		row, err = scanCertRequest(tx.QueryRow(ctx, `insert into platonus_cert_requests
			(user_id, idempotency_key, service_id, languages, request_fingerprint, provider_owner, state, application_id)
			values ($1, nullif($2, ''), $3, $4, $5, $6, $7, nullif($8, 0)) returning `+certRequestColumns,
			uid, key, req.ServiceID, req.Languages, fingerprint, providerOwner, state, appID))
		if err != nil {
			return err
		}
		meta, _ := json.Marshal(map[string]any{"service": req.ServiceID, "languages": req.Languages, "orgType": req.OrgType, "request": row.id})
		_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, meta) values ($1, $2, $1, $3::jsonb)`,
			uid, auditAction, string(meta))
		return err
	})
	return
}

func (row *certRequest) checkpoint(ctx context.Context, state string, appID int) error {
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update platonus_cert_requests set state = $2, application_id = nullif($3, 0),
			created_at = case when state = 'preflight' then now() else created_at end
			where id = $1 and state = $4 and provider_owner is not null`, row.id, state, appID, row.state)
		if err == nil && tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return err
	})
	if err == nil {
		row.state, row.appID = state, appID
	}
	return err
}

func respondCert(status int, body any) certResponse {
	b, err := json.Marshal(body)
	if err != nil {
		panic(err) // Certificate responses contain only JSON primitives and typed views.
	}
	return certResponse{Status: status, Body: b}
}

func writeCertOutcome(ctx context.Context, tx pgx.Tx, id int64, priorState, state string, appID int, response certResponse, provenService int) error {
	b, err := json.Marshal(response)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `update platonus_cert_requests set state = $2, application_id = nullif($3, 0),
		response = $4::jsonb, resolved_at = now(), provider_owner = null, request_fingerprint = null where id = $1 and state = $5`,
		id, state, appID, string(b), priorState)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	if provenService != 0 {
		_, err = tx.Exec(ctx, `insert into platonus_service_success (service_id) values ($1)
			on conflict (service_id) do update set last_at = now(), successes = platonus_service_success.successes + 1`, provenService)
	}
	return err
}

func (row *certRequest) resolve(ctx context.Context, state string, appID int, response certResponse, provenService int) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return db.Tx(ctx, func(tx pgx.Tx) error {
		return writeCertOutcome(ctx, tx, row.id, row.state, state, appID, response, provenService)
	})
}

var (
	msgCertPersist = httpx.Msg{
		KK: "SIVA өтініш күйін сақтай алмады. Өтініштер тізімін тексеріп, осы сұранысты қайталаңыз.",
		RU: "SIVA не сохранила состояние заявки. Проверьте список заявок и повторите этот запрос.",
	}
	msgCertPersistKnown = httpx.Msg{
		KK: "SIVA №%d өтінішінің күйін сақтай алмады. Өтініштер тізімін тексеріп, осы сұранысты қайталаңыз.",
		RU: "SIVA не сохранила состояние заявки №%d. Проверьте список заявок и повторите этот запрос.",
	}
)

func certPersistenceFailure(w http.ResponseWriter, r *http.Request, appID int, err error) {
	log.Printf("platonus live: cert ledger: %s", errClass(err))
	body := map[string]any{"code": "cert_persistence_failed", "message": msgText(r, msgCertPersist)}
	if appID > 0 {
		body["applicationId"] = appID
		body["message"] = fmt.Sprintf(msgText(r, msgCertPersistKnown), appID)
	}
	httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"error": body})
}
