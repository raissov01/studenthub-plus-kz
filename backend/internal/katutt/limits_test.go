package katutt

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"hash/crc32"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// ---------- TLS: the missing intermediate, the host name, redirects ----------

type ca struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	der  []byte
}

func mkCert(t *testing.T, tmpl *x509.Certificate, parent *ca) *ca {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	signer, parentCert := key, tmpl
	if parent != nil {
		signer, parentCert = parent.key, parent.cert
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parentCert, &key.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return &ca{cert: c, key: key, der: der}
}

// a root -> intermediate -> leaf chain; the server sends only the leaf, like kazatu.edu.kz
func tlsSite(t *testing.T, handler http.Handler) (srv *httptest.Server, roots *x509.CertPool, interPEM []byte) {
	t.Helper()
	now := time.Now()
	root := mkCert(t, &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Root"}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}, nil)
	inter := mkCert(t, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Test Intermediate"}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}, root)
	leaf := mkCert(t, &x509.Certificate{SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: "*.kazatu.edu.kz"}, DNSNames: []string{"kazatu.edu.kz", "*.kazatu.edu.kz"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}, inter)
	srv = httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf.der}, PrivateKey: leaf.key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	roots = x509.NewCertPool()
	roots.AddCert(root.cert)
	return srv, roots, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: inter.der})
}

// every host name dials the test server
func dialTo(c *http.Client, addr string) *http.Client {
	tr := c.Transport.(*http.Transport)
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	return c
}

func TestTLSClientBundledIntermediate(t *testing.T) {
	srv, roots, inter := tlsSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "https://example.com/x.zip", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	addr := srv.Listener.Addr().String()
	old := testHosts
	testHosts = false
	defer func() { testHosts = old }()
	ctx := context.Background()

	// the intermediate bundled: verified
	good := dialTo(newClient(roots, inter), addr)
	if b, err := get(ctx, good, "https://kazatu.edu.kz/page", 100); err != nil || string(b) != "ok" {
		t.Fatalf("with the bundled intermediate: %q %v", b, err)
	}
	// without it: refused (the server does not send it)
	if _, err := get(ctx, dialTo(newClient(roots, nil), addr), "https://kazatu.edu.kz/page", 100); err == nil {
		t.Fatal("an incomplete chain was accepted without the bundle")
	}
	// another root: refused (the check is real)
	if _, err := get(ctx, dialTo(newClient(x509.NewCertPool(), inter), addr), "https://kazatu.edu.kz/page", 100); err == nil {
		t.Fatal("an untrusted root was accepted")
	}
	// a university host the certificate does not name: refused
	if _, err := get(ctx, dialTo(newClient(roots, inter), addr), "https://a.b.kazatu.edu.kz/page", 100); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("wrong host name: %v", err)
	}
	// a redirect off the university's hosts: refused
	if _, err := get(ctx, good, "https://kazatu.edu.kz/away", 100); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("foreign redirect: %v", err)
	}
	// not a university URL at all: never requested
	if _, err := get(ctx, good, "https://example.com/x.zip", 100); err == nil {
		t.Fatal("a foreign URL was fetched")
	}
	// the size limit
	if _, err := get(ctx, good, "https://kazatu.edu.kz/page", 1); err == nil {
		t.Fatal("a body over the limit was accepted")
	}
	// the production client carries the bundled intermediate
	if blk, _ := pem.Decode(intermediatePEM); blk == nil {
		t.Fatal("the bundled intermediate is missing")
	} else if c, err := x509.ParseCertificate(blk.Bytes); err != nil || c.Subject.CommonName != "GoGetSSL RSA DV SSL CA 2" {
		t.Fatalf("bundled intermediate: %v %v", c, err)
	}
}

// ---------- ZIP limits ----------

func zipOf(t *testing.T, add func(zw *zip.Writer)) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	add(zw)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestUnzipLimits(t *testing.T) {
	xlsx, _ := os.ReadFile("testdata/ibdt.xlsx")
	// an entry over the per-file limit is skipped, the others are read
	data := zipOf(t, func(zw *zip.Writer) {
		w, _ := zw.Create("big.xlsx")
		_, _ = w.Write(make([]byte, maxFileBytes+1))
		w, _ = zw.Create("ok.xlsx")
		_, _ = w.Write(xlsx)
	})
	files, skipped, err := Unzip(data)
	if err != nil || len(files) != 1 || files[0].Name != "ok.xlsx" || len(skipped) != 1 || !strings.Contains(skipped[0], "too large") {
		t.Fatalf("oversize entry: %v %v %v", err, len(files), skipped)
	}
	// too many workbooks
	data = zipOf(t, func(zw *zip.Writer) {
		for i := 0; i <= maxFiles; i++ {
			w, _ := zw.Create(fmt.Sprintf("f%d.xls", i))
			_, _ = w.Write([]byte("x"))
		}
	})
	if _, _, err := Unzip(data); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("too many files: %v", err)
	}
	// a header that lies about the size: 6 MB inflate out of an entry that says 10 bytes
	var raw bytes.Buffer
	fw, _ := flate.NewWriter(&raw, flate.BestCompression)
	payload := make([]byte, 6<<20)
	_, _ = fw.Write(payload)
	_ = fw.Close()
	data = zipOf(t, func(zw *zip.Writer) {
		w, err := zw.CreateRaw(&zip.FileHeader{Name: "lie.xlsx", Method: zip.Deflate, CRC32: crc32.ChecksumIEEE(payload),
			CompressedSize64: uint64(raw.Len()), UncompressedSize64: 10})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(raw.Bytes())
	})
	files, skipped, err = Unzip(data)
	if err != nil || len(files) != 0 || len(skipped) != 1 {
		t.Fatalf("lying header: %v %d %v", err, len(files), skipped)
	}
	// the whole archive over its limit
	if _, _, err := Unzip(make([]byte, maxZipBytes+1)); err == nil {
		t.Fatal("oversize archive accepted")
	}
}

