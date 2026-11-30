package quiz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/pdf"
)

type sourceLine struct {
	Text                  string
	Marked, Bold          bool
	UnsupportedWordObject bool
	Page                  int
}
type readyMatrix [6]float64

func (m readyMatrix) point(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}
func (m readyMatrix) then(n readyMatrix) readyMatrix {
	return readyMatrix{m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1], m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3], m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5]}
}
func readyColored(rgb [3]float64) bool {
	return math.Max(rgb[0], math.Max(rgb[1], rgb[2]))-math.Min(rgb[0], math.Min(rgb[1], rgb[2])) > .15
}
func readyPDFRectangles(page pdf.Page) []pdf.Rect {
	type state struct {
		matrix readyMatrix
		color  [3]float64
	}
	current := state{matrix: readyMatrix{1, 0, 0, 1, 0, 0}}
	var stack []state
	var path, rects []pdf.Rect
	pdf.Interpret(page.V.Key("Contents"), func(s *pdf.Stack, op string) {
		args := make([]pdf.Value, s.Len())
		for i := len(args) - 1; i >= 0; i-- {
			args[i] = s.Pop()
		}
		switch op {
		case "q":
			stack = append(stack, current)
		case "Q":
			if len(stack) > 0 {
				current = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case "cm":
			if len(args) == 6 {
				var m readyMatrix
				for i := range m {
					m[i] = args[i].Float64()
				}
				current.matrix = current.matrix.then(m)
			}
		case "rg":
			if len(args) == 3 {
				for i := 0; i < 3; i++ {
					current.color[i] = args[i].Float64()
				}
			}
		case "g":
			if len(args) == 1 {
				g := args[0].Float64()
				current.color = [3]float64{g, g, g}
			}
		case "k":
			if len(args) == 4 {
				for i := 0; i < 3; i++ {
					current.color[i] = 1 - math.Min(1, args[i].Float64()+args[3].Float64())
				}
			}
		case "sc", "scn":
			if len(args) == 3 {
				for i := 0; i < 3; i++ {
					current.color[i] = args[i].Float64()
				}
			}
		case "re":
			if len(args) == 4 {
				x, y, w, h := args[0].Float64(), args[1].Float64(), args[2].Float64(), args[3].Float64()
				r := pdf.Rect{Min: pdf.Point{X: math.Inf(1), Y: math.Inf(1)}, Max: pdf.Point{X: math.Inf(-1), Y: math.Inf(-1)}}
				for _, p := range [][2]float64{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}} {
					px, py := current.matrix.point(p[0], p[1])
					r.Min.X = math.Min(r.Min.X, px)
					r.Min.Y = math.Min(r.Min.Y, py)
					r.Max.X = math.Max(r.Max.X, px)
					r.Max.Y = math.Max(r.Max.Y, py)
				}
				path = append(path, r)
			}
		case "f", "f*", "F", "B", "B*", "b", "b*":
			if readyColored(current.color) {
				rects = append(rects, path...)
			}
			path = nil
		case "n", "S", "s":
			path = nil
		}
	})
	annotations := page.V.Key("Annots")
	for i := 0; i < annotations.Len(); i++ {
		a := annotations.Index(i)
		if a.Key("Subtype").Name() != "Highlight" {
			continue
		}
		r := a.Key("Rect")
		if r.Len() == 4 {
			rects = append(rects, pdf.Rect{Min: pdf.Point{X: r.Index(0).Float64(), Y: r.Index(1).Float64()}, Max: pdf.Point{X: r.Index(2).Float64(), Y: r.Index(3).Float64()}})
		}
	}
	return rects
}

func readyPDF(data []byte) (lines []sourceLine, pages int, err error) {
	return readyPDFContext(context.Background(), data)
}

func readyPDFContext(ctx context.Context, data []byte) (lines []sourceLine, pages int, err error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	err = pdf.Parse(ctx, bytes.NewReader(data), int64(len(data)), func(reader *pdf.Reader) error {
		var extractErr error
		lines, pages, extractErr = readReadyPDF(reader)
		return extractErr
	})
	if err != nil && !errors.Is(err, errScanned) && !errors.Is(err, errTooManyPages) {
		return nil, 0, errZip
	}
	return lines, pages, err
}

func readReadyPDF(reader *pdf.Reader) (lines []sourceLine, pages int, err error) {
	pages = reader.NumPage()
	if pages > 100 {
		return nil, pages, errTooManyPages
	}
	chars := 0
	for pageNo, page := range reader.Pages(pages) {
		text := page.Content().Text
		if len(text) == 0 {
			continue
		}
		rects := readyPDFRectangles(page)
		sort.SliceStable(text, func(i, j int) bool {
			if math.Abs(text[i].Y-text[j].Y) > 1.5 {
				return text[i].Y > text[j].Y
			}
			return text[i].X < text[j].X
		})
		for i := 0; i < len(text); {
			first := text[i]
			j := i + 1
			for j < len(text) && math.Abs(text[j].Y-first.Y) <= 1.5 {
				j++
			}
			row := text[i:j]
			sort.SliceStable(row, func(a, b int) bool { return row[a].X < row[b].X })
			var value strings.Builder
			boldChars, totalChars := 0, 0
			marked := false
			right := first.X
			for k, t := range row {
				if (i+k)%256 == 0 {
					reader.Checkpoint()
				}
				if k > 0 && t.X-right > math.Max(1.5, t.FontSize*.15) {
					value.WriteByte(' ')
				}
				value.WriteString(t.S)
				right = t.X + t.W
				n := utf8.RuneCountInString(t.S)
				totalChars += n
				if t.Bold {
					boldChars += n
				}
				for i, r := range rects {
					if i%256 == 0 {
						reader.Checkpoint()
					}
					if r.Max.Y-r.Min.Y > math.Max(30, t.FontSize*2.8) {
						continue
					}
					if t.Y+t.FontSize*.35 >= r.Min.Y && t.Y+t.FontSize*.35 <= r.Max.Y && t.X+t.W*.5 >= r.Min.X && t.X+t.W*.5 <= r.Max.X {
						marked = true
						break
					}
				}
			}
			s := strings.TrimSpace(value.String())
			if s != "" {
				lines = append(lines, sourceLine{Text: s, Marked: marked, Bold: totalChars > 0 && boldChars*10 >= totalChars*9, Page: pageNo})
				chars += len([]rune(s))
			}
			if chars > 1500000 {
				return nil, pages, fmt.Errorf("import_text_too_long")
			}
			i = j
		}
	}
	if chars < 20 {
		return nil, pages, errScanned
	}
	return lines, pages, nil
}
