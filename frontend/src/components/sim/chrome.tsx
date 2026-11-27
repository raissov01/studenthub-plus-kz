'use client';
/* Exam chrome: the timer, the question navigator (grid, legend, counts), the modal/sheet frame with a focus trap,
   the display settings sheet (S27), the review screen (S14), the time-up modal (S18), the offline banner (S19)
   and the «continued in another tab» lock. */
import Link from 'next/link';
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { update } from '@/lib/store';
import { formatClock, isWarning } from '@/lib/sim/clock';
import { moveIndex, type Cell, type Counts } from '@/lib/sim/runner';
import type { Contrast, Display, TextSize } from '@/lib/sim/settings';
import { G } from './common';

/* ---------- timer ---------- */
export function Timer({ ms, exam, hidden, canHide, onToggle }: { ms: number | null; exam: string; hidden: boolean; canHide: boolean; onToggle: () => void }) {
  const { tt } = useApp();
  if (ms === null) return <span />;
  const warn = isWarning(ms, exam);
  // the warning forces the timer visible even when hidden (design.md «Timer»)
  const showHidden = hidden && !warn;
  return (
    <div className={'xr-timer' + (warn ? ' warn' : '') + (showHidden ? ' hidden' : '')}>
      <G n="clock" />
      {/* role=timer has an implicit aria-live=off: the screen reader hears only the separate warnings */}
      <span className="t tn" role="timer" aria-label={tt('Қалған уақыт', 'Осталось времени')}>
        {showHidden ? tt('Таймер жасырулы', 'Таймер скрыт') : formatClock(ms)}
      </span>
      {canHide && !warn ? (
        <button type="button" className="xr-pill" onClick={onToggle} aria-pressed={hidden}>
          {hidden ? tt('Көрсету', 'Показать') : tt('Жасыру', 'Скрыть')}
        </button>
      ) : null}
    </div>
  );
}

