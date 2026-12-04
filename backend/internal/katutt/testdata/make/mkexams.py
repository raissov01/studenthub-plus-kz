# Synthetic exam schedule workbooks (no real teachers: the names are invented) in the layout of the university's
# «Расписание экзаменов» files (checked against all 2026-12 archives): a header block, a row of group codes, one row
# per day with the exam cells. Covered: an exam cell merged across two groups, a day row continued in the next row
# (the date cell merged down), multi-line cells, a text day cell with a date number format (grate formats it as an
# error message), a Russian sheet, a copied sheet with last year's dates (Monday 14.12.2025 is a Sunday), a typo year,
# a sheet with no group codes, an empty sheet.
#
#   python3 -m venv v && v/bin/pip install openpyxl xlwt
#   v/bin/python make/mkexams.py exams.xlsx
#   v/bin/python make/mkexams.py exams.xls      # the same sheets as BIFF8 (xlwt)
import sys

dst = sys.argv[1]

UNI = "С.Сейфуллин атындағы Қазақ агротехникалық зерттеу университеті"

# sheet name -> list of (row, col, value[, number format]) with 1-based rows and columns, and merges (r1, c1, r2, c2)
SHEETS = []


def sheet(name, title, cols):
    cells = [(1, 1, UNI), (3, cols, '"Бекітемін"'), (5, cols, " __________________   Тестов Т.Т. "), (8, 1, title),
             (9, 1, "Бизнес және цифрлық технологиялар институты")]
    merges = []
    SHEETS.append((name, cells, merges))
    return cells, merges


# --- Kazakh sheet: 3 groups -------------------------------------------------------------------
c, m = sheet("2 ИС ПИ қаз 1,2,3", "                 Емтихан кестесі             14.12.2026 - 25.12.2026 ж.", 4)
c += [
    (11, 1, "Күн"), (11, 2, 'В057 Ақпараттық технологиялар "Бағдарламалық инженерия"'),
    (12, 1, "Күн"), (12, 2, "06-057-25-01  қазақ тобы"), (12, 3, "06-057-25-02 қазақ тобы "), (12, 4, "06-057-25-03 қазақ тобы"),
    (13, 1, "Дүйсенбі   14.12.2026"),
    (13, 2, "C / C ++ машиналық - бағытталған бағдарламалау - Емтихан 1,2-сабақ                       Аға оқытушы Алтынов Ж. 2408 (Тест)      "),
    (13, 3, "C / C ++ машиналық - бағытталған бағдарламалау - Емтихан 3,4-сабақ                       Аға оқытушы Алтынов Ж. 2408 (Тест)"),
    (13, 4, "Дискретті математика\nЕмтихан 5,6 сабақ\nдоцент Беркінов.А.Б 3213а Platonus"),
    (14, 1, "Сейсенбі 15.12.2026"),
    # a text day cell whose number format is a date (the curators' files)
    (15, 1, "Сәрсенбі 16.12.2026", "DATE14"),
    (16, 1, "Бейсенбі  17.12.2026"),
    (16, 2, "Философия - Емтихан 1,2-сабақ          Аға оқытушы Сапарова С.К. 2501 (Тест)"),
    # one cell for two groups
    (16, 3, "Философия - Емтихан 9,10-сабақ          Аға оқытушы Сапарова С.К. 2520 (Тест)"),
    # a day of two rows: the date cell merged down, the second line holds another group's exam
    (17, 1, "Дүйсенбі   21.12.2026"),
    (17, 2, "Python тілінде программалау - Емтихан 7,8-сабақ        Аға оқытушы Темірова Р. 2408 (Тест)"),
    (18, 3, "Python тілінде программалау - Емтихан 1,2-сабақ        Аға оқытушы Темірова Р. 2408 (Тест)"),
    (19, 1, "Жұма   25.12.2026"),
    (22, 1, "Институтының аға менеджері ____________ Тестова Т."),
]
m += [(11, 2, 11, 4), (16, 3, 16, 4), (17, 1, 18, 1), (22, 1, 22, 4)]

# --- Russian sheet ------------------------------------------------------------------------------
c, m = sheet("2 ИС ПИ рус 4", "Расписание экзаменов     14.12.2026   -   25.12.2026 гг.", 3)
c += [
    (11, 1, "Күн"), (11, 2, "06-057-25-04 орыс тобы"),
    (12, 1, "Понедельник  14.12.2026"),
    (12, 2, "Электротехника и электроника\n Экзамен 1,2  занятие, (портфолио)\nпрофессор Громов.Н.Г  1243"),
    (13, 1, "Вторник 15.12.2026"),
    (13, 2, "Иностранный язык Экзамен 3,4-занятие ст.преподаватель Лесова К.Н, 7408 ст.преподавтель Морозова Г.К., 2605 устный билет (аудирование, говорение, чтение)"),
    (14, 1, "Пятница 18.12.2026"),
]

