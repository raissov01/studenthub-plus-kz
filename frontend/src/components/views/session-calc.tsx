'use client';
/* «Сессия калькуляторы»: the gradebook in what-if mode (lib/session-calc.ts). A subject at a time: its groups with the
   real marks read-only and the empty weeks as number fields; the predicted Р1, Р2, admission and «what do I need on the
   exam» follow every keystroke. The typed marks stay on this device (localStorage per account, year and term) and are
   never sent anywhere; leaving the mode shows the normal gradebook again. */
import { useEffect, useMemo, useRef, useState } from 'react';
import { useApp, type App } from '@/components/app';
import { SubjectName } from '@/components/views/subject-name';
import { useAccount } from '@/lib/account';
import { band, cellOf, FIRST_HALF, groupKind, sortedGroups, WEEKS, type GroupKind } from '@/lib/gradebook';
import type { Gradebook, GradeGroup, GradeSubject } from '@/lib/platonus-view';
import { fmtScore, GRADING } from '@/lib/scores';
import {
  cleanTyped, clearSubject, emptyWeeks, groupId, parseTyped, predict, roundPl, setTyped, slotKey, storageKey,
  type Prediction, type SubjectTyped, type TermTyped,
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

function Status({ p, tt }: { p: Prediction; tt: TT }) {
  if (p.admission == null) return <span className="badge" data-status="none">{tt('Баға жоқ', 'Оценок нет')}</span>;
  if (p.partial) return <span className="badge b-sky" data-status="partial">{tt(`Р ${f1(p.admission)} · бір кезең ғана`, `Р ${f1(p.admission)} · только один период`)}</span>;
  if (!p.complete) return <span className="badge b-sky" data-status="open">{tt(`Р ${f1(p.admission)} · ${p.open} апта бос`, `Р ${f1(p.admission)} · ${p.open} нед. пусто`)}</span>;
  return p.admitted
    ? <span className="badge sc-ok" data-status="admitted">{tt(`Рұқсат ${roundPl(p.admission)} · жіберіледі`, `Допуск ${roundPl(p.admission)} · допущен`)}</span>
    : <span className="badge sc-bad" data-status="not-admitted">{tt(`Рұқсат ${roundPl(p.admission)} · жіберілмейді`, `Допуск ${roundPl(p.admission)} · не допущен`)}</span>;
}

/** the predicted numbers of a subject */
function Result({ p, tt }: { p: Prediction; tt: TT }) {
  const row = (k: string, label: string, v: string, sub?: string) => (
    <tr data-row={k}><th scope="row">{label}</th><td className="r num"><b>{v}</b>{sub ? <span className="tiny muted"> {sub}</span> : null}</td></tr>
  );
  return (
    <section className="sc-result" aria-live="polite">
      <div className="group table-wrap">
        <table className="sc-table">
          <caption className="sr-only">{tt('Болжам', 'Прогноз')}</caption>
          <tbody>
            {row('r1', 'Р1', f1(p.h1?.r), p.h1 ? `ТК ${f1(p.h1.tk)} · РК ${p.h1.rk}` : undefined)}
            {row('r2', 'Р2', f1(p.h2?.r), p.h2 ? `ТК ${f1(p.h2.tk)} · РК ${p.h2.rk}` : undefined)}
            {row('adm', tt('Рұқсат рейтингі', 'Рейтинг допуска'), p.admission == null ? '—' : p.partial || !p.complete ? f1(p.admission) : String(roundPl(p.admission)), tt(`кемінде ${GRADING.minAdmission}`, `минимум ${GRADING.minAdmission}`))}
            {p.final != null ? row('fin', tt('Қорытынды', 'Итог'), String(roundPl(p.final)), tt(`емтихан ${f1(p.exam)}`, `экзамен ${f1(p.exam)}`)) : null}
          </tbody>
        </table>
      </div>
      {p.admitted === false ? (
        <p className="small sc-warn" role="status">{tt(`Емтиханға жіберілу үшін рұқсат рейтингі кемінде ${GRADING.minAdmission} болуы керек: бос апталарға жоғарырақ баға жазып көріңіз.`, `Для допуска к экзамену нужен рейтинг не меньше ${GRADING.minAdmission}: попробуйте оценки повыше в пустых неделях.`)}</p>
      ) : null}
      {!p.partial && !p.complete && p.admission != null ? <p className="tiny muted" data-hint="open">{tt(`Семестр әлі бітпеген: ${p.open} аптаның бағасы жоқ. Рұқсат қазіргі бағалармен есептелді, ол әлі өзгереді. Бос апталарға болжам баға жазсаңыз, нақты рұқсат шығады.`, `Семестр ещё идёт: у ${p.open} нед. нет оценок. Допуск посчитан по текущим оценкам и ещё изменится. Впишите прогноз в пустые недели — появится итоговый допуск.`)}</p> : null}
      {p.partial ? <p className="tiny muted">{tt('Екінші кезеңге баға жазсаңыз, рұқсат рейтингі шығады.', 'Впишите оценки во второй период — появится рейтинг допуска.')}</p> : null}
      {p.need ? (
        <>
          <h4 className="small sc-h">{tt('Емтиханнан қанша керек', 'Сколько нужно на экзамене')}</h4>
          <ul className="sc-need" data-need>
            {p.need.map(n => (
              <li key={n.letter} data-letter={n.letter} className={n.need == null ? 'muted' : undefined}>
                <b>{n.letter}</b> <span className="num">{n.need == null ? tt('жетпейді', 'недостижимо') : `≥ ${fmtScore(n.need)}`}</span>
              </li>
            ))}
          </ul>
          {p.reach ? <p className="small">{tt(`Ең жақын қолжетімді баға — ${p.reach.letter}: емтиханнан кемінде ${fmtScore(p.reach.need)}.`, `Ближайшая достижимая оценка — ${p.reach.letter}: на экзамене не меньше ${fmtScore(p.reach.need)}.`)}</p> : null}
        </>
      ) : null}
    </section>
  );
}

function SubjectCalc({ s, typed, open, toggle, onSet, onClear }: {
  s: GradeSubject; typed: SubjectTyped; open: boolean; toggle: () => void; onSet: (key: string, v: number | null) => void; onClear: () => void;
}) {
  const { tt } = useApp();
  const p = useMemo(() => predict(s, typed), [s, typed]);
  const groups = sortedGroups(s.groups.map((g, i) => ({ ...g, gid: groupId(g, i) })));
  const bodyId = `sc-b-${s.name.replace(/[^\p{L}\p{N}]+/gu, '-')}`;
  return (
    <article className="sc-card" data-subject={s.name} data-open={open || undefined}>
      <button type="button" className="sc-head" aria-expanded={open} aria-controls={bodyId} onClick={toggle}>
        <SubjectName className="gb-name" raw={s.name} />
        <span className="sc-head-r">
          <Status p={p} tt={tt} />
          {p.typedCount ? <span className="tiny muted" data-typed={p.typedCount}>{tt(`${p.typedCount} болжам баға`, `прогнозных оценок: ${p.typedCount}`)}</span> : null}
        </span>
      </button>
      {open ? (
        <div className="sc-body" id={bodyId}>
          {groups.length ? groups.map(g => {
            const label = kindLabel(g.code, tt);
            return (
              <div key={g.gid} className="sc-grp" data-group={groupKind(g.code).kind}>
                <p className="gb-grp-h tiny"><b className="gb-grp-t">{label}</b>{g.teacher ? <span className="muted"> · {g.teacher}</span> : null}</p>
                <Strip g={g} gid={g.gid} label={label} typed={typed} tt={tt} />
                <Slots g={g} gid={g.gid} label={label} typed={typed} onSet={onSet} tt={tt} />
              </div>
            );
          }) : <p className="small muted">{tt('Бұл пәннің апталық журналы жоқ.', 'У этого предмета нет журнала по неделям.')}</p>}
          <Result p={p} tt={tt} />
          {p.typedCount ? <button type="button" className="btn ghost sc-clear" onClick={onClear}>{tt('Пәнді тазалау', 'Очистить предмет')}</button> : null}
        </div>
      ) : null}
    </article>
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
  // read the device copy once per account/term (the shell is static: never during the server render)
  useEffect(() => {
    if (!key) return;
    const t = setTimeout(() => { setTypedState(load(key)); loaded.current = key; }, 0);
    return () => clearTimeout(t);
  }, [key]);
  const update = (fn: (t: TermTyped) => TermTyped) => setTypedState(prev => {
    const next = fn(prev);
    if (key && loaded.current === key) save(key, next);
    return next;
  });
  const any = Object.keys(typed).length > 0;
  return (
    <section className="sc" id="sessCalc" aria-labelledby="scTitle">
      <div className="sc-top">
        <h3 id="scTitle" className="sc-title">{tt('Сессия калькуляторы', 'Калькулятор сессии')} <span className="badge b-sun">{tt('болжам', 'прогноз')}</span></h3>
        <p className="small muted">{tt('Пәнді ашып, бос апталарға болжамды баға (0–100) жазыңыз: Р1, Р2, рұқсат рейтингі және емтиханға қажет балл бірден есептеледі. Нақты бағалар өзгермейді. Жазғаныңыз тек осы құрылғыда сақталады.', 'Откройте предмет и впишите предполагаемые оценки (0–100) в пустые недели: Р1, Р2, рейтинг допуска и нужный балл на экзамене пересчитаются сразу. Реальные оценки не меняются. Введённое хранится только на этом устройстве.')}</p>
        <div className="btn-row">
          <button type="button" className="btn" id="scExit" onClick={onClose}>{tt('Журналға қайту', 'Вернуться к журналу')}</button>
          {any ? <button type="button" className="btn ghost" id="scClearAll" onClick={() => update(() => ({}))}>{tt('Барлығын тазалау', 'Очистить всё')}</button> : null}
        </div>
      </div>
      <div className="sc-list">
        {book.subjects.map(s => (
          <SubjectCalc key={s.name} s={s} typed={typed[s.name] ?? {}} open={open === s.name} toggle={() => setOpen(o => (o === s.name ? null : s.name))}
            onSet={(k, v) => update(t => setTyped(t, s.name, k, v))} onClear={() => update(t => clearSubject(t, s.name))} />
        ))}
      </div>
      <p className="tiny muted">{tt('Есеп Platonus журналының ережесімен жасалған, бірақ бұл болжам, ресми баға емес: ±1 балл айырма болуы мүмкін.', 'Расчёт сделан по правилу журнала Platonus, но это прогноз, не официальная оценка: возможна разница ±1 балл.')}</p>
    </section>
  );
}
