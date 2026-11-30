package quiz

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func mathRun(s string) string         { return "<m:r><m:t>" + s + "</m:t></m:r>" }
func wordRun(s string) string         { return "<w:r><w:t>" + s + "</w:t></w:r>" }
func mathArg(tag, body string) string { return "<m:" + tag + ">" + body + "</m:" + tag + ">" }
func mathFraction(a, b string) string {
	return mathArg("f", mathArg("num", mathRun(a))+mathArg("den", mathRun(b)))
}
func bankWord(t *testing.T, paragraphs ...string) []byte {
	t.Helper()
	return zipOf(t, map[string]string{"word/document.xml": fmt.Sprintf(
		`<w:document xmlns:w="%s" xmlns:m="%s"><w:body><w:p>%s</w:p></w:body></w:document>`,
		wordNamespace, mathNamespace, strings.Join(paragraphs, "</w:p><w:p>"))})
}

func TestReadyDOCXBankEquationsAndMarkers(t *testing.T) {
	tag := wordRun("&lt;variant&gt;")
	formula := func(a, b string) string { return mathArg("oMath", mathRun("R=")+mathFraction(a, b)) }
	highlight := `<m:r><w:rPr><w:highlight w:val="green"/></w:rPr><m:t>y</m:t></m:r>`
	data := bankWord(t,
		wordRun("&lt;question1&gt;Compare ")+mathArg("oMath", mathRun("x"))+wordRun(" and y"),
		tag+formula("a", "b")+tag+formula("b", "a"),
		wordRun("&lt;question2&gt;Marked choice"),
		tag+mathArg("oMath", mathRun("x"))+tag+mathArg("oMath", highlight),
		wordRun("&lt;question3&gt;Matrix"),
		mathArg("oMath", mathArg("m", mathArg("mr", mathArg("e", mathRun("a"))+mathArg("e", mathRun("b")))+mathArg("mr", mathArg("e", mathRun("c"))+mathArg("e", mathRun("d"))))),
		tag+mathArg("oMath", mathRun("a")), tag+mathArg("oMath", mathRun("c")),
	)
	result, err := readyBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	items := result.Items
	if len(items) != 3 {
		t.Fatalf("items %v", items)
	}
	if items[0].Question.Prompt != "Compare x and y" || !slices.Equal(items[0].Question.Options, []string{"R=(a/b)", "R=(b/a)"}) || items[0].Question.CorrectIndex != nil || !slices.Equal(items[0].Issues, []string{"missing_answer"}) {
		t.Fatalf("unmarked fractions %+v", items[0])
	}
	if !slices.Equal(items[1].Question.Options, []string{"x", "y"}) || items[1].Question.CorrectIndex == nil || *items[1].Question.CorrectIndex != 1 || len(items[1].Issues) > 0 {
		t.Fatalf("green formula %+v", items[1])
	}
	if items[2].Question.Prompt != "Matrix [[a, b], [c, d]]" || len(items[2].Question.Options) != 2 || items[2].Question.CorrectIndex != nil {
		t.Fatalf("matrix %+v", items[2])
	}
}

func TestReadyDOCXWordMathStructures(t *testing.T) {
	arg := func(tag, value string) string { return mathArg(tag, mathRun(value)) }
	for _, tc := range []struct{ xml, want string }{
		{mathArg("sSub", arg("e", "x")+arg("sub", "i+1")), "x_(i+1)"},
		{mathArg("sSup", arg("e", "a+b")+arg("sup", "n")), "(a+b)^(n)"},
		{mathArg("sSubSup", arg("e", "x")+arg("sub", "i")+arg("sup", "n")), "x_(i)^(n)"},
		{mathArg("rad", mathArg("deg", "")+arg("e", "1+x")), "√(1+x)"},
		{mathArg("rad", arg("deg", "3")+arg("e", "x")), "root(3, x)"},
		{mathArg("d", `<m:dPr><m:begChr m:val="["/><m:endChr m:val="]"/><m:sepChr m:val="|"/></m:dPr>`+arg("e", "x")+arg("e", "y")), "[x|y]"},
		{mathArg("nary", `<m:naryPr><m:chr m:val="∑"/></m:naryPr>`+arg("sub", "i=1")+arg("sup", "n")+arg("e", "x")), "∑_(i=1)^(n)(x)"},
		{mathFraction("a+b", "c-d"), "((a+b)/(c-d))"},
	} {
		lines, err := readyDOCX(bankWord(t, wordRun("before ")+mathArg("oMath", tc.xml)+wordRun(" after")))
		if err != nil || len(lines) != 1 || lines[0].UnsupportedWordObject || lines[0].Text != "before "+tc.want+" after" {
			t.Errorf("%s: %+v %v", tc.want, lines, err)
		}
	}
}

