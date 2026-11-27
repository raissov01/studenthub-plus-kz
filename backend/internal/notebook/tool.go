package notebook

// Entry points for cmd/notebook-ingest (the batch tool: index library books ahead of the first question and measure
// the cost of a question). They run as the connection owner, never for a request.

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

// LibraryBook returns the row id of library book fileID, creating the row when its file is in NOTEBOOK_LIBRARY_DIR.
func LibraryBook(ctx context.Context, fileID string) (int64, string, error) {
	if !refRe.MatchString(fileID) || fileID[0] == 'u' {
		return 0, "", errors.New("not a library id")
	}
	_, name, ok := libraryFile(fileID)
	if !ok {
		return 0, "", errors.New("no such file in NOTEBOOK_LIBRARY_DIR")
	}
	var id int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into notebook_books (kind, file_id, title) values ('library', $1, $2)
			on conflict (file_id) where kind = 'library' do nothing`, fileID, titleOf(name)); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select id from notebook_books where file_id = $1 and kind = 'library'`, fileID).Scan(&id)
	})
	return id, titleOf(name), err
}

// AskLibrary answers a question from one indexed library book (as the owner, no limits).
func AskLibrary(ctx context.Context, fileID, question, lang string) (Answer, AskStats, error) {
	s, ok, err := lookup(ctx, 0, fileID)
	if err != nil || !ok || s.Status != "ready" {
		if err == nil {
			err = errors.New("book is not indexed")
		}
		return Answer{}, AskStats{}, err
	}
	return ask(ctx, 0, []Book{{ID: s.ID, Ref: s.Book, Title: s.Title}}, question, lang)
}

// StudyLibrary makes a study output from pages from..to of an indexed library book.
func StudyLibrary(ctx context.Context, fileID, kind, lang string, from, to, count int) (Study, chat.Usage, error) {
	s, ok, err := lookup(ctx, 0, fileID)
	if err != nil || !ok || s.Status != "ready" {
		if err == nil {
			err = errors.New("book is not indexed")
		}
		return Study{}, chat.Usage{}, err
	}
	return study(ctx, 0, Book{ID: s.ID, Ref: s.Book, Title: s.Title}, kind, lang, from, to, count)
}
