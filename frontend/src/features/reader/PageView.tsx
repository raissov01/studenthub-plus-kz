'use client';
/* One page in page mode: the pdf.js canvas and text layer (no viewer UI), and the student's marks drawn over it in
   page-relative coordinates. Ink is captured here with pointer events (mouse, finger, stylus with pressure); once a
   stylus has touched the screen, fingers scroll instead of drawing (basic palm rejection). */
import { memo, useEffect, useRef, useState } from 'react';
import { findQuote, quoteOf, spanRanges } from './anchor';
import { hitsRects, hitsStroke, mergeLineRects, normPoint, normRect, simplify, strokePath, strokePx, type NPoint, type NRect } from './geometry';
import { loadPdfJs, type PDFDocumentProxy } from './pdf';
import { RIcon } from './icons';
import type { HighlightData, InkData, Mark, MarkColor, NoteData } from './types';

export type Tool = 'select' | 'highlight' | 'pen' | 'marker' | 'eraser' | 'note';
export const INK_HEX: Record<MarkColor, string> = { black: '#1D1930', red: '#D7263D', blue: '#2F6FD6', violet: '#5B45C9', yellow: '#F2B705', green: '#2E9E5B', pink: '#E0559A' };
export const PEN_WIDTH = 0.0035;
export const MARKER_WIDTH = 0.018;

export interface Selected { page: number; rects: NRect[]; quote: string; prefix: string; suffix: string; x: number; y: number }

interface Props {
  doc: PDFDocumentProxy;
  page: number;
  /** CSS px per PDF point */
  scale: number;
  /** page size at scale 1 */
  w: number; h: number;
  top: number;
  marks: Mark[];
  tool: Tool;
  penColor: MarkColor;
  bookmarked: boolean;
  search: string;
  flash?: string;
  label: string;
  noteLabel: string;
  onSize: (page: number, w: number, h: number) => void;
  onText: (page: number, has: boolean) => void;
  onSelect: (s: Selected | null, commit: boolean) => void;
  onInk: (page: number, data: InkData) => void;
  onErase: (ids: string[]) => void;
  onNoteAt: (page: number, x: number, y: number) => void;
  onOpenMark: (m: Mark) => void;
  onPlace: (m: Mark, rects: NRect[]) => void;
  /** reading or drawing the page failed (not a cancel): a range chunk the server refused once the session ended */
  onFail?: (e: unknown) => void;
}

let penSeen = false;

/** the text layer's text spans, in order */
const spansOf = (layer: HTMLElement) => Array.from(layer.querySelectorAll<HTMLSpanElement>('span'))
  .filter(s => s.childElementCount === 0 && !s.classList.contains('markedContent'));

function rangeRects(pageEl: HTMLElement, spans: HTMLSpanElement[], start: number, end: number): NRect[] {
  const box = pageEl.getBoundingClientRect();
  const out: NRect[] = [];
  for (const [i, from, to] of spanRanges(spans.map(s => s.textContent ?? ''), start, end)) {
    const node = spans[i].firstChild;
    if (!node) continue;
    const r = document.createRange();
    r.setStart(node, from); r.setEnd(node, to);
    for (const cr of Array.from(r.getClientRects())) { const n = normRect(cr, box); if (n) out.push(n); }
  }
  return mergeLineRects(out);
}

/** The joined-text range [start, end) a DOM selection covers, from the spans it touches. A selection dragged past the
    last word ends in pdf.js's «endOfContent» box, not in a span: it is clipped to the last span it reaches. */
function selectedRange(spans: HTMLSpanElement[], r: Range): [number, number] | null {
  let pos = 0, a = -1, b = -1;
  for (const s of spans) {
    const len = (s.textContent ?? '').length;
    if (r.intersectsNode(s)) {
      const from = s.contains(r.startContainer) && r.startContainer.nodeType === Node.TEXT_NODE ? r.startOffset : 0;
      const to = s.contains(r.endContainer) && r.endContainer.nodeType === Node.TEXT_NODE ? r.endOffset : len;
      if (to > from) {
        if (a < 0) a = pos + from;
        b = pos + to;
      }
    }
    pos += len + 1;
  }
  return a >= 0 && b > a ? [a, b] : null;
}

