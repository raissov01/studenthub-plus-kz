'use client';
/* Split pane (IELTS Reading, SAT passages): passage | questions side by side on a desktop with a draggable divider
   (←/→ in 5 % steps, double-click = 50/50), stacked with a sticky «Мәтін | Сұрақтар» switch on a phone and at
   «Өте үлкен» text below 1280 px. Highlights live in this tab only for now (annotation sync is a later slice):
   select text → «Белгілеу» / «Тазалау». */
import { memo, useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { cleanHtml } from '@/lib/sim/html';
import type { Stimulus } from '@/lib/exam-api';
import { G } from './common';

export function SplitPane({ passage, questions, qCount }: { passage: ReactNode; questions: ReactNode; qCount: string }) {
  const { tt } = useApp();
  const [pane, setPane] = useState<'p' | 'q'>('q');
  const [pct, setPct] = useState(50);
  const box = useRef<HTMLDivElement>(null);
  const clamp = useCallback((v: number) => {
    const w = box.current?.clientWidth || 1200;
    const min = Math.min(45, (360 / w) * 100);
    return Math.max(min, Math.min(100 - min, v));
  }, []);
  const drag = (e: React.PointerEvent) => {
    const el = box.current;
    if (!el) return;
    e.preventDefault();
    const r = el.getBoundingClientRect();
    const move = (ev: PointerEvent) => setPct(clamp(((ev.clientX - r.left) / r.width) * 100));
    const up = () => { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up); };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
  };
  return (
    <div className="xr-split">
      <div className="xr-split-seg">
        <div className="xr-seg" role="tablist" aria-label={tt('Көрініс', 'Вид')}>
          <button type="button" role="tab" aria-selected={pane === 'p'} onClick={() => setPane('p')}>{tt('Мәтін', 'Текст')}</button>
          <button type="button" role="tab" aria-selected={pane === 'q'} onClick={() => setPane('q')}>{tt('Сұрақтар', 'Вопросы')} {qCount}</button>
        </div>
      </div>
      <div className="xr-panes" ref={box}>
        <section className={'xr-pane p' + (pane !== 'p' ? ' off' : '')} style={{ flexBasis: `${pct}%` }} aria-label={tt('Мәтін', 'Текст')}>{passage}</section>
        <button
          type="button" className="xr-divider" role="separator" aria-orientation="vertical" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(pct)}
          aria-label={tt('Бөліктер шекарасы: ←/→ жылжытады', 'Граница панелей: ←/→ сдвигают')}
          onPointerDown={drag} onDoubleClick={() => setPct(50)}
          onKeyDown={e => {
            if (e.key === 'ArrowLeft') { e.preventDefault(); setPct(v => clamp(v - 5)); }
            else if (e.key === 'ArrowRight') { e.preventDefault(); setPct(v => clamp(v + 5)); }
            else if (e.key === 'Home' || e.key === 'Enter') { e.preventDefault(); setPct(50); }
          }}
        >⋮</button>
        <section className={'xr-pane q' + (pane !== 'q' ? ' off' : '')} aria-label={tt('Сұрақтар', 'Вопросы')}>{questions}</section>
      </div>
    </div>
  );
}

/** the passage HTML is set once and then owned by the DOM (highlights wrap text nodes in <mark>) */
const PassageBody = memo(function PassageBody({ html }: { html: string }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => { if (ref.current) ref.current.innerHTML = cleanHtml(html); }, [html]);
  return <div ref={ref} className="xr-passage-body" />;
});

export function Passage({ s }: { s: Stimulus }) {
  const { tt } = useApp();
  const root = useRef<HTMLDivElement>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; inMark: boolean } | null>(null);
  const range = useRef<Range | null>(null);

  const check = useCallback(() => {
    const sel = window.getSelection();
    const el = root.current;
    if (!sel || !el || sel.rangeCount === 0) { setMenu(null); return; }
    const r = sel.getRangeAt(0);
    if (!el.contains(r.commonAncestorContainer)) { setMenu(null); return; }
    const anchorMark = (r.startContainer.parentElement?.closest('mark') ?? null) as HTMLElement | null;
    if (r.collapsed && !anchorMark) { setMenu(null); return; }
    range.current = r.cloneRange();
    const b = r.getBoundingClientRect();
    setMenu({ x: Math.max(8, Math.min(window.innerWidth - 260, b.left)), y: Math.max(8, b.top - 52), inMark: !!anchorMark });
  }, []);

  useEffect(() => {
    const close = (e: KeyboardEvent) => { if (e.key === 'Escape') setMenu(null); };
    window.addEventListener('keydown', close);
    return () => window.removeEventListener('keydown', close);
  }, []);

  const highlight = () => {
    const r = range.current;
    if (r && !r.collapsed) wrapRange(r);
    window.getSelection()?.removeAllRanges();
    setMenu(null);
  };
  const clear = () => {
    const r = range.current, el = root.current;
    if (r && el) for (const m of [...el.querySelectorAll('mark')]) if (r.intersectsNode(m)) m.replaceWith(...m.childNodes);
    el?.normalize();
    window.getSelection()?.removeAllRanges();
    setMenu(null);
  };

  return (
    <div className="xr-passage" ref={root} onMouseUp={check} onKeyUp={e => { if (e.shiftKey) check(); }} onTouchEnd={() => setTimeout(check, 50)}>
      {s.title ? <h3>{s.title}</h3> : null}
      <PassageBody html={s.body_html} />
      {menu ? (
        <div className="xr-selmenu" role="toolbar" aria-label={tt('Белгілеу', 'Выделение')} style={{ left: menu.x, top: menu.y }}>
          <button type="button" onMouseDown={e => e.preventDefault()} onClick={highlight}><G n="hl" s={18} /> {tt('Белгілеу', 'Выделить')}</button>
          <button type="button" onMouseDown={e => e.preventDefault()} onClick={clear}><G n="x" s={18} /> {tt('Тазалау', 'Очистить')}</button>
        </div>
      ) : null}
    </div>
  );
}

/** wrap every text node inside the range in <mark> (works across paragraphs) */
function wrapRange(r: Range) {
  const root = r.commonAncestorContainer.nodeType === Node.TEXT_NODE ? r.commonAncestorContainer.parentNode! : r.commonAncestorContainer;
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  const nodes: Text[] = [];
  for (let n = walker.currentNode as Node | null; n; n = walker.nextNode()) if (n.nodeType === Node.TEXT_NODE && r.intersectsNode(n)) nodes.push(n as Text);
  for (const t of nodes) {
    if ((t.parentElement?.closest('mark'))) continue;
    let node = t;
    const start = t === r.startContainer ? r.startOffset : 0;
    const end = t === r.endContainer ? r.endOffset : t.length;
    if (end <= start || !t.data.slice(start, end).trim()) continue;
    if (start > 0) node = node.splitText(start);
    if (end - start < node.length) node.splitText(end - start);
    const m = document.createElement('mark');
    node.replaceWith(m);
    m.appendChild(node);
  }
}
