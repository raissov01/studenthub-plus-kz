'use client';
/* «Мәтін режимі»: the book's text as SIVA typography (Golos Text body, Geologica headings), from the offline
   conversion (tools/reflow-books.py → /files/swr-text/<id>.json). Continuous scroll, the reader's font size, line
   height and paper colour. Highlights are anchored to (block id, character offsets) and also carry the quote, so a
   highlight made on the PDF page shows here and one made here shows on the page. */
import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { locateInBlocks, quoteOf } from './anchor';
import { figureUrl } from './books';
import { bearerSession, fileHeaders } from './files';
import type { HighlightData, Mark, TextAnchor } from './types';

export interface RBlock { id: string; t: string; page: number; text?: string; rows?: string[][]; head?: number; src?: string; w?: number; h?: number; alt?: string; marker?: string }
export interface ReflowDoc { v: number; fileId: string; pages: number; lang?: string; toc: { id: string; level: number; text: string }[]; blocks: RBlock[] }
export interface TextSelected { page: number; anchor: TextAnchor; quote: string; prefix: string; suffix: string; x: number; y: number }

const TEXTUAL = new Set(['p', 'li', 'h1', 'h2', 'h3', 'caption', 'code']);

/** A figure of the book. /files is for signed-in accounts only (files.ts): a cookie session goes with a plain <img>
    (loading="lazy"), the Mini App's Bearer token does not, so then the picture is fetched with it into a blob URL, but
    only once its place nears the screen (IntersectionObserver): a book has hundreds of figures. A picture that fails
    to load is hidden, leaving the caption; another url tries again. */
function Figure({ url, w, h, alt }: { url: string; w?: number; h?: number; alt: string }) {
  const bearer = bearerSession();
  const [blob, setBlob] = useState<{ url: string; src: string } | null>(null);
  const [failedUrl, setFailedUrl] = useState('');
  const failed = failedUrl === url;
  const [near, setNear] = useState(false);
  const spot = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!bearer || near) return;
    const el = spot.current;
    if (!el || typeof IntersectionObserver === 'undefined') { setNear(true); return; }
    const io = new IntersectionObserver(es => { if (es.some(e => e.isIntersecting)) { setNear(true); io.disconnect(); } }, { rootMargin: '600px 0px' });
    io.observe(el);
    return () => io.disconnect();
  }, [bearer, near]);
  useEffect(() => {
    if (!bearer || !near) return;
    let on = true, made = '';
    fetch(url, { credentials: 'same-origin', headers: fileHeaders() })
      .then(r => (r.ok ? r.blob() : Promise.reject(new Error(String(r.status)))))
      .then(b => { if (on) { made = URL.createObjectURL(b); setBlob({ url, src: made }); } })
      .catch(() => { if (on) setFailedUrl(url); });
    return () => { on = false; if (made) URL.revokeObjectURL(made); };
  }, [url, bearer, near]);
  const src = bearer ? (blob?.url === url ? blob.src : '') : url;
  if (failed) return null;
  // the figure's place, kept until the picture comes (and watched for nearing the screen in Bearer mode)
  if (!src) return <span ref={spot} aria-hidden="true" style={{ display: 'block', width: w ? `min(100%, ${w}px)` : '100%', aspectRatio: w && h ? `${w} / ${h}` : undefined, minHeight: w && h ? undefined : 1 }} />;
  return (
    // eslint-disable-next-line @next/next/no-img-element -- a figure from the book's conversion, served as a static file
    <img src={src} width={w} height={h} alt={alt} loading="lazy" decoding="async"
      style={w && h ? { aspectRatio: `${w} / ${h}` } : undefined}
      onError={() => setFailedUrl(url)} />
  );
}

interface Props {
  doc: ReflowDoc;
  marks: Mark[];
  fontSize: number;
  lineHeight: number;
  target: { block?: string; page?: number; n: number } | null;
  flash?: string;
  pageLabel: (n: number) => string;
  onSelect: (s: TextSelected | null, commit: boolean) => void;
  onPosition: (page: number, pct: number) => void;
  onPlace: (m: Mark, anchor: TextAnchor) => void;
  onOpenMark: (m: Mark) => void;
  commitOnSelect: boolean;
}

interface Span { start: number; end: number; mark: Mark }

