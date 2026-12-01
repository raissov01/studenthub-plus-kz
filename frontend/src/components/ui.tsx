'use client';
/* Small building blocks with the exact legacy markup (row, chip, seg, section head, notes, share row, QR). */
import type { CSSProperties, KeyboardEvent as ReactKeyboardEvent, ReactNode } from 'react';
import qrcode from 'qrcode-generator';
import { IC, type IconName } from '@/lib/icons';
import { useApp, copyText } from '@/components/app';
import { track, withShareRef } from '@/features/analytics/track';
import { pathOf } from '@/lib/routes';
import { isUniversity, UNIVERSITIES } from '@/lib/universities';

export function Icon({ n, s = 22, className }: { n: IconName; s?: number; className?: string }) {
  return (
    <svg viewBox="0 0 24 24" width={s} height={s} fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round"
      strokeLinejoin="round" aria-hidden="true" className={className} dangerouslySetInnerHTML={{ __html: IC[n] }} />
  );
}

interface RowProps {
  go?: string;
  onClick?: () => void;
  icon?: IconName;
  tone?: string;
  title: ReactNode;
  sub?: ReactNode;
  end?: ReactNode;
  chev?: boolean;
  href?: string;
}
export function Row({ go, onClick, icon, tone = '', title, sub, end, chev = true, href }: RowProps) {
  const app = useApp();
  const inner = (
    <>
      {icon ? <span className={`ico ${tone}`}><Icon n={icon} /></span> : null}
      <span className="row-main"><span className="row-title">{title}</span>{sub ? <span className="row-sub">{sub}</span> : null}</span>
      {end ? <span className="row-end">{end}</span> : null}
      {chev ? <span className="chev"><Icon n={href ? 'ext' : 'chev'} s={18} /></span> : null}
    </>
  );
  if (href) return <a className="row" href={href} target="_blank" rel="noopener">{inner}</a>;
  if (!go && !onClick) return <div className="row">{inner}</div>;
  return <button className="row" type="button" onClick={() => (onClick ? onClick() : app.go(go!))}>{inner}</button>;
}

/** a result that opens a page: a real link (new tab, copy the address, «open in…»), navigated in-app on a plain click */
export function ViewLink({ to, className, style, children }: { to: string; className?: string; style?: CSSProperties; children: ReactNode }) {
  const { go } = useApp();
  return (
    <a className={className} style={style} href={pathOf(to)} onClick={e => {
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
      e.preventDefault(); go(to);
    }}>{children}</a>
  );
}

export function Chip({ pressed, onClick, children }: { pressed?: boolean; onClick: () => void; children: ReactNode }) {
  return <button className="chip" type="button" aria-pressed={!!pressed} onClick={onClick}>{children}</button>;
}

/** Segmented control. By default a tab strip (role=tablist: one tab stop, ←/→/Home/End move and select, aria-selected);
    `filter` makes it a plain group of toggle buttons (aria-pressed) for controls that only filter or choose a value. */
export function Seg({ items, cur, onPick, className, filter, label }: { items: [string, ReactNode][]; cur: string; onPick: (k: string) => void; className?: string; filter?: boolean; label?: string }) {
  const cls = className ? `seg ${className}` : 'seg';
  if (filter) {
    return (
      <div className={cls} role="group" aria-label={label}>
        {items.map(([k, l]) => <button key={k} type="button" aria-pressed={k === cur} onClick={() => onPick(k)}>{l}</button>)}
      </div>
    );
  }
  const has = items.some(([k]) => k === cur);
  const onKey = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const keys = items.map(([k]) => k);
    const i = Math.max(0, keys.indexOf(cur));
    const rtl = getComputedStyle(e.currentTarget).direction === 'rtl';
    let n = -1;
    if (e.key === 'ArrowRight') n = i + (rtl ? -1 : 1);
    else if (e.key === 'ArrowLeft') n = i + (rtl ? 1 : -1);
    else if (e.key === 'Home') n = 0;
    else if (e.key === 'End') n = keys.length - 1;
    else return;
    e.preventDefault();
    n = (n + keys.length) % keys.length;
    const list = e.currentTarget; // React clears currentTarget once the handler returns
    const nth = Array.from(document.querySelectorAll('[role="tablist"]')).indexOf(list);
    onPick(keys[n]);
    // a pick that remounts the list (a view switch) loses the focused node: find the same list again in the document
    const focusTab = () => {
      const root = list.isConnected ? list : document.querySelectorAll<HTMLElement>('[role="tablist"]')[nth];
      const tab = root?.querySelectorAll<HTMLElement>('[role="tab"]')[n];
      const active = document.activeElement;
      if (tab && active !== tab && (!active || active === document.body || !active.isConnected)) tab.focus(); // only when the focus was lost
    };
    requestAnimationFrame(focusTab);
    for (const ms of [60, 200, 500, 1000]) setTimeout(focusTab, ms);
  };
  return (
    <div className={cls} role="tablist" aria-label={label} onKeyDown={onKey}>
      {items.map(([k, l], i) => {
        const on = k === cur;
        return <button key={k} type="button" role="tab" aria-selected={on} tabIndex={on || (!has && i === 0) ? 0 : -1} onClick={() => onPick(k)}>{l}</button>;
      })}
    </div>
  );
}

