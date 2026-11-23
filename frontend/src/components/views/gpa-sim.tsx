'use client';
/* «Симулятор» inside the GPA calculator: what-if for this semester, target mode, retake effect and the student's own
   threshold chip. All maths is in lib/gpa-sim.ts; the state (AppState.gpaSim) stays on this device. */
import { useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { clears, currentStanding, fromTranscript, LETTERS, project, retakeEffect, solveTarget, toLetter, type GpaSim } from '@/lib/gpa-sim';
import { usePlatonusData } from '@/lib/platonus-data';
import { transcriptForGpa } from '@/lib/platonus-view';
import { update } from '@/lib/store';

const fmt = (x: number | null) => (x == null ? '—' : x.toFixed(2));
const sign = (d: number) => (d > 0 ? '+' : d < 0 ? '−' : '±') + Math.abs(d).toFixed(2);
const patch = (f: (g: GpaSim) => void) => update(s => { f(s.gpaSim); });

/** a letter (A, B+…) or a 0–100 score; a score is stored as its letter. Free text while typing, committed on blur. */
export function GradeInput({ value, onCommit, label, width = 78 }: { value: string; onCommit: (letter: string) => void; label: string; width?: number }) {
  const [draft, setDraft] = useState(value);
  const [bad, setBad] = useState(false);
  const focus = useRef(false);
  useEffect(() => { if (!focus.current) setDraft(value); }, [value]);
  const commit = () => {
    focus.current = false;
    const l = toLetter(draft);
    if (l == null) { setBad(draft.trim() !== ''); setDraft(value); return; }
    setBad(false); setDraft(l); if (l !== value) onCommit(l);
  };
  return (
    <>
      <input className="input num" style={{ width, flex: 'none' }} list="gpaLetters" autoComplete="off" autoCapitalize="characters" aria-label={label} aria-invalid={bad || undefined}
        value={draft} onFocus={() => { focus.current = true; }} onChange={e => { setDraft(e.target.value); setBad(false); }} onBlur={commit}
        onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur(); }} />
    </>
  );
}

/** a number typed as text, committed on blur; '' = null */
function NumField({ id, label, value, placeholder, disabled, onCommit, decimal = false, max }: {
  id: string; label: string; value: number | null; placeholder?: string; disabled?: boolean; decimal?: boolean; max: number; onCommit: (n: number | null) => void;
}) {
  const [draft, setDraft] = useState(value == null ? '' : String(value));
  const focus = useRef(false);
  useEffect(() => { if (!focus.current) setDraft(value == null ? '' : String(value)); }, [value]);
  const commit = () => {
    focus.current = false;
    const raw = draft.trim().replace(',', '.');
    if (!raw) { onCommit(null); return; }
    const v = decimal ? parseFloat(raw) : parseInt(raw, 10);
    if (Number.isFinite(v)) onCommit(Math.max(0, Math.min(max, v))); else setDraft(value == null ? '' : String(value));
  };
  return (
    <div className="field"><label htmlFor={id}>{label}</label>
      <input className="input num" id={id} type="text" inputMode={decimal ? 'decimal' : 'numeric'} autoComplete="off" disabled={disabled} placeholder={placeholder}
        value={draft} onFocus={() => { focus.current = true; }} onChange={e => setDraft(e.target.value)} onBlur={commit}
        onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur(); }} /></div>
  );
}