func TestReadyDOCXUnsupportedObjectsStayWithTheirQuestion(t *testing.T) {
	data := bankWord(t, wordRun("&lt;question1&gt;See ")+`<w:r><w:drawing/></w:r>`+wordRun(" here"), wordRun("&lt;variant&gt;first"), wordRun("&lt;variant&gt;second"),
		wordRun("&lt;question1&gt;Choose"), wordRun("&lt;variant&gt;")+mathArg("oMath", mathArg("acc", mathArg("e", mathRun("x")))), wordRun("&lt;variant&gt;ok"),
		wordRun("&lt;question1&gt;Intact"), wordRun("&lt;variant&gt;x"), wordRun("&lt;variant&gt;y"))
	result, err := readyBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	items := result.Items
	if len(items) != 3 || items[0].Question.Prompt != "See ⟦Word object⟧ here" || !slices.Contains(items[0].Issues, unsupportedWordObject) ||
		!slices.Contains(items[1].Issues, unsupportedWordObject) || !slices.Equal(items[1].Question.Options, []string{"⟦Word equation⟧", "ok"}) || slices.Contains(items[2].Issues, unsupportedWordObject) {
		t.Fatal(items)
	}
}

func TestReadyDOCXTaggedDuplicateChoicesPreservedBeforeConfirmation(t *testing.T) {
	result, err := readyBytes(bankWord(t, wordRun("&lt;question1&gt;Choice"), wordRun("&lt;variant&gt;a"), wordRun("&lt;variant&gt;a")))
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("parse failed: %v", err)
	}
	item := result.Items[0]
	if !slices.Equal(item.Question.Options, []string{"a", "a"}) || !slices.Contains(item.Issues, "duplicate_option") || !slices.Contains(item.Issues, "missing_answer") || item.Question.CorrectIndex != nil {
		t.Fatal(item)
	}
}

func TestReadyDOCXFullTaggedMathBank(t *testing.T) {
	var paragraphs []string
	for q := 0; q < 200; q++ {
		paragraphs = append(paragraphs, wordRun(fmt.Sprintf("&lt;question%d&gt;Item %d", q%3+1, q+1)))
		for option := 1; option <= 5; option++ {
			fraction := mathFraction(fmt.Sprint(q+1), fmt.Sprint(option))
			paragraphs = append(paragraphs, wordRun("&lt;variant&gt;")+mathArg("oMath", fraction))
		}
	}
	result, err := readyBytes(bankWord(t, paragraphs...))
	if err != nil || len(result.Items) != 200 {
		t.Fatalf("imported %d questions, err=%v", len(result.Items), err)
	}
	for i, item := range result.Items {
		if item.Number != i+1 || item.Question.CorrectIndex != nil || len(item.Question.Options) != 5 || !slices.Equal(item.Issues, []string{"missing_answer"}) {
			t.Fatalf("question %d: %+v", i+1, item)
		}
		for j, choice := range item.Question.Options {
			if want := fmt.Sprintf("(%d/%d)", i+1, j+1); choice != want {
				t.Fatalf("question %d, choice %d: got %q, want %q", i+1, j+1, choice, want)
			}
		}
	}
}

func TestReadyDOCXHighlightOnVariantLabel(t *testing.T) {
	markedTag := `<w:r><w:rPr><w:highlight w:val="green"/></w:rPr><w:t>&lt;variant&gt;</w:t></w:r>`
	bank := bankWord(t, wordRun("&lt;question&gt;Choose"), markedTag+mathArg("oMath", mathRun("x"))+wordRun("&lt;variant&gt;other"))
	result, err := readyBytes(bank)
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("parse: %v", err)
	}
	item := result.Items[0]
	if item.Question.CorrectIndex == nil || *item.Question.CorrectIndex != 0 || len(item.Issues) > 0 {
		t.Fatal(item)
	}
}
