package katutt

// Size checks BEFORE grate reads a workbook. grate allocates a sheet as rows × columns cells up front (from the
// declared dimension and from the furthest cell it meets), so a 10 KB .xlsx with one cell at ZZ200000 asks for
// gigabytes: a fatal out-of-memory, not a recoverable panic, inside the API process. These scans read only the
// declared dimensions and the cell addresses (streaming, bounded) and refuse a workbook that reaches beyond
// maxRows × maxCols anywhere. The real timetables stay under 120 rows and 50 columns.

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pbnjay/grate/xls/cfb"
)

// maxSheetXML bounds one worksheet's XML once inflated (a real one is < 1 MB).
const maxSheetXML = 40 << 20

var errTooBig = fmt.Errorf("a sheet is larger than %d rows × %d columns", maxRows, maxCols)

// refRC: «ZZ200000» -> row 200000, column 702 (1-based); ok false when it is not a cell reference.
func refRC(ref string) (row, col int, ok bool) {
	i := 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		col = col*26 + int(ref[i]-'A'+1)
		if col > 1<<20 {
			return 0, 0, false
		}
		i++
	}
	if i == 0 || i == len(ref) {
		return 0, 0, false
	}
	for ; i < len(ref); i++ {
		if ref[i] < '0' || ref[i] > '9' {
			return 0, 0, false
		}
		row = row*10 + int(ref[i]-'0')
		if row > 1<<24 {
			return 0, 0, false
		}
	}
	return row, col, true
}

func tooBig(row, col int) bool { return row > maxRows || col > maxCols }

// checkXLSX streams every worksheet: <dimension ref>, <row r>, <c r>.
func checkXLSX(data []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("not a readable .xlsx workbook")
	}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "xl/worksheets/") || !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = scanSheetXML(io.LimitReader(rc, maxSheetXML+1))
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func scanSheetXML(r io.Reader) error {
	cr := &countingReader{r: r}
	d := xml.NewDecoder(cr)
	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if cr.n > maxSheetXML {
				return fmt.Errorf("a sheet's XML is larger than %d MB", maxSheetXML>>20)
			}
			return fmt.Errorf("unreadable sheet XML")
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, a := range se.Attr {
			switch {
			case se.Name.Local == "dimension" && a.Name.Local == "ref":
				for _, part := range strings.Split(a.Value, ":") {
					if row, col, ok := refRC(part); ok && tooBig(row, col) {
						return errTooBig
					}
				}
			case se.Name.Local == "c" && a.Name.Local == "r":
				if row, col, ok := refRC(a.Value); !ok || tooBig(row, col) {
					return errTooBig
				}
			case se.Name.Local == "row" && a.Name.Local == "r":
				n := 0
				for _, ch := range a.Value {
					if ch < '0' || ch > '9' || n > maxRows {
						return errTooBig
					}
					n = n*10 + int(ch-'0')
				}
				if n > maxRows {
					return errTooBig
				}
			}
		}
	}
	if cr.n > maxSheetXML {
		return fmt.Errorf("a sheet's XML is larger than %d MB", maxSheetXML>>20)
	}
	return nil
}

// BIFF8 records that carry a cell address (row u16, col u16 at the start of the record)
var biffCell = map[uint16]bool{
	0x0006: true, // FORMULA
	0x0201: true, // BLANK
	0x0203: true, // NUMBER
	0x0204: true, // LABEL
	0x0205: true, // BOOLERR
	0x027E: true, // RK
	0x00FD: true, // LABELSST
	0x00D6: true, // RSTRING
	0x0208: true, // ROW (row, first col, last col + 1)
}

const (
	biffDimensions = 0x0200
	biffMulRK      = 0x00BD
	biffMulBlank   = 0x00BE
)

// checkXLS walks the Workbook stream's records: DIMENSIONS and every cell address.
func checkXLS(path string) error {
	doc, err := cfb.Open(path)
	if err != nil {
		return fmt.Errorf("not a readable .xls workbook")
	}
	rdr, err := doc.Open("Workbook")
	if err != nil {
		return fmt.Errorf("not a readable .xls workbook")
	}
	raw, err := io.ReadAll(io.LimitReader(rdr, maxFileBytes+1))
	if err != nil {
		return err
	}
	return scanBIFF(raw)
}

func scanBIFF(raw []byte) error {
	for p := 0; p+4 <= len(raw); {
		typ := binary.LittleEndian.Uint16(raw[p:])
		n := int(binary.LittleEndian.Uint16(raw[p+2:]))
		p += 4
		if p+n > len(raw) {
			break
		}
		rec := raw[p : p+n]
		p += n
		switch {
		case typ == biffDimensions && n >= 12:
			// rows: u32 first, u32 last+1; columns: u16 first, u16 last+1
			if tooBig(int(binary.LittleEndian.Uint32(rec[4:8])), int(binary.LittleEndian.Uint16(rec[10:12]))) {
				return errTooBig
			}
		case (typ == biffMulRK || typ == biffMulBlank) && n >= 6:
			row := int(binary.LittleEndian.Uint16(rec[0:2])) + 1
			last := int(binary.LittleEndian.Uint16(rec[n-2:])) + 1
			if tooBig(row, last) {
				return errTooBig
			}
		case biffCell[typ] && n >= 4:
			row := int(binary.LittleEndian.Uint16(rec[0:2])) + 1
			col := int(binary.LittleEndian.Uint16(rec[2:4])) + 1
			if typ == 0x0208 && n >= 6 {
				col = int(binary.LittleEndian.Uint16(rec[4:6])) // last column + 1
			}
			if tooBig(row, col) {
				return errTooBig
			}
		}
	}
	return nil
}

// checkSize runs the scan that fits the file (the .xls one needs the temporary file grate opens).
func checkSize(ext, path string, data []byte) error {
	if ext == ".xlsx" {
		return checkXLSX(data)
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return checkXLS(path)
}