function PageViewImpl(p: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const layerRef = useRef<HTMLDivElement>(null);
  const liveRef = useRef<SVGPathElement>(null);
  const [ready, setReady] = useState(false);
  const [textReady, setTextReady] = useState(0);
  const [hits, setHits] = useState<NRect[]>([]);
  const [placed, setPlaced] = useState<Record<string, NRect[]>>({});
  const cssW = p.w * p.scale, cssH = p.h * p.scale;
  const { doc, page, scale, onSize, onText, onFail } = p;

  // canvas + text layer, re-rendered (after a short pause) when the zoom changes
  useEffect(() => {
    let live = true;
    let task: { cancel: () => void; promise: Promise<unknown> } | null = null;
    let tl: { cancel: () => void } | null = null;
    const t = setTimeout(async () => {
      try {
        const pdfjs = await loadPdfJs();
        const pg = await doc.getPage(page);
        if (!live) return;
        const base = pg.getViewport({ scale: 1 });
        onSize(page, base.width, base.height);
        const vp = pg.getViewport({ scale });
        const cv = canvasRef.current;
        if (!cv) return;
        // sharp on retina screens, but never a canvas over ~16 M pixels
        const dpr = Math.min(window.devicePixelRatio || 1, 2, Math.sqrt(16e6 / Math.max(1, vp.width * vp.height)));
        const off = document.createElement('canvas');
        off.width = Math.floor(vp.width * dpr); off.height = Math.floor(vp.height * dpr);
        const ctx = off.getContext('2d', { alpha: false });
        if (!ctx) return;
        const rt = pg.render({ canvasContext: ctx, viewport: vp, transform: dpr !== 1 ? [dpr, 0, 0, dpr, 0, 0] : undefined });
        task = rt;
        await rt.promise;
        if (!live) return;
        cv.width = off.width; cv.height = off.height;
        cv.getContext('2d')?.drawImage(off, 0, 0);
        setReady(true);
        const layer = layerRef.current;
        if (!layer) return;
        layer.replaceChildren();
        layer.style.setProperty('--scale-factor', String(scale));
        const text = new pdfjs.TextLayer({ textContentSource: pg.streamTextContent(), container: layer, viewport: vp });
        tl = text;
        await text.render();
        if (!live) return;
        const chars = (layer.textContent ?? '').replace(/\s/g, '').length;
        onText(page, chars >= 20);
        setTextReady(n => n + 1);
      } catch (e) {
        if ((e as { name?: string })?.name === 'RenderingCancelledException') return;
        console.warn('reader: page', page, e);
        if (live) onFail?.(e);
      }
    }, 60);
    return () => { live = false; clearTimeout(t); task?.cancel(); tl?.cancel(); };
  }, [doc, page, scale, onSize, onText, onFail]);

  // search hits and text-mode highlights placed on this page (from the text layer once it is there)
  const { search, marks, onPlace } = p;
  useEffect(() => {
    const layer = layerRef.current, el = ref.current;
    if (!textReady || !layer || !el) return;
    // after layout: the rectangles come from the text layer's boxes
    const raf = requestAnimationFrame(() => {
    const spans = spansOf(layer);
    const joined = spans.map(s => s.textContent ?? '').join(' ');
    const next: Record<string, NRect[]> = {};
    for (const m of marks) {
      if (m.kind !== 'highlight' || m.deleted) continue;
      const d = m.data as HighlightData;
      if (d.rects.length) continue;
      const f = findQuote(joined, d.quote, d.prefix, d.suffix);
      if (!f) continue;
      const rects = rangeRects(el, spans, f.start, f.end);
      if (rects.length) { next[m.id] = rects; onPlace(m, rects); }
    }
    setPlaced(next);
    const q = search.trim().toLowerCase();
    if (q.length < 2) { setHits([]); return; }
    const lower = joined.toLowerCase();
    const hs: NRect[] = [];
    for (let at = lower.indexOf(q); at >= 0 && hs.length < 200; at = lower.indexOf(q, at + q.length)) hs.push(...rangeRects(el, spans, at, at + q.length));
    setHits(hs);
    });
    return () => cancelAnimationFrame(raf);
  }, [textReady, search, marks, onPlace]);

  // a text selection on this page → a highlight (or the popover)
  const { onSelect, tool } = p;
  useEffect(() => {
    const layer = layerRef.current, el = ref.current;
    if (!layer || !el || (tool !== 'select' && tool !== 'highlight')) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = (commit: boolean) => {
      const sel = window.getSelection();
      if (!sel || sel.isCollapsed || !sel.rangeCount) return;
      const r = sel.getRangeAt(0);
      if (!layer.contains(r.startContainer) || !layer.contains(r.endContainer)) return;
      const spans = spansOf(layer);
      const ab = selectedRange(spans, r);
      if (!ab) return;
      const [a, b] = ab;
      const joined = spans.map(s => s.textContent ?? '').join(' ');
      // the words' own boxes (the selection's client rects would include pdf.js's end-of-content filler)
      const rects = rangeRects(el, spans, a, b);
      const q = quoteOf(joined, a, b);
      if (!rects.length || !q.quote.trim()) return;
      const last = r.getBoundingClientRect();
      onSelect({ page, rects, ...q, x: last.left + last.width / 2, y: last.bottom }, commit);
    };
    // the pointer lifted: read the selection now (a highlight in the highlighter tool); the selectionchange that
    // follows must not turn that into a popover
    let lifted = false;
    const up = () => { clearTimeout(timer); lifted = true; timer = setTimeout(() => { lifted = false; read(tool === 'highlight'); }, 10); };
    const change = () => { if (lifted) return; clearTimeout(timer); timer = setTimeout(() => read(false), 450); };
    layer.addEventListener('pointerup', up);
    document.addEventListener('selectionchange', change);
    return () => { clearTimeout(timer); layer.removeEventListener('pointerup', up); document.removeEventListener('selectionchange', change); };
  }, [tool, page, onSelect]);

  // ink, eraser and note input
  const pts = useRef<NPoint[]>([]);
  const pointerId = useRef<number | null>(null);
  const [penFlag, setPenFlag] = useState(penSeen);
  const box = () => ref.current!.getBoundingClientRect();
  const erase = (x: number, y: number) => {
    const ids = p.marks.filter(m => {
      if (m.deleted) return false;
      if (m.kind === 'ink') return hitsStroke((m.data as InkData).points, x, y, 0.012, p.h / p.w);
      if (m.kind === 'highlight') return hitsRects((m.data as HighlightData).rects.length ? (m.data as HighlightData).rects : placed[m.id] ?? [], x, y);
      return false;
    }).map(m => m.id);
    if (ids.length) p.onErase(ids);
  };
  const down = (e: React.PointerEvent) => {
    if (e.pointerType === 'pen' && !penSeen) { penSeen = true; setPenFlag(true); }
    if (e.pointerType === 'touch' && penSeen) return; // a palm or a finger while drawing with a stylus
    if (e.button > 0) return;
    const b = box();
    const pt = normPoint(e.clientX, e.clientY, b, e.pointerType === 'pen' ? e.pressure : 0.5);
    if (p.tool === 'note') { p.onNoteAt(page, pt[0], pt[1]); return; }
    e.preventDefault();
    (e.target as Element).setPointerCapture?.(e.pointerId);
    pointerId.current = e.pointerId;
    if (p.tool === 'eraser') { erase(pt[0], pt[1]); return; }
    pts.current = [pt];
    liveRef.current?.setAttribute('d', strokePath(pts.current, cssW, cssH));
  };
  const move = (e: React.PointerEvent) => {
    if (pointerId.current !== e.pointerId) return;
    const b = box();
    const evs = typeof e.nativeEvent.getCoalescedEvents === 'function' ? e.nativeEvent.getCoalescedEvents() : [e.nativeEvent];
    for (const ev of evs.length ? evs : [e.nativeEvent]) {
      const pt = normPoint(ev.clientX, ev.clientY, b, e.pointerType === 'pen' ? ev.pressure : 0.5);
      if (p.tool === 'eraser') erase(pt[0], pt[1]);
      else pts.current.push(pt);
    }
    if (p.tool !== 'eraser') liveRef.current?.setAttribute('d', strokePath(pts.current, cssW, cssH));
  };
  const up = (e: React.PointerEvent) => {
    if (pointerId.current !== e.pointerId) return;
    pointerId.current = null;
    if (p.tool === 'pen' || p.tool === 'marker') {
      const points = simplify(pts.current).slice(0, 4000);
      pts.current = [];
      liveRef.current?.setAttribute('d', '');
      if (points.length) p.onInk(page, { tool: p.tool, width: p.tool === 'marker' ? MARKER_WIDTH : PEN_WIDTH, points });
    }
  };

  const inking = p.tool === 'pen' || p.tool === 'marker' || p.tool === 'eraser' || p.tool === 'note';
  const live = p.marks.filter(m => !m.deleted);
  return (
    <div ref={ref} className="rd-page" data-page={page} data-tool={p.tool} style={{ width: cssW, height: cssH, top: p.top }}
      role="group" aria-label={p.label}>
      {!ready ? <div className="rd-skel" aria-hidden="true">{Array.from({ length: 9 }, (_, i) => <i key={i} />)}</div> : null}
      <canvas ref={canvasRef} aria-hidden="true" />
      <div className="rd-hl" aria-hidden="true">
        {live.filter(m => m.kind === 'highlight').flatMap(m => {
          const d = m.data as HighlightData;
          const rects = d.rects.length ? d.rects : placed[m.id] ?? [];
          return rects.map((r, i) => <i key={m.id + i} data-c={m.color ?? 'yellow'} className={p.flash === m.id ? 'rd-flash' : undefined}
            style={{ left: r[0] * cssW, top: r[1] * cssH, width: r[2] * cssW, height: r[3] * cssH }} />);
        })}
        {p.flash ? live.filter(m => m.id === p.flash && m.kind === 'highlight').flatMap(m => {
          const d = m.data as HighlightData;
          return (d.rects.length ? d.rects : placed[m.id] ?? []).map((r, i) => <i key={'f' + i} className="rd-flash" style={{ left: r[0] * cssW - 2, top: r[1] * cssH - 2, width: r[2] * cssW + 4, height: r[3] * cssH + 4 }} />);
        }) : null}
        {hits.map((r, i) => <i key={'h' + i} className="rd-hit" style={{ left: r[0] * cssW, top: r[1] * cssH, width: r[2] * cssW, height: r[3] * cssH, opacity: .45 }} />)}
      </div>
      <div ref={layerRef} className="textLayer" />
      <svg className="rd-ink" width={cssW} height={cssH} aria-hidden="true">
        {live.filter(m => m.kind === 'ink').map(m => {
          const d = m.data as InkData;
          const avg = d.points.reduce((s, q) => s + q[2], 0) / Math.max(1, d.points.length);
          return <path key={m.id} d={strokePath(d.points, cssW, cssH)} stroke={INK_HEX[m.color ?? 'black']}
            strokeWidth={strokePx(d.width, cssW, avg, d.tool)} strokeOpacity={d.tool === 'marker' ? 0.4 : 1} />;
        })}
        <path ref={liveRef} d="" stroke={INK_HEX[p.penColor]} strokeOpacity={p.tool === 'marker' ? 0.4 : 1}
          strokeWidth={strokePx(p.tool === 'marker' ? MARKER_WIDTH : PEN_WIDTH, cssW, 0.5, p.tool === 'marker' ? 'marker' : 'pen')} />
      </svg>
      {inking ? <div className="rd-input" data-tool={p.tool} data-pen={penFlag ? '1' : '0'} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} /> : null}
      {live.filter(m => m.kind === 'note').map(m => {
        const d = m.data as NoteData;
        return <button key={m.id} type="button" className="rd-notepin" style={{ left: d.x * cssW, top: d.y * cssH }} aria-label={`${p.noteLabel}: ${d.text.slice(0, 60)}`}
          onClick={() => p.onOpenMark(m)}><RIcon n="note" s={15} /></button>;
      })}
      {live.filter(m => m.kind === 'highlight' && (m.data as HighlightData).note).map(m => {
        const d = m.data as HighlightData;
        const r = (d.rects.length ? d.rects : placed[m.id] ?? [])[0];
        return r ? <button key={'n' + m.id} type="button" className="rd-hlnote" style={{ left: (r[0] + r[2]) * cssW, top: r[1] * cssH }}
          aria-label={`${p.noteLabel}: ${(d.note ?? '').slice(0, 60)}`} onClick={() => p.onOpenMark(m)} /> : null;
      })}
      {p.bookmarked ? <span className="rd-ribbon" aria-hidden="true" /> : null}
      <span className="rd-pno" aria-hidden="true">{page}</span>
    </div>
  );
}

export const PageView = memo(PageViewImpl);
