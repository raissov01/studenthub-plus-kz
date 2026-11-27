'use client';
/* «Шетелде магистратура» (/masters): scholarships (filters: country, full/partial, field), the universities catalog
   (country, level, full grant, max tuition, sort), «Шансымды бағала» (GPA on the 4.0 or 100-point scale, IELTS/TOEFL,
   age, work years, field -> every scholarship and university marked; an estimate only) and the deadlines (a yearly
   month strip and the next 60 days). «Шетелде тағылымдама» (/grad-internships): programmes for graduates.
   The rules are pure functions in features/journey/logic.ts (tested); the data is in features/journey/data. */
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Chip, Empty, Icon, Row, SectionHead, Seg } from '@/components/ui';
import { today } from '@/components/views/alerts';
import { GRAD_INTERNSHIPS, type GradInternship } from '@/features/journey/data/grad-internships';
import type { L as LT } from '@/features/journey/data/guides';
import { SCHOLARSHIPS, type Scholarship } from '@/features/journey/data/scholarships';
import type { L as UL, ScholarshipProgram, University } from '@/features/journey/data/universities';
import {
  assessScholarship, assessUniversity, filterScholarships, nextClosingMonth, filterUniversities, monthStrip, scholarshipCountries, scholarshipFields,
  toGpa4, uniNextDeadline, upcomingDeadlines, type Applicant, type Gap, type GpaScale, type UniFilter, type Verdict,
} from '@/features/journey/logic';
import { parseYmd } from '@/lib/format';
import { giKey, schKey } from '@/features/doccheck/meta';
import { PrepButton } from '@/components/views/doccheck-list';
import { Loading } from '@/components/views/common';

/** the university catalog (~350 KB) is its own chunk, loaded only on /masters */
type UniDb = { UNIVERSITIES: University[]; COUNTRIES: Record<string, UL>; SHEET_PROGRAMS: ScholarshipProgram[] };
let uniCache: UniDb | null = null;
function useUniDb(): UniDb | null {
  const [db, setDb] = useState<UniDb | null>(uniCache);
  useEffect(() => {
    if (db) return;
    let live = true;
    import('@/features/journey/data/universities').then(m => { uniCache = m; if (live) setDb(m); }, () => { /* offline: the catalog stays empty */ });
    return () => { live = false; };
  }, [db]);
  return db;
}

type TT = (kk: string, ru: string) => string;
type Form = { gpa: string; scale: GpaScale; ielts: string; toefl: string; age: string; work: string; field: string };

/** scholarship field ids -> names (an id not listed shows as is) */
const FIELD_LABEL: Record<string, LT> = {
  stem: { kk: 'STEM', ru: 'STEM' },
  engineering: { kk: 'Инженерия', ru: 'Инженерия' },
  it: { kk: 'IT', ru: 'IT' },
  agriculture: { kk: 'Ауыл шаруашылығы', ru: 'Сельское хозяйство' },
  economics: { kk: 'Экономика', ru: 'Экономика' },
  business: { kk: 'Бизнес', ru: 'Бизнес' },
  social: { kk: 'Әлеуметтік ғылымдар', ru: 'Социальные науки' },
  humanities: { kk: 'Гуманитарлық', ru: 'Гуманитарные науки' },
  medicine: { kk: 'Медицина', ru: 'Медицина' },
  education: { kk: 'Білім беру', ru: 'Образование' },
  law: { kk: 'Құқық', ru: 'Право' },
  natural: { kk: 'Жаратылыстану', ru: 'Естественные науки' },
  arts: { kk: 'Өнер', ru: 'Искусство' },
  policy: { kk: 'Мемлекеттік саясат', ru: 'Госполитика' },
  development: { kk: 'Даму', ru: 'Развитие' },
  environment: { kk: 'Экология', ru: 'Экология' },
  priority: { kk: 'Басым мамандықтар тізімі бойынша', ru: 'По списку приоритетных специальностей' },
  any: { kk: 'Кез келген', ru: 'Любое' },
};

const num = (s: string) => { const v = parseFloat(s.replace(',', '.')); return Number.isFinite(v) && v >= 0 ? v : null; };
export function applicantOf(f: Form): Applicant {
  return { gpa: toGpa4(f.gpa, f.scale), ielts: num(f.ielts), toefl: num(f.toefl), age: num(f.age), work: num(f.work), field: f.field || null };
}
const filled = (a: Applicant) => Object.values(a).some(v => v != null);

