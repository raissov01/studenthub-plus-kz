'use client';
/* The Platonus gradebook («Бағалар» when Platonus is connected, and «Журнал» of the Platonus tab): per subject the 15
   weekly marks, ТК/РК/Р, admission rating, exam and the final result (docs/PLATONUS.md, lib/gradebook.ts).
   A phone gets one card per subject (a two-row week strip, chips, tap → detail sheet); a laptop gets a full table with a
   sticky subject column that scrolls sideways inside its card. Data is Platonus' own, read-only. */
import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react';
import { useApp, type App } from '@/components/app';
import { almatyWall, hhmm } from '@/components/views/common';
import {
  absences, averageRating, band, currentResult, FIRST_HALF, mark, nextBoundary, teacherLine, termParts, totalAbsences, weekStrip, WEEKS,
  type Cell, type Result,
} from '@/lib/gradebook';
import { termChoices, type CalendarEvent, type Gradebook, type GradeGroup, type GradeSubject } from '@/lib/platonus-view';
import { getGradebookTerm } from '@/lib/platonus-data';
import { SubjectName, SubjectNamesProvider, SubjectRename, useSubjectNames, useSubjectTitle } from '@/components/views/subject-name';
import { ApiError } from '@/lib/account';
import { admission, fmtScore, GRADING, needTable, nextReachable } from '@/lib/scores';

type TT = App['tt'];
const WIDE = '(min-width: 900px)';
const subscribe = (cb: () => void) => { const mq = window.matchMedia(WIDE); mq.addEventListener('change', cb); return () => mq.removeEventListener('change', cb); };
/** the table needs room: ≥900px (a phone and a narrow tablet get the cards) */
const useWide = () => useSyncExternalStore(subscribe, () => window.matchMedia(WIDE).matches, () => false);

const pad = (n: number) => String(n).padStart(2, '0');
const todayAlmaty = () => { const d = almatyWall(new Date().toISOString()); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };
const dm = (ymd: string) => `${ymd.slice(8, 10)}.${ymd.slice(5, 7)}`;
const show = (raw: string) => raw.trim() || '—';
const shown = (v: number) => String(Math.round(v * 10) / 10);

/** one weekly cell: a score tinted by its band, «н.п.» a dot, «н» a red-outlined cell, a future week empty */
function WeekCell({ c, tt }: { c: Cell; tt: TT }) {
  const label = c.kind === 'num' ? tt(`${c.week}-апта: ${c.raw}`, `${c.week}-я неделя: ${c.raw}`)
    : c.kind === 'np' ? tt(`${c.week}-апта: сабақ болмады (н.п.)`, `${c.week}-я неделя: занятия не было (н.п.)`)
      : c.kind === 'abs' ? tt(`${c.week}-апта: қатыспады (н)`, `${c.week}-я неделя: отсутствие (н)`)
        : c.kind === 'text' ? `${c.week}: ${c.raw}` : tt(`${c.week}-апта: әлі жоқ`, `${c.week}-я неделя: ещё нет`);
  const cls = c.kind === 'num' ? `gb-c gb-b-${band(c.value!)}` : `gb-c gb-${c.kind}`;
  return <li className={cls} aria-label={label} data-week={c.week} data-kind={c.kind}>{c.kind === 'num' ? Math.round(c.value!) : c.kind === 'abs' ? 'н' : c.kind === 'text' ? c.raw.slice(0, 3) : ''}</li>;
}
/** РК cell inside the strip: the boundary control's score, outlined */
function RkCell({ label, raw, tt }: { label: 'РК1' | 'РК2'; raw: string; tt: TT }) {
  const v = mark(raw);
  return <li className={`gb-c gb-rk${v != null ? ` gb-b-${band(v)}` : ''}`} aria-label={`${label}: ${show(raw)}`} data-rk={label} title={tt(label, label)}>{v != null ? Math.round(v) : raw.trim().slice(0, 3)}</li>;
}

