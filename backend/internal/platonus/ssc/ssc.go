// Package ssc talks to the Platonus "Student Service Centre" (ЦОО) REST API:
// listing applications, creating and submitting the automatic certificate
// ("справка по месту требования"), waiting until it is issued and downloading
// the resulting PDF.
//
// The package is transport-agnostic: callers pass a Doer that already adds the
// session headers (sid/token) and cookies. No retries are performed here.
package ssc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Doer is an already authenticated HTTP client (adds sid/token headers and cookies).
// A locally blocked request can report an error implementing DispatchPrevented.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// DispatchPrevented reports an explicit transport guarantee that a request
// never reached the HTTP transport. Ordinary network errors are ambiguous.
func DispatchPrevented(err error) bool {
	var blocked interface{ DispatchPrevented() }
	return errors.As(err, &blocked)
}

// Platonus document language ids (enums.Languages in the v6 sources;
// cross-checked with the sample: template "Үлгі_каз" has lang=2, "Шаблон_рус" lang=1).
// NOTE: kz is 2 and ru is 1, not the other way round.
const (
	LangRU = 1
	LangKZ = 2
	LangEN = 3
)

// LangCode returns the URL/Accept-Language code ("ru", "kz", "en") for a document language id.
func LangCode(id int) string {
	switch id {
	case LangKZ:
		return "kz"
	case LangEN:
		return "en"
	default:
		return "ru"
	}
}

// LangID maps "ru"/"kz"/"en" to a document language id (0 if unknown).
func LangID(code string) int {
	switch strings.ToLower(code) {
	case "ru":
		return LangRU
	case "kz", "kk":
		return LangKZ
	case "en":
		return LangEN
	}
	return 0
}

// Application status ids (enums.SSC.ApplicationStatus).
const (
	StatusSaved             = 1
	StatusSubmitted         = 2
	StatusAccepted          = 3
	StatusInWork            = 4
	StatusCompleted         = 5 // «Выполнена»
	StatusIssued            = 6 // «Выдана»
	StatusCanceled          = 7
	StatusCanceledAtRequest = 8
	StatusRejected          = 13
	StatusSuspended         = 14
)

// Platonus message types (enums.MessageTypes).
const (
	MsgError   = 1
	MsgInfo    = 2
	MsgWarning = 3
	MsgSuccess = 4
)

// Client is the SSC API client.
type Client struct {
	doer         Doer
	base         string
	lang         string // path language code, default "ru"
	poll         time.Duration
	beforeSubmit func(context.Context, int) error
}

// Option customises a Client.
type Option func(*Client)

// WithLang sets the path language code ("ru", "kz", "en").
func WithLang(code string) Option { return func(c *Client) { c.lang = code } }

// WithPollInterval overrides the WaitIssued polling interval (default 15s).
func WithPollInterval(d time.Duration) Option { return func(c *Client) { c.poll = d } }

// WithBeforeSubmit checkpoints a prepared draft immediately before the submit POST.
func WithBeforeSubmit(fn func(context.Context, int) error) Option {
	return func(c *Client) { c.beforeSubmit = fn }
}

// New creates a client. base is the Platonus origin, e.g. "https://platonus.kazatu.kz".
func New(doer Doer, base string, opts ...Option) *Client {
	c := &Client{doer: doer, base: strings.TrimRight(base, "/"), lang: "ru", poll: 15 * time.Second}
	for _, o := range opts {
		o(c)
	}
	return c
}

// HTTPError is returned for non-2xx responses.
type HTTPError struct {
	Method, Path string
	Status       int
	Body         string // truncated
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("platonus ssc: %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Body)
}

// IsAuthError reports a 401/403 (session probably expired; confirm with a cheap authed call,
// see PLATONUS_API.md: unknown paths also answer 403).
func (e *HTTPError) IsAuthError() bool { return e.Status == 401 || e.Status == 403 }

// PlatonusError is a business error message returned by Platonus (messageType=ERROR).
type PlatonusError struct {
	Text string
	Raw  string
}

func (e *PlatonusError) Error() string { return "platonus: " + e.Text }

func (c *Client) path(format string, a ...any) string {
	return fmt.Sprintf(format, a...)
}

func (c *Client) apiPrefix() string {
	return "/rest/student_service_centre/ssc_application_card"
}

func (c *Client) newReq(ctx context.Context, method, p string, q url.Values, body []byte) (*http.Request, error) {
	u := c.base + p
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", c.lang)
	if body != nil {
		req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	}
	return req, nil
}

const maxBody = 32 << 20

// do performs the request and returns the (size limited) body for 2xx responses.
func (c *Client) do(ctx context.Context, method, p string, q url.Values, body []byte) ([]byte, http.Header, error) {
	req, err := c.newReq(ctx, method, p, q, body)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.doer.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, nil, &HTTPError{Method: method, Path: p, Status: resp.StatusCode, Body: snippet(data)}
	}
	return data, resp.Header, nil
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}

