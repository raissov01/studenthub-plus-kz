// Package notebook is «Кітаптан сұра» (FEATURE_NOTEBOOK, off by default; docs/NOTEBOOK.md): an AI that answers ONLY
// from one book, with page citations, and makes a summary, flashcards and a test from a page range. Sources are the
// licensed library PDFs (indexed once, on the first question, shared by everyone) and a student's own uploads
// (private: RLS, owner only; deleting one removes its file and every passage). It uses the chat's upstream
// (internal/chat: OPENAI_* key, model, client) and the value of its per-minute limit, counted per student, plus a
// daily limit per student.
package notebook

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

// Feature is the switch name (FEATURE_NOTEBOOK, off unless set).
const Feature = "notebook"

func perDay() int           { return config.Int("NOTEBOOK_LIMIT_PER_DAY", 30) }
func studyPerDay() int      { return config.Int("NOTEBOOK_STUDY_PER_DAY", 10) }
func uploadsPerDay() int    { return config.Int("NOTEBOOK_UPLOADS_PER_DAY", 5) }
func uploadsMax() int       { return config.Int("NOTEBOOK_UPLOADS_MAX", 10) }
func uploadMaxBytes() int64 { return int64(config.Int("NOTEBOOK_UPLOAD_MAX_MB", 20)) << 20 }
func uploadMaxPages() int   { return config.Int("NOTEBOOK_UPLOAD_MAX_PAGES", 300) }
func libIndexPerDay() int   { return config.Int("NOTEBOOK_LIBRARY_INDEX_PER_DAY", 30) }
func userIndexPerDay() int  { return config.Int("NOTEBOOK_USER_INDEX_PER_DAY", 5) }

const maxTextUpload = 1 << 20

// maxUploadAttempts: a failed upload is retried by later questions at most this many runs in all.
const maxUploadAttempts = 3

func concurrentAnswers() int { return config.Int("NOTEBOOK_CONCURRENT", 4) }

var answerSlots = sync.OnceValue(func() chan struct{} { return make(chan struct{}, max(1, concurrentAnswers())) })

// busy takes one of the NOTEBOOK_CONCURRENT answer slots (retrieval + the model call), waiting up to 15 s; false
// = the handler answered 503 busy.
func busy(w http.ResponseWriter, r *http.Request) (func(), bool) {
	t := time.NewTimer(15 * time.Second)
	defer t.Stop()
	select {
	case answerSlots() <- struct{}{}:
		return func() { <-answerSlots() }, true
	case <-t.C:
	case <-r.Context().Done():
	}
	w.Header().Set("Retry-After", "10")
	httpx.Error(w, r, http.StatusServiceUnavailable, "busy", msgLoad)
	return nil, false
}