/** the two-row strip: 1–7 and РК1, 8–15 and РК2 */
function Strip({ groups, rk1, rk2 }: { groups: Pick<GradeGroup, 'weeks'>[]; rk1: string; rk2: string }) {
  const { tt } = useApp();
  const cells = weekStrip(groups);
  return (
    <div className="gb-strip">
      <p className="gb-strip-h tiny muted">{tt('1–7 апта · РК1', 'Недели 1–7 · РК1')}</p>
      <ol className="gb-row" aria-label={tt('1–7 апта мен РК1', 'Недели 1–7 и РК1')}>
        {cells.slice(0, FIRST_HALF).map(c => <WeekCell key={c.week} c={c} tt={tt} />)}
        <RkCell label="РК1" raw={rk1} tt={tt} />
      </ol>
      <p className="gb-strip-h tiny muted">{tt('8–15 апта · РК2', 'Недели 8–15 · РК2')}</p>
      <ol className="gb-row gb-row2" aria-label={tt('8–15 апта мен РК2', 'Недели 8–15 и РК2')}>
        {cells.slice(FIRST_HALF).map(c => <WeekCell key={c.week} c={c} tt={tt} />)}
        <RkCell label="РК2" raw={rk2} tt={tt} />
      </ol>
    </div>
  );
}

function ResultBadge({ r, tt }: { r: Result; tt: TT }) {
  if (r.kind === 'none') return <span className="gb-res gb-res-none" aria-label={tt('Нәтиже әлі жоқ', 'Результата пока нет')}>—</span>;
  const v = r.kind === 'final' ? r.percent : r.value;
  return (
    <span className={`gb-res gb-b-${band(v)}`} data-result={r.kind} aria-label={r.kind === 'final' ? tt(`Қорытынды ${shown(v)} %, ${r.letter}`, `Итог ${shown(v)} %, ${r.letter}`) : tt(`${r.label} рейтингі ${shown(v)}`, `Рейтинг ${r.label} ${shown(v)}`)}>
      <b className="num">{shown(v)}</b>
      <span className="gb-res-sub">{r.kind === 'final' ? r.letter || '%' : r.label}</span>
    </span>
  );
}

/** the labelled marks of a subject; only those Platonus has filled */
function chipsOf(s: GradeSubject, tt: TT, all = false): { k: string; label: string; v: string; bad?: boolean }[] {
  const rows: [string, string, string][] = [
    ['tk1', 'ТК1', s.tk1], ['rk1', 'РК1', s.rk1], ['r1', 'Р1', s.r1], ['tk2', 'ТК2', s.tk2], ['rk2', 'РК2', s.rk2], ['r2', 'Р2', s.r2],
    ['adm', tt('Рұқсат', 'Допуск'), s.admission], ['exam', tt('Емтихан', 'Экзамен'), s.finalControl],
    ['fin', tt('Қорытынды', 'Итог'), [s.finalPercent && s.finalPercent !== '0' ? s.finalPercent : '', s.finalLetter && s.finalPercent !== '0' ? s.finalLetter : ''].filter(Boolean).join(' · ')],
  ];
  if (all) rows.push(['cw', tt('Курстық жұмыс', 'Курсовая'), s.coursework], ['pr', tt('Практика', 'Практика'), s.practice], ['rs', tt('Зерттеу жұмысы', 'Исследоват. работа'), s.research]);
  return rows.filter(([, , v]) => v.trim()).map(([k, label, v]) => ({ k, label, v: v.trim(), bad: k === 'exam' && mark(v) == null }));
}
function Chips({ s, all }: { s: GradeSubject; all?: boolean }) {
  const { tt } = useApp();
  const rows = chipsOf(s, tt, all);
  if (!rows.length) return <p className="tiny muted">{tt('Баға әлі қойылмаған', 'Оценок пока нет')}</p>;
  return <ul className="gb-chips">{rows.map(c => <li key={c.k} className={`gb-chip${c.bad ? ' gb-chip-bad' : ''}`} data-chip={c.k}><b>{c.label}</b> <span className="num">{c.v}</span></li>)}</ul>;
}

