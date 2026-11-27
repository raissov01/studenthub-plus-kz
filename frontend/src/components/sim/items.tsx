'use client';
/* Answer inputs of the runner (and their read-only review states): MCQ with the SAT answer eliminator, choose-N,
   TRUE/FALSE/NOT GIVEN, gap (short text), SAT grid-in (numeric), choice from a shared list. Keyboard: an option
   list is a radio group (arrow keys move and select, as native radios do), the eliminator is a separate button
   «C нұсқасын жою». Essay and speaking belong to later slices. */
import { useId, useRef, type KeyboardEvent } from 'react';
import { useApp } from '@/components/app';
import type { AnswerValue, Group, Item, ItemOption } from '@/lib/exam-api';
import { sprInput, toggleEliminated, toggleMulti, wordCount, type Resp } from '@/lib/sim/runner';
import { G, MathText } from './common';

export interface ItemProps {
  item: Item;
  group?: Group;
  resp: Resp;
  disabled?: boolean;
  /** the SAT «ABC» tool is on: every option shows its eliminate button */
  eliminator?: boolean;
  onAnswer: (v: AnswerValue) => void;
  onEliminate: (ids: string[]) => void;
}

export function ItemInput(p: ItemProps) {
  const { tt } = useApp();
  switch (p.item.type) {
    case 'mcq': return <OptionList {...p} options={p.item.data.options ?? []} />;
    case 'mcq_multi': return <MultiList {...p} />;
    case 'tfng': return <Choice3 {...p} values={['TRUE', 'FALSE', 'NOT GIVEN']} />;
    case 'ynng': return <Choice3 {...p} values={['YES', 'NO', 'NOT GIVEN']} />;
    case 'spr': return <GridIn {...p} />;
    case 'gap': return <Gap {...p} />;
    case 'gap_choice':
    case 'match': return <Pick {...p} />;
    default: return <p className="xr-hint">{tt('Бұл сұрақ түрі жақында қосылады.', 'Этот тип вопроса появится скоро.')}</p>;
  }
}

/** radio-group keyboard: arrows move focus and select (like native radios), Home/End jump */
function radioKeys(e: KeyboardEvent<HTMLElement>, ids: string[], cur: number, pick: (i: number) => void) {
  const k = e.key;
  let n = cur;
  if (k === 'ArrowDown' || k === 'ArrowRight') n = (cur + 1) % ids.length;
  else if (k === 'ArrowUp' || k === 'ArrowLeft') n = (cur - 1 + ids.length) % ids.length;
  else if (k === 'Home') n = 0;
  else if (k === 'End') n = ids.length - 1;
  else return;
  e.preventDefault();
  pick(n);
  const group = e.currentTarget.closest('[role="radiogroup"]');
  (group?.querySelectorAll<HTMLElement>('[role="radio"]')[n])?.focus();
}

