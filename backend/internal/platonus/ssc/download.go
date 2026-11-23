package ssc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"strconv"
)

// ErrLanguageNotIssued is returned when the requested language was not selected for the application.
var ErrLanguageNotIssued = errors.New("platonus ssc: language was not selected for this application")

// ErrNoDocSource is returned when neither a scan nor a template exists for the language.
var ErrNoDocSource = errors.New("platonus ssc: no ready-document source (scan/template) for this language")

// ReadyDoc is a downloaded document.
type ReadyDoc struct {
	Filename string
	Data     []byte
	Lang     int
}

// DownloadReadyDoc downloads the issued document in one language.
//
// URL (v6 ssc_personal_cabinet_ctrl.js / ssc_application_ctrl.js):
//
//	GET /rest/student_service_centre/ssc_application_card/downloadReadyDoc/{cryptApplicationID}/{fileCryptID}?docLang={lang}
//
// fileCryptID: for registered scans it is scan.cryptID where scan.docLang==lang; for automatically
// issued documents it is service.applicationReadyDocumentTemplates[].cryptFileID of the template with
// lang==lang (the server renders the PDF from the template for this application). v6's
// getApplicationTemplateFileByLang picks by array index; we pick by the template's lang field, which is
// equivalent for the observed ordering [kz, ru, en]. The endpoint has NOT been exercised end-to-end live.
func (c *Client) DownloadReadyDoc(ctx context.Context, app *ApplicationDetail, lang int) (*ReadyDoc, error) {
	if app == nil || app.CryptID == "" {
		return nil, errors.New("platonus ssc: application has no cryptApplicationID")
	}
	if len(app.Languages) > 0 && !containsInt(app.Languages, lang) {
		return nil, ErrLanguageNotIssued
	}
	fileCrypt := ""
	for _, s := range app.Scans {
		if s.DocLang == lang && s.CryptID != "" {
			fileCrypt = s.CryptID
			break
		}
	}
	if fileCrypt == "" {
		if t, ok := app.TemplateFor(lang); ok {
			fileCrypt = t.CryptFileID
		}
	}
	if fileCrypt == "" {
		return nil, ErrNoDocSource
	}
	p := c.apiPrefix() + "/downloadReadyDoc/" + url.PathEscape(app.CryptID) + "/" + url.PathEscape(fileCrypt)
	body, hdr, err := c.do(ctx, "GET", p, url.Values{"docLang": {strconv.Itoa(lang)}}, nil)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(body, []byte("%PDF")) {
		return nil, fmt.Errorf("%w: content-type %q, first bytes %q", ErrNotPDF, hdr.Get("Content-Type"), firstBytes(body))
	}
	name := ""
	if cd := hdr.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			name = params["filename"]
		}
	}
	if name == "" {
		name = fmt.Sprintf("spravka-%d-%s.pdf", app.ID, LangCode(lang))
	}
	return &ReadyDoc{Filename: name, Data: body, Lang: lang}, nil
}

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func firstBytes(b []byte) string {
	if len(b) > 40 {
		b = b[:40]
	}
	return string(b)
}
