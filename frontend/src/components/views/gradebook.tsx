'use client';
/* The Platonus gradebook («Бағалар» when Platonus is connected, and «Журнал» of the Platonus tab): per subject the 15
   weekly marks, ТК/РК/Р, admission rating, exam and the final result (docs/PLATONUS.md, lib/gradebook.ts).
   A phone gets one card per subject: the full name, the one number that matters now with its meaning in words and a
   plain status (жақсы / шекте / қауіпті, өтті once passed; lib/gradebook.ts subjectView, shared with the sheet); a tap opens the detail sheet with the marks by
   their plain names and the weekly marks per group as a wrap grid (week numbers, «н» and «н.п.» explained). A laptop gets
   a full table with a sticky subject column that scrolls sideways inside its card. Data is Platonus' own, read-only. */
import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react';
import { useApp, type App } from '@/components/app';
import { almatyWall, hhmm } from '@/components/views/common';
import { Icon } from '@/components/ui';
import {
  absences, averageRating, band, examBad, FIRST_HALF, groupAbsences, groupKind, groupTeacher, mark, nextBoundary, sortedGroups, subjectView, teacherLine, termParts, totalAbsences, weekStrip, WEEKS,
  type GroupKind, type Status, type SubjectView,
  type Cell, type Result,
} from '@/lib/gradebook';
import { termChoices, type CalendarEvent, type Gradebook, type GradeSubject } from '@/lib/platonus-view';
import { getGradebookTerm, type GradebookTermResp } from '@/lib/platonus-data';
import { SubjectName, SubjectNamesProvider, SubjectRename, useSubjectNames } from '@/components/views/subject-name';
import { ApiError } from '@/lib/account';
import { EPS, fmtScore, GRADING, needTable, nextReachable } from '@/lib/scores';
import { SessionCalc } from '@/components/views/session-calc';
import { HowButton, Tip, termText } from '@/components/views/grades-help';
import { ReviewLine, SubjectReviewsBlock, useReviewSummary } from '@/components/views/subject-reviews';
import { codeFor } from '@/lib/subject-reviews';
import type { Summary } from '@/lib/subject-reviews';

type TT = App['tt'];
const WIDE = '(min-width: 900px)';
const subscribe = (cb: () => void) => { const mq = window.matchMedia(WIDE); mq.addEventListener('change', cb); return () => mq.removeEventListener('change', cb); };
/** the table needs room: ≥900px (a phone and a narrow tablet get the cards) */
const useWide = () => useSyncExternalStore(subscribe, () => window.matchMedia(WIDE).matches, () => false);

const pad = (n: number) => String(n).padStart(2, '0');
const todayAlmaty = () => { const d = almatyWall(new Date().toISOString()); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };
const dm = (ymd: string) => `${ymd.slice(8, 10)}.${ymd.slice(5, 7)}`;
const shown = (v: number) => String(Math.round(v * 10) / 10);

/** «Дәріс» / «Практика» / «Зертханалық» / «ОСӨЖ» from the group code's suffix; an unknown suffix is shown as it is */
function groupLabel(code: string, tt: TT): string {
  const { kind, suffix } = groupKind(code);
  const names: Record<Exclude<GroupKind, 'other'>, string> = {
    lecture: tt('Дәріс', 'Лекция'), practice: tt('Практикалық', 'Практика'), lab: tt('Зертханалық', 'Лабораторная'), srsp: tt('ОСӨЖ (оқытушымен өзіндік жұмыс)', 'СРСП (работа с преподавателем)'),
  };
  return kind === 'other' ? suffix || tt('Топ', 'Группа') : names[kind];
}

/** one week of one group in the detail sheet: the week number above, the mark below (≥15 px); «н» outlined in red,
    «н.п.» grey and spelled out, a week still to come dashed and empty. A screen reader reads the visually hidden
    «3-апта: 50» (an aria-label on a text-less <li> is skipped by VoiceOver / TalkBack) */
