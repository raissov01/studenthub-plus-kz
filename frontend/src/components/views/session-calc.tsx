'use client';
/* «Сессия калькуляторы»: the gradebook in what-if mode (lib/session-calc.ts). The subjects are listed with their status in
   words, where to act first on top. A subject asks one question — «what will you average in the remaining classes?» — a
   number or a chip fills every empty week at once, and the answer follows in one sentence: admitted or not, the minimum
   average needed, and the exam score per letter. Week-by-week editing (the real marks read-only, the empty weeks as
   number fields) stays under «Апта бойынша өзгерту». The typed marks stay on this device (localStorage per account, year and term) and are
   never sent anywhere; leaving the mode shows the normal gradebook again. */
import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react';
import { useApp, type App } from '@/components/app';
import { SubjectName } from '@/components/views/subject-name';
import { useAccount } from '@/lib/account';
import { band, cellOf, FIRST_HALF, groupKind, sortedGroups, WEEKS, type GroupKind } from '@/lib/gradebook';
import type { Gradebook, GradeGroup, GradeSubject } from '@/lib/platonus-view';
import { fmtScore, GRADING, letter } from '@/lib/scores';
import { HowButton, Tip } from '@/components/views/grades-help';
import {
  cleanTyped, clearSubject, emptySlots, emptyWeeks, fillRemaining, forCalc, groupId, minAvgForAdmission, parseTyped, predict, roundPl, setTyped, slotKey, STATUS_RANK, storageKey,
  subjectStatus, uniformAvg, weeksLeft, type CalcStatus, type Prediction, type SubjectTyped, type TermTyped,
} from '@/lib/session-calc';

type TT = App['tt'];

const load = (key: string): TermTyped => {
  try { const raw = window.localStorage.getItem(key); return raw ? cleanTyped(JSON.parse(raw)) : {}; } catch { return {}; }
};
const save = (key: string, v: TermTyped) => {
  try { if (Object.keys(v).length) window.localStorage.setItem(key, JSON.stringify(v)); else window.localStorage.removeItem(key); } catch { /* storage blocked: kept for this page only */ }
};

function kindLabel(code: string, tt: TT): string {
  const { kind, suffix } = groupKind(code);
  const names: Record<Exclude<GroupKind, 'other'>, string> = {
    lecture: tt('Дәріс', 'Лекция'), practice: tt('Практикалық', 'Практика'), lab: tt('Зертханалық', 'Лабораторная'), srsp: tt('ОСӨЖ', 'СРСП'),
  };
  return kind === 'other' ? suffix || tt('Топ', 'Группа') : names[kind];
}

/** a group's 15 weeks: real marks as in the gradebook, a typed mark outlined and dashed */
function Strip({ g, gid, label, typed, tt }: { g: GradeGroup; gid: string; label: string; typed: SubjectTyped; tt: TT }) {
  const cells = Array.from({ length: WEEKS }, (_, i) => {
    const w = i + 1;
    const c = cellOf(w, g.weeks[String(w)]);
    const t = c.kind === 'empty' ? typed[slotKey(gid, w)] : undefined;
    if (t != null) return <li key={w} className={`gb-c sc-typed gb-b-${band(t)}`} data-week={w} data-kind="typed" aria-label={tt(`${w}-апта: болжам ${fmtScore(t)}`, `${w}-я неделя: прогноз ${fmtScore(t)}`)}>{Math.round(t)}</li>;
    const cls = c.kind === 'num' ? `gb-c gb-b-${band(c.value!)}` : `gb-c gb-${c.kind}`;
    // the same spoken labels as the gradebook's own cells: a real mark is read out, never only seen
    const said = c.kind === 'num' ? tt(`${w}-апта: ${c.raw}`, `${w}-я неделя: ${c.raw}`)
      : c.kind === 'np' ? tt(`${w}-апта: баға қарастырылмаған (н.п.)`, `${w}-я неделя: оценка не предусмотрена (н.п.)`)
        : c.kind === 'abs' ? tt(`${w}-апта: қатыспады (н)`, `${w}-я неделя: отсутствие (н)`)
          : c.kind === 'text' ? `${w}: ${c.raw}` : tt(`${w}-апта: әлі жоқ`, `${w}-я неделя: ещё нет`);
    return <li key={w} className={cls} data-week={w} data-kind={c.kind} aria-label={said}>{c.kind === 'num' ? Math.round(c.value!) : c.kind === 'np' ? 'н.п' : c.kind === 'abs' ? 'н' : c.kind === 'text' ? c.raw.slice(0, 3) : ''}</li>;
  });
  return <ol className="gb-row15" aria-label={tt(`${label}: апталық бағалар`, `${label}: оценки по неделям`)}>{cells.flatMap((c, i) => (i === FIRST_HALF ? [<li key="g" className="gb-gap" aria-hidden="true" />, c] : [c]))}</ol>;
}

