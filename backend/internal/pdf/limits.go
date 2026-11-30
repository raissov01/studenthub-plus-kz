package pdf

import (
	"context"
	"errors"
	"io"
)

var (
	// ErrLimit indicates that a PDF exhausted a parser resource budget.
	ErrLimit = errors.New("pdf: resource limit exceeded")
	// ErrInvalid indicates that the document could not be parsed.
	ErrInvalid = errors.New("pdf: unreadable document")
)

const (
	maxTokenBytes     = 64 << 10
	maxFilters        = 4
	maxDecodedBytes   = 16 << 20
	maxPageGlyphs     = 64 << 10
	maxDocumentGlyphs = 512 << 10
)

type parseLimits struct {
	xrefEntries      int64
	allocationBytes  int64
	predictorColumns int64
	decodedBytes     int64
	sourceBytes      int64
}

func documentLimits() parseLimits {
	return parseLimits{
		xrefEntries:      131072,
		allocationBytes:  32 << 20,
		predictorColumns: 64 << 10,
		decodedBytes:     maxDecodedBytes,
		sourceBytes:      128 << 20,
	}
}

// Each counter is shared by all streams and indirect objects in one document.
// The allocation charges account for collection growth and decoded text.
type parseBudget struct {
	parseLimits
	done   <-chan struct{}
	glyphs int
}

func (b *parseBudget) check() {
	select {
	case <-b.done:
		panic(ErrDeadline)
	default:
	}
}

func (b *parseBudget) spend(n int64) {
	b.check()
	if n > b.allocationBytes {
		panic(ErrLimit)
	}
	b.allocationBytes -= n
}

// The styled reader works a page at a time. Bound the live glyph array
// separately so a large document with ordinary pages can reuse that space.
func (b *parseBudget) addGlyph(pageGlyphs int) {
	b.check()
	if pageGlyphs >= maxPageGlyphs || b.glyphs >= maxDocumentGlyphs {
		panic(ErrLimit)
	}
	b.glyphs++
}

var parseSlot = make(chan struct{}, 1)

// Parse runs one bounded PDF operation. The context controls both waiting for
// the parser and using the Reader. Keeping the slot through use bounds concurrency.
func Parse(ctx context.Context, f io.ReaderAt, size int64, use func(*Reader) error) error {
	select {
	case parseSlot <- struct{}{}:
	case <-ctx.Done():
		return ErrDeadline
	}
	defer func() { <-parseSlot }()
	return parseDocument(ctx, f, size, documentLimits(), use)
}

func parseDocument(ctx context.Context, f io.ReaderAt, size int64, limits parseLimits, use func(*Reader) error) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			switch rec {
			case ErrLimit:
				err = ErrLimit
			case ErrDeadline:
				err = ErrDeadline
			default:
				err = ErrInvalid
			}
		}
	}()
	r, err := newReader(f, size, nil, &parseBudget{parseLimits: limits, done: ctx.Done()})
	if err != nil {
		return err
	}
	return use(r)
}

// Checkpoint checks the parse context during caller-side CPU-only processing.
func (r *Reader) Checkpoint() { r.budget.check() }

type sourceReader struct {
	r      io.ReaderAt
	budget *parseBudget
}

func (r sourceReader) ReadAt(p []byte, offset int64) (int, error) {
	r.budget.check()
	if int64(len(p)) > r.budget.sourceBytes {
		panic(ErrLimit)
	}
	n, err := r.r.ReadAt(p, offset)
	r.budget.sourceBytes -= int64(n)
	return n, err
}

type decodedReader struct {
	r      io.Reader
	budget *parseBudget
}

func (r decodedReader) Read(p []byte) (int, error) {
	r.budget.check()
	// Allow an EOF probe when a stream ends exactly at the limit.
	if int64(len(p)) > r.budget.decodedBytes {
		p = p[:r.budget.decodedBytes+1]
	}
	n, err := r.r.Read(p)
	if int64(n) > r.budget.decodedBytes {
		panic(ErrLimit)
	}
	r.budget.decodedBytes -= int64(n)
	return n, err
}