function WeekCell({ c, tt }: { c: Cell; tt: TT }) {
  const label = c.kind === 'num' ? tt(`${c.week}-апта: ${c.raw}`, `${c.week}-я неделя: ${c.raw}`)
    : c.kind === 'np' ? tt(`${c.week}-апта: баға қарастырылмаған (н.п.)`, `${c.week}-я неделя: оценка не предусмотрена (н.п.)`)
      : c.kind === 'abs' ? tt(`${c.week}-апта: қатыспады (н)`, `${c.week}-я неделя: отсутствие (н)`)
        : c.kind === 'text' ? `${c.week}: ${c.raw}` : tt(`${c.week}-апта: әлі жоқ`, `${c.week}-я неделя: ещё нет`);
  const cls = c.kind === 'num' ? `gb-wc gb-b-${band(c.value!)}` : `gb-wc gb-${c.kind}`;
  const v = c.kind === 'num' ? Math.round(c.value!) : c.kind === 'np' ? 'н.п.' : c.kind === 'abs' ? 'н' : c.kind === 'text' ? c.raw.slice(0, 4) : '';
  return (
    <li className={cls} data-week={c.week} data-kind={c.kind}>
      <span className="sr-only gb-wc-sr">{label}</span>
      <span className="gb-wc-n" aria-hidden="true">{c.week}</span>
      <b className="gb-wc-v" aria-hidden="true">{v}</b>
    </li>
  );
}

/** one subject's groups (the lecture first), each with its weeks as a wrap grid in two halves: 1–7 (→ Р1) and 8–15 (→ Р2) */
function WeekGrids({ s }: { s: GradeSubject }) {
  const { tt } = useApp();
  const real = sortedGroups(s.groups);
  if (!real.length) return <p className="small muted">{tt('Апталық баға әлі жоқ', 'Оценок по неделям пока нет')}</p>;
  return (
    <div className="gb-groups">
      {real.map((g, gi) => {
        const cells = weekStrip([g]);
        const kind = groupKind(g.code).kind;
        const teacher = groupTeacher(real, g) || (gi === 0 ? g.teacher.trim() : '');
        const abs = groupAbsences(g);
        const label = groupLabel(g.code, tt);
        const half = (from: number, to: number, title: string) => (
          <div className="gb-half">
            <p className="gb-half-h tiny muted">{title}</p>
            <ol className="gb-wkgrid" aria-label={tt(`${label}: ${title}`, `${label}: ${title}`)}>
              {cells.slice(from, to).map(c => <WeekCell key={c.week} c={c} tt={tt} />)}
            </ol>
          </div>
        );
        return (
          <section key={gi} className="gb-grp-row" data-group={kind} data-code={g.code} aria-label={label}>
            <h4 className="gb-grp-h"><b className="gb-grp-t">{label}</b></h4>
            <p className="gb-grp-meta tiny muted">
              {teacher ? <span>{teacher}</span> : null}
              {g.code ? <span className="gb-grp-code">{tt(`Топ коды: ${g.code}`, `Код группы: ${g.code}`)}</span> : null}
            </p>
            <p className="gb-grp-abs small" data-abs={abs}>{tt(`Қатыспаған сабақ (н): ${abs}`, `Пропуски (н): ${abs}`)}</p>
            {half(0, FIRST_HALF, tt('1–7 апта → 1-рейтинг (Р1)', 'Недели 1–7 → рейтинг 1 (Р1)'))}
            {half(FIRST_HALF, WEEKS, tt('8–15 апта → 2-рейтинг (Р2)', 'Недели 8–15 → рейтинг 2 (Р2)'))}
          </section>
        );
      })}
    </div>
  );
}

/** what the big number is, in words */
function resultName(r: Result, tt: TT): string {
  if (r.kind === 'final') return tt('Қорытынды балл', 'Итоговый балл');
  if (r.kind === 'rating') return r.label === 'Р2' ? tt('2-рейтинг (Р2)', 'Рейтинг 2 (Р2)') : tt('1-рейтинг (Р1)', 'Рейтинг 1 (Р1)');
  if (r.kind === 'admission') return tt('Рұқсат рейтингі', 'Рейтинг допуска');
  return tt('Нәтиже әлі жоқ', 'Результата пока нет');
}

function ResultBadge({ r, tt }: { r: Result; tt: TT }) {
  if (r.kind === 'none') return <span className="gb-res gb-res-none" aria-label={tt('Нәтиже әлі жоқ', 'Результата пока нет')}>—</span>;
  const v = r.kind === 'final' ? r.percent : r.value;
  const said = r.kind === 'final' ? tt(`Қорытынды ${shown(v)} %, ${r.letter}`, `Итог ${shown(v)} %, ${r.letter}`)
    : r.kind === 'admission' ? tt(`Рұқсат рейтингі ${shown(v)}`, `Рейтинг допуска ${shown(v)}`) : tt(`${r.label} рейтингі ${shown(v)}`, `Рейтинг ${r.label} ${shown(v)}`);
  return (
    <span className={`gb-res gb-b-${band(v)}`} data-result={r.kind} aria-label={said}>
      <b className="num">{shown(v)}</b>
      <span className="gb-res-sub">{r.kind === 'final' ? r.letter || '%' : r.kind === 'admission' ? tt('Рұқсат', 'Допуск') : r.label}</span>
    </span>
  );
}