/* ---------- phone: a card per subject ---------- */
function SubjectCard({ s, open }: { s: GradeSubject; open: () => void }) {
  const { tt } = useApp();
  const title = useSubjectTitle()(s.name).title;
  const t = teacherLine(s);
  const abs = absences(s.groups);
  return (
    <article className="gb-card" data-subject={s.name} onClick={open}>
      <button className="gb-head" type="button" onClick={e => { e.stopPropagation(); open(); }} aria-label={tt(`${title}: толық мәлімет`, `${title}: подробности`)}>
        <span className="gb-main">
          <SubjectName className="gb-name" raw={s.name} />
          {t.teacher || t.code ? <span className="gb-sub tiny muted">{[t.teacher, t.code].filter(Boolean).join(' · ')}</span> : null}
        </span>
        <ResultBadge r={currentResult(s)} tt={tt} />
      </button>
      <Strip groups={s.groups} rk1={s.rk1} rk2={s.rk2} />
      <Chips s={s} />
      {abs ? <p className="tiny muted gb-abs-note">{tt(`Қалу: ${abs}`, `Пропусков: ${abs}`)}</p> : null}
    </article>
  );
}

/* ---------- laptop: the full table ---------- */
function Table({ subjects, open }: { subjects: GradeSubject[]; open: (s: GradeSubject) => void }) {
  const { tt } = useApp();
  const wk = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => from + i);
  const first = wk(1, FIRST_HALF), second = wk(FIRST_HALF + 1, WEEKS);
  const mk = (raw: string, emph = false) => {
    const v = mark(raw);
    return <td className={`num gb-t-mark${emph ? ' gb-t-emph' : ''}`}>{v != null ? <span className={`gb-pill gb-b-${band(v)}`}>{shown(v)}</span> : raw.trim() || ''}</td>;
  };
  return (
    <div className="gb-scroll" tabIndex={0} role="region" aria-label={tt('Бағалар кестесі', 'Таблица оценок')}>
      <table className="gb-table" id="gbTable">
        <caption className="sr-only">{tt('Platonus журналы: апталық бағалар, ТК, РК, рейтинг және қорытынды', 'Журнал Platonus: оценки по неделям, ТК, РК, рейтинги и итог')}</caption>
        <thead>
          <tr>
            <th scope="col" rowSpan={2} className="gb-sticky">{tt('Пән', 'Предмет')}</th>
            <th scope="colgroup" colSpan={FIRST_HALF + 1} className="gb-grp">{tt('ТК1 · 1–7 апта', 'ТК1 · недели 1–7')}</th>
            <th scope="col" rowSpan={2} className="gb-emph-h">РК1</th>
            <th scope="col" rowSpan={2} className="gb-emph-h">Р1</th>
            <th scope="colgroup" colSpan={WEEKS - FIRST_HALF + 1} className="gb-grp">{tt('ТК2 · 8–15 апта', 'ТК2 · недели 8–15')}</th>
            <th scope="col" rowSpan={2} className="gb-emph-h">РК2</th>
            <th scope="col" rowSpan={2} className="gb-emph-h">Р2</th>
            <th scope="col" rowSpan={2}>{tt('Рұқсат', 'Допуск')}</th>
            <th scope="col" rowSpan={2}>{tt('Емтихан', 'Экзамен')}</th>
            <th scope="col" rowSpan={2} className="gb-emph-h">{tt('Қорытынды', 'Итог')} %</th>
            <th scope="col" rowSpan={2}>{tt('Әріп', 'Буква')}</th>
          </tr>
          <tr>
            {first.map(w => <th key={w} scope="col" className="gb-wk">{w}</th>)}<th scope="col" className="gb-wk">ТК1</th>
            {second.map(w => <th key={w} scope="col" className="gb-wk">{w}</th>)}<th scope="col" className="gb-wk">ТК2</th>
          </tr>
        </thead>
        <tbody>
          {subjects.map(s => {
            const cells = weekStrip(s.groups);
            const t = teacherLine(s);
            const wc = (c: Cell) => <td key={c.week} className={`gb-t-c gb-t-${c.kind}${c.kind === 'num' ? ` gb-b-${band(c.value!)}` : ''}`} aria-label={tt(`${c.week}-апта: ${c.raw || '—'}`, `${c.week}-я неделя: ${c.raw || '—'}`)} data-week={c.week}>{c.kind === 'num' ? Math.round(c.value!) : c.kind === 'np' ? '·' : c.kind === 'abs' ? 'н' : c.kind === 'text' ? c.raw.slice(0, 3) : ''}</td>;
            return (
              <tr key={s.name} data-subject={s.name}>
                <th scope="row" className="gb-sticky">
                  <button type="button" className="gb-name-btn" onClick={() => open(s)}>
                    <SubjectName className="gb-name" raw={s.name} />
                    {t.teacher || t.code ? <span className="tiny muted gb-sub">{[t.teacher, t.code].filter(Boolean).join(' · ')}</span> : null}
                  </button>
                </th>
                {cells.slice(0, FIRST_HALF).map(wc)}{mk(s.tk1)}
                {mk(s.rk1, true)}{mk(s.r1, true)}
                {cells.slice(FIRST_HALF).map(wc)}{mk(s.tk2)}
                {mk(s.rk2, true)}{mk(s.r2, true)}
                {mk(s.admission)}
                <td className={`num${mark(s.finalControl) == null && s.finalControl.trim() ? ' gb-t-bad' : ''}`}>{s.finalControl.trim()}</td>
                {mk(s.finalPercent, true)}
                <td className="num">{s.finalLetter.trim()}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/* ---------- the detail sheet ---------- */
function DetailSheet({ s }: { s: GradeSubject }) {
  const { tt } = useApp();
  const r = currentResult(s);
  const abs = absences(s.groups);
  // «what do I need on the exam»: the same maths as the device sheet (lib/scores.ts), fed by Platonus' РК1 and РК2
  const e = { rk1: mark(s.rk1), rk2: mark(s.rk2) };
  const adm = e.rk1 != null && e.rk2 != null ? admission(e) : null;
  const examIn = mark(s.finalControl) != null;
  const need = adm != null && adm >= GRADING.minAdmission && !examIn ? needTable(e) : null;
  const reach = need ? nextReachable(e) : null;
  return (
    <>
      <h2><SubjectName raw={s.name} full /></h2>
      <SubjectRename raw={s.name} />
      <div className="gb-det-top">
        <ResultBadge r={r} tt={tt} />
        <div className="tiny muted gb-det-who">{s.groups.length ? s.groups.map((g, i) => <span key={i}>{[g.teacher, g.code].filter(Boolean).join(' · ')}</span>) : null}</div>
      </div>
      <Chips s={s} all />
      <p className="small" id="gbAbsCount">{tt(`Қалулар (н): ${abs}`, `Пропуски (н): ${abs}`)}</p>
      {s.groups.map((g, i) => (
        <section key={i} className="gb-det-group" aria-label={[g.code, g.teacher].filter(Boolean).join(' · ') || undefined}>
          <p className="tiny muted">{[g.code, g.teacher].filter(Boolean).join(' · ')}{g.tk1 ? ` · ТК1 ${g.tk1}` : ''}{g.tk2 && mark(g.tk2) ? ` · ТК2 ${g.tk2}` : ''}</p>
          <Strip groups={[g]} rk1={s.rk1} rk2={s.rk2} />
        </section>
      ))}
      {need ? (
        <section aria-labelledby="gbNeedH">
          <h3 id="gbNeedH">{tt('Емтиханнан қанша керек', 'Сколько нужно на экзамене')}</h3>
          <div className="group table-wrap"><table id="gbNeedTable"><thead><tr><th scope="col">{tt('Баға', 'Оценка')}</th><th scope="col" className="r">{tt('Емтихан', 'Экзамен')}</th></tr></thead>
            <tbody>{need.map(row => (
              <tr key={row.letter}><th scope="row">{row.letter}</th><td className="r num">{row.need == null ? tt('жетпейді', 'недостижимо') : tt(`кемінде ${fmtScore(row.need)}`, `не меньше ${fmtScore(row.need)}`)}</td></tr>
            ))}</tbody></table></div>
          {reach ? <p className="small">{tt(`Ең жақын қолжетімді баға — ${reach.letter}: емтиханнан кемінде ${fmtScore(reach.need)} балл.`, `Ближайшая достижимая оценка — ${reach.letter}: на экзамене нужно не меньше ${fmtScore(reach.need)}.`)}</p> : null}
          <p className="tiny muted">{tt('Есеп — өз бағалауыңыз, ресми формула емес.', 'Расчёт приблизительный, не официальная формула.')}</p>
        </section>
      ) : adm != null && adm < GRADING.minAdmission && !examIn ? (
        <p className="small" role="status">{tt(`Рұқсат рейтингі ${fmtScore(adm)}: емтиханға жіберілу үшін кемінде ${GRADING.minAdmission} керек.`, `Рейтинг допуска ${fmtScore(adm)}: для допуска к экзамену нужно не меньше ${GRADING.minAdmission}.`)}</p>
      ) : null}
    </>
  );
}

function Tile({ id, label, value, sub }: { id: string; label: string; value: ReactNode; sub?: string }) {
  return (
    <div className="gb-tile" data-tile={id}>
      <span className="eyebrow">{label}</span>
      <b className="gb-tile-n num">{value}</b>
      {sub ? <span className="tiny muted">{sub}</span> : null}
    </div>
  );
}

function Legend() {
  const { tt } = useApp();
  return (
    <ul className="gb-legend tiny" id="gbLegend" aria-label={tt('Түс белгілері', 'Обозначения цветов')}>
      <li><span className="gb-c gb-b-a" aria-hidden="true">90</span>≥ 90</li>
      <li><span className="gb-c gb-b-b" aria-hidden="true">80</span>75–89</li>
      <li><span className="gb-c gb-b-c" aria-hidden="true">60</span>50–74</li>
      <li><span className="gb-c gb-b-d" aria-hidden="true">40</span>&lt; 50</li>
      <li><span className="gb-c gb-np" aria-hidden="true" />{tt('н.п. — сабақ болмады', 'н.п. — занятия не было')}</li>
      <li><span className="gb-c gb-abs" aria-hidden="true">н</span>{tt('н — қатыспады', 'н — отсутствие')}</li>
      <li><span className="gb-c gb-empty" aria-hidden="true" />{tt('әлі жоқ', 'ещё нет')}</li>
    </ul>
  );
}

/** the whole gradebook: term, summary, legend and the cards or the table */
export function GradebookView({ book, events, header }: { book: Gradebook; events?: CalendarEvent[]; header?: ReactNode }) {
  const { tt, openSheet } = useApp();
  const wide = useWide();
  const subjects = book.subjects;
  const term = termParts(book);
  const avg = averageRating(subjects);
  const abs = totalAbsences(subjects);
  const rk = nextBoundary(events, todayAlmaty());
  const names = useSubjectNames(); // a sheet is rendered outside the screen's provider: hand the names over
  const open = (s: GradeSubject) => openSheet(<SubjectNamesProvider names={names}><DetailSheet s={s} /></SubjectNamesProvider>);
  return (
    <div className="gb" id="gradebook">
      {header ?? (
        <p className="gb-term" id="gbTerm">
          <span className="badge b-sky">{term.years}</span>{' '}
          <span className="small">{term.additional ? tt(`Қосымша кезең ${term.term}`, `Дополнительный период ${term.term}`) : tt(`${term.term}-семестр`, `${term.term}-й семестр`)}</span>
        </p>
      )}
      <div className="gb-tiles">
        <Tile id="avg" label={tt('Орташа рейтинг', 'Средний рейтинг')} value={avg == null ? '—' : shown(avg)} />
        <Tile id="count" label={tt('Пәндер', 'Предметы')} value={subjects.length} />
        <Tile id="abs" label={tt('Қалулар (н)', 'Пропуски (н)')} value={abs} />
        {rk ? <Tile id="rk" label={tt('Келесі РК', 'Следующий РК')} value={rk.number ? `РК${rk.number}` : 'РК'} sub={rk.start === rk.end ? dm(rk.start) : `${dm(rk.start)}–${dm(rk.end)}`} /> : null}
      </div>
      <Legend />
      {subjects.length === 0 ? <p className="small muted" id="gbEmpty">{tt('Platonus журналында бұл семестрге баға әлі жоқ', 'В журнале Platonus за этот семестр оценок пока нет')}</p>
        : wide ? <Table subjects={subjects} open={open} />
          : <div className="gb-cards">{subjects.map(s => <SubjectCard key={s.name} s={s} open={() => open(s)} />)}</div>}
    </div>
  );
}

const termName = (tt: TT, n: number) => (n < 0 ? tt(`Қосымша кезең ${-n}`, `Дополнительный период ${-n}`) : tt(`${n}-семестр`, `${n}-й семестр`));

/** the gradebook with Platonus' year / term picker («Платонустағыдай»): another term is read through
    GET /api/me/platonus/gradebook (live at most every 20 s, else the stored copy); the current term is `book` */
export function GradebookTerms({ book, events }: { book: Gradebook; events?: CalendarEvent[] }) {
  const { tt, go, S } = useApp();
  const ch = termChoices(book);
  const [sel, setSel] = useState({ year: book.year, term: book.term });
  // the gradebook of a picked other term; the current term always shows `book` (it follows the daily sync)
  const [other, setOther] = useState<Gradebook | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ text: string; expired: boolean } | null>(null);
  const [cachedAt, setCachedAt] = useState('');
  const ac = useRef<AbortController | null>(null);
  const pick = (year: number, term: number) => {
    setSel({ year, term }); setErr(null); setCachedAt('');
    ac.current?.abort();
    if (year === book.year && term === book.term) { setOther(null); setBusy(false); return; }
    const c = new AbortController(); ac.current = c;
    setBusy(true);
    getGradebookTerm(year, term, S.lang, c.signal).then(r => {
      if (c.signal.aborted) return;
      setOther(r.data); setBusy(false);
      if (r.cached) { const d = almatyWall(r.fetchedAt); setCachedAt(`${String(d.getDate()).padStart(2, '0')}.${String(d.getMonth() + 1).padStart(2, '0')} ${hhmm(r.fetchedAt)}`); }
      if (r.expired) setErr({ text: tt('Platonus сессиясы аяқталды — сақталған көшірме көрсетілді.', 'Сессия Platonus истекла — показана сохранённая копия.'), expired: true });
    }, e => {
      if (c.signal.aborted) return;
      setBusy(false);
      const expired = e instanceof ApiError && e.code === 'platonus_expired';
      setErr({ text: e instanceof Error ? e.message : tt('Болмады', 'Не получилось'), expired });
    });
  };
  useEffect(() => () => ac.current?.abort(), []);
  const current = sel.year === book.year && sel.term === book.term;
  const toTranscript = () => {
    const el = document.getElementById('pltTranscript');
    if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' }); else go('grades?t=platonus');
  };
  const header = (
    <div className="gb-term gb-picker" id="gbTerm">
      {ch.years.length > 1 || ch.terms.length > 1 ? (
        <>
          <label className="sr-only" htmlFor="gbYear">{tt('Оқу жылы', 'Учебный год')}</label>
          <select className="input gb-sel" id="gbYear" value={sel.year} disabled={busy} onChange={e => pick(Number(e.target.value), sel.term)}>
            {ch.years.map(y => <option key={y} value={y}>{`${y}–${y + 1}`}</option>)}
          </select>
          <label className="sr-only" htmlFor="gbTermSel">{tt('Семестр', 'Семестр')}</label>
          <select className="input gb-sel" id="gbTermSel" value={sel.term} disabled={busy} onChange={e => pick(sel.year, Number(e.target.value))}>
            {ch.terms.map(n => <option key={n} value={n}>{termName(tt, n)}</option>)}
          </select>
        </>
      ) : (
        <><span className="badge b-sky">{`${book.year}–${book.year + 1}`}</span> <span className="small">{termName(tt, book.term)}</span></>
      )}
      <button className="link-btn small" type="button" id="gbTranscript" onClick={toTranscript}>{tt('Транскрипт: бұрынғы курстардың қорытынды бағалары', 'Транскрипт: итоговые оценки прошлых курсов')}</button>
    </div>
  );
  return (
    <div aria-busy={busy || undefined}>
      {busy ? <>{header}<p className="small muted" id="gbLoading" role="status">{tt('Platonus-тан жүктеліп жатыр…', 'Загружаем из Platonus…')}</p></> : (
        <>
          <GradebookView book={current ? book : other ?? book} events={current ? events : undefined} header={header} />
          {cachedAt ? <p className="tiny muted" id="gbCached">{tt(`Сақталған көшірме: ${cachedAt}`, `Сохранённая копия: ${cachedAt}`)}</p> : null}
        </>
      )}
      {err ? (
        <p className="small urgent" role="alert" id="gbErr">{err.text}{' '}
          {err.expired ? <button className="link-btn" type="button" onClick={() => go('settings')}>{tt('Қайта кіру', 'Войти снова')}</button> : null}
        </p>
      ) : null}
    </div>
  );
}
