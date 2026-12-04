package katutt

// ReadExamWorkbook reads an exam schedule workbook. Unlike the lesson sheets, an exam cell merged across several group
// columns belongs to every one of them, so a horizontal continuation repeats the cell on its left (a vertical one
// repeats the cell above, as for the lessons).
func ReadExamWorkbook(name string, data []byte) ([]Sheet, error) {
	sheets, err := readSheets(name, data)
	for i := range sheets {
		fillMerged(sheets[i].Rows)
	}
	return sheets, err
}

func fillMerged(rows [][]string) {
	for r, row := range rows {
		for c, v := range row {
			switch v {
			case mergedDown, mergedDownEnd:
				if r > 0 && c < len(rows[r-1]) {
					row[c] = rows[r-1][c]
				} else {
					row[c] = ""
				}
			case mergedRight, mergedRightEnd:
				if c > 0 {
					row[c] = row[c-1]
				} else {
					row[c] = ""
				}
			}
		}
	}
}