const STATUS_ICON: Record<Status, 'check' | 'info' | 'flag'> = { good: 'check', edge: 'info', risk: 'flag', passed: 'check' };
/** «Жақсы» / «Шекте» / «Қауіпті» while the term runs, «Өтті» once the subject is passed: a word and an icon, never the colour alone */
function StatusPill({ status, tt }: { status: Status; tt: TT }) {
  const word = status === 'good' ? tt('Жақсы', 'Хорошо') : status === 'edge' ? tt('Шекте', 'На грани') : status === 'passed' ? tt('Өтті', 'Сдано') : tt('Қауіпті', 'Опасно');
  return <span className={`gb-status gb-st-${status}`} data-status={status}><Icon n={STATUS_ICON[status]} s={16} />{word}</span>;
}
/** one plain sentence: what the status means for this subject; it names the number the status comes from */
function statusText(v: SubjectView, raw: string, tt: TT): string {
  const r = v.result;
  const min = GRADING.minAdmission;
  const a = v.admission != null ? fmtScore(v.admission) : '';
  const one = r.kind === 'rating' ? fmtScore(r.value) : '';
  const lbl = r.kind === 'rating' ? r.label : '';
  const other = v.other ?? '';
  const need = v.need != null ? fmtScore(v.need) : '';
  switch (v.why) {
    case 'final-pass': return tt(`Пән жабылды${r.kind === 'final' && r.letter ? `: ${r.letter}` : ''}.`, `Предмет закрыт${r.kind === 'final' && r.letter ? `: ${r.letter}` : ''}.`);
    case 'final-fail':
      if (r.kind === 'final' && r.percent >= GRADING.minFinal - EPS) return tt(`Platonus-та қорытынды баға — ${r.letter}: пән жабылмады.`, `В Platonus итоговая оценка — ${r.letter}: предмет не закрыт.`);
      return tt(`Қорытынды өту шегінен (${GRADING.minFinal}) төмен: пән жабылмады.`, `Итог ниже проходного (${GRADING.minFinal}): предмет не закрыт.`);
    case 'exam-below': return tt(`Емтихан ${raw} — өту шегінен (${GRADING.minExam}) төмен: пән жабылмады.`, `Экзамен ${raw} — ниже проходного (${GRADING.minExam}): предмет не закрыт.`);
    case 'exam-fail': return tt(`Platonus-та «${raw}»: бақылау тапсырылмаған. Қайта тапсыру жайын эдвайзерден біліңіз.`, `В Platonus «${raw}»: контроль не сдан. О пересдаче узнайте у эдвайзера.`);
    case 'not-admitted': return tt('Platonus-та «недоп.»: емтиханға жіберілмегенсіз. Эдвайзерге хабарласыңыз.', 'В Platonus «недоп.»: вы не допущены к экзамену. Свяжитесь с эдвайзером.');
    case 'adm-below': return tt(`Рұқсат рейтингі ${a}: емтиханға жіберілу үшін кемінде ${min} керек.`, `Рейтинг допуска ${a}: для допуска к экзамену нужно не меньше ${min}.`);
    case 'adm-ok': return tt(`Рұқсат рейтингі ${a}: емтиханға жіберілуге жетеді (шегі — ${min}).`, `Рейтинг допуска ${a}: хватает для допуска к экзамену (порог — ${min}).`);
    case 'one-below': return tt(`${lbl} ${one} — ${min}-ден төмен. Емтиханға жіберілу үшін ${other}-ден кемінде ${need} керек.`, `${lbl} ${one} — ниже ${min}. Для допуска к экзамену на ${other} нужно не меньше ${need}.`);
    case 'one-unreachable': return tt(`${lbl} ${one}: ${other} 100 болса да, рұқсат рейтингі ${min}-ге жетпейді. Эдвайзерге хабарласыңыз.`, `${lbl} ${one}: даже со 100 на ${other} рейтинг допуска не дойдёт до ${min}. Свяжитесь с эдвайзером.`);
    case 'one-ok': return tt(`${lbl} ${one}. Емтиханға жіберілу үшін ${other}-ден кемінде ${need} жеткілікті.`, `${lbl} ${one}. Для допуска к экзамену на ${other} хватит ${need}.`);
    default: return '';
  }
}