/** the text of a block with its highlights as <mark> pieces */
function pieces(text: string, spans: Span[], flash: string | undefined, open: (m: Mark) => void): ReactNode[] {
  const cuts = new Set([0, text.length]);
  for (const s of spans) { cuts.add(Math.max(0, Math.min(text.length, s.start))); cuts.add(Math.max(0, Math.min(text.length, s.end))); }
  const pts = [...cuts].sort((a, b) => a - b);
  const out: ReactNode[] = [];
  for (let i = 0; i < pts.length - 1; i++) {
    const a = pts[i], b = pts[i + 1];
    const s = spans.find(x => x.start <= a && x.end >= b);
    const t = text.slice(a, b);
    out.push(s ? <mark key={a} data-c={s.mark.color ?? 'yellow'} data-mark={s.mark.id} className={flash === s.mark.id ? 'rd-flash' : undefined}
      onClick={(s.mark.data as HighlightData).note ? () => open(s.mark) : undefined}>{t}</mark> : t);
  }
  return out;
}

/** offset of a DOM position inside a block's text element */
function offsetIn(el: Element, node: Node, off: number): number {
  let pos = 0;
  const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
  for (let n = walk.nextNode(); n; n = walk.nextNode()) {
    if (n === node) return pos + off;
    pos += (n.textContent ?? '').length;
  }
  // the position is an element boundary: count the text before that child
  if (node.nodeType === Node.ELEMENT_NODE) {
    let p = 0;
    const kids = Array.from(node.childNodes).slice(0, off);
    for (const k of kids) p += (k.textContent ?? '').length;
    const w2 = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let n = w2.nextNode(); n; n = w2.nextNode()) { if (node.contains(n)) break; p += (n.textContent ?? '').length; }
    return p;
  }
  return pos;
}

