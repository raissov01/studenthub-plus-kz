# Word exam bank import

The reported import returned five questions. Inspection of the source XML identified 200 question tags. The numbered tag forms were split 80, 80 and 40 across `<question1>`, `<question2>` and `<question3>`. They had 1,000 `<variant>` tags and 1,051 Office Math objects. One paragraph contained two options. Sixty prompts continued into another paragraph.

The previous ready-DOCX reader on this branch matched XML local names. It could concatenate math text leaves, but it discarded their relationships. For example, a fraction, a product and a subscript could each yield the same two adjacent letters. The ready-line parser also lacked the numbered bank tags.

The importer now reads question and option boundaries in document order and linearizes supported Word equations. It groups operands and keeps fractions, roots, scripts, matrix rows and columns, fences and summation bounds. Green formatting on a tagged choice or its label can supply a key. The numeric suffix on a question supplies no answer key. Word defines fractions and the numerator and denominator as distinct structures. [Microsoft Office Math conversion reference](https://learn.microsoft.com/en-us/office/math/latex)

## Source review

Nine embedded drawings refer to three Windows Metafiles without alternative text. They occur in questions 105–108 and 118. The preview marks their original positions and requires replacement from the original document. Three other questions, 30, 87 and 88, contain repeated answer choices. The preview keeps both occurrences for the owner to review. Confirmation of an answer key cannot resolve either issue.

A read-only run of the Go importer on the original file produced 200 prompts and exactly five options for each. Every prompt and option contained text, all 200 answer keys remained unset, and the owner-confirmation check returned true. The two reciprocal fractions in the first question stayed distinct in their original positions. All option lengths fit the quiz limit.

## Reproduction

Run the following from `backend/`.

```sh
go test ./internal/quiz -count=1 -run 'TestReadyDOCX|TestLegacyQuestionMarkers'
```

The repository tests generate synthetic Word XML. They cover a 200-question, 1,000-option bank, reciprocal fractions, Word text on either side of an equation, matrices, roots, scripts, delimiters, summations, colored answer markers, repeated choices and unsupported objects.