/* ---------- navigator ---------- */
export function NavGrid({ cells, onPick, cols = 5, review = false, label }: { cells: Cell[]; onPick: (i: number) => void; cols?: number; review?: boolean; label: string }) {
  const { tt } = useApp();
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const cur = Math.max(0, cells.findIndex(c => c.current));
  // the roving tab stop follows the current question until the student moves it with the arrows
  const [moved, setMoved] = useState<{ at: number; to: number } | null>(null);
  const focus = moved && moved.at === cur ? moved.to : cur;
  const setFocus = (to: number) => setMoved({ at: cur, to });
  const key = (e: KeyboardEvent, i: number) => {
    const live = e.currentTarget.closest('ul');
    const c = review && live ? Math.max(1, Math.round(live.clientWidth / ((refs.current[0]?.offsetWidth || 46) + 10))) : cols;
    const n = moveIndex(i, e.key, cells.length, c);
    if (n === i && !['ArrowRight', 'ArrowLeft', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(e.key)) return;
    e.preventDefault();
    setFocus(n);
    refs.current[n]?.focus();
  };
  return (
    <ul className="xr-grid" aria-label={label}>
      {cells.map((c, i) => {
        const state = [c.answered ? tt('жауап берілді', 'есть ответ') : tt('жауапсыз', 'без ответа'), c.flagged ? tt('белгіленген', 'отмечен') : '', c.current ? tt('қазіргі', 'текущий') : '']
          .filter(Boolean).join(', ');
        return (
          <li key={c.itemId}>
            <button
              ref={el => { refs.current[i] = el; }}
              type="button" tabIndex={i === focus ? 0 : -1}
              className={'xr-cell tn' + (c.answered ? ' ans' : '') + (c.current ? ' cur' : '')}
              aria-current={c.current ? 'step' : undefined}
              aria-label={tt(`Сұрақ ${c.number}, ${state}`, `Вопрос ${c.number}, ${state}`)}
              onClick={() => onPick(i)} onKeyDown={e => key(e, i)}
            >
              {c.number}
              {c.flagged ? <span className="fl" aria-hidden="true"><G n="flag" s={10} /></span> : null}
            </button>
          </li>
        );
      })}
    </ul>
  );
}

export function Legend() {
  const { tt } = useApp();
  return (
    <ul className="xr-legend">
      <li><i className="l-ans" />{tt('Жауап берілді', 'Есть ответ')}</li>
      <li><i className="l-un" />{tt('Жауапсыз', 'Без ответа')}</li>
      <li><i className="l-cur" />{tt('Қазіргі', 'Текущий')}</li>
      <li><i className="l-fl" />{tt('Қарауға белгіленген', 'Отмечен для проверки')}</li>
    </ul>
  );
}

export function CountsLine({ c }: { c: Counts }) {
  const { tt } = useApp();
  return <p className="xr-counts tn">{tt(`${c.answered} жауап · ${c.flagged} белгі · ${c.unanswered} жауапсыз`, `${c.answered} ответов · ${c.flagged} отметок · ${c.unanswered} без ответа`)}</p>;
}

/* ---------- modal / sheet with a focus trap ---------- */
const FOCUSABLE = 'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';
export function Modal({ label, onClose, children, center = false, labelledBy }: { label?: string; labelledBy?: string; onClose?: () => void; children: ReactNode; center?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    const box = ref.current;
    const first = box?.querySelector<HTMLElement>('[data-autofocus]') ?? box?.querySelector<HTMLElement>(FOCUSABLE);
    (first ?? box)?.focus();
    return () => { if (prev?.isConnected) prev.focus(); };
  }, []);
  const key = (e: KeyboardEvent) => {
    if (e.key === 'Escape') { e.stopPropagation(); if (onClose) onClose(); return; }
    if (e.key !== 'Tab' || !ref.current) return;
    const els = [...ref.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(el => el.offsetParent !== null || el === document.activeElement);
    if (!els.length) { e.preventDefault(); return; }
    const a = els[0], b = els[els.length - 1];
    if (e.shiftKey && document.activeElement === a) { e.preventDefault(); b.focus(); }
    else if (!e.shiftKey && document.activeElement === b) { e.preventDefault(); a.focus(); }
  };
  return (
    <div className={'xr-scrim' + (center ? ' xr-modal' : '')} onMouseDown={e => { if (e.target === e.currentTarget && onClose) onClose(); }}>
      <div ref={ref} className="xr-sheet" role="dialog" aria-modal="true" aria-label={label} aria-labelledby={labelledBy} tabIndex={-1} onKeyDown={key}>
        {children}
      </div>
    </div>
  );
}

export function SheetHead({ title, onClose, id }: { title: string; onClose: () => void; id?: string }) {
  const { tt } = useApp();
  return (
    <div className="xr-sheet-head">
      <h2 id={id}>{title}</h2>
      <button type="button" className="xr-x" onClick={onClose} aria-label={tt('Жабу', 'Закрыть')}><G n="x" /></button>
    </div>
  );
}

/* ---------- display settings (S27) ---------- */
export function SettingsSheet({ value, onChange, onClose }: { value: Display; onChange: (d: Display) => void; onClose: () => void }) {
  const { tt, lang } = useApp();
  const contrasts: [Contrast, string][] = [['std', tt('Стандарт', 'Стандарт')], ['wob', tt('Ақ / қара', 'Белый / чёрный')], ['yob', tt('Сары / қара', 'Жёлтый / чёрный')]];
  const sizes: [TextSize, string, number][] = [['m', tt('Қалыпты', 'Обычный'), 14], ['l', tt('Үлкен', 'Крупный'), 17], ['xl', tt('Өте үлкен', 'Очень крупный'), 20]];
  return (
    <Modal labelledBy="xr-set-h" onClose={onClose}>
      <SheetHead id="xr-set-h" title={tt('Көрініс', 'Вид')} onClose={onClose} />
      <fieldset className="xr-set">
        <legend>{tt('Контраст', 'Контраст')}</legend>
        <div className="xr-radios">
          {contrasts.map(([k, l]) => (
            <label key={k} className="xr-radio">
              <input type="radio" name="xr-contrast" checked={value.contrast === k} onChange={() => onChange({ ...value, contrast: k })} />
              <span className={'xr-sw ' + k} aria-hidden="true">Аа</span>{l}
            </label>
          ))}
        </div>
      </fieldset>
      <fieldset className="xr-set">
        <legend>{tt('Мәтін өлшемі', 'Размер текста')}</legend>
        <div className="xr-radios">
          {sizes.map(([k, l, px]) => (
            <label key={k} className="xr-radio" style={{ fontSize: px }}>
              <input type="radio" name="xr-text" checked={value.text === k} onChange={() => onChange({ ...value, text: k })} />
              {l}
            </label>
          ))}
        </div>
      </fieldset>
      <fieldset className="xr-set">
        <legend>{tt('Тіл', 'Язык')}</legend>
        <div className="xr-seg">
          {(['kk', 'ru'] as const).map(l => (
            <button key={l} type="button" lang={l} aria-pressed={lang === l} onClick={() => update(s => { s.lang = l; })}>{l === 'kk' ? 'Қазақша' : 'Русский'}</button>
          ))}
        </div>
      </fieldset>
      <p className="xr-hint">{tt('Таймер тоқтамайды. Сұрақтар ағылшынша қалады.', 'Таймер не останавливается. Вопросы остаются на английском.')}</p>
    </Modal>
  );
}

/* ---------- review screen (S14) ---------- */
export function ReviewScreen({ title, cells, counts, warn, onPick, onBack, onSubmit, submitBlocked }: {
  title: string; cells: Cell[]; counts: Counts; warn: boolean; onPick: (i: number) => void; onBack: () => void; onSubmit: () => void; submitBlocked: boolean;
}) {
  const { tt } = useApp();
  return (
    <div className="xr-review">
      <h1>{tt('Жұмысыңды тексер', 'Проверь свою работу')}</h1>
      <p className="muted">{tt('Модульді жібергеннен кейін оған қайта оралу мүмкін емес. Жауапсыз не белгіленген сұрақты ашу үшін нөмірін бас.', 'После отправки модуля вернуться к нему нельзя. Нажмите номер, чтобы открыть вопрос без ответа или с отметкой.')}</p>
      {warn ? <p className="xr-row danger" role="status"><G n="clock" />{tt('5 минуттан аз қалды', 'Осталось меньше 5 минут')}</p> : null}
      <section className="xr-box" aria-labelledby="xr-rv-h">
        <h2 id="xr-rv-h">{title}</h2>
        <div className="xr-tags">
          <span className="xr-tag accent tn">{tt(`${counts.answered} жауап`, `${counts.answered} ответов`)}</span>
          <span className="xr-tag tn" style={{ border: '1px dashed var(--x-border-input)' }}>{tt(`${counts.unanswered} жауапсыз`, `${counts.unanswered} без ответа`)}</span>
          <span className="xr-tag flag tn">{tt(`${counts.flagged} белгі`, `${counts.flagged} отметок`)}</span>
        </div>
        <Legend />
        <NavGrid cells={cells} onPick={onPick} review label={tt('Модуль сұрақтары', 'Вопросы модуля')} />
      </section>
      <div className="xr-tags" style={{ justifyContent: 'flex-end' }}>
        <button type="button" className="xr-btn" onClick={onBack}>{tt('Сұрақтарға оралу', 'Вернуться к вопросам')}</button>
        <button type="button" className="xr-btn primary" onClick={onSubmit} aria-disabled={submitBlocked}>{tt('Модульді жіберу', 'Отправить модуль')}</button>
      </div>
      {submitBlocked ? <p className="xr-hint warn" role="status">{tt('Жіберу үшін интернетке қосыл. Жауаптар құрылғыда сақталды.', 'Подключитесь к интернету, чтобы отправить. Ответы сохранены на устройстве.')}</p> : null}
    </div>
  );
}

export function ConfirmSubmit({ unanswered, onYes, onNo }: { unanswered: number; onYes: () => void; onNo: () => void }) {
  const { tt } = useApp();
  return (
    <Modal labelledBy="xr-conf-h" onClose={onNo} center>
      <div className="xr-ico accent"><G n="info" s={28} /></div>
      <h2 id="xr-conf-h">{tt('Модульді жібересің бе?', 'Отправить модуль?')}</h2>
      <p className="muted" style={{ margin: '8px 0 16px' }}>{tt(`${unanswered} сұрақ жауапсыз қалды. Жібергеннен кейін оралу мүмкін емес.`, `${unanswered} вопросов без ответа. После отправки вернуться нельзя.`)}</p>
      <div className="xr-tags" style={{ justifyContent: 'center' }}>
        <button type="button" className="xr-btn" onClick={onNo} data-autofocus>{tt('Оралу', 'Вернуться')}</button>
        <button type="button" className="xr-btn primary" onClick={onYes}>{tt('Жіберу', 'Отправить')}</button>
      </div>
    </Modal>
  );
}

/* ---------- time up (S18): not dismissible, focus trapped ---------- */
export type TimeUpState = { kind: 'saving'; done: number; total: number } | { kind: 'saved'; total: number; nextLabel: string; seconds: number } | { kind: 'offline'; queued: number } | { kind: 'failed'; message: string };
export function TimeUpModal({ s, onNext, onRetry }: { s: TimeUpState; onNext: () => void; onRetry: () => void }) {
  const { tt } = useApp();
  return (
    <Modal labelledBy="xr-tu-h" center>
      <div className="xr-ico warn"><G n="clock" s={28} /></div>
      <h2 id="xr-tu-h">{tt('Уақыт бітті', 'Время вышло')}</h2>
      <p className="muted" style={{ marginTop: 8 }}>{tt('Жауаптарың автоматты түрде жіберіледі. Жауап берілмеген сұрақтар бос деп саналады.', 'Ответы отправляются автоматически. Вопросы без ответа считаются пустыми.')}</p>
      <div aria-live="polite">
        {s.kind === 'saving' ? <p className="xr-row muted"><span className="xr-spin" aria-hidden="true" />{tt(`Сақталып жатыр… ${s.done} / ${s.total}`, `Сохраняется… ${s.done} / ${s.total}`)}</p> : null}
        {s.kind === 'saved' ? <p className="xr-row success"><G n="check" />{tt(`Барлық ${s.total} жауап серверде сақталды`, `Все ${s.total} ответов сохранены на сервере`)}</p> : null}
        {s.kind === 'offline' ? <p className="xr-row inverse"><G n="wifioff" />{tt(`Интернет жоқ: ${s.queued} жауап құрылғыда күтіп тұр. Бетті жаппа — байланыс келгенде өзі жіберіледі.`, `Нет интернета: ${s.queued} ответов ждут на устройстве. Не закрывайте страницу — отправятся при подключении.`)}</p> : null}
        {s.kind === 'failed' ? <p className="xr-row danger">{s.message} {tt('Жауаптар құрылғыда сақталды.', 'Ответы сохранены на устройстве.')}</p> : null}
      </div>
      {s.kind === 'saved' ? <p style={{ margin: '0 0 14px' }}>{tt(`Келесі: ${s.nextLabel}. Ол ${s.seconds} секундтан кейін өзі басталады.`, `Далее: ${s.nextLabel}. Начнётся само через ${s.seconds} с.`)}</p> : null}
      {s.kind === 'failed' ? (
        <button type="button" className="xr-btn primary block" onClick={onRetry}>{tt('Қайталау', 'Повторить')}</button>
      ) : (
        <button type="button" className="xr-btn primary block" disabled={s.kind !== 'saved'} onClick={onNext}>
          {s.kind === 'saved' ? s.nextLabel : tt('Күте тұр…', 'Подождите…')}<G n="right" />
        </button>
      )}
    </Modal>
  );
}

/* ---------- offline banner (S19) ---------- */
export type NetState = 'online' | 'offline' | 'syncing' | 'synced';
export function OfflineBanner({ state, queued }: { state: NetState; queued: number }) {
  const { tt } = useApp();
  if (state === 'online') return <div role="status" className="sr" />;
  return (
    <div role="status" className={'xr-banner' + (state === 'synced' ? ' ok' : '')}>
      {state === 'synced' ? <G n="check" /> : state === 'syncing' ? <span className="xr-spin" aria-hidden="true" /> : <G n="wifioff" />}
      <span>
        {state === 'offline' ? tt(`Интернет жоқ. ${queued} жауап құрылғыда сақталды — жұмысты жалғастыра бер.`, `Нет интернета. ${queued} ответов сохранено на устройстве — продолжайте работу.`)
          : state === 'syncing' ? tt('Жауаптар серверге жіберілуде…', 'Ответы отправляются на сервер…')
          : tt('Барлық жауап серверде', 'Все ответы на сервере')}
      </span>
    </div>
  );
}

/* ---------- another tab ---------- */
export function LockScreen({ onTakeover, busy, error }: { onTakeover: () => void; busy: boolean; error: string }) {
  const { tt } = useApp();
  return (
    <main className="xr-center">
      <div className="xr-card">
        <div className="xr-ico accent"><G n="lock" s={28} /></div>
        <h1>{tt('Тест басқа қойындыда жалғасуда', 'Тест продолжается в другой вкладке')}</h1>
        <p className="muted">{tt('Жауаптарды бір уақытта тек бір қойынды жаза алады. Мұнда жалғастырсаң, ана қойынды тек оқуға ашылады. Таймер тоқтамайды.', 'Писать ответы может только одна вкладка. Если продолжить здесь, другая вкладка станет только для чтения. Таймер не останавливается.')}</p>
        {error ? <p className="xr-row danger" role="alert">{error}</p> : null}
        <button type="button" className="xr-btn primary" onClick={onTakeover} disabled={busy}>{tt('Осы жерде жалғастыру', 'Продолжить здесь')}</button>
        <Link className="xr-btn ghost" href="/sim">{tt('Жабу', 'Закрыть')}</Link>
      </div>
    </main>
  );
}
