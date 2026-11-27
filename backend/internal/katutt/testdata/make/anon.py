# Builds anonymised fixture grids from real KATU sheets: teacher cells -> «Оқытушы N», Zoom id/password cells ->
# «000 000 0000», title / signature rows above the tables reduced to codes, programmes and the «кесте» title.
import sys,os,re,json,glob
sys.path.insert(0,os.path.dirname(__file__))
from dump import sheets
K=os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
def fold(s):
    s=str(s).lower()
    for a,b in zip('әғқңөұүһіё','агкноуухие'): s=s.replace(a,b)
    return re.sub(r'\s+',' ',s).strip()
def role(v):
    f=fold(v)
    if not f: return None
    if 'идентиф' in f or 'zoom' in f or 'логин' in f or 'пароль' in f: return 'secret'
    if 'окытушы' in f or 'преподав' in f or 'ф.и.о' in f or 'фио' in f: return 'teacher'
    if 'пан атау' in f or 'наименов' in f or 'дисципл' in f: return 'subject'
    if 'апта кун' in f or 'дни недел' in f: return 'day'
    if 'лауазым' in f or 'должн' in f: return 'title'
    return None
CODE=re.compile(r'\d{2}\s*-+\s*\d{3}\s*-+\s*\d{2}\s*-+\s*\d{2}')
names={}
def fake(v):
    v=str(v).strip()
    if not v: return ''
    if v not in names: names[v]='Оқытушы %d.Т.'%(len(names)+1)
    return names[v]
realnames=set()
def build(path, sheet):
    for name,rows,merged,vis in sheets(path):
        if name.strip()!=sheet.strip(): continue
        rows=[[('' if v is None else (str(int(v)) if isinstance(v,float) and v==int(v) else str(v))) for v in r] for r in rows]
        nc=max(len(r) for r in rows); rows=[r+['']*(nc-len(r)) for r in rows]
        hdr=[i for i,r in enumerate(rows) if sum(1 for v in r if role(v)=='subject')>0]
        first=hdr[0] if hdr else 0
        cols={}
        for h in hdr:
            for c,v in enumerate(rows[h]):
                rl=role(v)
                if rl in('teacher','secret'): cols[c]=rl
        # last data row: last row with a time range
        tre=re.compile(r'^\s*\d{1,2}\s*[:.]\s*\d{2}\s*[-–—]?\s*\d{1,2}\s*[:.]\s*\d{2}\s*$')
        last=max(i for i,r in enumerate(rows) if any(tre.match(v) for v in r))
        out=[]
        for i,r in enumerate(rows[:last+1]):
            r=list(r)
            if i<first:
                for c,v in enumerate(r):
                    f=fold(v)
                    keep=CODE.search(v) or re.search(r'[ВBвb]\s?\d{3}',v) or '"' in v or '“' in v or '«' in v or 'кесте' in f or 'расписан' in f or 'институт' in f and '_' not in v and 'директор' not in f
                    if 'директор' in f or '_' in v or 'бекитем' in f or 'утвержд' in f or 'менеджер' in f: keep=False
                    r[c]=v if keep else ''
            elif i not in hdr:
                for c,v in enumerate(r):
                    if re.search(r'парол|логин|password|login|zoom|\d{3}\s?\d{3}\s?\d{3,4}',v,re.I): r[c]='000 000 0000 пароль 000000'
                for c,rl in cols.items():
                    if c<len(r) and r[c].strip():
                        if rl=='teacher': realnames.add(r[c].strip()); r[c]=fake(r[c])
                        else: r[c]='000 000 0000'
            out.append(r)
        return {'name':name,'rows':out}
    raise SystemExit('no sheet %r in %s'%(sheet,path))
spec=json.load(open(sys.argv[1]))
for fx in spec:
    data={'institute':fx['institute'],'file':fx['file'],'sheets':[]}
    for s in fx['sheets']:
        path=glob.glob(os.path.join(K,'x',fx['zip'],'*'+fx['match']+'*'))[0]
        data['sheets'].append(build(path,s))
    json.dump(data,open(os.path.join(K,'fixtures',fx['out']),'w'),ensure_ascii=False,indent=0)
# check: no real teacher name token in any fixture
toks=set()
for n in realnames:
    for t in re.split(r'[\s/,]+',n):
        t=t.strip('.')
        if len(t)>=4 and t[0].isupper(): toks.add(t)
bad=0
for f in glob.glob(os.path.join(K,'fixtures','*.json')):
    txt=open(f).read()
    for t in toks:
        if re.search(r'(?<![А-Яа-яӘәІіҢңҒғҮүҰұҚқӨөҺһA-Za-z])'+re.escape(t)+r'(?![А-Яа-яӘәІіҢңҒғҮүҰұҚқӨөҺһA-Za-z])',txt): print('LEAK',os.path.basename(f),t); bad+=1
print('teacher tokens checked',len(toks),'leaks',bad)
