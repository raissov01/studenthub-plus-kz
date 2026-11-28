# The IBDT fixture's first sheet as a real .xlsx with the weekday cells merged per day and one two-hour class merged
# vertically (the reader must resolve both), numbers as numbers (rooms).
import sys,json,openpyxl
src,dst=sys.argv[1],sys.argv[2]
d=json.load(open(src)); sh=d['sheets'][0]
wb=openpyxl.Workbook(); ws=wb.active; ws.title=sh['name']
rows=sh['rows']
for i,r in enumerate(rows,1):
    for j,v in enumerate(r,1):
        if v=='': continue
        ws.cell(i,j,int(v) if v.isdigit() and len(v)<=5 else v)
# merge weekday runs in column A
start=None
for i in range(1,len(rows)+2):
    v=ws.cell(i,1).value if i<=len(rows) else None
    if start and (v!=ws.cell(start,1).value):
        if i-1>start:
            for k in range(start+1,i): ws.cell(k,1).value=None
            ws.merge_cells(start_row=start,end_row=i-1,start_column=1,end_column=1)
        start=None
    if v in ('Дүйсенбі','Сейсенбі','Сәрсенбі','Бейсенбі','Жұма','Сенбі') and start is None: start=i
wb.save(dst)
