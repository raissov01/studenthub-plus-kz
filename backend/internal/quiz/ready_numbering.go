package quiz

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
)

type readyListLevel struct {
	format string
	start  int
}

func readyXMLAttr(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
func readyWordLists(o *ooxml) map[string]map[int]readyListLevel {
	result := map[string]map[int]readyListLevel{}
	if !o.has("word/numbering.xml") {
		return result
	}
	data, err := o.read("word/numbering.xml")
	if err != nil {
		return result
	}
	abstract := map[string]map[int]readyListLevel{}
	refs := map[string]string{}
	id, num := "", ""
	level := 0
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return result
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "abstractNum":
				id = readyXMLAttr(t.Attr, "abstractNumId")
				abstract[id] = map[int]readyListLevel{}
			case "lvl":
				level, _ = strconv.Atoi(readyXMLAttr(t.Attr, "ilvl"))
				if id != "" {
					abstract[id][level] = readyListLevel{start: 1}
				}
			case "numFmt":
				if id != "" {
					v := abstract[id][level]
					v.format = readyXMLAttr(t.Attr, "val")
					abstract[id][level] = v
				}
			case "start":
				if id != "" {
					v := abstract[id][level]
					v.start, _ = strconv.Atoi(readyXMLAttr(t.Attr, "val"))
					abstract[id][level] = v
				}
			case "num":
				num = readyXMLAttr(t.Attr, "numId")
			case "abstractNumId":
				if num != "" {
					refs[num] = readyXMLAttr(t.Attr, "val")
				}
			}
		case xml.EndElement:
			if t.Name.Local == "abstractNum" {
				id = ""
			}
			if t.Name.Local == "num" {
				num = ""
			}
		}
	}
	for number, ref := range refs {
		result[number] = abstract[ref]
	}
	return result
}