var (
	refRe    = regexp.MustCompile(`^(?:[0-9]{1,12}|u[0-9]{1,12})$`)
	storedRe = regexp.MustCompile(`^[0-9a-f]{32}\.(pdf|txt)$`)

	msgBook     = httpx.Msg{KK: "Кітап табылмады.", RU: "Книга не найдена."}
	msgOff      = httpx.Msg{KK: "AI уақытша қолжетімсіз.", RU: "AI временно недоступен."}
	msgDay      = httpx.Msg{KK: "Бүгінгі «Кітаптан сұра» лимиті таусылды. Ертең қайта келіңіз.", RU: "Дневной лимит «Спросить у книги» исчерпан. Приходите завтра."}
	msgUpstream = httpx.Msg{KK: "AI сервисі жауап бермеді. Кейінірек қайталаңыз.", RU: "AI-сервис не ответил. Повторите позже."}
	msgQuestion = httpx.Msg{KK: "Сұрақты жазыңыз (ең көбі 1000 таңба).", RU: "Напишите вопрос (до 1000 символов)."}
	msgRange    = httpx.Msg{KK: "Беттерді дұрыс таңдаңыз (бір ретте 30 беттен аспайды).", RU: "Выберите страницы правильно (не больше 30 за раз)."}
	msgFailed   = httpx.Msg{KK: "Кітапты дайындау мүмкін болмады.", RU: "Не удалось подготовить книгу."}
	msgBusy     = httpx.Msg{KK: "Бүгін кітап дайындау лимиті таусылды. Ертең қайталаңыз.", RU: "На сегодня лимит подготовки книг исчерпан. Попробуйте завтра."}
	msgType     = httpx.Msg{KK: "Тек PDF немесе мәтін файлы (.txt, .md) жүктеледі.", RU: "Можно загрузить только PDF или текстовый файл (.txt, .md)."}
	msgLarge    = httpx.Msg{KK: "Файл тым үлкен.", RU: "Файл слишком большой."}
	msgPages    = httpx.Msg{KK: "Файлда бет тым көп.", RU: "В файле слишком много страниц."}
	msgInvalid  = httpx.Msg{KK: "Файл ашылмады: бұзылған немесе құпиясөзбен қорғалған.", RU: "Файл не открылся: повреждён или защищён паролем."}
	msgLoad     = httpx.Msg{KK: "Қазір сұрақ көп. Бірнеше секундтан кейін қайталаңыз.", RU: "Сейчас много вопросов. Повторите через несколько секунд."}
	msgMany     = httpx.Msg{KK: "Жүктелген кітап тым көп. Біразын өшіріңіз.", RU: "Слишком много загруженных книг. Удалите часть."}
)