/** the empty weeks of a group as number fields (0–100); an invalid entry is flagged and not counted */
function Slots({ g, gid, label, typed, onSet, tt }: { g: GradeGroup; gid: string; label: string; typed: SubjectTyped; onSet: (key: string, v: number | null) => void; tt: TT }) {
  const weeks = emptyWeeks(g);
  const [draft, setDraft] = useState<Record<string, string>>({});
  if (!weeks.length) return <p className="tiny muted">{tt('Бос апта жоқ — барлық бағалар қойылған.', 'Пустых недель нет — все оценки выставлены.')}</p>;
  return (
    <div className="sc-slots" role="group" aria-label={tt(`${label}: бос апталар`, `${label}: пустые недели`)}>
      {weeks.map(w => {
        const key = slotKey(gid, w);
        const val = draft[key] ?? (typed[key] != null ? fmtScore(typed[key]) : '');
        const bad = parseTyped(val) === 'invalid';
        return (
          <label key={w} className="sc-slot" data-slot={key}>
            <span className="tiny muted">{tt(`${w}-апта`, `${w} нед.`)}</span>
            <input className="input num" inputMode="decimal" enterKeyHint="next" autoComplete="off" maxLength={5} value={val} data-filled={val ? '' : undefined} aria-invalid={bad || undefined}
              aria-label={tt(`${label}, ${w}-апта: болжамды баға 0–100`, `${label}, ${w}-я неделя: предполагаемая оценка 0–100`)}
              onChange={e => {
                const raw = e.target.value;
                setDraft(d => ({ ...d, [key]: raw }));
                const v = parseTyped(raw);
                // an invalid entry («150», «8a») is flagged and takes the old value out of the calculation
                onSet(key, v === 'invalid' ? null : v);
              }}
              onBlur={() => setDraft(d => { const n = { ...d }; delete n[key]; return n; })} />
          </label>
        );
      })}
    </div>
  );
}

const f1 = (v: number | null | undefined) => (v == null ? '—' : fmtScore(v));
const CHIPS = [60, 70, 80, 90, 100];
const HINT_KEY = 'siva.sesscalc.hint.v1';