export const SectionHead = ({ title, more }: { title: ReactNode; more?: ReactNode }) => (
  <div className="section-head"><h2>{title}</h2>{more}</div>
);
export const Note = ({ children }: { children: ReactNode }) => <p className="note">{children}</p>;

export function Empty({ icon, children, action }: { icon?: IconName; children: ReactNode; action?: ReactNode }) {
  return <div className="empty">{icon ? <Icon n={icon} s={28} /> : null}<span>{children}</span>{action}</div>;
}

/** Bytes of the UTF-8 encoding as a latin-1 string, so the byte-mode QR carries Cyrillic names intact. */
function utf8Latin1(s: string) {
  return Array.from(new TextEncoder().encode(s), b => String.fromCharCode(b)).join('');
}
export function Qr({ text, big }: { text: string; big?: boolean }) {
  let svg = '';
  try {
    const q = qrcode(0, 'M');
    q.addData(utf8Latin1(text));
    q.make();
    svg = q.createSvgTag({ cellSize: 4, margin: 8, scalable: true });
  } catch {
    return <div className={big ? 'qr qr-big' : 'qr'}><div className="code">{text}</div></div>;
  }
  return <div className={big ? 'qr qr-big' : 'qr'} dangerouslySetInnerHTML={{ __html: svg }} />;
}

/** «Бөлісу» (native share on touch devices, otherwise copy) + Telegram, for the real URL of a screen.
    The shared link carries ?ref=share so visits from friends can be counted (anonymously). */
export function ShareRow({ path, title, kind, id }: { path: string; title: string; kind: string; id: string }) {
  const { tt, toast } = useApp();
  const url = typeof window !== 'undefined' ? withShareRef(window.location.origin + path) : path;
  const text = title + ' — SIVA';
  const tg = 'https://t.me/share/url?url=' + encodeURIComponent(url) + '&text=' + encodeURIComponent(text);
  const share = () => {
    if (navigator.share && window.matchMedia('(pointer: coarse)').matches) {
      track('share_click', { kind, id, channel: 'native' });
      navigator.share({ title: text, text, url }).catch(() => { /* cancelled */ });
    } else {
      track('share_click', { kind, id, channel: 'copy' });
      copyText(url, toast, tt);
    }
  };
  return (
    <div className="share-row">
      <button className="chip" type="button" onClick={share}><Icon n="share" s={16} /> {tt('Бөлісу', 'Поделиться')}</button>
      <a className="chip" href={tg} target="_blank" rel="noopener" onClick={() => track('share_click', { kind, id, channel: 'telegram' })}><Icon n="send" s={16} /> Telegram</a>
    </div>
  );
}

/** «Иә, жою» confirmation sheet */
export function ConfirmSheet({ msg, yes, yesLabel }: { msg: string; yes: () => void; yesLabel?: string }) {
  const { tt, closeSheet, closeSheetDom } = useApp();
  return (
    <>
      <h2>{msg}</h2>
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Жоқ', 'Нет')}</button>
        <button className="btn danger" type="button" onClick={() => { closeSheetDom(); yes(); }}>{yesLabel ?? tt('Иә, жою', 'Да, удалить')}</button>
      </div>
    </>
  );
}

/** ♥ save toggle: opportunities go to «saved» (their deadlines show in «Менің тізімім»), the rest to favourites */
export function Heart({ id, opp }: { id: string; opp: boolean }) {
  const { S, tt, update, toast } = useApp();
  const on = !!(opp ? S.saved : S.fav)[id];
  const flip = () => {
    update(s => {
      const box = opp ? s.saved : s.fav;
      if (box[id]) delete box[id]; else box[id] = Date.now();
    });
    toast(on ? tt('Сақталғаннан алынды', 'Убрано из сохранённых') : tt('Сақталды', 'Сохранено'));
  };
  return (
    <button className="heart" type="button" onClick={flip} aria-pressed={on} aria-label={on ? tt('Сақталғаннан алу', 'Убрать из сохранённых') : tt('Сақтау', 'Сохранить')}>
      <Icon n="bookmark" s={20} />
    </button>
  );
}

/** University picker over lib/universities (the stored value is the exact name). `empty` adds a first "" option;
 *  a saved value that is not in the list (older free text) stays selectable so it is never lost silently. */
export function UniversitySelect({ id, value, onChange, empty, required }: { id: string; value: string; onChange: (v: string) => void; empty?: string; required?: boolean }) {
  const { tt } = useApp();
  const v = value.trim();
  return (
    <select className="input" id={id} value={v} onChange={e => onChange(e.target.value)} required={required}>
      {empty != null || !v ? <option value="">{empty ?? tt('Университетті таңдаңыз', 'Выберите университет')}</option> : null}
      {v && !isUniversity(v) ? <option value={v}>{v}</option> : null}
      {UNIVERSITIES.map(u => <option key={u.name} value={u.name}>{u.city ? `${u.name} · ${u.city}` : u.name}</option>)}
    </select>
  );
}