/** the labelled marks of a subject; only those Platonus has filled */
function chipsOf(s: GradeSubject, tt: TT, all = false): { k: string; label: string; v: string; bad?: boolean }[] {
  const rows: [string, string, string][] = [
    ['tk1', 'ТК1', s.tk1], ['rk1', 'РК1', s.rk1], ['r1', 'Р1', s.r1], ['tk2', 'ТК2', s.tk2], ['rk2', 'РК2', s.rk2], ['r2', 'Р2', s.r2],
    ['adm', tt('Рұқсат', 'Допуск'), s.admission], ['exam', tt('Емтихан', 'Экзамен'), s.finalControl],
    ['fin', tt('Қорытынды', 'Итог'), [s.finalPercent && s.finalPercent !== '0' ? s.finalPercent : '', s.finalLetter && s.finalPercent !== '0' ? s.finalLetter : ''].filter(Boolean).join(' · ')],
  ];
  if (all) rows.push(['cw', tt('Курстық жұмыс', 'Курсовая'), s.coursework], ['pr', tt('Практика', 'Практика'), s.practice], ['rs', tt('Зерттеу жұмысы', 'Исследоват. работа'), s.research]);
  // a word in the exam column is flagged unless it is a pass (lib/gradebook.ts examBad): «недоп.», «незачет», «неявка»…
  return rows.filter(([, , v]) => v.trim()).map(([k, label, v]) => ({ k, label, v: v.trim(), bad: k === 'exam' && examBad(v) }));
}

/** the detail sheet's marks with their plain names (the abbreviation in brackets) and a «бұл не?» on each kind */
function PlainMarks({ s }: { s: GradeSubject }) {
  const { tt } = useApp();
  const rows = chipsOf(s, tt, true);
  if (!rows.length) return <p className="tiny muted">{tt('Баға әлі қойылмаған', 'Оценок пока нет')}</p>;
  const names: Record<string, [string, 'tk' | 'rk' | 'r' | 'adm' | 'exam' | 'final' | null]> = {
    tk1: [tt('Ағымдағы бақылау 1 (ТК1)', 'Текущий контроль 1 (ТК1)'), 'tk'], rk1: [tt('Аралық бақылау 1 (РК1)', 'Рубежный контроль 1 (РК1)'), 'rk'], r1: [tt('1-рейтинг (Р1)', 'Рейтинг 1 (Р1)'), 'r'],
    tk2: [tt('Ағымдағы бақылау 2 (ТК2)', 'Текущий контроль 2 (ТК2)'), null], rk2: [tt('Аралық бақылау 2 (РК2)', 'Рубежный контроль 2 (РК2)'), null], r2: [tt('2-рейтинг (Р2)', 'Рейтинг 2 (Р2)'), null],
    adm: [termText('adm', tt).name, 'adm'], exam: [termText('exam', tt).name, 'exam'], fin: [termText('final', tt).name, 'final'],
  };
  return (
    <dl className="gb-det-list" id="gbMarks">
      {rows.map(c => {
        const [name, tip] = names[c.k] ?? [c.label, null];
        return [
          <dt key={c.k + 't'} data-mark={c.k}>{name}{tip ? <> <Tip k={tip} /></> : null}</dt>,
          <dd key={c.k + 'd'} className={`num${c.bad ? ' bad' : ''}`} data-chip={c.k}>{c.v}</dd>,
        ];
      })}
    </dl>
  );
}