# --- a copied sheet with last year's dates (Monday 14.12.2025 is a Sunday: the year is corrected) ---
c, m = sheet("ТЕХ 26-01", "Емтихан кестесі      14.12.2025   -   25.12.2025 жж.", 3)
c += [
    (12, 1, "Күн"), (12, 2, "02-183-26-01 Қазақ топ"), (12, 3, "02-183-26-02 Қазақ топ"),
    (14, 1, "Дүйсенбі   14.12.2025"),
    (14, 2, "Мәдениеттану және психология          Емтихан 1,2 сабақ (Жазбаша)          аға оқытушы, магистр Әлиева А.Ж.   ауд.4302 "),
    (14, 3, "Мәдениеттану және психология          Емтихан 3,4 сабақ (Жазбаша)          аға оқытушы, магистр Әлиева А.Ж.   ауд.4302 "),
    (15, 1, "Сейсенбі   15.12.2025"),
    (15, 3, "Жоғары математика 1      Емтихан 1,2 сабақ      ф.-м.ғ.к., доцент Тасов М.Ш.   ауд.4301"),
    # a typo year no neighbour year fixes: the academic year's is taken (23.12.2026 is a Wednesday)
    (16, 1, "Сәрсенбі  23.12.23"),
    (16, 2, "Сызба геометриясы және инженерлік графика Емтихан 1,2 сабақ (портфолио) аға оқытушы, Ұсенов М.М./Қайрат А ауд.4402"),
]

# --- no group codes -----------------------------------------------------------------------------
c, m = sheet("жоқ", "Емтихан кестесі 14.12.2026 - 25.12.2026", 3)
c += [(12, 1, "Күн"), (12, 2, "топ коды кейін"), (13, 1, "Дүйсенбі   14.12.2026"), (13, 2, "Философия - Емтихан 1,2-сабақ"),
      (14, 1, "Сейсенбі 15.12.2026")]

# --- empty --------------------------------------------------------------------------------------
SHEETS.append(("Лист1", [], []))


def merged_away(r, col, merges):
    return any(r1 <= r <= r2 and c1 <= col <= c2 and (r, col) != (r1, c1) for r1, c1, r2, c2 in merges)


if dst.endswith(".xlsx"):
    import openpyxl
    wb = openpyxl.Workbook()
    wb.remove(wb.active)
    for name, cells, merges in SHEETS:
        ws = wb.create_sheet(name)
        for cell in cells:
            x = ws.cell(cell[0], cell[1], cell[2])
            if len(cell) > 3:
                x.number_format = "mm-dd-yy"  # built-in format 14, as in the real files
        for r1, c1, r2, c2 in merges:
            ws.merge_cells(start_row=r1, end_row=r2, start_column=c1, end_column=c2)
    wb.save(dst)
    # openpyxl writes inline strings; Excel (and the university's files) use the shared string table, which is what
    # grate's reader sees in the real files: rewrite the cells to shared strings
    import re, zipfile, shutil
    from xml.sax.saxutils import escape
    zin = zipfile.ZipFile(dst)
    items = {n: zin.read(n) for n in zin.namelist()}
    zin.close()
    table, index = [], {}

    def to_shared(m):
        text = m.group(3)
        if text not in index:
            index[text] = len(table)
            table.append(text)
        return '<c r="%s"%s t="s"><v>%d</v></c>' % (m.group(1), m.group(2), index[text])

    cell = re.compile(r'<c r="([A-Z]+[0-9]+)"((?: s="[0-9]+")?) t="inlineStr"><is><t[^>]*>(.*?)</t></is></c>', re.S)
    for n in list(items):
        if n.startswith("xl/worksheets/sheet"):
            items[n] = cell.sub(to_shared, items[n].decode()).encode()
    sst = '<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="%d" uniqueCount="%d">' % (len(table), len(table))
    sst += "".join('<si><t xml:space="preserve">%s</t></si>' % t for t in table) + "</sst>"
    items["xl/sharedStrings.xml"] = sst.encode()
    ct = items["[Content_Types].xml"].decode()
    if "sharedStrings" not in ct:
        ct = ct.replace("</Types>", '<Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/></Types>')
    items["[Content_Types].xml"] = ct.encode()
    rels = items["xl/_rels/workbook.xml.rels"].decode()
    if "sharedStrings" not in rels:
        rels = rels.replace("</Relationships>", '<Relationship Id="rIdSST" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/></Relationships>')
    items["xl/_rels/workbook.xml.rels"] = rels.encode()
    with zipfile.ZipFile(dst, "w", zipfile.ZIP_DEFLATED) as z:
        for n, b in items.items():
            z.writestr(n, b)
else:
    import xlwt
    wb = xlwt.Workbook(encoding="utf-8")
    for name, cells, merges in SHEETS:
        ws = wb.add_sheet(name)
        done = set()
        for r1, c1, r2, c2 in merges:
            v = next((cell for cell in cells if cell[0] == r1 and cell[1] == c1), None)
            style = xlwt.easyxf(num_format_str="M/D/YY") if v and len(v) > 3 else xlwt.Style.default_style
            ws.write_merge(r1 - 1, r2 - 1, c1 - 1, c2 - 1, v[2] if v else "", style)
            done.add((r1, c1))
        for cell in cells:
            if (cell[0], cell[1]) in done or merged_away(cell[0], cell[1], merges):
                continue
            style = xlwt.easyxf(num_format_str="M/D/YY") if len(cell) > 3 else xlwt.Style.default_style
            ws.write(cell[0] - 1, cell[1] - 1, cell[2], style)
    wb.save(dst)
