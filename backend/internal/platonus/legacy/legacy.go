// Package legacy parses the legacy Platonus JSP pages (HTML) that have no REST equivalent:
// the current gradebook, the individual curriculum (IUP) and the academic calendar.
//
// Parsers are pure functions over HTML text. They never panic on unexpected input: an expired
// session (login page) yields ErrSessionExpired, any other unrecognised page ErrUnrecognizedPage.
package legacy

import (
	"errors"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var (
	// ErrSessionExpired means the response is the login page (cookies/session are no longer valid).
	ErrSessionExpired = errors.New("platonus legacy: session expired (login page)")
	// ErrUnrecognizedPage means the HTML is not the expected page.
	ErrUnrecognizedPage = errors.New("platonus legacy: unrecognized page")
)

func parseHTML(src string) (*html.Node, error) {
	return html.Parse(strings.NewReader(src))
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func isEl(n *html.Node, tag string) bool {
	return n != nil && n.Type == html.ElementNode && n.Data == tag
}

// walk visits n and its descendants in document order; returning false from fn skips the subtree.
func walk(n *html.Node, fn func(*html.Node) bool) {
	if !fn(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}

func findAll(n *html.Node, pred func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	walk(n, func(x *html.Node) bool {
		if pred(x) {
			out = append(out, x)
		}
		return true
	})
	return out
}

func findFirst(n *html.Node, pred func(*html.Node) bool) *html.Node {
	var found *html.Node
	walk(n, func(x *html.Node) bool {
		if found != nil {
			return false
		}
		if pred(x) {
			found = x
			return false
		}
		return true
	})
	return found
}

var wsRe = regexp.MustCompile(`[\s\x{00a0}]+`)

func collapse(s string) string { return strings.TrimSpace(wsRe.ReplaceAllString(s, " ")) }

// text returns the collapsed text content (br becomes a space).
func text(n *html.Node) string {
	var sb strings.Builder
	var rec func(*html.Node)
	rec = func(x *html.Node) {
		switch x.Type {
		case html.TextNode:
			sb.WriteString(x.Data)
		case html.ElementNode:
			if x.Data == "script" || x.Data == "style" {
				return
			}
			if x.Data == "br" {
				sb.WriteByte(' ')
			}
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return collapse(sb.String())
}

// looksLikeLogin reports whether the document shows a login form (password input).
func looksLikeLogin(doc *html.Node) bool {
	return findFirst(doc, func(n *html.Node) bool {
		return isEl(n, "input") && strings.EqualFold(attr(n, "type"), "password")
	}) != nil
}

// notRecognized picks the right error for a page that lacks the expected markers.
func notRecognized(doc *html.Node, what string) error {
	if looksLikeLogin(doc) {
		return ErrSessionExpired
	}
	return errors.Join(ErrUnrecognizedPage, errors.New(what))
}

// cell is one grid position of an expanded table.
type cell struct {
	Text    string
	Node    *html.Node
	Spanned bool // continuation of a rowspan/colspan started elsewhere
	Header  bool
}

// tableRows returns the <tr> elements of table (including those under thead/tbody/tfoot, but not
// those of nested tables), flagged whether they live in a thead.
type trInfo struct {
	Node   *html.Node
	InHead bool
}

func tableRows(table *html.Node) []trInfo {
	var out []trInfo
	var rec func(n *html.Node, inHead bool)
	rec = func(n *html.Node, inHead bool) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.Data {
			case "thead":
				rec(c, true)
			case "tbody", "tfoot":
				rec(c, inHead)
			case "tr":
				out = append(out, trInfo{c, inHead})
			}
		}
	}
	rec(table, false)
	return out
}

func rowCells(tr *html.Node) []*html.Node {
	var out []*html.Node
	for c := tr.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
			out = append(out, c)
		}
	}
	return out
}

func spanAttr(n *html.Node, key string) int {
	v := strings.TrimSpace(strings.Trim(attr(n, key), `"' `))
	if v == "" {
		return 1
	}
	i := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			break
		}
		i = i*10 + int(r-'0')
		if i > 1000 {
			return 1000
		}
	}
	if i < 1 {
		return 1
	}
	return i
}

// expandGrid lays rows out on a grid honouring rowspan/colspan. Every output row is padded to the same width.
func expandGrid(trs []*html.Node) [][]cell {
	type pend struct {
		left int
		c    cell
	}
	var pending []pend
	var grid [][]cell
	for _, tr := range trs {
		var row []cell
		col := 0
		put := func(c cell) {
			for len(row) <= col {
				row = append(row, cell{Spanned: true})
			}
			row[col] = c
		}
		takePending := func() {
			for col < len(pending) && pending[col].left > 0 {
				c := pending[col].c
				c.Spanned = true
				put(c)
				pending[col].left--
				col++
			}
		}
		for _, td := range rowCells(tr) {
			takePending()
			cs, rs := spanAttr(td, "colspan"), spanAttr(td, "rowspan")
			base := cell{Text: text(td), Node: td, Header: td.Data == "th" || hasClass(td, "tableHeaderClass")}
			for k := 0; k < cs; k++ {
				c := base
				c.Spanned = k > 0
				put(c)
				for len(pending) <= col {
					pending = append(pending, pend{})
				}
				if rs > 1 {
					pending[col] = pend{left: rs - 1, c: base}
				}
				col++
			}
		}
		takePending()
		grid = append(grid, row)
	}
	w := 0
	for _, r := range grid {
		if len(r) > w {
			w = len(r)
		}
	}
	for i := range grid {
		for len(grid[i]) < w {
			grid[i] = append(grid[i], cell{Spanned: true})
		}
	}
	return grid
}