func init() {
	me.RegisterExport("notebookUploads", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select id, title, bytes, pages, status, created_at from notebook_books
			where owner_id = app_user_id() order by created_at`)
	})
	// the rows go with the account (cascade); the files only once the deletion has committed (the hook runs inside
	// the deletion transaction, which may still roll back)
	me.RegisterDeleteHook(func(ctx context.Context, tx pgx.Tx, uid int64) error {
		rows, err := tx.Query(ctx, `select stored_name from notebook_books where owner_id = $1 and stored_name is not null`, uid)
		if err != nil {
			return err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(names) == 0 {
			return err
		}
		safego.Go("notebook: remove files", func() { removeAfterDelete(uid, names, 2*time.Second, 15) })
		return nil
	})
}

// removeAfterDelete removes the files of a deleted account once its users row is really gone: the deletion
// transaction commits within moments; if it rolled back the row stays and so do the files.
func removeAfterDelete(uid int64, names []string, every time.Duration, tries int) bool {
	for range tries {
		time.Sleep(every)
		var exists bool
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := db.QueryRow(ctx, `select exists(select 1 from users where id = $1)`, uid).Scan(&exists)
		cancel()
		if err != nil {
			continue
		}
		if !exists {
			for _, n := range names {
				removeStored(n)
			}
			return true
		}
	}
	log.Printf("notebook: account %d still exists, its %d files are kept", uid, len(names))
	return false
}

// Routes wires the notebook endpoints behind FEATURE_NOTEBOOK.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/notebook/books/{book}", auth.Need(status))
	h("POST /api/notebook/ask", auth.Write(auth.Need(askHandler)))
	h("POST /api/notebook/study", auth.Write(auth.Need(studyHandler)))
	h("GET /api/notebook/uploads", auth.Need(listUploads))
	h("POST /api/notebook/uploads", auth.Write(auth.Need(upload)))
	h("DELETE /api/notebook/uploads/{id}", auth.Write(auth.Need(deleteUpload)))
	h("GET /api/notebook/uploads/{id}/file", auth.Need(uploadFile))
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("notebook: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func uidKey(u *auth.User) string { return strconv.FormatInt(u.ID, 10) }

// limited counts one hit; on refusal it answers 429 with Retry-After.
func limited(w http.ResponseWriter, r *http.Request, key string, n int, window time.Duration, code string, m httpx.Msg) bool {
	ok, retry := ratelimit.Allow(r.Context(), key, n, window)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(retry.Seconds())))))
		httpx.Error(w, r, http.StatusTooManyRequests, code, m)
	}
	return !ok
}

func langOf(r *http.Request, v string) string {
	if v == "kk" || v == "ru" || v == "en" {
		return v
	}
	return httpx.Lang(r)
}

// ---------- books ----------

// BookState is a book's indexing state as the API shows it.
type BookState struct {
	Book      string    `json:"book"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Status    string    `json:"status"` // none | pending | indexing | ready | failed
	Pages     int       `json:"pages"`
	DonePages int       `json:"donePages"`
	Chunks    int       `json:"chunks"`
	Note      string    `json:"note,omitempty"`
	Bytes     int64     `json:"bytes,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	ID        int64     `json:"-"`
	updated   time.Time
	attempts  int
}

const stateCols = `id, kind, coalesce(file_id, ''), title, status, pages, done_pages, chunks, error, bytes, created_at, updated_at, attempts`

// book is the indexed book a question uses; Version (the row's last change) keys its cached vectors.
func (s BookState) book() Book {
	return Book{ID: s.ID, Ref: s.Book, Title: s.Title, Version: s.updated.UnixNano()}
}

func scanState(row pgx.Row) (BookState, error) {
	var s BookState
	var file string
	err := row.Scan(&s.ID, &s.Kind, &file, &s.Title, &s.Status, &s.Pages, &s.DonePages, &s.Chunks, &s.Note, &s.Bytes, &s.CreatedAt, &s.updated, &s.attempts)
	s.Book = file
	if s.Kind == "upload" {
		s.Book = "u" + strconv.FormatInt(s.ID, 10)
	}
	return s, err
}

// lookup finds the book a ref names, as uid sees it (RLS): ok false = no such book for this student. A library book
// that was never indexed has no row: it is returned with status "none" when its file exists.
func lookup(ctx context.Context, uid int64, ref string) (BookState, bool, error) {
	var s BookState
	var err error
	if id, isUp := strings.CutPrefix(ref, "u"); isUp {
		n, _ := strconv.ParseInt(id, 10, 64)
		err = withRead(ctx, uid, func(tx pgx.Tx) error {
			s, err = scanState(tx.QueryRow(ctx, `select `+stateCols+` from notebook_books where id = $1 and kind = 'upload'`, n))
			return err
		})
	} else {
		err = withRead(ctx, uid, func(tx pgx.Tx) error {
			s, err = scanState(tx.QueryRow(ctx, `select `+stateCols+` from notebook_books where file_id = $1 and kind = 'library'`, ref))
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			if _, name, ok := libraryFile(ref); ok {
				return BookState{Book: ref, Kind: "library", Title: titleOf(name), Status: "none"}, true, nil
			}
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return s, false, nil
	}
	return s, err == nil, err
}

// stale: a run that should be going is not (the process restarted) or a failure is old enough to retry.
func stale(s BookState) bool {
	switch s.Status {
	case "none":
		return true
	case "pending", "indexing":
		return !isRunning(s.ID)
	case "failed":
		// a library book retries hourly (its file may be fixed); an upload at most maxUploadAttempts times
		return time.Since(s.updated) > time.Hour && (s.Kind == "library" || s.attempts < maxUploadAttempts)
	}
	return false
}

// ensureIndexed starts indexing a book that is not ready (counted against the indexing budgets). It returns the
// state to show; started false with ok false means a budget refused it (the handler answered).
func ensureIndexed(w http.ResponseWriter, r *http.Request, u *auth.User, s BookState) (BookState, bool) {
	if s.Status == "ready" || !stale(s) {
		return s, true
	}
	ctx := r.Context()
	if s.Kind == "library" {
		if limited(w, r, "notebook:ix:u:"+uidKey(u), userIndexPerDay(), 24*time.Hour, "index_limit", msgBusy) ||
			limited(w, r, "notebook:ix:lib", libIndexPerDay(), 24*time.Hour, "index_limit", msgBusy) {
			return s, false
		}
		if s.Status == "none" {
			err := db.Tx(ctx, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `insert into notebook_books (kind, file_id, title) values ('library', $1, $2)
					on conflict (file_id) where kind = 'library' do nothing`, s.Book, s.Title); err != nil {
					return err
				}
				return tx.QueryRow(ctx, `select id from notebook_books where file_id = $1 and kind = 'library'`, s.Book).Scan(&s.ID)
			})
			if err != nil {
				fail(w, r, "create library book", err)
				return s, false
			}
		}
	} else if limited(w, r, "notebook:ix:u:"+uidKey(u), userIndexPerDay(), 24*time.Hour, "index_limit", msgBusy) {
		// re-indexing an own upload (interrupted or failed) costs like a library book
		return s, false
	}
	db.Tx(ctx, func(tx pgx.Tx) error { //nolint:errcheck // best effort: the run sets it again
		_, err := tx.Exec(ctx, `update notebook_books set status = 'pending', updated_at = now() where id = $1 and status <> 'ready'`, s.ID)
		return err
	})
	s.Status = "pending"
	kick(s.ID, s.Kind == "library")
	if !async { // tests: the run is over
		if fresh, ok, err := lookup(ctx, u.ID, s.Book); err == nil && ok {
			s = fresh
		}
	}
	return s, true
}

func refOf(w http.ResponseWriter, r *http.Request, ref string) bool {
	if !refRe.MatchString(ref) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
		return false
	}
	return true
}

// status: GET /api/notebook/books/{book} — the indexing state (polled while a book is being prepared).
func status(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ref := r.PathValue("book")
	if !refOf(w, r, ref) {
		return
	}
	s, ok, err := lookup(r.Context(), u.ID, ref)
	switch {
	case err != nil:
		fail(w, r, "status", err)
	case !ok:
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
	default:
		if s.Status == "failed" {
			s.Note = "" // the internal reason stays in the log / row
		}
		httpx.JSON(w, http.StatusOK, s)
	}
}

// gate: consent, a key, the chat's per-minute limit; then the book, indexed (202 while it is being prepared).
func gate(w http.ResponseWriter, r *http.Request, u *auth.User, ref string) (BookState, bool) {
	if !refOf(w, r, ref) {
		return BookState{}, false
	}
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return BookState{}, false
	}
	if !chat.Ready() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "ai_off", msgOff)
		return BookState{}, false
	}
	// the chat's per-minute limit value (CHAT_LIMIT_PER_MIN), counted per student (the chat itself counts per IP)
	if limited(w, r, "notebook:m:"+uidKey(u), chat.PerMinute(), time.Minute, "rate_limited", httpx.MsgSlow) {
		return BookState{}, false
	}
	s, ok, err := lookup(r.Context(), u.ID, ref)
	if err != nil {
		fail(w, r, "lookup", err)
		return s, false
	}
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
		return s, false
	}
	if s, ok = ensureIndexed(w, r, u, s); !ok {
		return s, false
	}
	switch s.Status {
	case "ready":
		return s, true
	case "failed":
		httpx.Error(w, r, http.StatusUnprocessableEntity, "index_failed", msgFailed)
	default:
		httpx.JSON(w, http.StatusAccepted, s)
	}
	return s, false
}

// askHandler: POST /api/notebook/ask {book, question, lang} → 200 Answer, or 202 {status…} while the book is being
// indexed (the browser polls GET /api/notebook/books/{book} and asks again).
func askHandler(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var body struct {
		Book     string `json:"book"`
		Question string `json:"question"`
		Lang     string `json:"lang"`
	}
	if err := httpx.Decode(r, &body, 8<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	q := strings.TrimSpace(body.Question)
	if q == "" || utf8.RuneCountInString(q) > maxQuestion {
		httpx.Error(w, r, http.StatusBadRequest, "bad_question", msgQuestion)
		return
	}
	lang := langOf(r, body.Lang)
	s, ok := gate(w, r, u, body.Book)
	if !ok {
		return
	}
	if limited(w, r, "notebook:d:"+uidKey(u), perDay(), 24*time.Hour, "day_limit", msgDay) {
		return
	}
	done, ok := busy(w, r)
	if !ok {
		return
	}
	defer done()
	ans, st, err := ask(r.Context(), u.ID, []Book{s.book()}, q, lang)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("notebook: ask book %s: %v", s.Book, err)
		}
		httpx.Error(w, r, http.StatusBadGateway, "ai_upstream", msgUpstream)
		return
	}
	log.Printf("notebook: ask book=%s found=%t passages=%d best=%.2f tokens embed=%d in=%d out=%d",
		s.Book, ans.Found, st.Passages, st.Best, st.Embed.TotalTokens, st.Chat.PromptTokens, st.Chat.CompletionTokens)
	httpx.JSON(w, http.StatusOK, ans)
}

// studyHandler: POST /api/notebook/study {book, kind: summary|cards|quiz, from, to, count?, lang} → 200 Study.
func studyHandler(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var body struct {
		Book  string `json:"book"`
		Kind  string `json:"kind"`
		From  int    `json:"from"`
		To    int    `json:"to"`
		Count int    `json:"count"`
		Lang  string `json:"lang"`
	}
	if err := httpx.Decode(r, &body, 4<<10); err != nil || !StudyKinds[body.Kind] {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if body.From < 1 || body.To < body.From || body.To-body.From >= studyMaxPages || body.To > 5000 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_range", msgRange)
		return
	}
	count := body.Count
	if count == 0 {
		count = map[string]int{"summary": 8, "cards": 10, "quiz": 8}[body.Kind]
	}
	if count < 1 || count > 20 {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	lang := langOf(r, body.Lang)
	s, ok := gate(w, r, u, body.Book)
	if !ok {
		return
	}
	if limited(w, r, "notebook:s:"+uidKey(u), studyPerDay(), 24*time.Hour, "day_limit", msgDay) {
		return
	}
	done, ok := busy(w, r)
	if !ok {
		return
	}
	defer done()
	out, usage, err := study(r.Context(), u.ID, s.book(), body.Kind, lang, body.From, body.To, count)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("notebook: study book %s: %v", s.Book, err)
		}
		httpx.Error(w, r, http.StatusBadGateway, "ai_upstream", msgUpstream)
		return
	}
	log.Printf("notebook: study book=%s kind=%s pages=%d-%d found=%t dropped=%d tokens in=%d out=%d",
		s.Book, body.Kind, body.From, body.To, out.Found, out.Dropped, usage.PromptTokens, usage.CompletionTokens)
	httpx.JSON(w, http.StatusOK, out)
}

// ---------- own uploads ----------

func listUploads(w http.ResponseWriter, r *http.Request, u *auth.User) {
	out := []BookState{}
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+stateCols+` from notebook_books where owner_id = app_user_id() and kind = 'upload' order by created_at desc`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			s, err := scanState(rows)
			if err != nil {
				return err
			}
			if s.Status == "failed" {
				s.Note = ""
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, "uploads", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "max": uploadsMax(), "maxMB": uploadMaxBytes() >> 20, "maxPages": uploadMaxPages()})
}

var (
	errType    = errors.New("type")
	errLarge   = errors.New("large")
	errInvalid = errors.New("invalid")
	errMany    = errors.New("many")
)

// readFile reads the one "file" part of a multipart body into a temporary file in dir (never in memory whole).
func readFile(w http.ResponseWriter, r *http.Request, dir string) (tmp, orig string, size int64, err error) {
	limit := uploadMaxBytes()
	r.Body = http.MaxBytesReader(w, r.Body, limit+64<<10)
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" || params["boundary"] == "" {
		return "", "", 0, errInvalid
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return "", "", 0, errInvalid
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			removeTmp(tmp)
			var mb *http.MaxBytesError
			if errors.As(err, &mb) {
				return "", "", 0, errLarge
			}
			return "", "", 0, errInvalid
		}
		if part.FormName() != "file" || tmp != "" {
			part.Close()
			removeTmp(tmp)
			return "", "", 0, errInvalid
		}
		orig = part.FileName()
		if err := os.MkdirAll(dir, 0o750); err != nil {
			part.Close()
			return "", "", 0, err
		}
		f, err := os.CreateTemp(dir, ".up-*")
		if err != nil {
			part.Close()
			return "", "", 0, err
		}
		tmp = f.Name()
		size, err = io.Copy(f, io.LimitReader(part, limit+1))
		part.Close()
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			removeTmp(tmp)
			var mb *http.MaxBytesError
			if errors.As(err, &mb) {
				return "", "", 0, errLarge
			}
			return "", "", 0, errInvalid
		}
		if size > limit {
			removeTmp(tmp)
			return "", "", 0, errLarge
		}
	}
	if tmp == "" || size == 0 {
		removeTmp(tmp)
		return "", "", 0, errInvalid
	}
	return tmp, orig, size, nil
}

func removeTmp(p string) {
	if p != "" {
		_ = os.Remove(p)
	}
}

func removeStored(name string) {
	if !storedRe.MatchString(name) {
		return
	}
	if err := os.Remove(filepath.Join(uploadDir(), name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("notebook: remove %s: %v", name, err)
	}
}

// sniff decides the kind by the content: a PDF by its header, a note by being valid UTF-8 text with a text name.
func sniff(path, orig string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 8<<10)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if strings.HasPrefix(string(head), "%PDF-") {
		return "pdf", nil
	}
	ext := strings.ToLower(filepath.Ext(orig))
	if ext != ".txt" && ext != ".md" {
		return "", errType
	}
	st, err := f.Stat()
	if err != nil || st.Size() > maxTextUpload {
		return "", errLarge
	}
	all, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(all) || strings.ContainsRune(string(all), 0) {
		return "", errType
	}
	bad := 0
	for _, c := range string(all) {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' && c != '\f' {
			bad++
		}
	}
	if bad*100 > len(all) {
		return "", errType
	}
	return "txt", nil
}

func randomName(kind string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]) + "." + kind, nil
}

// upload: POST /api/notebook/uploads (multipart, one "file": PDF ≤ NOTEBOOK_UPLOAD_MAX_MB / _PAGES, or .txt/.md ≤ 1 MB)
// → 201 BookState. The file is private (UPLOAD_DIR/notebook/<random>, 0640) and indexed in the background.
func upload(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	if !chat.Ready() {
		httpx.Error(w, r, http.StatusServiceUnavailable, "ai_off", msgOff)
		return
	}
	ctx := r.Context()
	var count int
	if err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from notebook_books where owner_id = app_user_id()`).Scan(&count)
	}); err != nil {
		fail(w, r, "count uploads", err)
		return
	}
	if count >= uploadsMax() {
		httpx.Error(w, r, http.StatusConflict, "limit_reached", msgMany)
		return
	}
	dir := uploadDir()
	tmp, orig, size, err := readFile(w, r, dir)
	if err != nil {
		uploadErr(w, r, err)
		return
	}
	defer removeTmp(tmp) // renamed away on success
	kind, err := sniff(tmp, orig)
	if err != nil {
		uploadErr(w, r, err)
		return
	}
	pages := 0
	if kind == "pdf" {
		if pages, err = pageCount(ctx, tmp); err != nil {
			uploadErr(w, r, errInvalid)
			return
		}
		if pages > uploadMaxPages() {
			httpx.Error(w, r, http.StatusRequestEntityTooLarge, "file_pages", msgPages)
			return
		}
	}
	// counted once the file is known to be good: a rejected file costs nothing (the write limit bounds retries)
	if limited(w, r, "notebook:up:u:"+uidKey(u), uploadsPerDay(), 24*time.Hour, "day_limit", msgDay) {
		return
	}
	name, err := randomName(kind)
	if err != nil {
		fail(w, r, "name", err)
		return
	}
	if err := os.Chmod(tmp, 0o640); err != nil {
		fail(w, r, "chmod", err)
		return
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		fail(w, r, "store", err)
		return
	}
	title := strings.TrimSuffix(filepath.Base(strings.ReplaceAll(orig, `\`, "/")), filepath.Ext(orig))
	title = chat.Sanitize(title, 120)
	if title == "" || title == "." {
		title = "PDF"
	}
	var s BookState
	err = db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		// one upload of a student at a time: two parallel ones cannot both pass the cap
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('notebook:upload:' || $1::text, 0))`, u.ID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from notebook_books where owner_id = app_user_id()`).Scan(&n); err != nil {
			return err
		}
		if n >= uploadsMax() {
			return errMany
		}
		var err error
		s, err = scanState(tx.QueryRow(ctx, `insert into notebook_books (kind, owner_id, stored_name, title, bytes, pages)
			values ('upload', app_user_id(), $1, $2, $3, $4) returning `+stateCols, name, title, size, pages))
		return err
	})
	if err != nil {
		removeStored(name)
		if errors.Is(err, errMany) {
			httpx.Error(w, r, http.StatusConflict, "limit_reached", msgMany)
			return
		}
		fail(w, r, "insert upload", err)
		return
	}
	kick(s.ID, false)
	if !async {
		if fresh, ok, err := lookup(ctx, u.ID, s.Book); err == nil && ok {
			s = fresh
		}
	}
	httpx.JSON(w, http.StatusCreated, s)
}

func uploadErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errLarge):
		httpx.Error(w, r, http.StatusRequestEntityTooLarge, "file_large", msgLarge)
	case errors.Is(err, errType):
		httpx.Error(w, r, http.StatusUnsupportedMediaType, "file_type", msgType)
	case errors.Is(err, errInvalid):
		httpx.Error(w, r, http.StatusBadRequest, "file_invalid", msgInvalid)
	default:
		fail(w, r, "upload", err)
	}
}

func uploadID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
		return 0, false
	}
	return id, true
}

// deleteUpload: DELETE /api/notebook/uploads/{id} — the row (its pages and passages cascade) and the file. Own only:
// under RLS another student's id deletes nothing (404).
func deleteUpload(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := uploadID(w, r)
	if !ok {
		return
	}
	var name string
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `delete from notebook_books where id = $1 and kind = 'upload' and owner_id = app_user_id() returning stored_name`, id).Scan(&name)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
		return
	}
	if err != nil {
		fail(w, r, "delete upload", err)
		return
	}
	removeStored(name)
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

// uploadFile: GET /api/notebook/uploads/{id}/file — the owner's own file (a citation opens it at the page).
func uploadFile(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := uploadID(w, r)
	if !ok {
		return
	}
	var name, title string
	ctx := r.Context()
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select stored_name, title from notebook_books where id = $1 and kind = 'upload' and owner_id = app_user_id()`, id).Scan(&name, &title)
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !storedRe.MatchString(name)) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
		return
	}
	if err != nil {
		fail(w, r, "file", err)
		return
	}
	f, err := os.Open(filepath.Join(uploadDir(), name))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgBook)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fail(w, r, "stat", err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	if strings.HasSuffix(name, ".txt") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": title + filepath.Ext(name)}))
	http.ServeContent(w, r, "", st.ModTime(), f)
}