function gapText(g: Gap, tt: TT): string {
  switch (g.k) {
    case 'gpa': return tt(`GPA ${g.need} керек`, `нужен GPA ${g.need}`);
    case 'lang': {
      const parts = [g.ielts != null ? `IELTS ${g.ielts}` : '', g.toefl != null ? `TOEFL ${g.toefl}` : ''].filter(Boolean).join(' / ');
      return tt(`${parts} керек`, `нужен ${parts}`);
    }
    case 'age': return tt(`жас шегі ${g.max}`, `возраст до ${g.max}`);
    case 'work': return tt(`${g.need} жыл жұмыс өтілі керек`, `нужен стаж ${g.need} г.`);
    case 'field': return tt('мамандық сәйкес емес', 'специальность не подходит');
  }
}

/** «Сәйкессің» / «Жетпейді: IELTS 6.5 керек» / «Белгісіз» */
function VerdictBadge({ v }: { v: Verdict }) {
  const { tt } = useApp();
  if (v.status === 'fit') return <span className="badge b-sky jr-fit">{tt('Сәйкессің', 'Подходишь')}</span>;
  if (v.status === 'short') return <span className="badge b-bad jr-short">{tt('Жетпейді', 'Не хватает')}: {v.gaps.map(g => gapText(g, tt)).join(', ')}</span>;
  return <span className="badge b-line jr-unknown">{tt('Белгісіз', 'Неизвестно')}</span>;
}

const MONTHS: [string, string][] = [['Қаңтар', 'Январь'], ['Ақпан', 'Февраль'], ['Наурыз', 'Март'], ['Сәуір', 'Апрель'], ['Мамыр', 'Май'], ['Маусым', 'Июнь'],
  ['Шілде', 'Июль'], ['Тамыз', 'Август'], ['Қыркүйек', 'Сентябрь'], ['Қазан', 'Октябрь'], ['Қараша', 'Ноябрь'], ['Желтоқсан', 'Декабрь']];
const monthName = (m: number, tt: TT) => tt(...MONTHS[m - 1]);

const Ext = ({ href, children }: { href: string; children: ReactNode }) => (
  <a className="btn ghost jr-ext" href={href} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={16} /> {children}</a>
);

/* ---------- scholarships ---------- */

function ScholarshipCard({ s, a }: { s: Scholarship; a: Applicant | null }) {
  const { tt, L } = useApp();
  const r = s.req;
  const req = [
    r.minGpa != null ? `GPA ${r.minGpa}+` : '', r.ielts != null ? `IELTS ${r.ielts}+` : '', r.toefl != null ? `TOEFL ${r.toefl}+` : '',
    r.maxAge != null ? tt(`${r.maxAge} жасқа дейін`, `до ${r.maxAge} лет`) : '', r.workYears ? tt(`${r.workYears} жыл тәжірибе`, `опыт ${r.workYears} г.`) : '',
  ].filter(Boolean);
  return (
    <article className="card jr-card" data-id={s.id}>
      <div className="badges">
        <span className={`badge ${s.funding === 'full' ? 'b-sky' : 'b-line'}`}>{s.funding === 'full' ? tt('Толық грант', 'Полный грант') : tt('Жартылай', 'Частичный')}</span>
        <span className="badge b-line">{L(s.country)}</span>
        {a ? <VerdictBadge v={assessScholarship(s, a)} /> : null}
      </div>
      <h3>{s.name}</h3>
      <dl className="kv kv-plain">
        <div className="kv-row"><dt>{tt('Не береді', 'Что покрывает')}</dt><dd>{L(s.covers)}</dd></div>
        {req.length || r.note ? <div className="kv-row"><dt>{tt('Талаптар', 'Требования')}</dt><dd>{[...req, r.note ? L(r.note) : ''].filter(Boolean).join(' · ')}</dd></div> : null}
        {s.fields?.length ? <div className="kv-row"><dt>{tt('Бағыттар', 'Направления')}</dt><dd>{s.fields.map(f => (FIELD_LABEL[f] ? L(FIELD_LABEL[f]) : f)).join(', ')}</dd></div> : null}
        <div className="kv-row"><dt>{tt('Мерзімі', 'Дедлайн')}</dt><dd>{s.deadline.months.length ? null : <>{tt('Мерзімі жарияланбаған, ресми сайтты қара.', 'Срок не объявлен, смотрите официальный сайт.')} </>}{L(s.deadline.note)}{s.deadline.months.length ? ` (${s.deadline.months.map(m => monthName(m, tt)).join(', ')})` : ''}</dd></div>
      </dl>
      {s.tip ? <p className="tiny muted">{L(s.tip)}</p> : null}
      <div className="btn-row">
        <PrepButton k={schKey(s.id)} />
        <Ext href={s.url}>{tt('Ресми сайт', 'Официальный сайт')}</Ext>
      </div>
    </article>
  );
}

