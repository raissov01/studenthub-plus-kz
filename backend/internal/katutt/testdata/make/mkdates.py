# Synthetic exam workbook (invented names) whose day cells are typed Excel dates, not text: grate gives them as
# time.Time (formatted «00:00» before the fix) or, in .xls with an upper-case «DD.MM.YYYY» format, as the bare serial
# number. One sheet has codes and exam cells but no recognisable day column at all.
#
#   v/bin/python make/mkdates.py exam_dates.xlsx
#   v/bin/python make/mkdates.py exam_dates.xls
import datetime
import sys

dst = sys.argv[1]
HEAD = [["С.Сейфуллин атындағы Қазақ агротехникалық зерттеу университеті"], ["", "", "Бекітемін"],
        ["Емтихан кестесі 14.12.2026 - 18.12.2026"], ["Күні", "07-111-25-01 қазақ тобы", "07-111-25-02 қазақ тобы"]]
DAYS = [(datetime.datetime(2026, 12, 14), "dd.mm.yyyy", "Ботаника Емтихан 1,2-сабақ Тестова А.Б. 2408", "Зоология Емтихан 3,4-сабақ 2409"),
        (datetime.datetime(2026, 12, 16), "dddd dd.mm.yyyy", "Химия Емтихан 1,2-сабақ 2410", "Физика Емтихан 1,2-сабақ 2411"),
        (datetime.datetime(2026, 12, 18), "dd.mm.yyyy", "Тарих Емтихан 5,6-сабақ 2412", "Тарих Емтихан 5,6-сабақ 2412")]
NODATES = HEAD + [["", "Ботаника Емтихан 1,2-сабақ 2408", "Зоология Емтихан 3,4-сабақ 2409"],
                  ["", "Химия Емтихан 1,2-сабақ 2410", "Физика Емтихан 1,2-сабақ 2411"]]

if dst.endswith(".xlsx"):
    import openpyxl
    wb = openpyxl.Workbook()
    ws = wb.active
    ws.title = "2 курс"
    for r in HEAD:
        ws.append(r)
    for d, fmt, a, b in DAYS:
        ws.append([d, a, b])
        ws.cell(ws.max_row, 1).number_format = fmt
    ws2 = wb.create_sheet("күнсіз")
    for r in NODATES:
        ws2.append(r)
    wb.save(dst)
else:
    import xlwt
    wb = xlwt.Workbook(encoding="utf-8")
    for name, rows, days in (("2 курс", HEAD, DAYS), ("күнсіз", NODATES, [])):
        ws = wb.add_sheet(name)
        for i, r in enumerate(rows):
            for j, v in enumerate(r):
                ws.write(i, j, v)
        for k, (d, fmt, a, b) in enumerate(days):
            i = len(rows) + k
            ws.write(i, 0, d, xlwt.easyxf(num_format_str=fmt.upper() if fmt == "dd.mm.yyyy" else fmt))
            ws.write(i, 1, a)
            ws.write(i, 2, b)
    wb.save(dst)
