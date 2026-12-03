package wabot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// The engine behind paid works is gylym-bot's internal API (its docs/WHATSAPP_API.md): GYLYM_API_URL on the shared
// Docker network, GYLYM_API_SECRET as a bearer token. It gets a hashed chat id, the order and the receipt file; never a
// phone number.

// WorkOrder is one order to create. Key makes a retry return the same order.
type WorkOrder struct {
	User   string `json:"wa_user"`
	Kind   string `json:"kind"`
	Topic  string `json:"topic"`
	Size   int    `json:"size"`
	Lang   string `json:"language"`
	Photos bool   `json:"photos"`
	Key    string `json:"idempotency_key"`
	// Price is the quote the student approved: the engine creates nothing at another price («price_changed»).
	Price int `json:"expected_price_kzt"`
}

// WorkFile is one result file; Token downloads it for a few minutes.
type WorkFile struct {
	Name  string `json:"name"`
	Token string `json:"token"`
}

// WorkStatus is the engine's view of an order: awaiting_payment, pending_admin, rejected, expired, paid, generating,
// done, failed or refunded. Price is the full price; Due is what is left to transfer by Kaspi when the balance of an
// earlier refund covers a part.
type WorkStatus struct {
	OrderID  int64  `json:"order_id"`
	Status   string `json:"status"`
	Price    int    `json:"price_kzt"`
	Due      int    `json:"amount_due_kzt"`
	Rejected bool   `json:"receipt_rejected"` // awaiting_payment after a rejected receipt: another one is taken for a day
	Kaspi    struct {
		Name  string `json:"name"`
		Phone string `json:"phone"`
	} `json:"kaspi"`
	Files    []WorkFile `json:"files"`
	Message  string     `json:"message"`
	PaidWith string     `json:"paid_with"`
}

// WorksError is a refusal of the engine (HTTP 4xx with a machine code).
type WorksError struct {
	Code   string
	Status int
}

func (e *WorksError) Error() string { return "works: " + e.Code + " (" + strconv.Itoa(e.Status) + ")" }

// WorksAPI is the engine (tests replace Works with a fake).
type WorksAPI interface {
	Ready() bool
	Quote(ctx context.Context, kind string, size int, photos bool) (int, error)
	Create(ctx context.Context, o WorkOrder) (WorkStatus, error)
	Receipt(ctx context.Context, orderID int64, user, fileName string, data []byte) (WorkStatus, error)
	Status(ctx context.Context, orderID int64, user string) (WorkStatus, error)
	// Cancel closes an order that still waits for its receipt, so the balance it holds returns at once.
	Cancel(ctx context.Context, orderID int64, user string) error
	File(ctx context.Context, token string, limit int64) ([]byte, error)
}

// Works is the engine client.
var Works WorksAPI = gylymAPI{}

var errWorkFileLarge = errors.New("works: file too large")

type gylymAPI struct{}

func (gylymAPI) base() string {
	return strings.TrimRight(config.Str("GYLYM_API_URL", ""), "/")
}

func (g gylymAPI) Ready() bool {
	u, err := url.Parse(g.base())
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && len(config.Str("GYLYM_API_SECRET", "")) >= 32
}

func (g gylymAPI) do(ctx context.Context, timeout time.Duration, method, path, contentType string, body io.Reader, limit int64) ([]byte, error) {
	if !g.Ready() {
		return nil, errors.New("works: engine is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, g.base()+"/internal/wa"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+config.Str("GYLYM_API_SECRET", ""))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("works: engine unreachable") // the error text would carry the internal address
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, errors.New("works: engine response unreadable")
	}
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" || len(e.Error) > 64 {
			e.Error = "http_error"
		}
		return nil, &WorksError{Code: e.Error, Status: resp.StatusCode}
	}
	if int64(len(raw)) > limit {
		return nil, errWorkFileLarge
	}
	return raw, nil
}

func (g gylymAPI) json(ctx context.Context, timeout time.Duration, method, path string, in, out any) error {
	var body io.Reader
	contentType := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, contentType = bytes.NewReader(b), "application/json"
	}
	raw, err := g.do(ctx, timeout, method, path, contentType, body, 1<<20)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (g gylymAPI) Quote(ctx context.Context, kind string, size int, photos bool) (int, error) {
	var out struct {
		Price int `json:"price_kzt"`
	}
	err := g.json(ctx, 10*time.Second, http.MethodPost, "/quote", map[string]any{"kind": kind, "pages_or_slides": size, "photos": photos}, &out)
	return out.Price, err
}

func (g gylymAPI) Create(ctx context.Context, o WorkOrder) (WorkStatus, error) {
	var out WorkStatus
	err := g.json(ctx, 20*time.Second, http.MethodPost, "/orders", o, &out)
	return out, err
}

func (g gylymAPI) Status(ctx context.Context, orderID int64, user string) (WorkStatus, error) {
	var out WorkStatus
	// A finished order may convert its PDF copy on the first read: allow for it.
	err := g.json(ctx, 90*time.Second, http.MethodGet, fmt.Sprintf("/orders/%d?wa_user=%s", orderID, url.QueryEscape(user)), nil, &out)
	return out, err
}

func (g gylymAPI) Cancel(ctx context.Context, orderID int64, user string) error {
	var out WorkStatus
	return g.json(ctx, 10*time.Second, http.MethodPost, fmt.Sprintf("/orders/%d/cancel?wa_user=%s", orderID, url.QueryEscape(user)), nil, &out)
}

func (g gylymAPI) Receipt(ctx context.Context, orderID int64, user, fileName string, data []byte) (WorkStatus, error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	part, err := form.CreateFormFile("file", fileName)
	if err != nil {
		return WorkStatus{}, err
	}
	if _, err := part.Write(data); err != nil {
		return WorkStatus{}, err
	}
	if err := form.Close(); err != nil {
		return WorkStatus{}, err
	}
	// The receipt is read by a vision model on the other side.
	raw, err := g.do(ctx, 150*time.Second, http.MethodPost, fmt.Sprintf("/orders/%d/receipt?wa_user=%s", orderID, url.QueryEscape(user)),
		form.FormDataContentType(), &buf, 1<<20)
	if err != nil {
		return WorkStatus{}, err
	}
	var out WorkStatus
	return out, json.Unmarshal(raw, &out)
}

func (g gylymAPI) File(ctx context.Context, token string, limit int64) ([]byte, error) {
	return g.do(ctx, 60*time.Second, http.MethodGet, "/files/"+url.PathEscape(token), "", nil, limit)
}
