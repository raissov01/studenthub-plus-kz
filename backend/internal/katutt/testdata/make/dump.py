import sys,os
import xlrd, openpyxl
def sheets(path):
    if path.endswith('.xls'):
        b=xlrd.open_workbook(path, formatting_info=True)
        for sh in b.sheets():
            rows=[[sh.cell_value(r,c) for c in range(sh.ncols)] for r in range(sh.nrows)]
            merged=[(a,b_-1,c,d-1) for a,b_,c,d in sh.merged_cells]
            yield sh.name, rows, merged, sh.visibility
    else:
        b=openpyxl.load_workbook(path, data_only=True)
        for ws in b.worksheets:
            rows=[[c.value for c in r] for r in ws.iter_rows()]
            merged=[(m.min_row-1,m.max_row-1,m.min_col-1,m.max_col-1) for m in ws.merged_cells.ranges]
            yield ws.title, rows, merged, ws.sheet_state
def fmt(v):
    if v is None or v=='': return ''
    s=str(v).replace('\n','⏎')
    return s[:40]
def main():
    path=sys.argv[1]; maxr=int(sys.argv[2]) if len(sys.argv)>2 else 30
    for name,rows,merged,vis in sheets(path):
        nc=max((len(r) for r in rows),default=0)
        print(f"### SHEET {name!r} rows={len(rows)} cols={nc} merged={len(merged)} vis={vis}")
        for i,r in enumerate(rows[:maxr]):
            cells=[f"{j}:{fmt(v)}" for j,v in enumerate(r) if fmt(v)]
            if cells: print(f" r{i}: "+" | ".join(cells))
if __name__=='__main__': main()