export function GpaSimulator() {
  const { S, ui, tt, setUi, lang } = useApp();
  const manual = S.gpaSim;
  const plan = S.gpaPlan;
  // the transcript of a connected Platonus account is the starting point; what the student typed wins over it
  const pl = usePlatonusData(lang);
  const plat = fromTranscript(transcriptForGpa(pl.data?.data.transcript?.data) ?? { gpa: null, credits: 0 });
  const fromPlat = plat.sim.gpa != null || (plat.sim.credits ?? 0) > 0;
  const sim: GpaSim = fromPlat
    ? { ...manual, gpa: manual.gpa ?? plat.sim.gpa, credits: manual.credits ?? (plat.sim.credits || null), ...(manual.past.length ? {} : { past: plat.sim.past, usePast: plat.sim.usePast }) }
    : manual;
  const st = currentStanding(sim, S.profile);
  const computed = sim.usePast && sim.past.length > 0;
  const pr = project(st, plan.map(x => ({ cr: x.cr, g: x.g })));
  const clear = clears(pr.newGpa, sim.threshold);
  const planCr = pr.semCredits;
  const target = ui.target || 3.5;
  const remaining = planCr > 0 ? planCr : ui.nextCr || 15;
  const tg = solveTarget(st, target, remaining, plan);
  const rt = sim.retake && sim.past[sim.retake.i] ? sim.retake : null;
  const rEff = rt ? retakeEffect(sim.past, rt.i, rt.l) : null;
  const lowest = sim.past.reduce((m, s, i) => (!sim.past[m] || (toLetter(s.l) ?? 'A') > (toLetter(sim.past[m].l) ?? 'A') ? i : m), 0);

  return (
    <>
      <datalist id="gpaLetters">{LETTERS.map(l => <option key={l} value={l} />)}</datalist>
      <section className="section" id="gpaSim">
        <SectionHead title={tt('Симулятор', 'Симулятор')} />
        <p className="tiny muted">{tt('Не болса, егер… Бағаларды өзгертіп, жиынтық GPA қалай өзгеретінін көріңіз. Деректер тек осы құрылғыда.', 'Что будет, если… Меняйте оценки и смотрите, как изменится накопительный GPA. Данные только на этом устройстве.')}</p>

        <div className="card">
          <h3>{tt('Қазіргі жағдай', 'Текущее положение')}</h3>
          <div className="grid-2">
            <NumField id="gsGpa" label={tt('Жиынтық GPA', 'Накопительный GPA')} decimal max={4} value={computed ? st.gpa : manual.gpa}
              placeholder={plat.sim.gpa != null ? plat.sim.gpa.toFixed(2) : S.profile.gpa == null ? '3.25' : S.profile.gpa.toFixed(2)} disabled={computed} onCommit={v => patch(g => { g.gpa = v; })} />
            <NumField id="gsCr" label={tt('Жиналған кредит', 'Набрано кредитов')} max={1000} value={computed ? st.credits : manual.credits}
              placeholder={String(plat.sim.credits || S.profile.credits || 60)} disabled={computed} onCommit={v => patch(g => { g.credits = v == null ? null : Math.round(v); })} />
          </div>
          <p className="tiny muted" id="gsSrc">{computed ? tt('GPA мен кредит төмендегі өткен пәндерден есептелді.', 'GPA и кредиты посчитаны из списка прошлых предметов ниже.')
            : fromPlat ? tt('Бос өрістер Platonus транскриптінен алынды; өзіңіз жазсаңыз, сіздікі басым.', 'Пустые поля взяты из транскрипта Platonus; то, что вы введёте, главнее.')
              : tt('Бос қалдырсаңыз, профильдегі мән алынады.', 'Если оставить пустым, берётся значение из профиля.')}</p>
          <div>
            <h4 className="row-title" style={{ margin: '8px 0' }}>{tt('Өткен пәндер (қосымша)', 'Прошлые предметы (необязательно)')}{sim.past.length ? <span className="badge b-sun" style={{ marginInlineStart: 8 }}>{sim.past.length}</span> : null}</h4>
            <div className="group">{sim.past.map((x, i) => (
              <div key={i} className="row" style={{ gap: 8 }}>
                <input className="input" style={{ flex: 1, minWidth: 0 }} aria-label={tt('Өткен пән', 'Прошлый предмет')} placeholder={tt('Пән атауы', 'Название предмета')} value={x.n}
                  onChange={e => patch(g => { if (g.past[i]) g.past[i].n = e.target.value; })} />
                <input className="input num" style={{ width: 64, flex: 'none' }} type="number" min="1" max="30" aria-label={tt('Кредит', 'Кредиты')} value={x.cr}
                  onChange={e => patch(g => { if (g.past[i]) g.past[i].cr = Math.max(0, parseInt(e.target.value, 10) || 0); })} />
                <GradeInput value={x.l} label={tt('Баға', 'Оценка')} onCommit={l => patch(g => { if (g.past[i]) g.past[i].l = l; })} />
                <button className="icon-btn" type="button" style={{ color: 'var(--muted)', flex: 'none' }} aria-label={tt('Жою', 'Удалить')}
                  onClick={() => patch(g => { g.past.splice(i, 1); if (!g.past.length) g.usePast = false; g.retake = null; })}><Icon n="x" s={18} /></button>
              </div>
            ))}</div>
            <div className="card-row" style={{ gap: 8, flexWrap: 'wrap', marginTop: 8 }}>
              <button className="btn secondary" type="button" id="gsPastAdd" onClick={() => patch(g => { g.past.push({ n: '', cr: 5, l: 'B' }); })}><Icon n="plus" s={18} /> {tt('Пән қосу', 'Добавить предмет')}</button>
              {sim.past.length ? (
                <label className="row-title" style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                  <input type="checkbox" checked={sim.usePast} onChange={e => patch(g => { g.usePast = e.target.checked; })} />
                  {tt('GPA-ды осы тізімнен есептеу', 'Считать GPA из этого списка')}
                </label>
              ) : null}
            </div>
          </div>
        </div>

        <div className="card" aria-live="polite">
          <h3>{tt('Осы семестр: не болса', 'Этот семестр: что если')}</h3>
          {plan.length ? (
            <>
              <div className="grid-2">
                <div><span className="eyebrow">{tt('Семестр GPA', 'GPA семестра')}</span><div className="big-num num" id="gsSem">{fmt(pr.semGpa)}</div></div>
                <div><span className="eyebrow">{tt('Жаңа жиынтық GPA', 'Новый накопительный GPA')}</span><div className="big-num num" id="gsNew" style={{ color: 'var(--sky)' }}>{fmt(pr.newGpa)}</div></div>
              </div>
              <p className="num" id="gsDelta">
                {pr.delta == null ? tt('Өзгерісті көру үшін ағымдағы GPA мен кредитті көрсетіңіз.', 'Укажите текущий GPA и кредиты, чтобы увидеть изменение.')
                  : <b style={{ color: pr.delta < 0 ? 'var(--bad)' : 'var(--ok)' }}>{pr.delta > 0 ? '↑ ' : pr.delta < 0 ? '↓ ' : '= '}{sign(pr.delta)}</b>}
                {' '}<span className="tiny muted">{tt(`${pr.semCredits} кредит · барлығы ${pr.newCredits}`, `${pr.semCredits} кредитов · всего ${pr.newCredits}`)}</span>
              </p>
              <p className="tiny muted">{tt('Пәндер мен бағаларды жоғарыдағы «Осы сессиядағы пәндер» тізімінде өзгертіңіз: әріп (B+) немесе балл (0–100) жазуға болады.', 'Предметы и оценки меняются в списке «Дисциплины этой сессии» выше: можно ввести букву (B+) или балл (0–100).')}</p>
            </>
          ) : <p className="muted">{tt('Алдымен жоғарыда осы сессиядағы пәндерді қосыңыз.', 'Сначала добавьте предметы этой сессии выше.')}</p>}
          <div className="grid-2">
            <NumField id="gsThr" label={tt('Менің шегім (өзім қоямын)', 'Мой порог (задаю сам)')} decimal max={4} value={sim.threshold} placeholder={tt('мыс., 3.0', 'напр., 3.0')} onCommit={v => patch(g => { g.threshold = v; })} />
            <div className="field"><span className="lbl">{tt('Нәтиже', 'Результат')}</span>
              <div id="gsThrState" className="chips">{clear == null
                ? <span className="chip" style={{ cursor: 'default' }}>{tt('Шек көрсетілмеген', 'Порог не задан')}</span>
                : <span className="chip" style={{ cursor: 'default', borderColor: clear ? 'var(--ok)' : 'var(--bad)', color: clear ? 'var(--ok)' : 'var(--bad)' }}>
                  {clear ? tt(`${fmt(sim.threshold)} шегінен өтеді`, `Проходит порог ${fmt(sim.threshold)}`) : tt(`${fmt(sim.threshold)} шегіне жетпейді`, `Не дотягивает до порога ${fmt(sim.threshold)}`)}</span>}</div></div>
          </div>
          <p className="tiny muted">{tt('Шәкіртақы мен грант шектері университет пен жылға қарай өзгереді — қолданбада жазылмаған. Өз шегіңізді университеттен біліп, осында енгізіңіз.', 'Пороги стипендий и грантов зависят от университета и года, в приложении их нет. Узнайте свой порог в университете и введите его здесь.')}</p>
        </div>

        <div className="card" aria-live="polite">
          <h3>{tt('Мақсатты GPA', 'Целевой GPA')}</h3>
          <div className="grid-2">
            <NumField id="gTarget" label={tt('Мақсат', 'Цель')} decimal max={4} value={target} onCommit={v => setUi({ target: v ?? 3.5 })} />
            {planCr > 0
              ? <div className="field"><span className="lbl">{tt('Қалған кредит', 'Оставшиеся кредиты')}</span><span className="num" id="gNext">{planCr}</span><span className="tiny muted">{tt('осы сессиядағы пәндерден', 'из предметов этой сессии')}</span></div>
              : <NumField id="gNext" label={tt('Алдағы кредиттер', 'Предстоящие кредиты')} max={200} value={ui.nextCr || 15} onCommit={v => { if (v && v > 0) setUi({ nextCr: Math.round(v) }); }} />}
          </div>
          <p id="gsTarget">{tg.status === 'nocredits' ? tt('Кредит санын көрсетіңіз.', 'Укажите число кредитов.')
            : tg.status === 'met' ? tt('Мақсатқа жеттіңіз — тіпті ең төмен бағамен де сақталады. Деңгейді ұстаңыз.', 'Цель уже достигнута — даже при самых низких оценках. Держите уровень.')
              : tg.status === 'unreachable' ? tt(`Қол жетпейді: ${remaining} кредитте ${target.toFixed(2)}-ге жету үшін орташа ${tg.need.toFixed(2)} керек, ал максимум 4.00. Барлығы «A» болса да ең көбі ${tg.maxGpa.toFixed(2)}.`, `Недостижимо: за ${remaining} кредитов для ${target.toFixed(2)} нужен средний ${tg.need.toFixed(2)}, а максимум 4.00. Даже со всеми «A» выйдет ${tg.maxGpa.toFixed(2)}.`)
                : <>{tt(`${remaining} кредитте орташа `, `На ${remaining} кредитов нужен средний балл `)}<b className="num">{tg.need.toFixed(2)}</b>{tt(' керек — әр пәннен кемінде ', ' — то есть минимум ')}<b>{tg.letter}</b>{tt('.', ' по каждому предмету.')}</>}</p>
          {tg.status === 'ok' && plan.length ? (
            <p className="tiny muted">{tg.below.length
              ? tt(`Қазіргі болжам бойынша ${tg.letter}-тан төмен: ${tg.below.join(', ')}. Орташа есеп: біреуін төмен алсаңыз, басқасын жоғары алу керек.`, `По текущему прогнозу ниже ${tg.letter}: ${tg.below.join(', ')}. Это среднее: если где-то ниже, в другом нужно выше.`)
              : tt(`Барлық пән болжамы ${tg.letter} немесе жоғары — мақсатқа сай.`, `Прогноз по всем предметам ${tg.letter} или выше — цель выполнима.`)}</p>
          ) : null}
        </div>

        <div className="card" aria-live="polite">
          <h3>{tt('Қайта тапсыру әсері', 'Эффект пересдачи')}</h3>
          {sim.past.length ? (
            <>
              <div className="grid-2">
                <div className="field"><label htmlFor="gsRetSub">{tt('Қай пән', 'Какой предмет')}</label>
                  <select className="input" id="gsRetSub" value={rt ? rt.i : lowest} onChange={e => patch(g => { g.retake = { i: +e.target.value, l: g.retake?.l ?? 'B' }; })}>
                    {sim.past.map((x, i) => <option key={i} value={i}>{(x.n || tt('Атаусыз', 'Без названия')) + ' · ' + x.l}</option>)}</select></div>
                <div className="field"><label htmlFor="gsRetNew">{tt('Жаңа баға', 'Новая оценка')}</label>
                  <GradeInput value={rt ? rt.l : 'B'} label={tt('Жаңа баға', 'Новая оценка')} width={96} onCommit={l => patch(g => { g.retake = { i: g.retake?.i ?? lowest, l }; })} /></div>
              </div>
              {rEff ? <p id="gsRetRes">{tt('Жиынтық GPA: ', 'Накопительный GPA: ')}<b className="num">{fmt(rEff.before)}</b> → <b className="num">{fmt(rEff.after)}</b>{rEff.delta != null ? <> <b className="num" style={{ color: rEff.delta < 0 ? 'var(--bad)' : 'var(--ok)' }}>({sign(rEff.delta)})</b></> : null}</p>
                : <p className="tiny muted">{tt('Пәнді және жаңа бағаны таңдаңыз.', 'Выберите предмет и новую оценку.')}</p>}
              <p className="tiny muted">{tt('Қайта тапсырылған баға ескісін ауыстырады деп есептелді; кредит саны өзгермейді. Университет ережесі өзгеше болуы мүмкін.', 'Считается, что новая оценка заменяет старую, число кредитов не меняется. Правила вуза могут отличаться.')}</p>
            </>
          ) : <p className="muted">{tt('Қайта тапсыруды есептеу үшін «Өткен пәндер» тізіміне пән қосыңыз.', 'Чтобы посчитать пересдачу, добавьте предметы в список «Прошлые предметы».')}</p>}
        </div>
      </section>
    </>
  );
}
