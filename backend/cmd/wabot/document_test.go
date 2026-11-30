package main

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

type mediaRoundTripper func(*http.Request) (*http.Response, error)

func (f mediaRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestIncomingMediaActualBodyIsBounded(t *testing.T) {
	body := bytes.Repeat([]byte("x"), incomingDocumentLimit*2)
	client := &http.Client{Transport: boundedMediaTransport{mediaRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body)), ContentLength: -1}, nil
	})}}
	response, err := client.Get("https://media.example/document")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil || len(raw) > incomingDocumentLimit+1025 {
		t.Fatal("unbounded actual download", len(raw), err)
	}
}
func TestUnsupportedAndOversizedDocumentsAreNotDownloaded(t *testing.T) {
	w := &WA{}
	for _, doc := range []*waE2E.DocumentMessage{{FileName: proto.String("bad.exe"), FileLength: proto.Uint64(5)}, {FileName: proto.String("big.pdf"), FileLength: proto.Uint64(incomingDocumentLimit + 1)}} {
		in := w.enrichDocument(Incoming{documentMessage: doc, Document: &Document{FileName: doc.GetFileName()}})
		if in.Document.Error == "" || len(in.Document.Data) != 0 {
			t.Fatal("unsupported file downloaded")
		}
	}
}