function Scholarships({ a, db }: { a: Applicant | null; db: UniDb | null }) {
  const { tt, L } = useApp();
  const [f, setF] = useState({ country: '', funding: '' as '' | 'full' | 'partial', field: '' });
  const countries = useMemo(() => scholarshipCountries(SCHOLARSHIPS), []);
  const fields = useMemo(() => scholarshipFields(SCHOLARSHIPS), []);
  const list = filterScholarships(SCHOLARSHIPS, f);
  return (
    <div id="mScholarships">
      <div className="grid-2 jr-filters">
        <div className="field"><label htmlFor="mCountry">{tt('Ел', 'Страна')}</label>
          <select className="input" id="mCountry" value={f.country} onChange={e => setF({ ...f, country: e.target.value })}>
            <option value="">{tt('Барлығы', 'Все')}</option>{countries.map(c => <option key={c.ru} value={c.ru}>{L(c)}</option>)}
          </select></div>
        <div className="field"><label htmlFor="mField">{tt('Бағыт', 'Направление')}</label>
          <select className="input" id="mField" value={f.field} onChange={e => setF({ ...f, field: e.target.value })}>
            <option value="">{tt('Кез келген', 'Любое')}</option>{fields.map(x => <option key={x} value={x}>{FIELD_LABEL[x] ? L(FIELD_LABEL[x]) : x}</option>)}
          </select></div>
      </div>
      <div className="chips" role="group" aria-label={tt('Қаржыландыру', 'Финансирование')}>
        <Chip pressed={!f.funding} onClick={() => setF({ ...f, funding: '' })}>{tt('Барлығы', 'Все')}</Chip>
        <Chip pressed={f.funding === 'full'} onClick={() => setF({ ...f, funding: 'full' })}>{tt('Толық грант', 'Полный грант')}</Chip>
        <Chip pressed={f.funding === 'partial'} onClick={() => setF({ ...f, funding: 'partial' })}>{tt('Жартылай', 'Частичный')}</Chip>
      </div>
      <p className="tiny muted" role="status">{tt(`Табылды: ${list.length}`, `Найдено: ${list.length}`)}</p>
      {list.length ? <div className="list">{list.map(s => <ScholarshipCard key={s.id} s={s} a={a} />)}</div>
        : <Empty icon="search">{tt('Бұл сүзгіде ештеңе жоқ.', 'В этом фильтре ничего нет.')}</Empty>}
      {db?.SHEET_PROGRAMS.length ? (
        <section className="section">
          <SectionHead title={tt('Басқа бағдарламалар', 'Другие программы')} />
          <div className="group">{db.SHEET_PROGRAMS.map(p => <Row key={p.id} icon="award" title={p.name} sub={[db.COUNTRIES[p.country] ? L(db.COUNTRIES[p.country]) : p.country, L(p.summary), p.deadline ? L(p.deadline) : ''].filter(Boolean).join(' · ')} href={p.url} chev={!!p.url} />)}</div>
        </section>
      ) : null}
    </div>
  );
}

/* ---------- universities ---------- */

const UNI_PAGE = 20;
const TUITION_CAPS = [0, 5000, 10000, 20000, 40000];
const usd = (n: number) => '$' + Math.round(n).toLocaleString('en-US');
/** the sheet's tuition for Austria and Germany is in euros */
const EUR_COUNTRIES = ['AT', 'DE'];
const fee = (n: number, country: string) => (EUR_COUNTRIES.includes(country) ? '€' : '$') + Math.round(n).toLocaleString('en-US');
const ddmm = (s: string | undefined, I: ReturnType<typeof useApp>['I']) => {
  const m = /^(\d{1,2})-(\d{1,2})$/.exec(s ?? '');
  return m ? I.fDate(new Date(2026, +m[2] - 1, +m[1])) : '';
};