// ---------- oversized sheets: refused before grate allocates ----------

func TestOversizedSheetRefused(t *testing.T) {
	src, _ := os.ReadFile("testdata/ibdt.xlsx")
	// one cell at ZZ200000 (≈ 140 million cells for grate's grid): the file stays ~10 KB
	bomb := rezip(t, src, func(name string, b []byte) []byte {
		if name != "xl/worksheets/sheet1.xml" {
			return b
		}
		s := strings.Replace(string(b), "</sheetData>", `<row r="200000"><c r="ZZ200000" t="inlineStr"><is><t>x</t></is></c></row></sheetData>`, 1)
		return []byte(s)
	})
	if _, err := ReadWorkbook("bomb.xlsx", bomb); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("bomb: %v", err)
	}
	// only a declared dimension
	dim := rezip(t, src, func(name string, b []byte) []byte {
		if name != "xl/worksheets/sheet1.xml" {
			return b
		}
		return []byte(strings.Replace(string(b), "<sheetData>", `<dimension ref="A1:XFD1048576"/><sheetData>`, 1))
	})
	if _, err := ReadWorkbook("dim.xlsx", dim); err == nil {
		t.Fatal("a huge declared dimension was accepted")
	}
	// .xls records: DIMENSIONS, a cell, MULBLANK beyond the limits
	rec := func(typ uint16, body ...uint16) []byte {
		b := make([]byte, 4+2*len(body))
		binary.LittleEndian.PutUint16(b, typ)
		binary.LittleEndian.PutUint16(b[2:], uint16(2*len(body)))
		for i, v := range body {
			binary.LittleEndian.PutUint16(b[4+2*i:], v)
		}
		return b
	}
	ok := append(rec(0x0809, 0x600, 0x10), rec(0x00FD, 10, 5, 0, 0, 0)...)
	if err := scanBIFF(ok); err != nil {
		t.Fatalf("a small sheet refused: %v", err)
	}
	for name, bad := range map[string][]byte{
		"dimensions": rec(biffDimensions, 0, 0, 0xFFFF, 0, 0, 0x100), // rows to 65535
		"cell":       rec(0x0203, 60000, 1, 0, 0, 0, 0, 0),
		"mulblank":   rec(biffMulBlank, 10, 0, 0, 0, 300),
	} {
		if err := scanBIFF(bad); err == nil {
			t.Fatalf("%s beyond the limits accepted", name)
		}
	}
}

func rezip(t *testing.T, src []byte, edit func(name string, b []byte) []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	return zipOf(t, func(zw *zip.Writer) {
		for _, f := range zr.File {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			w, _ := zw.Create(f.Name)
			_, _ = w.Write(edit(f.Name, b))
		}
	})
}

// ---------- period rollover ----------

// the day another period sheet takes over is known at import time; on that day the archive is parsed again
func TestNextSwitch(t *testing.T) {
	fx := loadFixture(t, "isilh.json")
	var all []GroupTT
	for _, sh := range fx.Sheets {
		gs, _, _ := ParseSheet(sh, ParseOptions{File: fx.File, AcadStart: 2026})
		all = append(all, gs...)
	}
	at := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 12, 0, 0, 0, Almaty) }
	// periods 28.09–09.10 and 12.10–11.12
	if n := NextSwitch(all, at(2026, 10, 1)); n == nil || n.Format("2006-01-02") != "2026-10-10" {
		t.Fatalf("on 1 October: %v", n)
	}
	if n := NextSwitch(all, at(2026, 11, 27)); n == nil || n.Format("2006-01-02") != "2026-12-12" {
		t.Fatalf("on 27 November: %v", n)
	}
	if n := NextSwitch(all, at(2026, 12, 20)); n != nil {
		t.Fatalf("after the last period: %v", n)
	}
	// before the switch the first sheet, after it the second
	before, _ := Choose(all, at(2026, 10, 9))
	after, _ := Choose(all, at(2026, 10, 12))
	if before[0].Sheet == after[0].Sheet {
		t.Fatalf("no rollover: %q", before[0].Sheet)
	}
}