/** the subject's status in words (the list row and the card head): where the student has to act */
function Status({ st, typed, tt }: { st: CalcStatus; typed: boolean; tt: TT }) {
  const a = st.admission == null ? '' : fmtScore(st.admission);
  switch (st.kind) {
    case 'none': return <span className="badge" data-status="none">{tt('Баға әлі жоқ', 'Оценок пока нет')}</span>;
    case 'exam': return <span className="badge" data-status="exam">{tt('Емтихан бағасы қойылды', 'Экзамен в журнале')}</span>;
    case 'no-show': return <span className="badge sc-bad" data-status="no-show">{tt('Емтиханға келмеген', 'Не явился на экзамен')}</span>;
    case 'admitted': return <span className="badge sc-ok" data-status="admitted">{typed ? tt(`Жіберіледі · рұқсат ${a}`, `Допуск будет · ${a}`) : tt(`Жіберілді · рұқсат ${a}`, `Допущен · ${a}`)}</span>;
    case 'not-admitted': return <span className="badge sc-bad" data-status="not-admitted">{tt(`Жіберілмейді · рұқсат ${a}`, `Не допущен · ${a}`)}</span>;
    case 'risky': return <span className="badge sc-bad" data-status="risky">{tt(`Қауіпті · ${a}`, `Под угрозой · ${a}`)}{st.weeksLeft ? tt(` · ${st.weeksLeft} апта қалды`, ` · осталось ${st.weeksLeft} нед.`) : ''}</span>;
    default: return <span className="badge b-sky" data-status="open">{tt(`Әзірше белгісіз · ${st.weeksLeft} апта қалды`, `Пока неизвестно · осталось ${st.weeksLeft} нед.`)}</span>;
  }
}

/** the answer in one plain sentence; the only live region of a subject (the letter list and the table stay quiet) */
function Verdict({ p, st, minAvg, left, tt }: { p: Prediction; st: CalcStatus; minAvg: number | null; left: number; tt: TT }) {
  const min = GRADING.minAdmission;
  // «even 100 is not enough» only when 100 everywhere really gives «not admitted»; an unknown verdict says nothing
  const howMuch = left === 0 ? null
    : st.unreachable ? tt(`Қалған сабақтардың бәрінен 100 алсаңыз да, рұқсат ${min}-ге жетпейді — оқытушымен не эдвайзермен сөйлесіңіз.`, `Даже со 100 на всех оставшихся занятиях допуск не дойдёт до ${min} — поговорите с преподавателем или эдвайзером.`)
      : minAvg == null ? null : minAvg === 0 ? tt('Рұқсатқа жететін балды жинап қойдыңыз.', 'Баллов на допуск уже достаточно.')
        : tt(`Жіберілу үшін қалған сабақтарда орта есеппен кемінде ${minAvg} алу керек.`, `Для допуска на оставшихся занятиях нужно в среднем не меньше ${minAvg}.`);
  let main: string, tone = '';
  if (st.kind === 'none') main = tt('Бұл пәнде әлі баға жоқ.', 'По этому предмету оценок пока нет.');
  else if (st.kind === 'exam') main = p.final != null ? tt(`Емтихан бағасы журналда: қорытынды ${roundPl(p.final)} (${letter(p.final)}).`, `Экзамен в журнале: итог ${roundPl(p.final)} (${letter(p.final)}).`) : tt('Емтихан бағасы журналда.', 'Экзамен в журнале.');
  else if (st.kind === 'no-show') { tone = 'bad'; main = tt('Platonus: емтиханға келмеген («н»). Қайта тапсыру туралы эдвайзерден не деканаттан біліңіз.', 'Platonus: неявка на экзамен («н»). О пересдаче узнайте у эдвайзера или в деканате.'); }
  else if (st.kind === 'not-admitted' && st.platonus === 'not-admitted') { tone = 'bad'; main = st.admission != null ? tt(`Platonus: емтиханға жіберілмеген (рұқсат ${st.admission}).`, `Platonus: не допущен к экзамену (допуск ${st.admission}).`) : tt('Platonus: емтиханға жіберілмеген.', 'Platonus: не допущен к экзамену.'); }
  else if (st.kind === 'admitted') { main = tt(`Емтиханға жіберілесіз (рұқсат ${st.admission}).`, `Вы допущены к экзамену (допуск ${st.admission}).`); tone = 'ok'; }
  else if (st.kind === 'not-admitted') {
    tone = 'bad';
    main = minAvg != null && minAvg > 0 && left > 0
      ? tt(`Жіберілмейсіз: рұқсат ${st.admission}, кемінде ${min} керек — қалған сабақтарда орта есеппен кемінде ${minAvg} алу керек.`, `Не допущены: допуск ${st.admission}, нужно не меньше ${min} — на оставшихся занятиях нужно в среднем не меньше ${minAvg}.`)
      : tt(`Жіберілмейсіз: рұқсат ${st.admission}, кемінде ${min} керек.`, `Не допущены: допуск ${st.admission}, нужно не меньше ${min}.`);
  } else main = tt(`Әзірше белгісіз: ${st.weeksLeft} апта қалды, қазіргі рейтинг ${fmtScore(st.admission!)}.`, `Пока неизвестно: осталось ${st.weeksLeft} нед., текущий рейтинг ${fmtScore(st.admission!)}.`);
  const extra = st.kind === 'open' || st.kind === 'risky' ? howMuch : null;
  return (
    <p className={`sc-verdict${tone ? ` sc-v-${tone}` : ''}`} data-verdict={st.kind} aria-live="polite">
      <b>{main}</b>{extra ? <> {extra}</> : null}
    </p>
  );
}

