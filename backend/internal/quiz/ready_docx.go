package quiz

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const wordNamespace = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
const mathNamespace = "http://schemas.openxmlformats.org/officeDocument/2006/math"
const unsupportedWordObject = "unsupported_word_object"

var readyBankTag = regexp.MustCompile(`(?i)<(?:question[0-9]*|variant)>`)

func (d *readyDraft) noteWordObject(line sourceLine) {
	if line.UnsupportedWordObject && !slices.Contains(d.issues, unsupportedWordObject) {
		d.issues = append(d.issues, unsupportedWordObject)
	}
}

func wordName(n xml.Name) bool {
	return n.Space == wordNamespace || n.Space == "http://purl.oclc.org/ooxml/wordprocessingml/main"
}
func mathName(n xml.Name) bool {
	return n.Space == mathNamespace || n.Space == "http://purl.oclc.org/ooxml/officeDocument/math"
}

func wordOn(v string) bool { return v != "0" && v != "false" && v != "off" }

func wordMark(name string, attrs []xml.Attr) bool {
	switch name {
	case "highlight":
		v := readyXMLAttr(attrs, "val")
		return v != "" && v != "none" && v != "white" && v != "black"
	case "shd":
		fill := readyXMLAttr(attrs, "fill")
		if len(fill) == 6 {
			if n, err := strconv.ParseUint(fill, 16, 24); err == nil {
				return readyColored([3]float64{float64(n>>16) / 255, float64((n>>8)&255) / 255, float64(n&255) / 255})
			}
		}
	}
	return false
}

type wordSpan struct {
	start, end                int
	marked, bold, unsupported bool
}

// Run offsets let two options in one paragraph retain independent highlighting.
// A bank's <variant> prefix is metadata and doesn't count towards answer emphasis.
type wordParagraph struct {
	text   strings.Builder
	spans  []wordSpan
	shaded bool
}

func (p *wordParagraph) write(s string, marked, bold, unsupported bool) {
	if s == "" {
		return
	}
	start := p.text.Len()
	p.text.WriteString(s)
	p.spans = append(p.spans, wordSpan{start, p.text.Len(), marked, bold, unsupported})
}

func (p *wordParagraph) lines(prefix string) []sourceLine {
	s := p.text.String()
	tags := readyBankTag.FindAllStringIndex(s, -1)
	tagged := len(tags) > 0 && strings.TrimSpace(s[:tags[0][0]]) == ""
	if !tagged {
		tags = [][]int{{0, 0}}
	}
	var out []sourceLine
	span := 0
	for i, tag := range tags {
		end := len(s)
		if i+1 < len(tags) {
			end = tags[i+1][0]
		}
		text := strings.TrimSpace(s[tag[0]:end])
		if text == "" {
			continue
		}
		if !tagged {
			text = prefix + text
		}
		line := sourceLine{Text: text}
		total, marked, bold, tagMarked := 0, 0, 0, 0
		for span < len(p.spans) && p.spans[span].end <= tag[0] {
			span++
		}
		for j := span; j < len(p.spans) && p.spans[j].start < end; j++ {
			part := p.spans[j]
			if part.marked && part.start < tag[1] {
				tagMarked += min(part.end, tag[1]) - max(part.start, tag[0])
			}
			if part.end <= tag[1] {
				continue
			}
			n := utf8.RuneCountInString(strings.TrimSpace(s[max(part.start, tag[1]):min(part.end, end)]))
			total += n
			if part.marked {
				marked += n
			}
			if part.bold {
				bold += n
			}
			line.UnsupportedWordObject = line.UnsupportedWordObject || part.unsupported
		}
		line.Marked = p.shaded || (tagged && tagMarked == tag[1]-tag[0]) || (total > 0 && marked*2 >= total)
		line.Bold = total > 0 && bold*10 >= total*9
		out = append(out, line)
	}
	return out
}

func readyDOCX(data []byte) ([]sourceLine, error) {
	o, err := openOOXML(data)
	if err != nil {
		return nil, err
	}
	doc, err := o.read("word/document.xml")
	if err != nil {
		return nil, err
	}
	lists := readyWordLists(o)
	counters := map[string]map[int]int{}
	var listID string
	var level, charCount int
	var lines []sourceLine
	var p wordParagraph
	inP, inRun, inText := false, false, false
	marked, bold := false, false
	d := xml.NewDecoder(bytes.NewReader(doc))
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errZip
		}
		switch t := token.(type) {
		case xml.StartElement:
			if inP && mathName(t.Name) && t.Name.Local == "oMath" {
				formula, err := readWordMath(d, t)
				if err != nil {
					return nil, err
				}
				p.write(formula.text, marked || formula.marked, bold, formula.unsupported)
				continue
			}
			if inP && t.Name.Space == "http://schemas.openxmlformats.org/markup-compatibility/2006" && t.Name.Local == "AlternateContent" {
				// Choice and Fallback are alternate representations of a single object.
				p.write("⟦Word object⟧", false, false, true)
				if err := d.Skip(); err != nil {
					return nil, errZip
				}
				continue
			}
			if !wordName(t.Name) {
				continue
			}
			switch t.Name.Local {
			case "p":
				inP = true
			case "numId":
				listID = readyXMLAttr(t.Attr, "val")
			case "ilvl":
				level, _ = strconv.Atoi(readyXMLAttr(t.Attr, "val"))
			case "r":
				inRun, marked, bold = true, false, false
			case "t":
				inText = true
			case "tab", "br", "cr":
				if inRun {
					p.write(" ", marked, bold, false)
				}
			case "b":
				if inRun {
					bold = wordOn(readyXMLAttr(t.Attr, "val"))
				}
			case "highlight", "shd":
				if wordMark(t.Name.Local, t.Attr) {
					if inRun {
						marked = true
					} else if t.Name.Local == "shd" {
						p.shaded = true
					}
				}
			case "drawing", "pict", "object", "sym":
				if inP {
					p.write("⟦Word object⟧", false, false, true)
					if err := d.Skip(); err != nil {
						return nil, errZip
					}
				}
			}
		case xml.CharData:
			if inP && inRun && inText {
				p.write(string(t), marked, bold, false)
			}
		case xml.EndElement:
			if !wordName(t.Name) {
				continue
			}
			switch t.Name.Local {
			case "t":
				inText = false
			case "r":
				inRun, marked, bold = false, false, false
			case "p":
				prefix := ""
				if definition, ok := lists[listID][level]; ok && strings.TrimSpace(p.text.String()) != "" {
					if counters[listID] == nil {
						counters[listID] = map[int]int{}
					}
					n := counters[listID][level]
					if n == 0 {
						n = max(1, definition.start)
					}
					counters[listID][level] = n + 1
					for deeper := range counters[listID] {
						if deeper > level {
							delete(counters[listID], deeper)
						}
					}
					switch definition.format {
					case "decimal":
						if level > 0 && n <= 8 {
							prefix = string(rune('A'+n-1)) + ") "
						} else {
							prefix = strconv.Itoa(n) + ". "
						}
					case "upperLetter", "lowerLetter":
						if n <= 8 {
							prefix = string(rune('A'+n-1)) + ") "
						}
					}
				}
				lines = append(lines, p.lines(prefix)...)
				charCount += utf8.RuneCountInString(p.text.String())
				if len(lines) > 60000 || charCount > 1500000 {
					return nil, errTooLarge
				}
				p = wordParagraph{}
				inP, listID, level = false, "", 0
			}
		}
	}
	return lines, nil
}