function UniversitySheet({ u, a, db }: { u: University; a: Applicant | null; db: UniDb }) {
  const { tt, L, I } = useApp();
  const rows: [string, string][] = [
    [tt('Ел', 'Страна'), [db.COUNTRIES[u.country] ? L(db.COUNTRIES[u.country]) : u.country, u.city].filter(Boolean).join(', ')],
    [tt('Оқу ақысы', 'Стоимость обучения'), [u.tuitionUsd != null ? tt(`${fee(u.tuitionUsd, u.country)} / жыл`, `${fee(u.tuitionUsd, u.country)} / год`) : '', u.tuitionNote ? L(u.tuitionNote) : '', u.tuitionUsd != null || u.tuitionNote ? tt('кесте бойынша, шамамен', 'по таблице, примерно') : ''].filter(Boolean).join(' · ')],
    [tt('Қабылдау үлесі', 'Доля принятых'), u.acceptance != null ? `${Math.round(u.acceptance * 100)}%` : ''],
    [tt('Қаржылай көмек', 'Финансовая помощь'), [u.fullGrant ? tt('Толық грант бар', 'Есть полный грант') : '', u.aid ? L(u.aid) : ''].filter(Boolean).join(' · ')],
    [tt('Тіл', 'Язык'), [u.ielts != null ? `IELTS ${u.ielts}` : '', u.toefl != null ? `TOEFL ${u.toefl}` : ''].filter(Boolean).join(' / ')],
    ['SAT', u.levels.includes('bachelor') ? u.sat ?? '' : ''],
    [tt('Магистратура талаптары', 'Требования магистратуры'), u.masterReq ? L(u.masterReq) : ''],
    [tt('Бакалавриат талаптары', 'Требования бакалавриата'), u.bachelorReq ? L(u.bachelorReq) : ''],
    [tt('Эссе', 'Эссе'), u.essay ? L(u.essay) : ''],
    [tt('Ұсыным хаттар', 'Рекомендации'), u.recs ?? ''],
    [tt('Өтінім жарнасы', 'Сбор за заявку'), u.appFee ?? ''],
  ];
  const dl = u.deadlines;
  return (
    <div id="uniSheet">
      <h2>{u.name}</h2>
      {a ? <div className="badges"><VerdictBadge v={assessUniversity(u, a)} /></div> : null}
      <dl className="kv kv-plain">{rows.filter(r => r[1]).map(([k, v]) => <div className="kv-row" key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
      {dl && (dl.early || dl.main || dl.note) ? (
        <section className="section">
          <h3>{tt('Мерзімдер (жыл сайын)', 'Сроки (ежегодно)')}</h3>
          <dl className="kv kv-plain">
            {dl.early ? <div className="kv-row"><dt>{tt('Ерте кезең', 'Ранний этап')}</dt><dd>{ddmm(dl.early, I)}</dd></div> : null}
            {dl.main ? <div className="kv-row"><dt>{tt('Негізгі кезең', 'Основной этап')}</dt><dd>{ddmm(dl.main, I)}</dd></div> : null}
          </dl>
          {dl.note ? <p className="tiny muted">{L(dl.note)}</p> : null}
          <p className="note">{tt('Өткен жылдардың дерегі, ресми сайттан тексер.', 'Данные прошлых лет, проверьте на официальном сайте.')}</p>
        </section>
      ) : null}
      <div className="jr-actions">
        {u.links.site ? <Ext href={u.links.site}>{tt('Ресми сайт', 'Официальный сайт')}</Ext> : null}
        {u.links.apply ? <Ext href={u.links.apply}>{tt('Өтінім беру', 'Подать заявку')}</Ext> : null}
        {u.links.aid ? <Ext href={u.links.aid}>{tt('Қаржылай көмек', 'Финансовая помощь')}</Ext> : null}
      </div>
    </div>
  );
}

function Universities({ a, db }: { a: Applicant | null; db: UniDb | null }) {
  const { tt, L, I, openSheet } = useApp();
  const [f, setF] = useState<UniFilter>({ country: '', level: 'master', fullGrant: false, maxTuition: null, sort: 'deadline' });
  const [n, setN] = useState(UNI_PAGE);
  const day = today();
  const set = (p: Partial<UniFilter>) => { setF({ ...f, ...p }); setN(UNI_PAGE); };
  const countries = useMemo(() => (db ? [...new Set(db.UNIVERSITIES.map(u => u.country))].sort((x, y) => (db.COUNTRIES[x]?.ru ?? x).localeCompare(db.COUNTRIES[y]?.ru ?? y)) : []), [db]);
  if (!db) return <Loading />;
  const { COUNTRIES } = db;
  const list = filterUniversities(db.UNIVERSITIES, f, day);
  return (
    <div id="mUniversities">
      <div className="grid-2 jr-filters">
        <div className="field"><label htmlFor="uCountry">{tt('Ел', 'Страна')}</label>
          <select className="input" id="uCountry" value={f.country} onChange={e => set({ country: e.target.value })}>
            <option value="">{tt('Барлығы', 'Все')}</option>{countries.map(c => <option key={c} value={c}>{COUNTRIES[c] ? L(COUNTRIES[c]) : c}</option>)}
          </select></div>
        <div className="field"><label htmlFor="uTuition">{tt('Оқу ақысы, жылына', 'Стоимость в год')}</label>
          <select className="input" id="uTuition" value={f.maxTuition == null ? '' : String(f.maxTuition)} onChange={e => set({ maxTuition: e.target.value === '' ? null : +e.target.value })}>
            <option value="">{tt('Кез келген', 'Любая')}</option>
            {TUITION_CAPS.map(c => <option key={c} value={c}>{c === 0 ? tt('Тегін', 'Бесплатно') : tt(`${usd(c)} дейін`, `до ${usd(c)}`)}</option>)}
          </select></div>
      </div>
      <Seg items={[['master', tt('Магистратура', 'Магистратура')], ['bachelor', tt('Бакалавриат', 'Бакалавриат')]]} cur={f.level} onPick={k => set({ level: k as UniFilter['level'] })} />
      <div className="chips wrap" role="group" aria-label={tt('Сүзгі', 'Фильтр')}>
        <Chip pressed={f.fullGrant} onClick={() => set({ fullGrant: !f.fullGrant })}>{tt('Толық грант', 'Полный грант')}</Chip>
        <Chip pressed={f.sort === 'deadline'} onClick={() => set({ sort: 'deadline' })}>{tt('Мерзімі жақын', 'Ближе дедлайн')}</Chip>
        <Chip pressed={f.sort === 'acceptance'} onClick={() => set({ sort: 'acceptance' })}>{tt('Түсу оңай', 'Легче поступить')}</Chip>
      </div>
      <p className="tiny muted" role="status">{tt(`Табылды: ${list.length}`, `Найдено: ${list.length}`)}</p>
      <p className="note">{tt('Иесінің кестелерінен: ақы мен мерзімдер өткен жылдардың дерегі, шамамен. Ресми сайттан тексер.', 'Из таблиц владельца: стоимость и сроки — данные прошлых лет, примерно. Проверьте на официальном сайте.')}</p>
      {list.length ? (
        <div className="list" id="uniList">
          {list.slice(0, n).map(u => {
            const next = uniNextDeadline(u, day);
            return (
              <button key={u.id} className="card jr-card jr-uni" type="button" onClick={() => openSheet(<UniversitySheet u={u} a={a} db={db} />)}>
                <div className="badges">
                  <span className="badge b-line">{COUNTRIES[u.country] ? L(COUNTRIES[u.country]) : u.country}</span>
                  {u.fullGrant ? <span className="badge b-sky">{tt('Толық грант', 'Полный грант')}</span> : null}
                  {a ? <VerdictBadge v={assessUniversity(u, a)} /> : null}
                </div>
                <h3>{u.name}</h3>
                <span className="row-sub">{[
                  u.tuitionUsd != null ? (u.tuitionUsd === 0 ? tt('Оқу тегін', 'Обучение бесплатно') : tt(`${fee(u.tuitionUsd, u.country)} / жыл, шамамен`, `${fee(u.tuitionUsd, u.country)} / год, примерно`)) : '',
                  u.acceptance != null ? tt(`қабылдау ${Math.round(u.acceptance * 100)}%`, `принимают ${Math.round(u.acceptance * 100)}%`) : '',
                ].filter(Boolean).join(' · ')}</span>
                {next ? <span className="tiny muted"><Icon n="clock" s={13} /> {tt('Келесі мерзім', 'Ближайший срок')}: {I.fDate(parseYmd(next.date))} ({tt('өткен жылдардың дерегі', 'по прошлым годам')})</span> : null}
              </button>
            );
          })}
        </div>
      ) : <Empty icon="search">{tt('Бұл сүзгіде ештеңе жоқ.', 'В этом фильтре ничего нет.')}</Empty>}
      {list.length > n ? <button className="btn ghost block" type="button" onClick={() => setN(n + UNI_PAGE)}>{tt('Тағы көрсету', 'Показать ещё')}</button> : null}
    </div>
  );
}

/* ---------- chance ---------- */

function Chance({ form, setForm, db }: { form: Form; setForm: (f: Form) => void; db: UniDb | null }) {
  const { tt, L } = useApp();
  const a = applicantOf(form);
  const fields = useMemo(() => scholarshipFields(SCHOLARSHIPS), []);
  const field = (id: keyof Form, label: string, ph: string) => (
    <div className="field"><label htmlFor={'c-' + id}>{label}</label>
      <input className="input num" id={'c-' + id} type="text" inputMode="decimal" value={form[id]} placeholder={ph} onChange={e => setForm({ ...form, [id]: e.target.value })} /></div>
  );
  const verdicts = SCHOLARSHIPS.filter(s => s.level.includes('master')).map(s => ({ s, v: assessScholarship(s, a) }));
  const count = (st: Verdict['status']) => verdicts.filter(x => x.v.status === st).length;
  const langUnis = (db?.UNIVERSITIES ?? []).filter(u => u.levels.includes('master') && (u.ielts != null || u.toefl != null));
  const uniFit = langUnis.filter(u => assessUniversity(u, a).status === 'fit').length;
  const gpaBad = form.gpa.trim() !== '' && a.gpa == null;
  return (
    <div id="mChance">
      <p className="note jr-estimate"><Icon n="shield" s={15} /> {tt('Бұл — шамамен бағалау, ресми шешім емес. Талаптар жыл сайын өзгеруі мүмкін: өтінім алдында ресми сайттан тексер.',
        'Это примерная оценка, а не решение комиссии. Требования меняются каждый год: перед заявкой проверьте на официальном сайте.')}</p>
      <div className="card">
        <div className="field">
          <span className="lbl">{tt('GPA шкаласы', 'Шкала GPA')}</span>
          <Seg items={[['4', '4.0'], ['100', tt('100 балл', '100 баллов')]]} cur={form.scale} onPick={k => setForm({ ...form, scale: k as GpaScale })} />
        </div>
        <div className="grid-2">
          {field('gpa', 'GPA', form.scale === '4' ? tt('мысалы, 3.2', 'например, 3.2') : tt('мысалы, 85', 'например, 85'))}
          {field('ielts', 'IELTS', tt('мысалы, 6.5', 'например, 6.5'))}
          {field('toefl', 'TOEFL iBT', tt('мысалы, 90', 'например, 90'))}
          {field('age', tt('Жасың', 'Возраст'), tt('мысалы, 22', 'например, 22'))}
          {field('work', tt('Жұмыс өтілі, жыл', 'Стаж, лет'), tt('мысалы, 1', 'например, 1'))}
          <div className="field"><label htmlFor="c-field">{tt('Бағыт', 'Направление')}</label>
            <select className="input" id="c-field" value={form.field} onChange={e => setForm({ ...form, field: e.target.value })}>
              <option value="">{tt('Көрсетілмеген', 'Не указано')}</option>{fields.map(x => <option key={x} value={x}>{FIELD_LABEL[x] ? L(FIELD_LABEL[x]) : x}</option>)}
            </select></div>
        </div>
        {gpaBad ? <p className="tiny urgent" role="alert">{form.scale === '4' ? tt('GPA 0 мен 4 аралығында болады', 'GPA от 0 до 4') : tt('Балл 0 мен 100 аралығында болады', 'Балл от 0 до 100')}</p> : null}
        {form.scale === '100' && a.gpa != null ? <p className="tiny muted num" id="cGpa4">{tt(`4.0 шкаласында: ${a.gpa.toFixed(2)}`, `По шкале 4.0: ${a.gpa.toFixed(2)}`)}</p> : null}
      </div>
      <p className="small num" role="status" id="cSummary">{tt(`Сәйкессің: ${count('fit')} · Жетпейді: ${count('short')} · Белгісіз: ${count('unknown')}`, `Подходишь: ${count('fit')} · Не хватает: ${count('short')} · Неизвестно: ${count('unknown')}`)}</p>
      <div className="group" id="cList">
        {verdicts.map(({ s, v }) => (
          <div key={s.id} className="row jr-verdict">
            <span className="row-main"><span className="row-title">{s.name}</span><span className="row-sub">{L(s.country)}</span><VerdictBadge v={v} /></span>
          </div>
        ))}
      </div>
      {langUnis.length ? <p className="tiny muted num">{tt(`Тіл талабы бойынша университеттер: ${uniFit} / ${langUnis.length} сәйкес. Белгілері «Университеттер» бөлімінде.`,
        `Университеты по языку: подходят ${uniFit} из ${langUnis.length}. Отметки — во вкладке «Университеты».`)}</p> : null}
    </div>
  );
}

/* ---------- deadlines ---------- */

function Deadlines({ db }: { db: UniDb | null }) {
  const { tt, I } = useApp();
  const strip = useMemo(() => monthStrip(SCHOLARSHIPS.filter(s => s.level.includes('master'))), []);
  const cur = new Date().getMonth() + 1;
  const [m, setM] = useState(cur);
  const sel = strip[m - 1];
  // master's only: this is the master's page
  const up = upcomingDeadlines(SCHOLARSHIPS.filter(s => s.level.includes('master')), (db?.UNIVERSITIES ?? []).filter(u => u.levels.includes('master')), today(), 60);
  return (
    <div id="mDeadlines">
      <div className="jr-months" role="group" aria-label={tt('Айлар', 'Месяцы')}>
        {strip.map(x => (
          <button key={x.month} type="button" className={`jr-month${x.month === cur ? ' jr-now' : ''}`} aria-pressed={x.month === m} onClick={() => setM(x.month)}>
            <span>{I.monS[x.month - 1]}</span>
            <b className="num">{x.closing.length || ''}</b>
          </button>
        ))}
      </div>
      <section className="section" id="mMonth">
        <h3>{monthName(m, tt)}</h3>
        {sel.closing.length || sel.open.length ? (
          <div className="group">
            {sel.closing.map(s => <Row key={'c' + s.id} icon="clock" tone="bad" title={s.name} sub={tt('Мерзімі осы айда', 'Дедлайн в этом месяце')} href={s.url} />)}
            {sel.open.map(s => {
              const close = nextClosingMonth(s.deadline.months, m);
              return <Row key={'o' + s.id} icon="edit" title={s.name} href={s.url}
                sub={close ? tt(`Өтінім қабылданып жатыр, мерзімі: ${monthName(close, tt)}`, `Идёт приём заявок, срок: ${monthName(close, tt)}`) : tt('Өтінім жыл бойы қабылданады', 'Заявки принимаются круглый год')} />;
            })}
          </div>
        ) : <p className="note">{tt('Бұл айда стипендия мерзімі жоқ.', 'В этом месяце дедлайнов стипендий нет.')}</p>}
      </section>
      <section className="section" id="mUpcoming">
        <SectionHead title={tt('Алдағы 60 күн', 'Ближайшие 60 дней')} />
        {up.length ? (
          <div className="group">
            {up.map(x => {
              const name = x.kind === 'scholarship' ? x.s.name : x.u.name;
              const when = x.approx ? tt(`${monthName(+x.date.slice(5, 7), tt)} айының соңына дейін`, `до конца месяца: ${monthName(+x.date.slice(5, 7), tt)}`) : I.fDate(parseYmd(x.date));
              const kind = x.kind === 'scholarship' ? tt('Стипендия', 'Стипендия') : x.which === 'early' ? tt('Университет, ерте кезең', 'Университет, ранний этап') : tt('Университет', 'Университет');
              const href = x.kind === 'scholarship' ? x.s.url : x.u.links.apply || x.u.links.site;
              return <Row key={x.kind + (x.kind === 'scholarship' ? x.s.id : x.u.id + x.which)} icon="clock" tone={x.days <= 14 ? 'bad' : ''} title={name} sub={`${kind} · ${when}`} href={href} chev={!!href} />;
            })}
          </div>
        ) : <p className="note">{tt('Алдағы 60 күнде мерзім жоқ.', 'В ближайшие 60 дней сроков нет.')}</p>}
        <p className="note">{tt('Өткен жылдардың дерегі, ресми сайттан тексер.', 'Данные прошлых лет, проверьте на официальном сайте.')}</p>
      </section>
    </div>
  );
}

/** /masters */
export function Masters() {
  const { S, tt } = useApp();
  const [tab, setTab] = useState('sch');
  // the chance form is shared by the tabs: once filled, the scholarship and university cards show their mark too
  const [form, setForm] = useState<Form>(() => ({ gpa: S.profile.gpa == null ? '' : String(S.profile.gpa), scale: '4', ielts: '', toefl: '', age: '', work: '', field: '' }));
  const a = applicantOf(form);
  const shown = filled(a) ? a : null;
  const db = useUniDb();
  return (
    <div className="masters" id="masters">
      <p className="small">{tt('Шетелдік магистратураға стипендиялар мен университеттер: талаптар, мерзімдер, ресми сілтемелер.', 'Стипендии и университеты для магистратуры за рубежом: требования, сроки, официальные ссылки.')}</p>
      <Seg items={[['sch', tt('Стипендиялар', 'Стипендии')], ['uni', tt('Университеттер', 'Университеты')], ['chance', tt('Шансым', 'Шансы')], ['dates', tt('Мерзімдер', 'Сроки')]]} cur={tab} onPick={setTab} className="seg-grid" />
      {tab === 'chance' ? null : (
        <button className="link-btn jr-chance-link" type="button" onClick={() => setTab('chance')}>{shown ? tt('Деректерімді өзгерту', 'Изменить мои данные') : tt('Шансымды бағала', 'Оценить мои шансы')}</button>
      )}
      {tab === 'sch' ? <Scholarships a={shown} db={db} /> : tab === 'uni' ? <Universities a={shown} db={db} /> : tab === 'chance' ? <Chance form={form} setForm={setForm} db={db} /> : <Deadlines db={db} />}
    </div>
  );
}

/* ---------- graduate internships ---------- */

function GradCard({ g }: { g: GradInternship }) {
  const { tt, L } = useApp();
  const months = g.duration.min != null && g.duration.min !== g.duration.max ? `${g.duration.min}–${g.duration.max}` : `${g.duration.max}`;
  return (
    <article className="card jr-card" data-id={g.id}>
      <div className="badges">
        <span className="badge b-line">{L(g.country)}</span>
        <span className="badge b-sky num">{tt(`${months} ай`, `${months} мес.`)}</span>
      </div>
      <h3>{g.name}</h3>
      <dl className="kv kv-plain">
        <div className="kv-row"><dt>{tt('Кімге', 'Кому')}</dt><dd>{L(g.who)}</dd></div>
        <div className="kv-row"><dt>{tt('Қашан', 'Когда')}</dt><dd>{L(g.when)}</dd></div>
        {g.paid ? <div className="kv-row"><dt>{tt('Төлем', 'Оплата')}</dt><dd>{L(g.paid)}</dd></div> : null}
        {g.cost ? <div className="kv-row"><dt>{tt('Шығын', 'Расходы')}</dt><dd>{L(g.cost)}</dd></div> : null}
      </dl>
      {g.steps.length ? (
        <details className="jr-steps">
          <summary className="link-btn">{tt(`Қадамдар (${g.steps.length})`, `Шаги (${g.steps.length})`)}</summary>
          <ol>{g.steps.map((s, i) => <li key={i}>{L(s)}</li>)}</ol>
        </details>
      ) : null}
      <div className="btn-row">
        <PrepButton k={giKey(g.id)} />
        <Ext href={g.url}>{tt('Ресми сайт', 'Официальный сайт')}</Ext>
      </div>
    </article>
  );
}

/** /grad-internships */
export function GradInternships() {
  const { tt } = useApp();
  return (
    <div id="gradIntern">
      <p className="small">{tt('Бакалаврды бітірген соң шетелде тағылымдамадан өтуге болатын бағдарламалар: кімге, қанша уақыт, қашан, қанша тұрады.',
        'Программы, где после бакалавриата можно пройти стажировку за рубежом: кому, на сколько, когда и сколько стоит.')}</p>
      {GRAD_INTERNSHIPS.length ? <div className="list">{GRAD_INTERNSHIPS.map(g => <GradCard key={g.id} g={g} />)}</div>
        : <Empty icon="globe">{tt('Әзірге бағдарлама жоқ.', 'Пока нет программ.')}</Empty>}
      <p className="note">{tt('Шарттар жыл сайын өзгереді — өтінім алдында ресми сайттан тексер.', 'Условия меняются каждый год — перед заявкой проверьте на официальном сайте.')}</p>
    </div>
  );
}