// Message is a parsed Platonus message object ({message, messageHeader, messageType}).
type Message struct {
	Text    string
	Header  string
	Reasons []string
	Type    int
}

// IsError reports messageType == ERROR_MESSAGE.
func (m Message) IsError() bool { return m.Type == MsgError }

// parseMessage mirrors the v6 UI: `message = response.message ? response.message : response`.
// The message may be an object or a plain string (then the type is read from the top level).
// Verified live 2026-11-25: the submit answer is {"message": {"messageHeader": "…", "reasonList": ["…"],
// "messageType": 1|4, …}}: the human text is messageHeader (e.g. «Невозможно сохранить данные. Заполните все
// обязательные поля»), with details in reasonList; message.message may be empty. Text = messageHeader, plus the
// reasons; else the reasons; else message.message. messageType 4 = success, 1 = error.
func parseMessage(body []byte) Message {
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil {
		return Message{Text: snippet(body)}
	}
	obj := top
	var m Message
	var plain string
	if raw, ok := top["message"]; ok && len(raw) > 0 && string(raw) != "null" {
		var inner map[string]json.RawMessage
		if json.Unmarshal(raw, &inner) == nil {
			obj = inner
		} else {
			_ = json.Unmarshal(raw, &plain)
		}
	}
	if plain == "" {
		_ = json.Unmarshal(obj["message"], &plain)
	}
	_ = json.Unmarshal(obj["messageHeader"], &m.Header)
	var reasons []string
	_ = json.Unmarshal(obj["reasonList"], &reasons)
	var rs []string
	for _, r := range reasons {
		if r = strings.TrimSpace(r); r != "" {
			rs = append(rs, r)
		}
	}
	m.Reasons = rs
	m.Text = messageText(m.Header, plain, m.Reasons)
	if t, ok := obj["messageType"]; ok {
		_ = json.Unmarshal(t, &m.Type)
	} else if t, ok := top["messageType"]; ok {
		_ = json.Unmarshal(t, &m.Type)
	}
	return m
}

func messageText(header, plain string, reasons []string) string {
	switch h := strings.TrimSpace(header); {
	case h != "" && len(reasons) > 0:
		return h + ": " + strings.Join(reasons, "; ")
	case h != "":
		return h
	case len(reasons) > 0:
		return strings.Join(reasons, "; ")
	default:
		return strings.TrimSpace(plain)
	}
}

type writeAcknowledgment struct {
	ApplicationID        int             `json:"application_id"`
	CompanionRequiresAck bool            `json:"companionRequiresAck"`
	Message              json.RawMessage `json:"message"`
}

// decodeWriteAcknowledgment recognizes the nested SSC write contract. Every
// field that can change the write outcome must decode before it can be trusted.
func decodeWriteAcknowledgment(body []byte) (writeAcknowledgment, Message, error) {
	var ack *writeAcknowledgment
	if err := json.Unmarshal(body, &ack); err != nil {
		return writeAcknowledgment{}, Message{}, err
	}
	if ack == nil {
		return writeAcknowledgment{}, Message{}, errors.New("SSC write acknowledgment is empty")
	}
	var message Message
	if ack.Message != nil {
		var wire *struct {
			Type    int       `json:"messageType"`
			Header  string    `json:"messageHeader"`
			Plain   string    `json:"message"`
			Reasons []*string `json:"reasonList"`
		}
		if err := json.Unmarshal(ack.Message, &wire); err != nil {
			return writeAcknowledgment{}, Message{}, err
		}
		if wire == nil {
			return writeAcknowledgment{}, Message{}, errors.New("SSC write acknowledgment message is null")
		}
		message.Type, message.Header = wire.Type, wire.Header
		for _, reason := range wire.Reasons {
			if reason == nil {
				return writeAcknowledgment{}, Message{}, errors.New("SSC write acknowledgment reason is null")
			}
			if text := strings.TrimSpace(*reason); text != "" {
				message.Reasons = append(message.Reasons, text)
			}
		}
		message.Text = messageText(wire.Header, wire.Plain, message.Reasons)
	}
	return *ack, message, nil
}

var (
	// ErrTimeout is returned by WaitIssued when the deadline passes.
	ErrTimeout = errors.New("platonus ssc: timed out waiting for application to be issued")
	// ErrNotPDF is returned when a download is not a PDF.
	ErrNotPDF = errors.New("platonus ssc: downloaded document is not a PDF")
)
