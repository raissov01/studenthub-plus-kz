package katutt

// Finding and downloading the archives.
//
// TLS: kazatu.edu.kz serves only its leaf certificate (*.kazatu.edu.kz, issued by «GoGetSSL RSA DV SSL CA 2»)
// without the intermediate, so a standard client fails with «unable to get local issuer certificate». Verification
// is NOT turned off: this client alone verifies the chain itself against the system roots, with the served
// certificates plus the bundled intermediate (gogetssl-rsa-dv-ssl-ca-2.pem, the CA's own copy from
// http://crt.sectigo.com/GoGetSSLRSADVSSLCA2.crt, valid to 2035-08-19, chaining to «Sectigo Public Server
// Authentication Root R46») as intermediates, and checks the host name — what a browser does with AIA fetching.
// Only the university's hosts are fetched at all (allowedHost), redirects included.

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// PageURL is the bachelor page whose «Расписание занятий» section lists one archive per institute.
const PageURL = "https://kazatu.edu.kz/ru/pages/obucenie/bakalavriat"

//go:embed gogetssl-rsa-dv-ssl-ca-2.pem
var intermediatePEM []byte

const (
	maxPageBytes = 4 << 20
	userAgent    = "SIVA timetable import (+https://studenthub.studywithraissov.com)"
)

func allowedHost(h string) bool {
	h = strings.ToLower(h)
	for _, d := range []string{"kazatu.edu.kz", "kazatu.kz"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// NewClient is the HTTP client of the importer (see the TLS note above): the system roots, the bundled intermediate.
func NewClient() *http.Client {
	return newClient(nil, intermediatePEM)
}

// newClient verifies against roots (nil: the system pool) with the served chain plus the PEM intermediates.
func newClient(roots *x509.CertPool, intermediates []byte) *http.Client {
	inter := x509.NewCertPool()
	inter.AppendCertsFromPEM(intermediates)
	verify := func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("no server certificate")
		}
		if cs.ServerName == "" {
			return errors.New("no server name to verify") // an empty DNSName would skip the host check
		}
		pool := inter.Clone()
		for _, c := range cs.PeerCertificates[1:] {
			pool.AddCert(c)
		}
		rp := roots
		if rp == nil {
			var err error
			if rp, err = x509.SystemCertPool(); err != nil {
				return err
			}
		}
		_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{DNSName: cs.ServerName, Roots: rp, Intermediates: pool})
		return err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
		// the standard check would fail on the missing intermediate; VerifyConnection does the full check instead
		InsecureSkipVerify: true, //nolint:gosec // verified in VerifyConnection (roots, chain, host name)
		VerifyConnection:   verify,
	}
	return &http.Client{
		Timeout:   90 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.Scheme != "https" || !allowedHost(req.URL.Hostname()) {
				return fmt.Errorf("redirect to %s refused", req.URL.Host)
			}
			return nil
		},
	}
}

// get downloads at most limit bytes from an allowed https URL.
func get(ctx context.Context, c *http.Client, raw string, limit int64) ([]byte, error) {
	if u, err := url.Parse(raw); !testHosts && (err != nil || u.Scheme != "https" || !allowedHost(u.Hostname())) {
		return nil, fmt.Errorf("not a university https URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, shortErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, shortErr(err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("larger than %d MB", limit>>20)
	}
	return b, nil
}

// testHosts lets the tests fetch from httptest servers (127.0.0.1).
var testHosts = false

// shortErr: «Get "https://portal.kazatu.kz/…": dial tcp: lookup portal.kazatu.kz: no such host» -> the tail.
func shortErr(err error) error {
	s := err.Error()
	if i := strings.LastIndex(s, "\": "); i >= 0 {
		s = s[i+3:]
	}
	return errors.New(clip(s, 300))
}

// Link is one archive link on the page.
type Link struct {
	URL       string     `json:"url"`
	Kind      string     `json:"kind"` // lessons | exams | distance_lessons | distance_exams
	Institute string     `json:"institute"`
	Date      *time.Time `json:"date,omitempty"` // «(обновлено 11.11.2026)»
}

var reUpdated = regexp.MustCompile(`(?i)обновлено\s*-?\s*(\d{1,2})\.(\d{1,2})\.(\d{4})`)

// Discover reads the page: section titles (div.reports_head), then per institute its name, «(обновлено …)» and the
// ZIP link. Links outside the university's hosts are ignored.
func Discover(page []byte, base string) []Link {
	bu, _ := url.Parse(base)
	z := html.NewTokenizer(bytes.NewReader(page))
	var out []Link
	section, institute := "", ""
	var date *time.Time
	inHead := false
	headDepth := 0
	seen := map[string]bool{}
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return out
		case html.StartTagToken:
			t := z.Token()
			switch t.Data {
			case "div":
				if inHead {
					headDepth++
				}
				for _, a := range t.Attr {
					if a.Key == "class" && strings.Contains(a.Val, "reports_head") {
						inHead, headDepth, section = true, 0, ""
						institute, date = "", nil
					}
				}
			case "a":
				href := ""
				for _, a := range t.Attr {
					if a.Key == "href" {
						href = strings.TrimSpace(a.Val)
					}
				}
				if !strings.HasSuffix(strings.ToLower(href), ".zip") {
					continue
				}
				u, err := bu.Parse(href)
				if err != nil || (!testHosts && (u.Scheme != "https" || !allowedHost(u.Hostname()))) {
					continue
				}
				kind := sectionKind(section)
				if kind == "" || seen[u.String()] {
					continue
				}
				seen[u.String()] = true
				out = append(out, Link{URL: u.String(), Kind: kind, Institute: clip(institute, 160), Date: date})
			}
		case html.EndTagToken:
			if t := z.Token(); t.Data == "div" && inHead {
				if headDepth == 0 {
					inHead = false
				} else {
					headDepth--
				}
			}
		case html.TextToken:
			txt := strings.Join(strings.Fields(html.UnescapeString(string(z.Text()))), " ")
			if txt == "" {
				continue
			}
			if inHead {
				section = strings.TrimSpace(section + " " + txt)
				continue
			}
			if m := reUpdated.FindStringSubmatch(txt); m != nil {
				if t, err := time.Parse("2.1.2006", m[1]+"."+m[2]+"."+m[3]); err == nil {
					date = &t
				}
				continue
			}
			f := fold(txt)
			if strings.Contains(f, "институт") || strings.Contains(f, "факультет") {
				institute, date = txt, nil
			}
		}
	}
}

// sectionKind: «Расписание занятий (бакалавриат)» -> lessons, «Расписание экзаменов …» -> exams, «Очное ДО …» ->
// distance_*; anything else (rankings, documents) -> "".
func sectionKind(s string) string {
	f := fold(s)
	distance := strings.Contains(f, "очное до") || strings.Contains(f, "дистанц")
	switch {
	case strings.Contains(f, "экзамен"):
		if distance {
			return "distance_exams"
		}
		return "exams"
	case strings.Contains(f, "заняти") || strings.Contains(f, "сабак кесте"):
		if distance {
			return "distance_lessons"
		}
		return "lessons"
	}
	return ""
}
