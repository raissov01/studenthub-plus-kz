package exam

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Passage and template HTML is sanitised at import (architecture §7): an allow-list of tags, no attributes except
// img[data-asset] and td/th colspan/rowspan, and every block gets a stable data-p="<n>" so annotations anchor to
// (data-p, char offset). Anything else is dropped; the text inside a dropped tag is kept unless the tag is one of
// dropWhole (scripts, styles, embeds, forms).

var allowedTags = map[atom.Atom]bool{
	atom.P: true, atom.H3: true, atom.Em: true, atom.Strong: true, atom.Ul: true, atom.Ol: true, atom.Li: true,
	atom.Table: true, atom.Thead: true, atom.Tbody: true, atom.Tr: true, atom.Td: true, atom.Th: true,
	atom.Sup: true, atom.Sub: true, atom.Br: true, atom.Img: true,
}

// blocks get data-p numbers
var blockTags = map[atom.Atom]bool{atom.P: true, atom.H3: true, atom.Li: true, atom.Td: true, atom.Th: true}

var dropWhole = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Noscript: true,
	atom.Template: true, atom.Form: true, atom.Svg: true, atom.Math: true, atom.Head: true, atom.Title: true,
	atom.Textarea: true, atom.Select: true, atom.Button: true, atom.Audio: true, atom.Video: true,
}

// SanitizeHTML returns the allow-listed HTML; numberBlocks adds data-p="1", "2", … in document order.
func SanitizeHTML(in string, numberBlocks bool) string {
	if strings.TrimSpace(in) == "" {
		return ""
	}
	ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(in), ctx)
	if err != nil {
		return html.EscapeString(in)
	}
	var b strings.Builder
	n := 0
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		switch x.Type {
		case html.TextNode:
			b.WriteString(html.EscapeString(x.Data))
			return
		case html.ElementNode:
		default:
			for c := x.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			return
		}
		if dropWhole[x.DataAtom] {
			return
		}
		if !allowedTags[x.DataAtom] {
			for c := x.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			return
		}
		var attrs []string
		if x.DataAtom == atom.Img {
			ref := ""
			for _, a := range x.Attr {
				if a.Key == "data-asset" && reRef.MatchString(a.Val) {
					ref = a.Val
				}
			}
			if ref == "" {
				return // an image is only ever an imported asset
			}
			attrs = append(attrs, `data-asset="`+ref+`"`)
		}
		if x.DataAtom == atom.Td || x.DataAtom == atom.Th {
			for _, a := range x.Attr {
				if slices.Contains([]string{"colspan", "rowspan"}, a.Key) {
					if v, err := strconv.Atoi(a.Val); err == nil && v >= 1 && v <= 50 {
						attrs = append(attrs, a.Key+`="`+strconv.Itoa(v)+`"`)
					}
				}
			}
		}
		if numberBlocks && blockTags[x.DataAtom] {
			n++
			attrs = append(attrs, `data-p="`+strconv.Itoa(n)+`"`)
		}
		b.WriteString("<" + x.Data)
		for _, a := range attrs {
			b.WriteString(" " + a)
		}
		b.WriteString(">")
		if x.DataAtom == atom.Br || x.DataAtom == atom.Img {
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		b.WriteString("</" + x.Data + ">")
	}
	for _, x := range nodes {
		walk(x)
	}
	return b.String()
}