/* ---------- phone: a card per subject ---------- */
function SubjectCard({ s, open, reviews }: { s: GradeSubject; open: () => void; reviews?: Summary['items'][string] }) {
  const { tt } = useApp();
  const v = subjectView(s);
  const r = v.result;
  const abs = absences(s.groups);
  const exam = s.finalControl.trim();
  // the button is named by its own content (name, number, status, sentence): no aria-label to replace it
  return (
    <article className="gb-card" data-subject={s.name} data-status={v.status ?? 'none'} data-why={v.why ?? 'none'} onClick={open}>
      <button className="gb-head" type="button" onClick={e => { e.stopPropagation(); open(); }}>
        <SubjectName className="gb-name" raw={s.name} />
        <span className="gb-now">
          <ResultBadge r={r} tt={tt} />
          <span className="gb-now-t">
            <span className="gb-now-l small">{resultName(r, tt)}</span>
            {v.status ? <StatusPill status={v.status} tt={tt} /> : null}
          </span>
        </span>
        {v.why ? <span className="gb-why small">{statusText(v, exam, tt)}</span>
          : <span className="gb-why small muted">{tt('Баға әлі қойылмаған', 'Оценок пока нет')}</span>}
        {(v.exam === 'pass' || v.exam === 'other') && r.kind !== 'final' ? <span className="gb-why small" data-chip="exam">{tt(`Емтихан: ${exam}`, `Экзамен: ${exam}`)}</span> : null}
        <span className="gb-meta small">
          {abs ? <span className="gb-meta-abs" data-abs={abs}>{tt(`Қатыспаған (н): ${abs}`, `Пропуски (н): ${abs}`)}</span> : null}
          <span className="gb-more">{tt('Апталық бағалар', 'Оценки по неделям')}<Icon n="chev" s={16} /></span>
        </span>
      </button>
      <ReviewLine s={reviews} />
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
          {subjects.map(s => {
            const t = teacherLine(s);
            const groups = sortedGroups(s.groups);
            const wc = (c: Cell, g: string) => <td key={c.week} className={`gb-t-c gb-t-${c.kind}${c.kind === 'num' ? ` gb-b-${band(c.value!)}` : ''}`} aria-label={tt(`${c.week}-апта: ${c.raw || '—'}`, `${c.week}-я неделя: ${c.raw || '—'}`)} data-week={c.week} data-group-code={g}>{c.kind === 'num' ? Math.round(c.value!) : c.kind === 'np' ? 'н.п' : c.kind === 'abs' ? 'н' : c.kind === 'text' ? c.raw.slice(0, 3) : ''}</td>;
            return (
              <tbody key={s.name} className="gb-subject">
                <tr data-subject={s.name} className="gb-subj-row">
                  <th scope="row" className="gb-sticky">
                    <button type="button" className="gb-name-btn" onClick={() => open(s)}>
                      <SubjectName className="gb-name" raw={s.name} />
                      {t.teacher ? <span className="tiny muted gb-sub">{t.teacher}</span> : null}
                    </button>
                  </th>
                  <td colSpan={FIRST_HALF} className="gb-blank" />{mk(s.tk1)}
                  {mk(s.rk1, true)}{mk(s.r1, true)}
                  <td colSpan={WEEKS - FIRST_HALF} className="gb-blank" />{mk(s.tk2)}
                  {mk(s.rk2, true)}{mk(s.r2, true)}
                  {mk(s.admission)}
                  <td className={`num${examBad(s.finalControl) ? ' gb-t-bad' : ''}`}>{s.finalControl.trim()}</td>
                  {mk(s.finalPercent, true)}
                  <td className="num">{s.finalLetter.trim()}</td>
                </tr>
                {groups.map((g, gi) => {
                  const cells = weekStrip([g]);
                  const teacher = groupTeacher(groups, g);
                  return (
                    <tr key={gi} className="gb-grp-tr" data-group-of={s.name} data-group={groupKind(g.code).kind}>
                      <th scope="row" className="gb-sticky gb-sub-row">
                        <span className="gb-gl tiny"><b>{groupLabel(g.code, tt)}</b>{teacher ? <span className="muted"> · {teacher}</span> : null}</span>
                      </th>
                      {cells.slice(0, FIRST_HALF).map(c => wc(c, g.code))}{mk(g.tk1)}
                      <td colSpan={2} className="gb-blank" />
                      {cells.slice(FIRST_HALF).map(c => wc(c, g.code))}{mk(g.tk2)}
                      <td colSpan={6} className="gb-blank" />
                    </tr>
                  );
                })}
              </tbody>
            );
          })}
      </table>
    </div>
  );
}

/* ---------- the detail sheet ---------- */
function DetailSheet({ s }: { s: GradeSubject }) {
  const { tt } = useApp();
  const names = useSubjectNames();
  // the same subjectView as the card: the number, the status and the sentence never differ between the two
  const v = subjectView(s);
  const r = v.result;
  const abs = absences(s.groups);
  // «what do I need on the exam»: the same maths as the device sheet (lib/scores.ts) on the admission rating the card shows
  // (Platonus' own, else (Р1 + Р2) / 2); needTable only reads admission(), so both halves carry that rating
  const examIn = s.finalControl.trim() !== '';
  const e = v.admission != null ? { rk1: v.admission, rk2: v.admission } : null;
  const need = e && v.status !== 'risk' && !examIn ? needTable(e) : null;
  const reach = need && e ? nextReachable(e) : null;
  return (
    <>
      <h2><SubjectName raw={s.name} full /></h2>
      <SubjectRename raw={s.name} />
      <div className="gb-det-top">
        <ResultBadge r={r} tt={tt} />
        <div className="gb-now-t">
          <span className="gb-now-l small">{resultName(r, tt)}</span>
          {v.status ? <StatusPill status={v.status} tt={tt} /> : null}
        </div>
      </div>
      {v.why ? <p className="small gb-why" id="gbStatus" data-why={v.why}>{statusText(v, s.finalControl.trim(), tt)}</p> : null}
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
      ) : null}
      <section className="gb-det-sec" aria-labelledby="gbMarksH">
        <h3 id="gbMarksH">{tt('Бақылау бағалары', 'Контрольные оценки')}</h3>
        <PlainMarks s={s} />
        <p className="small" id="gbAbsCount">{tt(`Қатыспаған сабақ (н): ${abs}`, `Пропуски (н): ${abs}`)}</p>
      </section>
      <section className="gb-det-sec gb-det-group" aria-labelledby="gbWeeksH">
        <h3 id="gbWeeksH">{tt('Апталық бағалар', 'Оценки по неделям')}</h3>
        <Legend id="gbLegendDet" />
        <WeekGrids s={s} />
      </section>
      <HowButton id="gbHowDet" />
      <SubjectReviewsBlock code={codeFor(names, s.name) || undefined} name={s.name} />
    </>
  );
}

