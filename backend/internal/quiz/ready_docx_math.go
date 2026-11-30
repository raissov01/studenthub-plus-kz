package quiz

import (
	"encoding/xml"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Parse one Office Math object at a time. A whole unsupported equation gets a
// visible placeholder: flattening an unknown operator can change its answer.
type wordMathNode struct {
	name, val, text string
	children        []wordMathNode
	marked          bool
}

type wordMathResult struct {
	text                string
	marked, unsupported bool
}

func readWordMath(d *xml.Decoder, start xml.StartElement) (wordMathResult, error) {
	limits := mathReadBudget{nodes: 8192, textBytes: 64 << 10}
	root, err := readMathNode(d, start, 0, &limits)
	if err != nil {
		return wordMathResult{}, err
	}
	var marks mathMarkCount
	text, ok := root.render(&marks)
	if !ok || strings.TrimSpace(text) == "" {
		return wordMathResult{text: "⟦Word equation⟧", unsupported: true}, nil
	}
	return wordMathResult{text: text, marked: marks.total > 0 && marks.marked*2 >= marks.total}, nil
}

type mathReadBudget struct{ nodes, textBytes int }

func readMathNode(d *xml.Decoder, start xml.StartElement, depth int, budget *mathReadBudget) (wordMathNode, error) {
	if depth > 64 || budget.nodes <= 0 {
		return wordMathNode{}, errTooLarge
	}
	budget.nodes--
	n := wordMathNode{name: start.Name.Local, val: readyXMLAttr(start.Attr, "val")}
	if mathName(start.Name) && (n.name == "chr" || n.name == "begChr" || n.name == "endChr" || n.name == "sepChr") && utf8.RuneCountInString(n.val) > 1 {
		return wordMathNode{}, errZip
	}
	if wordName(start.Name) {
		n.name = "w:" + n.name
		n.marked = wordMark(start.Name.Local, start.Attr)
	} else if !mathName(start.Name) {
		n.name = "unknown"
	}
	var text strings.Builder
	for {
		t, err := d.Token()
		if err != nil {
			return wordMathNode{}, errZip
		}
		switch t := t.(type) {
		case xml.CharData:
			if n.name == "t" {
				budget.textBytes -= len(t)
				if budget.textBytes < 0 {
					return wordMathNode{}, errTooLarge
				}
				text.Write(t)
			}
		case xml.StartElement:
			child, err := readMathNode(d, t, depth+1, budget)
			if err != nil {
				return wordMathNode{}, err
			}
			n.children = append(n.children, child)
		case xml.EndElement:
			n.text = text.String()
			return n, nil
		}
	}
}

func (n *wordMathNode) child(name string) *wordMathNode {
	if n != nil {
		for i := range n.children {
			if n.children[i].name == name {
				return &n.children[i]
			}
		}
	}
	return nil
}

func (n *wordMathNode) prop(name, fallback string) string {
	if c := n.child(name); c != nil {
		return c.val
	}
	return fallback
}

type mathMarkCount struct{ marked, total int }

// Group a compound operand when converting a 2-D expression to linear text.
func mathOperand(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if (size == len(s) && unicode.IsLetter(r)) || (s != "" && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) < 0) {
		return s
	}
	return "(" + s + ")"
}

func (n *wordMathNode) render(marks *mathMarkCount) (string, bool) {
	// Validate every structural child. Metadata is read by the owning operator.
	// Unknown constructs never become an apparently successful partial expression.
	var parts []string
	var names []string
	var props *wordMathNode
	for i := range n.children {
		c := &n.children[i]
		switch c.name {
		case n.name + "Pr":
			props = c
			continue
		case "argPr", "ctrlPr", "w:rPr", "w:bookmarkStart", "w:bookmarkEnd", "w:proofErr":
			continue
		}
		part, ok := c.render(marks)
		if !ok {
			return "", false
		}
		parts = append(parts, part)
		names = append(names, c.name)
	}
	match := func(want ...string) bool { return slices.Equal(names, want) }
	all := func(want string) bool {
		if len(names) == 0 {
			return false
		}
		for _, name := range names {
			if name != want {
				return false
			}
		}
		return true
	}
	switch n.name {
	case "t":
		return n.text, len(n.children) == 0
	case "r":
		if !all("t") {
			return "", false
		}
		// Math style can distinguish a vector or a number set. Plain text has no
		// faithful equivalent for every script/style combination.
		style := props.prop("sty", "i")
		if props.prop("scr", "roman") != "roman" || (style != "i" && style != "p") {
			return "", false
		}
		s := strings.Join(parts, "")
		count := utf8.RuneCountInString(strings.TrimSpace(s))
		marks.total += count
		if p := n.child("w:rPr"); p != nil {
			for _, property := range p.children {
				if property.marked {
					marks.marked += count
					break
				}
			}
		}
		return s, true
	case "oMath", "e", "sub", "sup", "deg", "num", "den":
		return strings.Join(parts, ""), true
	case "f":
		if !match("num", "den") || parts[0] == "" || parts[1] == "" {
			return "", false
		}
		switch props.prop("type", "bar") {
		case "bar", "skw", "lin":
			return "(" + mathOperand(parts[0]) + "/" + mathOperand(parts[1]) + ")", true
		}
	case "sSub", "sSup", "sSubSup":
		if slices.Contains(parts, "") {
			return "", false
		}
		if match("e", "sub") && n.name == "sSub" {
			return mathOperand(parts[0]) + "_(" + parts[1] + ")", true
		}
		if match("e", "sup") && n.name == "sSup" {
			return mathOperand(parts[0]) + "^(" + parts[1] + ")", true
		}
		if match("e", "sub", "sup") && n.name == "sSubSup" {
			return mathOperand(parts[0]) + "_(" + parts[1] + ")^(" + parts[2] + ")", true
		}
	case "rad":
		if !match("deg", "e") || parts[1] == "" {
			return "", false
		}
		if parts[0] == "" {
			return "√(" + parts[1] + ")", true
		}
		if !wordOn(props.prop("degHide", "0")) {
			return "root(" + parts[0] + ", " + parts[1] + ")", true
		}
	case "mr":
		if all("e") {
			return "[" + strings.Join(parts, ", ") + "]", true
		}
	case "m":
		if all("mr") {
			return "[" + strings.Join(parts, ", ") + "]", true
		}
	case "d":
		if all("e") {
			return props.prop("begChr", "(") + strings.Join(parts, props.prop("sepChr", "│")) + props.prop("endChr", ")"), true
		}
	case "nary":
		if !match("sub", "sup", "e") {
			return "", false
		}
		op := props.prop("chr", "∫")
		if parts[0] != "" {
			if wordOn(props.prop("subHide", "0")) {
				return "", false
			}
			op += "_(" + parts[0] + ")"
		}
		if parts[1] != "" {
			if wordOn(props.prop("supHide", "0")) {
				return "", false
			}
			op += "^(" + parts[1] + ")"
		}
		if parts[2] != "" {
			op += "(" + parts[2] + ")"
		}
		return op, true
	}
	return "", false
}
