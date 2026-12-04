package main

import (
	"context"
	"errors"
	"go.mau.fi/whatsmeow"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

const incomingDocumentLimit = 4 << 20

var errDocumentLarge = errors.New("document too large")

type boundedMediaTransport struct{ base http.RoundTripper }
type mediaBody struct {
	io.Reader
	io.Closer
}

func (t boundedMediaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	// Cipher padding/MAC fit in this allowance. Bound the actual body even if Content-Length is absent or forged.
	const limit = incomingDocumentLimit + 1024
	if response.ContentLength > limit {
		response.Body.Close()
		return nil, errDocumentLarge
	}
	response.Body = mediaBody{io.LimitReader(response.Body, limit+1), response.Body}
	return response, nil
}

// mediaClientTimeout bounds one media request. Uploads set it: a 2.8 MB document from the outbox twice did not reach
// WhatsApp from the production server in 20 s. Downloads keep their own shorter context deadlines.
const mediaClientTimeout = 2 * time.Minute

func boundedMediaClient() *http.Client {
	return &http.Client{Transport: boundedMediaTransport{http.DefaultTransport}, Timeout: mediaClientTimeout}
}
func (w *WA) enrichDocument(in Incoming) Incoming {
	doc := in.documentMessage
	if in.FromMe || (in.Group && in.imageMessage == nil) || (doc == nil && in.imageMessage == nil) || in.Document == nil {
		return in
	}
	var media whatsmeow.DownloadableMessage
	var length uint64
	allowed := false
	if doc != nil {
		media = doc
		length = doc.GetFileLength()
		ext := strings.ToLower(filepath.Ext(doc.GetFileName()))
		allowed = ext == ".pdf" || ext == ".docx" || ext == ".xlsx"
	}
	if image := in.imageMessage; image != nil {
		media = image
		length = image.GetFileLength()
		allowed = image.GetMimetype() == "image/jpeg" || image.GetMimetype() == "image/png" || image.GetMimetype() == "image/webp"
	}
	if !allowed || length == 0 || length > incomingDocumentLimit {
		in.Document.Error = "unsupported_or_large"
		return in
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, err := w.cli.Download(ctx, media)
	if err != nil || len(data) == 0 || len(data) > incomingDocumentLimit {
		in.Document.Error = "download_failed"
		return in
	}
	in.Document.Data = data
	return in
}