function Tile({ id, label, value, sub }: { id: string; label: ReactNode; value: ReactNode; sub?: string }) {
  return (
    <div className="gb-tile" data-tile={id}>
      <span className="eyebrow">{label}</span>
      <b className="gb-tile-n num">{value}</b>
      {sub ? <span className="tiny muted">{sub}</span> : null}
    </div>
  );
}

function Legend({ id = 'gbLegend' }: { id?: string }) {
  const { tt } = useApp();
  return (
    <ul className="gb-legend small" id={id} aria-label={tt('Белгілер', 'Обозначения')}>
      <li><span className="gb-c gb-abs" aria-hidden="true">н</span>{tt('н — сабаққа қатыспадыңыз (0 балл)', 'н — вы отсутствовали (0 баллов)')}</li>
      <li><span className="gb-c gb-np" aria-hidden="true">н.п.</span>{tt('н.п. — бұл аптаға баға қарастырылмаған (есепке кірмейді)', 'н.п. — оценка за неделю не предусмотрена (не считается)')}</li>
      <li><span className="gb-c gb-empty" aria-hidden="true" />{tt('бос — баға әлі қойылмаған', 'пусто — оценки ещё нет')}</li>
      <li className="gb-legend-bands"><span className="gb-c gb-b-a" aria-hidden="true">90</span><span className="gb-c gb-b-b" aria-hidden="true">80</span><span className="gb-c gb-b-c" aria-hidden="true">60</span><span className="gb-c gb-b-d" aria-hidden="true">40</span>
        {tt('түсі: ≥ 90 · 75–89 · 50–74 · 50-ден төмен', 'цвет: ≥ 90 · 75–89 · 50–74 · ниже 50')}</li>
    </ul>
  );
}

/** the abbreviations on the cards, once, in plain words */
function Abbr() {
  const { tt } = useApp();
  return (
    <ul className="gb-abbr small" id="gbAbbr" aria-label={tt('Қысқартулар', 'Сокращения')}>
      <li><b>ТК</b> — {tt('ағымдағы бақылау: сабақ түрлерінің орташа бағалары салмақпен (дәріс 0,2, ОСӨЖ 0,3, қалғаны практика / зертхана)', 'текущий контроль: средние по видам занятий с весами (лекция 0,2, СРСП 0,3, остальное — практика / лабораторные)')}</li>
      <li><b>РК</b> — {tt('аралық бақылау: сол орташалардың салмақсыз орташасы', 'рубежный контроль: те же средние без весов')}</li>
      <li><b>Р1, Р2</b> — {tt('1- және 2-рейтинг, (ТК + РК) / 2: 1–7 және 8–15 апталар', 'рейтинги 1 и 2, (ТК + РК) / 2: недели 1–7 и 8–15')}</li>
      <li><b>{tt('Рұқсат', 'Допуск')}</b> — {tt(`(Р1 + Р2) / 2: емтиханға жіберілу үшін кемінде ${GRADING.minAdmission}`, `(Р1 + Р2) / 2: для допуска к экзамену не меньше ${GRADING.minAdmission}`)}</li>
      <li><b>{tt('ОСӨЖ', 'СРСП')}</b> — {termText('srsp', tt).text}</li>
      <li><b>{tt('Жақсы · Шекте · Қауіпті', 'Хорошо · На грани · Опасно')}</b> — {tt(`рұқсат рейтингі (тек Р1 болса — Р1) 75 және жоғары · ${GRADING.minAdmission}–74 · ${GRADING.minAdmission}-ден төмен (емтиханға рұқсат шегі)`, `рейтинг допуска (пока есть только Р1 — Р1) 75 и выше · ${GRADING.minAdmission}–74 · ниже ${GRADING.minAdmission} (порог допуска к экзамену)`)}</li>
      <li><b>{tt('Өтті', 'Сдано')}</b> — {tt('пән жабылды: қорытынды мен әріп Platonus-та', 'предмет закрыт: итог и буква в Platonus')}</li>
    </ul>
  );
}