function OptionList({ item, resp, disabled, eliminator, onAnswer, onEliminate, options }: ItemProps & { options: ItemOption[] }) {
  const { tt } = useApp();
  const label = useId();
  const ids = options.map(o => o.id);
  const sel = typeof resp.value === 'string' ? ids.indexOf(resp.value) : -1;
  return (
    <div className="xr-opts" role="radiogroup" aria-labelledby={label} aria-disabled={disabled || undefined}>
      <span id={label} className="sr">{tt(`${item.number}-сұрақтың жауаптары`, `Ответы на вопрос ${item.number}`)}</span>
      {options.map((o, i) => {
        const checked = resp.value === o.id;
        const elim = resp.eliminated.includes(o.id);
        return (
          <div key={o.id} className={'xr-opt' + (elim ? ' elim' : '')}>
            <button
              type="button" role="radio" className="xr-opt-btn" aria-checked={checked} disabled={disabled}
              tabIndex={checked || (sel < 0 && i === 0) ? 0 : -1}
              aria-label={elim ? `${o.id}: ${o.text} (${tt('жойылған', 'исключён')})` : undefined}
              onClick={() => onAnswer(checked ? null : o.id)}
              onKeyDown={e => radioKeys(e, ids, i, n => onAnswer(ids[n]))}
            >
              <span className="xr-letter" aria-hidden="true">{o.id}</span>
              <span className="xr-opt-text"><MathText text={o.text} /></span>
            </button>
            {eliminator ? (
              <button type="button" className="xr-opt-x" disabled={disabled} aria-pressed={elim}
                aria-label={elim ? tt(`${o.id} нұсқасын қайтару`, `Вернуть вариант ${o.id}`) : tt(`${o.id} нұсқасын жою`, `Исключить вариант ${o.id}`)}
                onClick={() => onEliminate(toggleEliminated(resp.eliminated, o.id))}>
                {elim ? tt('Қайтару', 'Вернуть') : <s aria-hidden="true">{o.id}</s>}
              </button>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

function MultiList({ item, resp, disabled, onAnswer }: ItemProps) {
  const { tt } = useApp();
  const n = item.data.choose_n || 2;
  const cur = Array.isArray(resp.value) ? resp.value : [];
  const label = useId();
  return (
    <div className="xr-opts" role="group" aria-labelledby={label} aria-disabled={disabled || undefined}>
      <span id={label} className="xr-hint" aria-live="polite">{tt(`${cur.length} / ${n} таңдалды`, `Выбрано ${cur.length} / ${n}`)}</span>
      {(item.data.options ?? []).map(o => {
        const on = cur.includes(o.id);
        return (
          <div key={o.id} className="xr-opt">
            <button type="button" role="checkbox" className="xr-opt-btn sq" aria-checked={on} disabled={disabled || (!on && cur.length >= n)}
              onClick={() => { const v = toggleMulti(cur, o.id, n); onAnswer(v.length ? v : null); }}>
              <span className="xr-letter" aria-hidden="true">{on ? <G n="check" s={16} /> : o.id}</span>
              <span className="xr-opt-text"><MathText text={o.text} /></span>
            </button>
          </div>
        );
      })}
    </div>
  );
}

function Choice3({ item, resp, disabled, onAnswer, values }: ItemProps & { values: string[] }) {
  const { tt } = useApp();
  const sel = typeof resp.value === 'string' ? values.indexOf(resp.value) : -1;
  return (
    <div className="xr-tf" role="radiogroup" aria-label={tt(`${item.number}-сұрақ`, `Вопрос ${item.number}`)}>
      {values.map((v, i) => (
        <button key={v} type="button" role="radio" className="xr-opt-btn" aria-checked={resp.value === v} disabled={disabled}
          tabIndex={resp.value === v || (sel < 0 && i === 0) ? 0 : -1}
          onClick={() => onAnswer(resp.value === v ? null : v)}
          onKeyDown={e => radioKeys(e, values, i, n => onAnswer(values[n]))}>
          {v}
        </button>
      ))}
    </div>
  );
}

/** typed answers are sent after a short pause, not on every key (the outbox would fill with one op per letter) */
function useDebounced<T>(fn: (v: T) => void, ms = 600) {
  const t = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  return (v: T, now = false) => {
    clearTimeout(t.current);
    if (now) fn(v); else t.current = setTimeout(() => fn(v), ms);
  };
}

function GridIn({ item, resp, disabled, onAnswer }: ItemProps) {
  const { tt } = useApp();
  const id = useId();
  const send = useDebounced<string>(v => onAnswer(v || null));
  const value = typeof resp.value === 'string' ? resp.value : '';
  return (
    <div className="xr-spr">
      <label htmlFor={id} className="xr-hint">{tt('Жауабыңды енгіз (сан, бөлшек не ондық)', 'Введите ответ (число, дробь или десятичная)')}</label>
      <input
        id={id} key={item.id} className="xr-input tn" inputMode="decimal" autoComplete="off" spellCheck={false} disabled={disabled}
        defaultValue={value} aria-describedby={id + '-h'}
        onChange={e => { const v = sprInput(e.target.value); if (v !== e.target.value) e.target.value = v; send(v); }}
        onBlur={e => send(sprInput(e.target.value), true)}
      />
      <p id={id + '-h'} className="xr-hint">{tt('Ең көбі 5 таңба (минуспен 6): 3.5, -2/3, 12', 'Не больше 5 символов (с минусом 6): 3.5, -2/3, 12')}</p>
    </div>
  );
}

function Gap({ item, resp, disabled, onAnswer }: ItemProps) {
  const { tt } = useApp();
  const id = useId();
  const send = useDebounced<string>(v => onAnswer(v.trim() ? v : null));
  const value = typeof resp.value === 'string' ? resp.value : '';
  const max = item.data.max_words || 0;
  const over = max > 0 && wordCount(value) > max;
  return (
    <div className="xr-spr">
      <label htmlFor={id} className="sr">{tt(`${item.number}-сұрақтың жауабы`, `Ответ на вопрос ${item.number}`)}</label>
      <input id={id} key={item.id} className="xr-input" autoComplete="off" autoCapitalize="off" spellCheck={false} disabled={disabled}
        defaultValue={value} placeholder={String(item.number)}
        onChange={e => send(e.target.value)} onBlur={e => send(e.target.value, true)} />
      {over ? <p className="xr-hint warn" role="status">{tt(`${max} сөзден көп (ескерту ғана)`, `Больше ${max} слов (только предупреждение)`)}</p> : null}
    </div>
  );
}

function Pick({ item, group, resp, disabled, onAnswer }: ItemProps) {
  const { tt } = useApp();
  const id = useId();
  const options = item.data.options?.length ? item.data.options : group?.shared_options ?? [];
  return (
    <div className="xr-spr">
      <label htmlFor={id} className="sr">{tt(`${item.number}-сұрақтың жауабы`, `Ответ на вопрос ${item.number}`)}</label>
      <select id={id} className="xr-select" disabled={disabled} value={typeof resp.value === 'string' ? resp.value : ''} onChange={e => onAnswer(e.target.value || null)}>
        <option value="">{tt('Таңдаңыз', 'Выберите')}</option>
        {options.map(o => <option key={o.id} value={o.id}>{o.id} — {o.text}</option>)}
      </select>
    </div>
  );
}