function TextViewImpl(p: Props) {
  const scroller = useRef<HTMLDivElement>(null);
  const { doc, marks, onPlace } = p;

  // per block: its highlights (anchored, or found by quote on the same page and remembered)
  const byBlock = useMemo(() => {
    const m = new Map<string, Span[]>();
    for (const mk of marks) {
      if (mk.deleted || mk.kind !== 'highlight') continue;
      const d = mk.data as HighlightData;
      const a = d.anchor ?? locateInBlocks(doc.blocks, mk.page, d.quote, d.prefix, d.suffix);
      if (!a) continue;
      const list = m.get(a.block) ?? [];
      list.push({ start: a.start, end: a.end, mark: mk });
      m.set(a.block, list);
    }
    return m;
  }, [doc, marks]);

  // remember where page-mode highlights landed (after render, outside the memo)
  useEffect(() => {
    for (const mk of marks) {
      if (mk.deleted || mk.kind !== 'highlight' || (mk.data as HighlightData).anchor) continue;
      const d = mk.data as HighlightData;
      const a = locateInBlocks(doc.blocks, mk.page, d.quote, d.prefix, d.suffix);
      if (a) onPlace(mk, a);
    }
  }, [doc, marks, onPlace]);

  // jump to a block / page
  useLayoutEffect(() => {
    const sc = scroller.current;
    if (!sc || !p.target) return;
    let id = p.target.block;
    if (!id && p.target.page) id = (doc.blocks.find(b => b.page >= p.target!.page!) ?? doc.blocks[doc.blocks.length - 1])?.id;
    const el = id ? sc.querySelector<HTMLElement>(`[data-b="${CSS.escape(id)}"]`) : null;
    if (el) sc.scrollTop = Math.max(0, el.offsetTop - 16);
  }, [p.target, doc]);

  // position: the page of the first block on screen, and the share read
  const { onPosition } = p;
  useEffect(() => {
    const sc = scroller.current;
    if (!sc) return;
    let raf = 0;
    const on = () => {
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(() => {
        const els = sc.querySelectorAll<HTMLElement>('[data-b]');
        let lo = 0, hi = els.length - 1, ans = 0;
        const y = sc.scrollTop + 24;
        while (lo <= hi) { const mid = (lo + hi) >> 1; if (els[mid].offsetTop <= y) { ans = mid; lo = mid + 1; } else hi = mid - 1; }
        const page = Number(els[ans]?.dataset.p) || 1;
        const max = sc.scrollHeight - sc.clientHeight;
        onPosition(page, max > 0 ? Math.min(1, sc.scrollTop / max) : 1);
      });
    };
    sc.addEventListener('scroll', on, { passive: true });
    on();
    return () => { cancelAnimationFrame(raf); sc.removeEventListener('scroll', on); };
  }, [onPosition, doc]);

  // a selection inside one block → highlight / popover
  const { onSelect, commitOnSelect } = p;
  useEffect(() => {
    const sc = scroller.current;
    if (!sc) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = (commit: boolean) => {
      const sel = window.getSelection();
      if (!sel || sel.isCollapsed || !sel.rangeCount) return;
      const r = sel.getRangeAt(0);
      const startEl = (r.startContainer.nodeType === Node.ELEMENT_NODE ? r.startContainer as Element : r.startContainer.parentElement)?.closest<HTMLElement>('[data-tx]');
      if (!startEl || !sc.contains(startEl)) return;
      const blockId = startEl.dataset.tx!;
      const block = doc.blocks.find(b => b.id === blockId);
      if (!block?.text) return;
      const start = offsetIn(startEl, r.startContainer, r.startOffset);
      // a selection running into the next block stops at the end of this one
      const end = startEl.contains(r.endContainer) ? offsetIn(startEl, r.endContainer, r.endOffset) : block.text.length;
      if (end <= start) return;
      const q = quoteOf(block.text, start, end);
      if (!q.quote.trim()) return;
      const box = r.getBoundingClientRect();
      onSelect({ page: block.page, anchor: { block: blockId, start, end }, ...q, x: box.left + box.width / 2, y: box.bottom }, commit);
    };
    // the pointer lifted: read the selection now (a highlight in the highlighter tool); the selectionchange that
    // follows must not turn that into a popover
    let lifted = false;
    const up = () => { clearTimeout(timer); lifted = true; timer = setTimeout(() => { lifted = false; read(commitOnSelect); }, 10); };
    const change = () => { if (lifted) return; clearTimeout(timer); timer = setTimeout(() => read(false), 450); };
    sc.addEventListener('pointerup', up);
    document.addEventListener('selectionchange', change);
    return () => { clearTimeout(timer); sc.removeEventListener('pointerup', up); document.removeEventListener('selectionchange', change); };
  }, [doc, onSelect, commitOnSelect]);

  let lastPage = 0;
  const out: ReactNode[] = [];
  for (const b of doc.blocks) {
    if (b.page !== lastPage) {
      out.push(<span key={'pg' + b.page} className="rd-pmark" aria-hidden="true">{p.pageLabel(b.page)}</span>);
      lastPage = b.page;
    }
    const spans = byBlock.get(b.id) ?? [];
    const body = b.text && TEXTUAL.has(b.t) ? <span data-tx={b.id}>{spans.length ? pieces(b.text, spans, p.flash, p.onOpenMark) : b.text}</span> : null;
    const attrs = { 'data-b': b.id, 'data-p': b.page, id: 'rb-' + b.id };
    switch (b.t) {
      case 'h1': out.push(<h2 key={b.id} {...attrs}>{body}</h2>); break;
      case 'h2': out.push(<h3 key={b.id} {...attrs}>{body}</h3>); break;
      case 'h3': out.push(<h4 key={b.id} {...attrs}>{body}</h4>); break;
      case 'li': out.push(<p key={b.id} className="rd-li" {...attrs}><b aria-hidden="true">{b.marker ?? '•'}</b> {body}</p>); break;
      case 'caption': out.push(<p key={b.id} className="rd-cap" {...attrs}>{body}</p>); break;
      case 'code': out.push(<pre key={b.id} {...attrs}>{body}</pre>); break;
      case 'table': {
        const rows = b.rows ?? [];
        const head = b.head ? rows.slice(0, b.head) : [];
        out.push(
          <div key={b.id} className="rd-tbl" {...attrs} tabIndex={0}>
            <table>
              {head.length ? <thead>{head.map((r, i) => <tr key={i}>{r.map((c, j) => <th key={j} scope="col">{c}</th>)}</tr>)}</thead> : null}
              <tbody>{rows.slice(head.length).map((r, i) => <tr key={i}>{r.map((c, j) => <td key={j}>{c}</td>)}</tr>)}</tbody>
            </table>
          </div>,
        );
        break;
      }
      case 'img':
        // a picture of the book (its own image box, tools/reflow-books.py Figures) with its caption under it; a
        // picture that fails to load leaves the caption only
        if (!b.src) { if (b.alt) out.push(<p key={b.id} className="rd-cap" {...attrs}>{b.alt}</p>); break; }
        out.push(
          <figure key={b.id} className="rd-fig" {...attrs}>
            <Figure url={figureUrl(b.src)} w={b.w} h={b.h} alt={b.alt ?? ''} />
            {b.alt ? <figcaption>{b.alt}</figcaption> : null}
          </figure>,
        );
        break;
      default: out.push(<p key={b.id} {...attrs}>{body}</p>);
    }
  }
  return (
    <div ref={scroller} className="rd-text" data-testid="reader-text">
      <article className="rd-article" lang={p.doc.lang || undefined} style={{ ['--rd-fs' as string]: p.fontSize + 'px', ['--rd-lh' as string]: String(p.lineHeight) }}>{out}</article>
    </div>
  );
}

export const TextView = memo(TextViewImpl);