/** the whole gradebook: term, summary, legend and the cards or the table */
export function GradebookView({ book, events, header, note }: { book: Gradebook; events?: CalendarEvent[]; header?: ReactNode; note?: ReactNode }) {
  const { tt, openSheet } = useApp();
  const wide = useWide();
  const subjects = book.subjects;
  const term = termParts(book);
  const avg = averageRating(subjects);
  const abs = totalAbsences(subjects);
  const rk = nextBoundary(events, todayAlmaty());
  const names = useSubjectNames(); // a sheet is rendered outside the screen's provider: hand the names over
  const reviews = useReviewSummary(subjects.map(s => codeFor(names, s.name)));
  const open = (s: GradeSubject) => openSheet(<SubjectNamesProvider names={names}><DetailSheet s={s} /></SubjectNamesProvider>);
  // «Сессия калькуляторы»: the same subjects in what-if mode (components/views/session-calc.tsx), per year and term
  const termKey = `${book.year}:${book.term}`;
  const [calcFor, setCalcFor] = useState('');
  const calc = calcFor === termKey && subjects.length > 0;
  return (
    <div className="gb" id="gradebook">
      {header ?? (
        <p className="gb-term" id="gbTerm">
          <span className="badge b-sky">{term.years}</span>{' '}
          <span className="small">{term.additional ? tt(`Қосымша кезең ${term.term}`, `Дополнительный период ${term.term}`) : tt(`${term.term}-семестр`, `${term.term}-й семестр`)}</span>
        </p>
      )}
      {note}
      <div className="gb-tiles">
        <Tile id="avg" label={<>{tt('Орташа рейтинг', 'Средний рейтинг')} <Tip k="avg" /></>} value={avg == null ? '—' : shown(avg)} />
        <Tile id="count" label={tt('Пәндер', 'Предметы')} value={subjects.length} />
        <Tile id="abs" label={tt('Қатыспаған сабақ (н)', 'Пропуски (н)')} value={abs} />
        {rk ? <Tile id="rk" label={tt('Келесі бақылау', 'Следующий контроль')} value={rk.number ? `РК${rk.number}` : 'РК'} sub={rk.start === rk.end ? dm(rk.start) : `${dm(rk.start)}–${dm(rk.end)}`} /> : null}
      </div>
      {subjects.length > 0 && !calc ? (
        // one line on a phone (the hint stays for screen readers), so the first subject fits on the first screen
        <button type="button" className="btn ghost sc-open" id="scOpen" onClick={() => setCalcFor(termKey)}>
          <span className="sc-open-t"><Icon n="calc" s={18} />{tt('Сессия калькуляторы', 'Калькулятор сессии')}<Icon n="chev" s={16} /></span>
          <span className="tiny muted sc-open-hint">{tt('Емтиханға жіберілесіз бе, емтиханнан қанша керек — тексеру', 'Допустят ли к экзамену и сколько на нём нужно — проверить')}</span>
        </button>
      ) : null}
      {calc ? <SessionCalc key={termKey} book={book} onClose={() => setCalcFor('')} /> : (
        // the legend and the abbreviations: one tap away on a phone, open on a laptop (the table needs them)
        <details className="card gb-key" id="gbKey" open={wide || undefined}>
          <summary className="gb-key-s">{tt('Белгілер мен қысқартулар', 'Обозначения и сокращения')} <span className="tiny muted">ТК, РК, Р, н, н.п.</span></summary>
          <Legend /><Abbr /><HowButton />
        </details>
      )}
      {calc ? null : subjects.length === 0 ? <p className="small muted" id="gbEmpty">{tt('Platonus журналында бұл семестрге баға әлі жоқ', 'В журнале Platonus за этот семестр оценок пока нет')}</p>
        : wide ? <Table subjects={subjects} open={open} />
          : <div className="gb-cards">{subjects.map(s => <SubjectCard key={s.name} s={s} open={() => open(s)} reviews={reviews[codeFor(names, s.name)]} />)}</div>}
    </div>
  );
}

const termName = (tt: TT, n: number) => (n < 0 ? tt(`Қосымша кезең ${-n}`, `Дополнительный период ${-n}`) : tt(`${n}-семестр`, `${n}-й семестр`));

/** the gradebook with Platonus' year / term picker («Платонустағыдай»): another term is read through
    GET /api/me/platonus/gradebook (live at most every 20 s, else the stored copy); the current term is `book` */