/** «what do I need on the exam» per letter, as a short readable list; out-of-reach letters greyed */
function ExamNeed({ p, tt }: { p: Prediction; tt: TT }) {
  if (!p.need) return null;
  return (
    <section className="sc-need-box" aria-labelledby="scNeedH">
      <h4 className="small sc-h" id="scNeedH">{tt('Емтиханнан қанша алу керек', 'Сколько нужно на экзамене')}</h4>
      {p.reach ? <p className="small" data-reach={p.reach.letter}>{tt(`Ең жақын қолжетімді баға — ${p.reach.letter}: емтиханнан кемінде ${fmtScore(p.reach.need)}.`, `Ближайшая достижимая оценка — ${p.reach.letter}: на экзамене не меньше ${fmtScore(p.reach.need)}.`)}</p> : null}
      <ul className="sc-need" data-need>
        {p.need.map(n => (
          <li key={n.letter} data-letter={n.letter} className={n.need == null ? 'sc-need-no' : undefined}>
            <span><b>{n.letter}</b> {tt('үшін', 'на')}</span>
            <span className="num">{n.need == null ? tt('жетпейді', 'недостижимо') : fmtScore(n.need)}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** the predicted numbers, with plain names and a «бұл не?» next to each */
function Numbers({ p, printed, tt }: { p: Prediction; printed?: number | null; tt: TT }) {
  const row = (k: string, label: ReactNode, v: string, sub?: string) => (
    <tr data-row={k}><th scope="row">{label}</th><td className="r num"><b>{v}</b>{sub ? <span className="tiny muted"> {sub}</span> : null}</td></tr>
  );
  return (
    <div className="group table-wrap">
      <table className="sc-table">
        <caption className="sr-only">{tt('Болжам', 'Прогноз')}</caption>
        <tbody>
          {row('r1', <>{tt('1-рейтинг (Р1)', 'Рейтинг 1 (Р1)')} <Tip k="r" /></>, f1(p.h1?.r), p.h1 ? `ТК ${f1(p.h1.tk)} · РК ${p.h1.rk}` : undefined)}
          {row('r2', tt('2-рейтинг (Р2)', 'Рейтинг 2 (Р2)'), f1(p.h2?.r), p.h2 ? `ТК ${f1(p.h2.tk)} · РК ${p.h2.rk}` : undefined)}
          {row('adm', <>{tt('Рұқсат рейтингі', 'Рейтинг допуска')} <Tip k="adm" /></>, printed != null ? String(printed) : p.admission == null ? '—' : p.partial || !p.complete ? f1(p.admission) : String(roundPl(p.admission)), tt(`кемінде ${GRADING.minAdmission}`, `минимум ${GRADING.minAdmission}`))}
          {p.final != null ? row('fin', <>{tt('Қорытынды', 'Итог')} <Tip k="final" /></>, String(roundPl(p.final)), tt(`емтихан ${f1(p.exam)}`, `экзамен ${f1(p.exam)}`)) : null}
        </tbody>
      </table>
    </div>
  );
}

/** the main question: one average for all remaining weeks, typed or picked from the chips */
function AvgQuestion({ s, typed, left, onFill, tt }: { s: GradeSubject; typed: SubjectTyped; left: number; onFill: (v: number | null) => void; tt: TT }) {
  const cur = uniformAvg(s, typed);
  const [draft, setDraft] = useState<string | null>(null);
  const inputId = useId(), helpId = useId();
  const val = draft ?? (typeof cur === 'number' ? fmtScore(cur) : '');
  const bad = parseTyped(val) === 'invalid';
  return (
    <div className="sc-q" role="group" aria-labelledby={inputId + 'l'}>
      <label className="sc-q-h" id={inputId + 'l'} htmlFor={inputId}>{tt('Қалған сабақтарда орта есеппен қанша балл аласыз?', 'Сколько баллов в среднем получите на оставшихся занятиях?')}</label>
      <p className="tiny muted" id={helpId}>{tt(`${left} апта қалды. Бұл баға барлық бос апталарға бірдей қойылады.`, `Осталось ${left} нед. Эта оценка ставится во все пустые недели сразу.`)}</p>
      <div className="sc-q-row">
        <input className="input num sc-q-in" id={inputId} inputMode="numeric" enterKeyHint="done" autoComplete="off" maxLength={5} placeholder="0–100" value={val}
          aria-describedby={helpId + (bad ? ` ${inputId}e` : '')} aria-invalid={bad || undefined} data-avg-input
          onChange={e => {
            const raw = e.target.value;
            setDraft(raw);
            const v = parseTyped(raw);
            if (v !== 'invalid') onFill(v);
          }}
          onBlur={() => setDraft(null)} />
        <div className="sc-q-chips" role="group" aria-label={tt('Жылдам таңдау', 'Быстрый выбор')}>
          {CHIPS.map(v => <button key={v} type="button" className="chip" aria-pressed={cur === v} data-chip-avg={v} onClick={() => { setDraft(null); onFill(v); }}>{v}</button>)}
        </div>
      </div>
      {bad ? <p className="tiny urgent" id={inputId + 'e'} role="alert">{tt('0-ден 100-ге дейінгі сан жазыңыз.', 'Введите число от 0 до 100.')}</p> : null}
      {cur === 'mixed' ? <p className="tiny muted" data-hint="mixed">{tt('Апталар бөлек өзгертілген. Жаңа баға таңдасаңыз, барлық бос апта соған ауысады.', 'Недели изменены по отдельности. Если выбрать оценку здесь, все пустые недели получат её.')}</p> : null}
    </div>
  );
}

function SubjectCalc({ s, typed, open, toggle, onSet, onFill, onClear }: {
  s: GradeSubject; typed: SubjectTyped; open: boolean; toggle: () => void; onSet: (key: string, v: number | null) => void; onFill: (v: number | null) => void; onClear: () => void;
}) {
  const { tt } = useApp();
  // a «недоп.» while weeks are still empty is set aside (lib/session-calc.ts forCalc): the term counts as running
  const c = useMemo(() => forCalc(s), [s]);
  const pending = c !== s;
  const p = useMemo(() => predict(c, typed), [c, typed]);
  const st = useMemo(() => subjectStatus(s, typed), [s, typed]);
  const base = useMemo(() => ({ minAvg: minAvgForAdmission(c), left: weeksLeft(c), slots: emptySlots(c).length }), [c]);
  const groups = sortedGroups(s.groups.map((g, i) => ({ ...g, gid: groupId(g, i) })));
  const bodyId = `sc-b-${s.name.replace(/[^\p{L}\p{N}]+/gu, '-')}`;
  // the exam column filled in (a mark, «н», a final «недоп.»): the term is over, nothing left to plan
  const closed = !!c.finalControl.trim();
  const ask = base.slots > 0 && !closed;
  return (
    <article className="sc-card" data-subject={s.name} data-open={open || undefined} data-kind={st.kind}>
      <button type="button" className="sc-head" aria-expanded={open} aria-controls={bodyId} onClick={toggle}>
        <SubjectName className="gb-name" raw={s.name} />
        <span className="sc-head-r">
          <Status st={st} typed={p.typedCount > 0} tt={tt} />
          {p.typedCount ? <span className="tiny muted" data-typed={p.typedCount}>{tt('болжам қойылды', 'прогноз введён')}</span> : null}
        </span>
      </button>
      {open ? (
        <div className="sc-body" id={bodyId}>
          {ask ? <AvgQuestion s={s} typed={typed} left={base.left} onFill={onFill} tt={tt} /> : null}
          {pending ? <p className="tiny muted" data-hint="pending">{tt('Platonus қазір «недоп.» деп тұр — бағалар әлі толық емес.', 'В Platonus сейчас «недоп.» — оценки ещё не полные.')}</p> : null}
          <section className="sc-result">
            <Verdict p={p} st={st} minAvg={base.minAvg} left={closed ? 0 : base.left} tt={tt} />
            <ExamNeed p={p} tt={tt} />
            <Numbers p={p} printed={closed && !p.typedCount ? st.admission : null} tt={tt} />
          </section>
          {groups.length ? (
            <details className="sc-adv" id={`${bodyId}-adv`}>
              <summary className="small">{tt('Апта бойынша өзгерту', 'Изменить по неделям')}</summary>
              <p className="tiny muted">{tt('Әр бос аптаға жеке баға жазыңыз. Нақты бағалар өзгермейді; сіздің болжамыңыз үзік сызықпен белгіленеді.', 'Впишите оценку в каждую пустую неделю отдельно. Реальные оценки не меняются; ваш прогноз отмечен пунктиром.')}</p>
              {groups.map(g => {
                const label = kindLabel(g.code, tt);
                return (
                  <div key={g.gid} className="sc-grp" data-group={groupKind(g.code).kind}>
                    <p className="gb-grp-h tiny"><b className="gb-grp-t">{label}</b>{g.teacher ? <span className="muted"> · {g.teacher}</span> : null}</p>
                    <Strip g={g} gid={g.gid} label={label} typed={typed} tt={tt} />
                    <Slots g={g} gid={g.gid} label={label} typed={typed} onSet={onSet} tt={tt} />
                  </div>
                );
              })}
            </details>
          ) : <p className="small muted">{tt('Бұл пәннің апталық журналы жоқ.', 'У этого предмета нет журнала по неделям.')}</p>}
          {p.typedCount ? <button type="button" className="btn ghost sc-clear" onClick={onClear}>{tt('Болжамды тазалау', 'Очистить прогноз')}</button> : null}
        </div>
      ) : null}
    </article>
  );
}

/** the first-visit «how to use it» in three steps; dismissed once per device */
function Steps({ onClose }: { onClose: () => void }) {
  const { tt } = useApp();
  return (
    <section className="sc-steps" id="scSteps" aria-labelledby="scStepsH">
      <h4 className="small sc-h" id="scStepsH">{tt('Қалай қолдану керек', 'Как пользоваться')}</h4>
      <ol className="small">
        <li>{tt('Пәнді таңдаңыз — қауіптілері жоғарыда.', 'Выберите предмет — рискованные вверху.')}</li>
        <li>{tt('Қалған сабақтарға күтетін бағаңызды қойыңыз (мысалы, 70).', 'Поставьте оценку, которую ждёте на оставшихся занятиях (например, 70).')}</li>
        <li>{tt('Емтиханға жіберілетініңізді және емтиханнан қанша керек екенін көресіз.', 'Увидите, допустят ли вас к экзамену и сколько нужно на нём набрать.')}</li>
      </ol>
      <button type="button" className="btn secondary sc-steps-ok" id="scStepsOk" onClick={onClose}>{tt('Түсінікті', 'Понятно')}</button>
    </section>
  );
}

export function SessionCalc({ book, onClose }: { book: Gradebook; onClose: () => void }) {
  const { tt } = useApp();
  const acc = useAccount();
  // no key until /api/me has answered: a signed-in student must never read or write the guest copy meanwhile
  const key = acc.loaded ? storageKey(acc.user?.id, book.year, book.term) : '';
  const [typed, setTypedState] = useState<TermTyped>({});
  const loaded = useRef('');
  const [open, setOpen] = useState<string | null>(null);
  const [hint, setHint] = useState(false);
  // read the device copy once per account/term (the shell is static: never during the server render)
  useEffect(() => {
    if (!key) return;
    const t = setTimeout(() => { setTypedState(load(key)); loaded.current = key; }, 0);
    return () => clearTimeout(t);
  }, [key]);
  useEffect(() => {
    const t = setTimeout(() => { let seen = false; try { seen = window.localStorage.getItem(HINT_KEY) === '1'; } catch { /* blocked: show it */ } setHint(!seen); }, 0);
    return () => clearTimeout(t);
  }, []);
  const closeHint = () => { setHint(false); try { window.localStorage.setItem(HINT_KEY, '1'); } catch { /* kept for this page */ } };
  const update = (fn: (t: TermTyped) => TermTyped) => setTypedState(prev => {
    const next = fn(prev);
    if (key && loaded.current === key) save(key, next);
    return next;
  });
  // where to act first: by the real marks only, so a row never jumps away while the student types
  const subjects = useMemo(() => book.subjects.map((s, i) => ({ s, i, r: STATUS_RANK[subjectStatus(s).kind] })).sort((a, b) => a.r - b.r || a.i - b.i).map(x => x.s), [book.subjects]);
  const any = Object.keys(typed).length > 0;
  return (
    <section className="sc" id="sessCalc" aria-labelledby="scTitle">
      <div className="sc-top">
        <h3 id="scTitle" className="sc-title">{tt('Сессия калькуляторы', 'Калькулятор сессии')} <span className="badge b-sun">{tt('болжам', 'прогноз')}</span></h3>
        <p className="small muted">{tt('Емтиханға жіберілесіз бе және емтиханнан қанша алу керек — осыны есептейді. Нақты бағаларыңыз өзгермейді, жазғаныңыз тек осы құрылғыда қалады.', 'Считает, допустят ли вас к экзамену и сколько на нём нужно набрать. Реальные оценки не меняются, введённое остаётся только на этом устройстве.')}</p>
        {hint ? <Steps onClose={closeHint} /> : null}
        <HowButton id="scHow" />
        <div className="btn-row">
          <button type="button" className="btn" id="scExit" onClick={onClose}>{tt('Журналға қайту', 'Вернуться к журналу')}</button>
          {any ? <button type="button" className="btn ghost" id="scClearAll" onClick={() => update(() => ({}))}>{tt('Барлығын тазалау', 'Очистить всё')}</button> : null}
        </div>
      </div>
      <div className="sc-list">
        {subjects.map(s => (
          <SubjectCalc key={s.name} s={s} typed={typed[s.name] ?? {}} open={open === s.name} toggle={() => setOpen(o => (o === s.name ? null : s.name))}
            onSet={(k, v) => update(t => setTyped(t, s.name, k, v))}
            onFill={v => update(t => { const f = fillRemaining(s, v); const n = clearSubject(t, s.name); return Object.keys(f).length ? { ...n, [s.name]: f } : n; })}
            onClear={() => update(t => clearSubject(t, s.name))} />
        ))}
      </div>
      <p className="tiny muted">{tt('Есеп Platonus журналының ережесімен жасалған, бірақ бұл болжам, ресми баға емес: ±1 балл айырма болуы мүмкін.', 'Расчёт сделан по правилу журнала Platonus, но это прогноз, не официальная оценка: возможна разница ±1 балл.')}</p>
    </section>
  );
}