export function GradebookTerms({ book, events, fetchedAt, stale, action }: { book: Gradebook; events?: CalendarEvent[]; /** when the stored current term came from Platonus */ fetchedAt?: string; /** the link has expired: the copy no longer updates */ stale?: boolean; /** «Жаңарту», in the row of the term pickers */ action?: ReactNode }) {
  const { tt, go, S } = useApp();
  const ch = termChoices(book);
  const [selection, setSelection] = useState<Pick<Gradebook, 'year' | 'term'> | null>(null);
  const sel = selection ?? book;
  // the gradebook of a picked other term; the current term always shows `book` (it follows the daily sync)
  const [other, setOther] = useState<GradebookTermResp | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ text: string; expired: boolean } | null>(null);
  const ac = useRef<AbortController | null>(null);
  const pick = (year: number, term: number) => {
    const isCurrent = year === book.year && term === book.term;
    setSelection(isCurrent ? null : { year, term });
    setErr(null); setOther(null);
    ac.current?.abort();
    if (isCurrent) { setBusy(false); return; }
    const c = new AbortController(); ac.current = c;
    setBusy(true);
    getGradebookTerm(year, term, S.lang, c.signal).then(r => {
      if (c.signal.aborted) return;
      if (r.data.year !== year || r.data.term !== term) {
        throw new Error(tt('Platonus басқа семестрдің журналын қайтарды.', 'Platonus вернул журнал за другой семестр.'));
      }
      setOther(r); setBusy(false);
      if (r.expired) setErr({ text: tt('Platonus сессиясы аяқталды — сақталған көшірме көрсетілді.', 'Сессия Platonus истекла — показана сохранённая копия.'), expired: true });
    }).catch(e => {
      if (c.signal.aborted) return;
      setBusy(false);
      const expired = e instanceof ApiError && e.code === 'platonus_expired';
      setErr({ text: e instanceof Error ? e.message : tt('Болмады', 'Не получилось'), expired });
    });
  };
  useEffect(() => () => ac.current?.abort(), []);
  const current = sel.year === book.year && sel.term === book.term;
  const selectedBook = current ? book : other?.data;
  const cachedAt = !current && other?.cached ? other.fetchedAt : '';
  const cachedDate = cachedAt ? almatyWall(cachedAt) : null;
  const dmyhm = (iso: string) => { const d = almatyWall(iso); return `${pad(d.getDate())}.${pad(d.getMonth() + 1)}.${d.getFullYear()} ${hhmm(iso)}`; };
  const fetched = current && fetchedAt ? (
    <p className={`small gb-fetched${stale ? ' gb-stale' : ' muted'}`} id="gbFetched">
      {stale ? tt(`Сақталған көшірме: ${dmyhm(fetchedAt)}. Platonus сессиясы аяқталғандықтан бағалар жаңармайды.`, `Сохранённая копия: ${dmyhm(fetchedAt)}. Сессия Platonus истекла, оценки не обновляются.`)
        : tt(`Platonus-тан алынды: ${dmyhm(fetchedAt)}`, `Получено из Platonus: ${dmyhm(fetchedAt)}`)}
    </p>
  ) : null;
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
      {action ? <span className="gb-action">{action}</span> : null}
      <button className="link-btn small" type="button" id="gbTranscript" onClick={toTranscript}>{tt('Транскрипт: бұрынғы курстар', 'Транскрипт: прошлые курсы')}</button>
    </div>
  );
  return (
    <div aria-busy={busy || undefined}>
      {busy ? <>{header}<p className="small muted" id="gbLoading" role="status">{tt('Platonus-тан жүктеліп жатыр…', 'Загружаем из Platonus…')}</p></> : selectedBook ? (
        <>
          <GradebookView book={selectedBook} events={current ? events : undefined} header={header} note={fetched} />
          {cachedDate ? <p className="tiny muted" id="gbCached">{tt('Сақталған көшірме', 'Сохранённая копия')}{' · '}{pad(cachedDate.getDate())}.{pad(cachedDate.getMonth() + 1)}.{cachedDate.getFullYear()} {hhmm(cachedAt)}</p> : null}
        </>
      ) : header}
      {err ? (
        <p className="small urgent" role="alert" id="gbErr">{err.text}{' '}
          {!selectedBook ? <button className="link-btn" type="button" onClick={() => pick(sel.year, sel.term)}>{tt('Қайта көру', 'Повторить')}</button> : null}{' '}
          {err.expired ? <button className="link-btn" type="button" onClick={() => go('settings')}>{tt('Қайта кіру', 'Войти снова')}</button> : null}
        </p>
      ) : null}
    </div>
  );
}
