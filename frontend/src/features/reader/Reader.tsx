'use client';
/* The in-app reader (/read/<fileId>, FEATURE_READER): a library PDF in SIVA's own chrome. Page mode renders the PDF
   pages as cards with pdf.js (range-loaded, virtualized); text mode («Мәтін режимі») shows the converted text in the
   app's typography when the book has a good conversion. Marks (highlights, ink, sticky notes, bookmarks) live on the
   device and sync to the account (sync.ts); «Карточка жаса» turns a highlight into a flashcard; «PDF-ке түсіру»
   draws the marks into a copy of the file (export.ts). Loaded only on this route: nothing here is in the shared bundle.
   The library files are for signed-in accounts only (files.ts): signed out, or when /files answers 401 / 403, the
   reader shows a sign-in (or «restricted») screen instead of a broken page. */
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useApp, copyText } from '@/components/app';
import { useDeviceSession, type DeviceSession } from '@/lib/account';
import { ScreenLoading } from '@/components/ScreenLoading';
import { useConfig } from '@/lib/config';
import { useDialog } from '@/lib/use-dialog';
import { findQuote, itemRects } from './anchor';
import { bookById, textUrl } from './books';
import { FileLink } from './FileLink';
import { accessOf, checkFiles, fileHeaders, pdfAccess } from './files';
import { burnIn, exportName } from './export';
import { clampZoom, currentPage, fitScale, pinchZoom, visiblePages, type NRect } from './geometry';
import { RIcon, type ReaderIcon } from './icons';
import { PageView, type Selected, type Tool } from './PageView';
import { openPdf, pageItems, type PDFDocumentProxy } from './pdf';
import { REFLOW } from './reflow-index';
import { readerData } from './sync';
import { AskPanel } from '@/features/notebook/AskPanel';
import { pageFromHash, type Cite } from '@/features/notebook/logic';
import { TextView, type ReflowDoc, type TextSelected } from './TextView';
import {
  HIGHLIGHT_COLORS, PEN_COLORS, live, mergeMarks, newId, nextRev,
  type HighlightData, type Mark, type MarkColor, type MarkKind, type NoteData, type TextAnchor,
} from './types';
import './reader.css';

type Paper = 'light' | 'sepia' | 'dark';
type Panel = null | 'marks' | 'search' | 'more' | 'toc' | 'type' | 'ask';
type SyncState = 'synced' | 'pending' | 'offline' | 'signedout' | 'limit';
interface Undo { before: Mark | null; after: Mark }
interface Dialog { kind: 'note' | 'card'; page: number; x?: number; y?: number; mark?: Mark; quote?: string }

const GAP = 12;
const PREF = 'studenthub.reader';
function readPref<T>(k: string, fb: T): T {
  try { const v = JSON.parse(localStorage.getItem(PREF) || '{}')[k]; return v ?? fb; } catch { return fb; }
}
function writePref(k: string, v: unknown) {
  try { const o = JSON.parse(localStorage.getItem(PREF) || '{}'); o[k] = v; localStorage.setItem(PREF, JSON.stringify(o)); } catch { /* private mode */ }
}

function IB({ n, label, pressed, onClick, disabled, className, id }: { n: ReaderIcon; label: string; pressed?: boolean; onClick: () => void; disabled?: boolean; className?: string; id?: string }) {
  return (
    <button type="button" id={id} className={'rd-ib' + (className ? ' ' + className : '')} aria-label={label} title={label}
      aria-pressed={pressed === undefined ? undefined : pressed} onClick={onClick} disabled={disabled}><RIcon n={n} /></button>
  );
}

export function Reader({ id }: { id: string }) {
  const session = useDeviceSession();
  return session.ready ? <BookReader key={`${id}:${session.generation}`} id={id} session={session} /> : <ScreenLoading />;
}

function BookReader({ id, session }: { id: string; session: DeviceSession }) {
  const { tt, lang, go, back, toast, S, update } = useApp();
  const data = readerData(session);
  const cfg = useConfig();
  const book = useMemo(() => bookById(id), [id]);
  /** text mode is offered only for a book whose conversion is rated «ok» (reflow-index.ts) AND whose JSON is really
      served: most books have none yet, and a missing / broken file must hide the toggle, never show an error */
  const [textDoc, setTextDoc] = useState<ReflowDoc | null>(null);
  const [textMissing, setTextMissing] = useState(false);
  const reflowOk = REFLOW[id] === 'ok' && !textMissing;

  // ---------- document ----------
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null);
  const [err, setErr] = useState('');
  /** the server refused the file: no session (or it ran out) / a restricted account */
  const [denied, setDenied] = useState<'signin' | 'restricted' | null>(null);
  const signedIn = session.uid > 0;
  /** a page read that failed mid-reading (a page, a thumbnail): a range chunk refused because the session ended or the
      account was restricted shows the same screen as at open. pdf.js passes the status of a refused chunk on; when it
      does not, one session check (at a time) tells. */
  const asking = useRef(false);
  const onReadFail = useCallback((e: unknown) => {
    const a = pdfAccess(e);
    if (a === 'signin' || a === 'restricted') { setDenied(a); return; }
    if (asking.current) return;
    asking.current = true;
    void checkFiles().then(x => { if (x !== 'ok') setDenied(x); }).finally(() => { asking.current = false; });
  }, []);
  const [loaded, setLoaded] = useState(0);
  const [attempt, setAttempt] = useState(0);
  const [sizes, setSizes] = useState<Record<number, [number, number]>>({});
  const [base, setBase] = useState<[number, number]>([595, 842]);
  useEffect(() => {
    if (!book || !signedIn) return;
    let live_ = true, opened: PDFDocumentProxy | null = null;
    // the session first: a refused book shows the sign-in screen without pdf.js ever meeting the 401
    checkFiles().then(a => {
      if (!live_) return Promise.reject(new Error('stale'));
      if (a !== 'ok') { setDenied(a); return Promise.reject(new Error('denied')); }
      return openPdf(book.url, fileHeaders(), l => { if (live_) setLoaded(l); });
    }).then(async d => {
      if (!live_) { void d.destroy(); return; }
      opened = d;
      const p1 = await d.getPage(1);
      const vp = p1.getViewport({ scale: 1 });
      if (!live_) return;
      setBase([vp.width, vp.height]);
      setDoc(d);
    }, e => {
      if (!live_ || (e instanceof Error && (e.message === 'stale' || e.message === 'denied'))) return;
      const a = pdfAccess(e);
      if (a === 'signin' || a === 'restricted') setDenied(a);
      else setErr(String((e as { name?: string })?.name || e));
    });
    return () => { live_ = false; void opened?.destroy(); };
  }, [book, attempt, signedIn]);
  const pages = doc?.numPages ?? 0;

  const [modeWanted, setMode] = useState<'page' | 'text'>('page');
  /** the last session was in text mode but the text is not there (any more): pages, silently */
  const mode = textMissing ? 'page' : modeWanted;
  /** a counter for «jump there» requests to the text view (a new value scrolls even to the same place) */
  const nonce = useRef(0);

  // ---------- marks ----------
  const [marks, setMarks] = useState<Mark[]>([]);
  const [sync, setSync] = useState<SyncState>('synced');
  const [startPage, setStartPage] = useState(0);
  const [undo, setUndo] = useState<Undo[]>([]);
  const [redo, setRedo] = useState<Undo[]>([]);
  const signed = session.canSync;
  /** send the queue soon after a change (the background loop also retries) */
  const kickRef = useRef<(() => void) | null>(null);
  const kickTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => {
    if (!book) return;
    let on = true;
    void data.pull(id, lang).then(r => {
      if (!on) return;
      setMarks(current => mergeMarks(current, r.marks));
      // a citation link (/read/<id>#page=N) opens at its page, otherwise where the student stopped
      setStartPage(p => p || pageFromHash(window.location.hash) || r.progress?.page || 1);
      if (r.progress?.mode === 'text' && REFLOW[id] === 'ok' && !pageFromHash(window.location.hash)) setMode('text');
    });
    const auto = data.autoSync(id, lang, ms => { if (on) setMarks(current => mergeMarks(current, ms)); }, s => { if (on) setSync(s); });
    kickRef.current = auto.kick;
    return () => { on = false; auto.stop(); clearTimeout(kickTimer.current); kickRef.current = null; };
  }, [book, id, lang, data]);

  const save = useCallback((m: Mark) => {
    setMarks(ms => mergeMarks(ms, [m]));
    void data.putMark(id, m).then(() => {
      clearTimeout(kickTimer.current);
      kickTimer.current = setTimeout(() => kickRef.current?.(), 1500);
    });
    setSync(s => (s === 'signedout' || !signed ? 'signedout' : 'pending'));
  }, [data, id, signed]);
  const commit = useCallback((after: Mark, before: Mark | null) => {
    save(after);
    setUndo(u => [...u.slice(-99), { before, after }]);
    setRedo([]);
  }, [save]);
  const create = useCallback((kind: MarkKind, page: number, color: MarkColor | null, data: Mark['data']) => {
    const m: Mark = { id: newId(), page, kind, color, data, rev: nextRev() };
    commit(m, null);
    return m;
  }, [commit]);
  const edit = useCallback((m: Mark, patch: Partial<Mark>) => commit({ ...m, ...patch, rev: nextRev(m.rev) }, m), [commit]);
  const remove = useCallback((m: Mark) => commit({ ...m, deleted: true, rev: nextRev(m.rev) }, m), [commit]);
  const doUndo = useCallback(() => {
    const last = undo[undo.length - 1];
    if (!last) return;
    const cur = marks.find(x => x.id === last.after.id) ?? last.after;
    save(last.before ? { ...last.before, deleted: false, rev: nextRev(cur.rev) } : { ...cur, deleted: true, rev: nextRev(cur.rev) });
    setUndo(u => u.slice(0, -1));
    setRedo(r => [...r, last]);
  }, [undo, marks, save]);
  const doRedo = useCallback(() => {
    const last = redo[redo.length - 1];
    if (!last) return;
    const cur = marks.find(x => x.id === last.after.id) ?? last.after;
    save({ ...last.after, rev: nextRev(cur.rev) });
    setRedo(r => r.slice(0, -1));
    setUndo(u => [...u, last]);
  }, [redo, marks, save]);
  // a text-mode highlight got rectangles on the page (or a page highlight got its text-mode anchor): kept, no undo step
  const placeRects = useCallback((m: Mark, rects: NRect[]) => save({ ...m, data: { ...(m.data as HighlightData), rects }, rev: nextRev(m.rev) }), [save]);
  const placeAnchor = useCallback((m: Mark, anchor: TextAnchor) => save({ ...m, data: { ...(m.data as HighlightData), anchor }, rev: nextRev(m.rev) }), [save]);
  const shown = useMemo(() => live(marks), [marks]);
  const byPage = useMemo(() => {
    const m = new Map<number, Mark[]>();
    for (const x of marks) { const l = m.get(x.page) ?? []; l.push(x); m.set(x.page, l); }
    return m;
  }, [marks]);

  // ---------- view state ----------
  const [tool, setTool] = useState<Tool>('select');
  const [hlColor, setHlColor] = useState<MarkColor>(() => readPref('hl', 'yellow'));
  const [penColor, setPenColor] = useState<MarkColor>(() => readPref('pen', 'black'));
  const [paper, setPaper] = useState<Paper>(() => readPref('paper', 'light'));
  const [fontSize, setFontSize] = useState<number>(() => readPref('fs', 18));
  const [lineHeight, setLineHeight] = useState<number>(() => readPref('lh', 1.65));
  const [zoom, setZoom] = useState<number>(1);
  const [panel, setPanel] = useState<Panel>(null);
  /** the phone's «⋯» menu of the bottom bar: what does not fit in one row at ≤600 px (bookmark, redo, zoom, export) */
  const [toolMenu, setToolMenu] = useState(false);
  const [thumbs, setThumbs] = useState<boolean>(() => readPref('thumbs', true));
  const [pageNow, setPageNow] = useState(1);
  const [pct, setPct] = useState(0);
  const [sel, setSel] = useState<(Selected & { text?: undefined }) | (TextSelected & { rects?: undefined }) | null>(null);
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [flash, setFlash] = useState<string | undefined>();
  const [textTarget, setTextTarget] = useState<{ block?: string; page?: number; n: number } | null>(null);
  const [noText, setNoText] = useState<Record<number, boolean>>({});
  const [exporting, setExporting] = useState(false);
  useEffect(() => writePref('paper', paper), [paper]);
  useEffect(() => writePref('fs', fontSize), [fontSize]);
  useEffect(() => writePref('lh', lineHeight), [lineHeight]);
  useEffect(() => writePref('hl', hlColor), [hlColor]);
  useEffect(() => writePref('pen', penColor), [penColor]);
  useEffect(() => writePref('thumbs', thumbs), [thumbs]);

  // ---------- layout (page mode) ----------
  const scroller = useRef<HTMLDivElement>(null);
  const [view, setView] = useState({ w: 390, h: 700, top: 0 });
  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setView(v => ({ ...v, w: el.clientWidth, h: el.clientHeight })));
    ro.observe(el);
    setView(v => ({ ...v, w: el.clientWidth, h: el.clientHeight }));
    return () => ro.disconnect();
  }, [doc, mode]);
  const fitW = fitScale('width', base[0], base[1], Math.min(view.w, 1100), view.h, view.w < 600 ? 8 : 24);
  const scale = clampZoom(fitW * zoom);
  const size = useCallback((n: number): [number, number] => sizes[n] ?? base, [sizes, base]);
  const layout = useMemo(() => {
    const tops: number[] = [], heights: number[] = [];
    let y = GAP, maxW = 0;
    for (let n = 1; n <= pages; n++) {
      const [w, h] = size(n);
      tops.push(y); heights.push(h * scale);
      y += h * scale + GAP;
      maxW = Math.max(maxW, w * scale);
    }
    return { tops, heights, height: y, width: maxW };
  }, [pages, size, scale]);
  const onSize = useCallback((n: number, w: number, h: number) => {
    setSizes(s => (s[n] && s[n][0] === w && s[n][1] === h ? s : { ...s, [n]: [w, h] }));
  }, []);
  const onText = useCallback((n: number, has: boolean) => setNoText(s => (s[n] === !has ? s : { ...s, [n]: !has })), []);
  const visible = useMemo(() => visiblePages(layout.tops, layout.heights, view.top, view.h, 1), [layout, view.top, view.h]);
  const goPage = useCallback((n: number, smooth = false) => {
    const p = Math.max(1, Math.min(pages || 1, n));
    if (mode === 'text') { setTextTarget({ page: p, n: ++nonce.current }); return; }
    const el = scroller.current;
    if (el && layout.tops[p - 1] != null) el.scrollTo({ top: layout.tops[p - 1] - GAP, behavior: smooth ? 'smooth' : 'auto' });
  }, [pages, layout, mode]);
  // restore the last page once the document and the saved position are known
  const restored = useRef(false);
  useEffect(() => {
    if (restored.current || !doc || !startPage || mode !== 'page') return;
    restored.current = true;
    requestAnimationFrame(() => goPage(startPage));
  }, [doc, startPage, goPage, mode]);
  // a citation followed while the book is open (#page=N changed): go there
  useEffect(() => {
    const on = () => { const p = pageFromHash(window.location.hash); if (p) goPage(p, true); };
    window.addEventListener('hashchange', on);
    return () => window.removeEventListener('hashchange', on);
  }, [goPage]);
  // keep the reading position when the zoom changes
  const anchorPage = useRef(1);
  useEffect(() => {
    const el = scroller.current;
    if (!el || mode !== 'page' || !restored.current) return;
    const p = anchorPage.current;
    if (layout.tops[p - 1] != null) el.scrollTop = layout.tops[p - 1] - GAP;
  }, [scale]); // eslint-disable-line react-hooks/exhaustive-deps -- only on zoom
  const onScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const p = currentPage(layout.tops, el.scrollTop, el.clientHeight);
    anchorPage.current = p;
    setView(v => (Math.abs(v.top - el.scrollTop) < 40 && v.h === el.clientHeight ? v : { ...v, top: el.scrollTop, h: el.clientHeight }));
    if (p !== pageNow) setPageNow(p);
  };
  // the position goes to the device at once and to the account a few seconds later
  useEffect(() => {
    if (!doc || !startPage) return;
    void data.saveProgress(id, { page: pageNow, pages, zoom, mode, at: Date.now() }, lang);
  }, [data, pageNow, zoom, mode, doc, id, pages, lang, startPage]);

  // pinch zoom on touch screens (two fingers; one finger scrolls)
  const pinch = useRef<{ d: number; z: number } | null>(null);
  const [pinchScale, setPinchScale] = useState(1);
  const pinchScaleRef = useRef(1);
  useEffect(() => { pinchScaleRef.current = pinchScale; }, [pinchScale]);
  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const dist = (t: TouchList) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);
    const start = (e: TouchEvent) => { if (e.touches.length === 2) pinch.current = { d: dist(e.touches), z: zoom }; };
    const move = (e: TouchEvent) => {
      if (!pinch.current || e.touches.length !== 2) return;
      e.preventDefault();
      setPinchScale(pinchZoom(pinch.current.z, pinch.current.d, dist(e.touches)) / pinch.current.z);
    };
    const end = () => {
      if (!pinch.current) return;
      const z = clampZoom(pinch.current.z * pinchScaleRef.current);
      pinch.current = null;
      setPinchScale(1);
      setZoom(Math.min(4, Math.max(0.3, z)));
    };
    el.addEventListener('touchstart', start, { passive: true });
    el.addEventListener('touchmove', move, { passive: false });
    el.addEventListener('touchend', end);
    el.addEventListener('touchcancel', end);
    return () => { el.removeEventListener('touchstart', start); el.removeEventListener('touchmove', move); el.removeEventListener('touchend', end); el.removeEventListener('touchcancel', end); };
  }, [zoom, mode, doc]);

  // ---------- text mode ----------
  // fetched up front (it is small and static): the toggle appears only once the file is known to exist
  useEffect(() => {
    if (REFLOW[id] !== 'ok' || textDoc || textMissing || !signedIn) return;
    let on = true;
    fetch(textUrl(id), { credentials: 'same-origin', headers: fileHeaders() })
      .then(r => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))))
      .then((d: ReflowDoc) => {
        if (!on) return;
        if (!d || !Array.isArray(d.blocks) || !d.blocks.length) throw new Error('empty');
        setTextDoc({ ...d, toc: Array.isArray(d.toc) ? d.toc : [] });
      })
      .catch(() => { if (on) setTextMissing(true); });
    return () => { on = false; };
  }, [id, textDoc, textMissing, signedIn]);
  const switchMode = (m: 'page' | 'text') => {
    if (m === mode) return;
    setSel(null); setPanel(null);
    if (m === 'text') { setTool(t => (t === 'highlight' ? t : 'select')); setTextTarget({ page: pageNow, n: ++nonce.current }); }
    else { restored.current = false; setStartPage(pageNow); }
    setMode(m);
  };
  const onTextPosition = useCallback((p: number, share: number) => { setPageNow(p); setPct(share); }, []);

  // ---------- selections → highlights ----------
  const highlightFrom = useCallback((s: NonNullable<typeof sel>, color: MarkColor) => {
    const data: HighlightData = { rects: s.rects ?? [], quote: s.quote, prefix: s.prefix, suffix: s.suffix, ...('anchor' in s && s.anchor ? { anchor: s.anchor } : {}) };
    const m = create('highlight', s.page, color, data);
    window.getSelection()?.removeAllRanges();
    setSel(null);
    return m;
  }, [create]);
  const onSelect = useCallback((s: Selected | TextSelected | null, commitNow: boolean) => {
    if (!s) { setSel(null); return; }
    if (commitNow) highlightFrom(s, hlColor);
    else setSel(s);
  }, [highlightFrom, hlColor]);
  useEffect(() => {
    const clear = () => { const s = window.getSelection(); if (!s || s.isCollapsed) setSel(null); };
    document.addEventListener('selectionchange', clear);
    return () => document.removeEventListener('selectionchange', clear);
  }, []);

  // ---------- ink / notes ----------
  const onInk = useCallback((page: number, data: Mark['data']) => { create('ink', page, penColor, data); }, [create, penColor]);
  const onErase = useCallback((ids: string[]) => { for (const m of marks) if (ids.includes(m.id) && !m.deleted) remove(m); }, [marks, remove]);
  const onNoteAt = useCallback((page: number, x: number, y: number) => setDialog({ kind: 'note', page, x, y }), []);
  const openMark = useCallback((m: Mark) => setDialog({ kind: 'note', page: m.page, mark: m }), []);
  const bookmark = shown.find(m => m.kind === 'bookmark' && m.page === pageNow);
  const toggleBookmark = () => {
    if (bookmark) remove(bookmark);
    else create('bookmark', pageNow, null, { label: '' });
    toast(bookmark ? tt('Бетбелгі алынды', 'Закладка убрана') : tt(`${pageNow}-бет белгіленді`, `Закладка на странице ${pageNow}`));
  };

  // ---------- search ----------
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<{ page: number; snippet: string }[]>([]);
  const [searching, setSearching] = useState(false);
  const [searched, setSearched] = useState('');
  const searchRun = useRef(0);
  const runSearch = async () => {
    const term = q.trim();
    const run = ++searchRun.current;
    setHits([]); setSearched(term);
    if (term.length < 2) return;
    if (mode === 'text' && textDoc) {
      const low = term.toLowerCase();
      setHits(textDoc.blocks.filter(b => b.text?.toLowerCase().includes(low)).slice(0, 300).map(b => {
        const i = b.text!.toLowerCase().indexOf(low);
        return { page: b.page, snippet: (i > 30 ? '…' : '') + b.text!.slice(Math.max(0, i - 30), i + term.length + 50) };
      }));
      return;
    }
    if (!doc) return;
    setSearching(true);
    const out: { page: number; snippet: string }[] = [];
    for (let n = 1; n <= doc.numPages && run === searchRun.current; n++) {
      try {
        const items = await pageItems(await doc.getPage(n));
        const text = items.map(i => i.str).join(' ');
        const f = findQuote(text, term);
        if (f) {
          out.push({ page: n, snippet: (f.start > 30 ? '…' : '') + text.slice(Math.max(0, f.start - 30), f.end + 50).replace(/\s+/g, ' ') });
          if (run === searchRun.current) setHits([...out]);
        }
      } catch { /* a broken page: skip */ }
    }
    if (run === searchRun.current) setSearching(false);
  };

  // ---------- export ----------
  const exportPdf = async () => {
    if (!book || exporting) return;
    setExporting(true);
    try {
      const r = await fetch(book.url, { credentials: 'same-origin', headers: fileHeaders() });
      const access = accessOf(r.status);
      if (access === 'signin' || access === 'restricted') { setDenied(access); return; }
      if (access !== 'ok') throw new Error(String(r.status));
      const bytes = await r.arrayBuffer();
      const out = await burnIn(bytes, shown, async m => {
        if (!doc) return [];
        const d = m.data as HighlightData;
        const items = await pageItems(await doc.getPage(m.page));
        const f = findQuote(items.map(i => i.str).join(' '), d.quote, d.prefix, d.suffix);
        return f ? itemRects(items, f.start, f.end) : [];
      });
      const url = URL.createObjectURL(new Blob([out.slice().buffer as ArrayBuffer], { type: 'application/pdf' }));
      const a = document.createElement('a');
      a.href = url; a.download = exportName(book.name);
      document.body.appendChild(a); a.click(); a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 30_000);
      toast(tt('Белгілері бар PDF жүктелді', 'PDF с пометками скачан'));
    } catch {
      toast(tt('PDF жасалмады. Қайталап көріңіз.', 'Не удалось сделать PDF. Попробуйте ещё раз.'));
    } finally { setExporting(false); }
  };

  // ---------- flashcards ----------
  const saveCard = (front: string, backText: string, page: number) => {
    if (!book) return;
    const deckId = `book-${id}`;
    const card = { q: front.trim().slice(0, 1000), a: backText.trim().slice(0, 1000), src: `${book.name}, ${tt(`${page}-бет`, `с. ${page}`)}` };
    update(s => {
      let d = s.decks.find(x => x.id === deckId);
      if (!d) { d = { id: deckId, name: book.name.slice(0, 120), cards: [] }; s.decks.push(d); }
      d.cards.push(card);
    });
    toast(tt('Карточка «Карточкалар» бөліміне қосылды', 'Карточка добавлена в «Карточки»'));
  };
  const deckCount = S.decks.find(d => d.id === `book-${id}`)?.cards.length ?? 0;

  // ---------- keyboard ----------
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t.closest('input, textarea, select, [contenteditable]')) return;
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z') { e.preventDefault(); if (e.shiftKey) doRedo(); else doUndo(); return; }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') { e.preventDefault(); setPanel('search'); return; }
      if (e.key === 'Escape') { setPanel(null); setSel(null); setDialog(null); setToolMenu(false); return; }
      if (mode !== 'page') return;
      if (e.key === 'ArrowRight' || e.key === 'PageDown') { e.preventDefault(); goPage(pageNow + 1, true); }
      else if (e.key === 'ArrowLeft' || e.key === 'PageUp') { e.preventDefault(); goPage(pageNow - 1, true); }
      else if (e.key === '+' || e.key === '=') setZoom(z => Math.min(4, z * 1.2));
      else if (e.key === '-') setZoom(z => Math.max(0.3, z / 1.2));
    };
    window.addEventListener('keydown', on);
    return () => window.removeEventListener('keydown', on);
  }, [doUndo, doRedo, goPage, pageNow, mode]);

  const leave = () => { if (window.history.length > 1) back(); else go('useful'); };

  // ---------- states ----------
  const shell = (body: ReactNode) => (
    <div className="rd" data-paper={paper} role="dialog" aria-modal="true" aria-label={tt('Кітап оқу', 'Чтение книги')}>
      <div className="rd-top"><IB n="back" label={tt('Артқа', 'Назад')} onClick={leave} /><div className="rd-title"><b>{book?.name ?? tt('Кітап', 'Книга')}</b></div></div>
      <div className="rd-body"><div className="rd-state">{body}</div></div>
      <div />
    </div>
  );
  if (cfg.features.reader === false) return shell(<><h2>{tt('Оқу құралы өшірулі', 'Читалка выключена')}</h2><p>{tt('Файлды кітапханадан жүктеп алыңыз.', 'Скачайте файл из библиотеки.')}</p></>);
  if (!book) return shell(<><h2>{tt('Кітап табылмады', 'Книга не найдена')}</h2><p>{tt('Бұл файлды сайтта ашу мүмкін емес. Кітапханадан басқасын таңдаңыз.', 'Этот файл нельзя открыть на сайте. Выберите другой в библиотеке.')}</p><button className="btn" type="button" onClick={() => go('useful')}>{tt('Кітапханаға', 'В библиотеку')}</button></>);
  if (!signedIn || denied === 'signin') return shell(<>
    <h2 id="rdNeedSignIn">{signedIn ? tt('Қайта кіріңіз', 'Войдите снова') : tt('Кітапты оқу үшін кіріңіз', 'Войдите, чтобы читать книгу')}</h2>
    <p>{signedIn ? tt('Кіру мерзімі бітті. Кітапты ашу үшін аккаунтқа қайта кіріңіз: белгілеріңіз осы құрылғыда сақталған.', 'Сессия истекла. Чтобы открыть книгу, войдите снова: ваши пометки сохранены на этом устройстве.')
      : tt('Кітапхана файлдары тек аккаунтқа кірген студенттерге ашық. Кіру тегін: Google, Telegram немесе email арқылы.', 'Файлы библиотеки доступны только после входа в аккаунт. Вход бесплатный: через Google, Telegram или email.')}</p>
    <div className="rd-row"><button className="btn" type="button" id="rdSignInGo" onClick={() => go('profile')}>{tt('Кіру', 'Войти')}</button><button className="btn ghost" type="button" onClick={() => go('useful')}>{tt('Кітапханаға', 'В библиотеку')}</button></div>
  </>);
  if (denied === 'restricted') return shell(<><h2>{tt('Файл жабық', 'Файл недоступен')}</h2><p>{tt('Аккаунтыңыз әкімші шешімімен шектелген: кітапхана файлдары уақытша жабық. Сұрақ болса, қолдауға жазыңыз.', 'Ваш аккаунт ограничен администратором: файлы библиотеки временно недоступны. По вопросам напишите в поддержку.')}</p><button className="btn ghost" type="button" onClick={() => go('useful')}>{tt('Кітапханаға', 'В библиотеку')}</button></>);
  if (err && mode === 'page') return shell(<><h2>{tt('Кітап ашылмады', 'Книга не открылась')}</h2><p>{tt('Интернетті тексеріп, қайталап көріңіз. Файлды жүктеп алуға да болады.', 'Проверьте интернет и попробуйте ещё раз. Файл можно и скачать.')}</p><div className="rd-row"><button className="btn" type="button" onClick={() => { setErr(''); setDoc(null); setAttempt(a => a + 1); }}>{tt('Қайталау', 'Повторить')}</button><FileLink className="btn ghost" url={book.url} onSignIn={() => setDenied('signin')}>{tt('Жүктеу', 'Скачать')}</FileLink></div></>);

  const pageLabel = tt(`${pageNow} / ${pages || '…'}`, `${pageNow} / ${pages || '…'}`);
  const syncText = !signed ? tt('Осы құрылғыда', 'На этом устройстве')
    : sync === 'synced' ? tt('Сақталды', 'Сохранено') : sync === 'offline' ? tt('Желі жоқ — кейін жіберіледі', 'Нет сети — отправим позже')
    : sync === 'limit' ? tt('Белгі шегі толды', 'Лимит пометок') : tt('Жіберілуде…', 'Отправляется…');
  const pageHasNoText = mode === 'page' && noText[pageNow] === true;

  const list = [...shown].sort((a, b) => a.page - b.page || a.rev - b.rev);
  const jumpTo = (m: Mark) => {
    setPanel(p => (view.w < 1100 ? null : p));
    setFlash(m.id); setTimeout(() => setFlash(undefined), 2200);
    if (mode === 'text') {
      const a = (m.data as HighlightData).anchor;
      setTextTarget({ block: a?.block, page: m.page, n: ++nonce.current });
    } else goPage(m.page, true);
  };
  /** a citation of «Кітаптан сұра»: this book's page, kept in the address (#page=N) so it can be shared */
  const openCite = (c: Cite) => {
    if (c.book !== id) { go('read:' + c.book); return; }
    if (view.w < 1100) setPanel(null);
    window.history.replaceState(window.history.state, '', `#page=${c.page}`);
    goPage(c.page, true);
  };
  const kindLabel = (k: MarkKind) => k === 'highlight' ? tt('Бояу', 'Выделение') : k === 'ink' ? tt('Сызба', 'Рисунок') : k === 'note' ? tt('Жазба', 'Заметка') : tt('Бетбелгі', 'Закладка');

  return (
    <div className="rd" data-paper={paper} role="dialog" aria-modal="true" aria-label={tt(`Кітап: ${book.name}`, `Книга: ${book.name}`)}>
      <div>
        <div className="rd-top">
          <IB n="back" label={tt('Артқа', 'Назад')} onClick={leave} />
          {mode === 'page' ? <IB n="panel" className="rd-hide-sm" label={tt('Беттер тізімі', 'Миниатюры страниц')} pressed={thumbs} onClick={() => setThumbs(v => !v)} /> : null}
          <div className="rd-title">
            <b>{book.name}</b>
            <span>{mode === 'text' ? tt(`${Math.round(pct * 100)}% оқылды · ${pageNow}-бет`, `Прочитано ${Math.round(pct * 100)}% · с. ${pageNow}`) : syncText}</span>
          </div>
          {mode === 'page' ? (
            <button type="button" className="rd-pagebtn num" id="rdPage" aria-label={tt('Бетке өту', 'Перейти на страницу')}
              onClick={() => { const v = window.prompt(tt('Бет нөмірі', 'Номер страницы'), String(pageNow)); if (v && Number(v) > 0) goPage(Number(v)); }}>{pageLabel}</button>
          ) : null}
          {reflowOk && textDoc ? <IB id="rdMode" n={mode === 'page' ? 'text' : 'page'} label={mode === 'page' ? tt('Мәтін режимі', 'Режим текста') : tt('Бет режимі', 'Режим страниц')} onClick={() => switchMode(mode === 'page' ? 'text' : 'page')} /> : null}
          {cfg.features.notebook ? <IB id="rdAsk" n="ask" label={tt('Кітаптан сұра', 'Спросить у книги')} pressed={panel === 'ask'} onClick={() => setPanel(p => (p === 'ask' ? null : 'ask'))} /> : null}
          <IB id="rdSearch" n="search" label={tt('Кітаптан іздеу', 'Поиск по книге')} pressed={panel === 'search'} onClick={() => setPanel(p => (p === 'search' ? null : 'search'))} />
          <IB id="rdMarks" n="list" label={tt('Белгілер', 'Пометки')} pressed={panel === 'marks'} onClick={() => setPanel(p => (p === 'marks' ? null : 'marks'))} />
          <IB id="rdMore" n="more" label={tt('Баптаулар', 'Настройки')} pressed={panel === 'more'} onClick={() => setPanel(p => (p === 'more' ? null : 'more'))} />
        </div>
        {!signed && shown.length ? (
          <div className="rd-banner" id="rdSignIn">
            <p>{tt('Белгілер осы құрылғыда сақталады.', 'Пометки хранятся на этом устройстве.')}</p>
            <button className="btn secondary" type="button" onClick={() => go('profile')}>{tt('Кіру', 'Войти')}</button>
          </div>
        ) : null}
      </div>

      <div className="rd-body">
        {mode === 'page' && doc ? (
          <nav className="rd-side" data-open={thumbs ? '1' : '0'} aria-label={tt('Беттер', 'Страницы')}>
            <Thumbs doc={doc} pages={pages} current={pageNow} onFail={onReadFail} onPick={n => goPage(n)} label={n => tt(`${n}-бет`, `Страница ${n}`)} />
          </nav>
        ) : null}

        {mode === 'page' ? (
          <div ref={scroller} className="rd-scroll" onScroll={onScroll} data-testid="reader-pages">
            {!doc ? (
              <div className="rd-state" role="status">
                <h2>{tt('Кітап ашылып жатыр…', 'Книга открывается…')}</h2>
                <div className="rd-bar-progress"><i style={{ width: `${Math.min(100, (loaded / (1024 * 1024)) * 25)}%` }} /></div>
                <p>{tt('Тек ашылған беттер жүктеледі — үлкен кітап та тез ашылады.', 'Загружаются только открытые страницы — даже большая книга открывается быстро.')}</p>
              </div>
            ) : (
              <div className="rd-pages" style={{ height: layout.height, width: Math.max(layout.width + 16, 100) + 'px', transform: pinchScale !== 1 ? `scale(${pinchScale})` : undefined, transformOrigin: 'top center' }}>
                {visible.map(n => {
                  const [w, h] = size(n);
                  return (
                    <PageView key={n} doc={doc} page={n} scale={scale} w={w} h={h} top={layout.tops[n - 1]} marks={byPage.get(n) ?? []}
                      tool={tool} penColor={penColor} bookmarked={shown.some(m => m.kind === 'bookmark' && m.page === n)}
                      search={panel === 'search' ? searched : ''} flash={flash} label={tt(`${n}-бет`, `Страница ${n}`)} noteLabel={tt('Жазба', 'Заметка')}
                      onSize={onSize} onText={onText} onSelect={onSelect} onInk={onInk} onErase={onErase} onNoteAt={onNoteAt} onOpenMark={openMark} onPlace={placeRects} onFail={onReadFail} />
                  );
                })}
              </div>
            )}
          </div>
        ) : textDoc ? (
          <TextView doc={textDoc} marks={marks} fontSize={fontSize} lineHeight={lineHeight} target={textTarget} flash={flash}
            pageLabel={n => tt(`${n}-бет`, `с. ${n}`)} onSelect={onSelect} onPosition={onTextPosition} onPlace={placeAnchor} onOpenMark={openMark}
            commitOnSelect={tool === 'highlight'} />
        ) : (
          <div className="rd-state" role="status">
            <h2>{tt('Мәтін дайындалып жатыр…', 'Готовим текст…')}</h2>
          </div>
        )}

        {panel === 'marks' ? (
          <aside className="rd-panel" aria-label={tt('Белгілер', 'Пометки')} id="rdMarksPanel">
            <header><h2>{tt(`Белгілер (${list.length})`, `Пометки (${list.length})`)}</h2><IB n="x" label={tt('Жабу', 'Закрыть')} onClick={() => setPanel(null)} /></header>
            <div className="rd-pbody">
              {list.length ? list.map(m => {
                const d = m.data as HighlightData & NoteData;
                const text = m.kind === 'highlight' ? d.quote : m.kind === 'note' ? d.text : m.kind === 'ink' ? tt('Қолмен сызылған', 'Рисунок от руки') : tt('Бетбелгі', 'Закладка');
                return (
                  <div key={m.id} className="rd-row" style={{ flexWrap: 'nowrap' }}>
                    <button type="button" className="rd-item" onClick={() => jumpTo(m)}>
                      <span className="rd-swatch" style={m.color ? undefined : { background: 'var(--surface-2)' }} data-c={m.color ?? ''} />
                      <span><small>{kindLabel(m.kind)} · {tt(`${m.page}-бет`, `с. ${m.page}`)}</small><p>{text}</p>{m.kind === 'highlight' && d.note ? <small>{d.note}</small> : null}</span>
                      <span />
                    </button>
                    <IB n="trash" label={tt('Өшіру', 'Удалить')} onClick={() => remove(m)} />
                  </div>
                );
              }) : <p className="small muted">{tt('Әзірге белгі жоқ. Мәтінді белгілеңіз, қаламмен сызыңыз немесе жазба қалдырыңыз.', 'Пометок пока нет. Выделите текст, нарисуйте пером или оставьте заметку.')}</p>}
              {deckCount ? <button className="btn ghost" type="button" onClick={() => go('cards')}>{tt(`Осы кітаптың карточкалары: ${deckCount}`, `Карточки этой книги: ${deckCount}`)}</button> : null}
            </div>
          </aside>
        ) : null}

        {panel === 'search' ? (
          <aside className="rd-panel" aria-label={tt('Іздеу', 'Поиск')}>
            <header><h2>{tt('Кітаптан іздеу', 'Поиск по книге')}</h2><IB n="x" label={tt('Жабу', 'Закрыть')} onClick={() => { setPanel(null); searchRun.current++; }} /></header>
            <div className="rd-pbody">
              <form className="rd-row" onSubmit={e => { e.preventDefault(); void runSearch(); }} role="search">
                <input className="input" id="rdQ" type="search" value={q} onChange={e => setQ(e.target.value)} placeholder={tt('Сөз не сөз тіркесі', 'Слово или фраза')} aria-label={tt('Іздеу', 'Поиск')} style={{ flex: 1 }} autoFocus />
                <button className="btn" type="submit">{tt('Іздеу', 'Найти')}</button>
              </form>
              {searching ? <p className="small muted" role="status">{tt(`Ізделуде… табылды: ${hits.length}`, `Ищем… найдено: ${hits.length}`)}</p> : null}
              {!searching && searched && !hits.length ? <p className="small muted">{tt('Табылмады. Сканерленген беттерде мәтін қабаты болмауы мүмкін.', 'Не найдено. На отсканированных страницах может не быть текстового слоя.')}</p> : null}
              {hits.map((h, i) => (
                <button key={i} type="button" className="rd-item" onClick={() => { goPage(h.page, true); if (view.w < 1100) setPanel(null); }}>
                  <span /><span><small>{tt(`${h.page}-бет`, `с. ${h.page}`)}</small><p>{h.snippet}</p></span><span />
                </button>
              ))}
            </div>
          </aside>
        ) : null}

        {panel === 'ask' && cfg.features.notebook ? (
          <aside className="rd-panel" aria-label={tt('Кітаптан сұра', 'Спросить у книги')} id="rdAskPanel">
            <header><h2>{tt('Кітаптан сұра', 'Спросить у книги')}</h2><IB n="x" label={tt('Жабу', 'Закрыть')} onClick={() => setPanel(null)} /></header>
            <div className="rd-pbody">
              <AskPanel book={id} name={book.name} pages={pages} page={pageNow} onCite={openCite} />
            </div>
          </aside>
        ) : null}

        {panel === 'toc' && textDoc ? (
          <aside className="rd-panel" aria-label={tt('Мазмұны', 'Оглавление')}>
            <header><h2>{tt('Мазмұны', 'Оглавление')}</h2><IB n="x" label={tt('Жабу', 'Закрыть')} onClick={() => setPanel(null)} /></header>
            <div className="rd-pbody">
              {textDoc.toc.length ? textDoc.toc.map(t => (
                <button key={t.id} type="button" className="rd-item" style={{ paddingLeft: 10 + (t.level - 1) * 14 }} onClick={() => { setTextTarget({ block: t.id, n: ++nonce.current }); if (view.w < 1100) setPanel(null); }}>
                  <span /><span><p>{t.text}</p></span><span />
                </button>
              )) : <p className="small muted">{tt('Бұл кітапта тараулар белгіленбеген.', 'В этой книге нет размеченных глав.')}</p>}
            </div>
          </aside>
        ) : null}

        {panel === 'more' ? (
          <aside className="rd-panel" aria-label={tt('Баптаулар', 'Настройки')} id="rdMorePanel">
            <header><h2>{tt('Баптаулар', 'Настройки')}</h2><IB n="x" label={tt('Жабу', 'Закрыть')} onClick={() => setPanel(null)} /></header>
            <div className="rd-pbody">
              <div className="rd-field">
                <label>{tt('Фон', 'Фон')}</label>
                <div className="seg" role="group" aria-label={tt('Фон', 'Фон')}>
                  {(['light', 'sepia', 'dark'] as Paper[]).map(p => (
                    <button key={p} type="button" aria-pressed={paper === p} onClick={() => setPaper(p)}>
                      {p === 'light' ? tt('Ақ', 'Светлый') : p === 'sepia' ? tt('Сепия', 'Сепия') : tt('Қараңғы', 'Тёмный')}
                    </button>
                  ))}
                </div>
              </div>
              {mode === 'page' ? (
                <div className="rd-field">
                  <label>{tt(`Масштаб: ${Math.round(zoom * 100)}%`, `Масштаб: ${Math.round(zoom * 100)}%`)}</label>
                  <div className="rd-row">
                    <button className="btn ghost" type="button" onClick={() => setZoom(1)}><RIcon n="fitWidth" s={18} /> {tt('Ені бойынша', 'По ширине')}</button>
                    <button className="btn ghost" type="button" onClick={() => setZoom(fitScale('page', base[0], base[1], Math.min(view.w, 1100), view.h, 16) / fitW)}><RIcon n="fitPage" s={18} /> {tt('Бүкіл бет', 'Страница целиком')}</button>
                  </div>
                </div>
              ) : (
                <>
                  <div className="rd-field">
                    <label htmlFor="rdFs">{tt(`Әріп өлшемі: ${fontSize}`, `Размер шрифта: ${fontSize}`)}</label>
                    <div className="rd-range"><span aria-hidden="true">A</span><input id="rdFs" type="range" min={14} max={28} step={1} value={fontSize} onChange={e => setFontSize(Number(e.target.value))} /><span aria-hidden="true" style={{ fontSize: 22 }}>A</span></div>
                  </div>
                  <div className="rd-field">
                    <label htmlFor="rdLh">{tt(`Жол аралығы: ${lineHeight.toFixed(2)}`, `Межстрочный: ${lineHeight.toFixed(2)}`)}</label>
                    <input id="rdLh" type="range" min={1.3} max={2.1} step={0.05} value={lineHeight} onChange={e => setLineHeight(Number(e.target.value))} />
                  </div>
                </>
              )}
              <button className="btn" type="button" id="rdExport" onClick={() => void exportPdf()} disabled={exporting}>
                <RIcon n="download" s={18} /> {exporting ? tt('Дайындалып жатыр…', 'Готовим…') : tt('Белгілерімен PDF жүктеу', 'Скачать PDF с пометками')}
              </button>
              <FileLink className="btn ghost" url={book.url} onSignIn={() => setDenied('signin')}>{tt('Түпнұсқа файлды жүктеу', 'Скачать исходный файл')}{book.size ? ` (${book.size})` : ''}</FileLink>
              <p className="small muted">{signed ? tt('Белгілер аккаунтыңызда сақталады; желі жоқта құрылғыда күтіп, кейін жіберіледі.', 'Пометки сохраняются в аккаунте; без сети ждут на устройстве и отправляются позже.')
                : tt('Белгілер осы құрылғыда сақталады.', 'Пометки хранятся на этом устройстве.')}</p>
            </div>
          </aside>
        ) : null}
      </div>

      <div className="rd-tools" role="toolbar" aria-label={tt('Құралдар', 'Инструменты')}>
        <IB n="select" label={tt('Оқу және белгілеу', 'Чтение и выделение')} pressed={tool === 'select'} onClick={() => setTool('select')} />
        <IB id="rdHl" n="highlight" label={tt('Бояу', 'Маркер текста')} pressed={tool === 'highlight'} onClick={() => setTool('highlight')} />
        {tool === 'highlight' ? (
          <span className="rd-dots" role="group" aria-label={tt('Бояу түсі', 'Цвет выделения')}>
            {HIGHLIGHT_COLORS.map(c => <button key={c} type="button" aria-pressed={hlColor === c} className="rd-dot" data-c={c} aria-label={colorName(c, tt)} onClick={() => setHlColor(c)} />)}
          </span>
        ) : null}
        {mode === 'page' ? (
          <>
            <IB id="rdPen" n="pen" label={tt('Қалам', 'Ручка')} pressed={tool === 'pen'} onClick={() => setTool('pen')} />
            <IB n="marker" label={tt('Маркер', 'Маркер')} pressed={tool === 'marker'} onClick={() => setTool('marker')} />
            <IB id="rdEraser" n="eraser" label={tt('Өшіргіш', 'Ластик')} pressed={tool === 'eraser'} onClick={() => setTool('eraser')} />
            {tool === 'pen' || tool === 'marker' ? (
              <span className="rd-dots" role="group" aria-label={tt('Қалам түсі', 'Цвет ручки')}>
                {PEN_COLORS.map(c => <button key={c} type="button" aria-pressed={penColor === c} className="rd-dot" data-c={c} aria-label={colorName(c, tt)} onClick={() => setPenColor(c)} />)}
              </span>
            ) : null}
            <IB id="rdNote" n="note" label={tt('Жазба қалдыру', 'Оставить заметку')} pressed={tool === 'note'} onClick={() => setTool('note')} />
            <IB id="rdBookmark" className="rd-fold" n="bookmark" label={bookmark ? tt('Бетбелгіні алу', 'Убрать закладку') : tt('Бетбелгі қою', 'Добавить закладку')} pressed={!!bookmark} onClick={toggleBookmark} />
          </>
        ) : (
          <>
            <IB n="toc" label={tt('Мазмұны', 'Оглавление')} pressed={panel === 'toc'} onClick={() => setPanel(p => (p === 'toc' ? null : 'toc'))} />
            <span className="rd-text-note">{tt('Қаламмен сызу — тек бет режимінде', 'Рисовать пером — только в режиме страниц')}</span>
          </>
        )}
        <span className="rd-sep rd-fold" aria-hidden="true" />
        <IB id="rdUndo" n="undo" label={tt('Болдырмау', 'Отменить')} onClick={doUndo} disabled={!undo.length} />
        <IB id="rdRedo" className="rd-fold" n="redo" label={tt('Қайтару', 'Повторить')} onClick={doRedo} disabled={!redo.length} />
        {mode === 'page' ? (
          <>
            <span className="rd-sep rd-fold" aria-hidden="true" />
            <IB className="rd-fold" n="zoomOut" label={tt('Кішірейту', 'Уменьшить')} onClick={() => setZoom(z => Math.max(0.3, z / 1.2))} />
            <IB className="rd-fold" n="zoomIn" label={tt('Үлкейту', 'Увеличить')} onClick={() => setZoom(z => Math.min(4, z * 1.2))} />
          </>
        ) : null}
        <IB id="rdToolMore" className="rd-foldbtn" n="more" label={tt('Тағы құралдар', 'Ещё инструменты')} pressed={toolMenu} onClick={() => setToolMenu(v => !v)} />
        {pageHasNoText && (tool === 'highlight' || tool === 'select') ? <span className="rd-text-note" role="status">{tt('Бұл бет сканерленген: мәтінді белгілеу жоқ, қаламмен сызуға болады', 'Страница отсканирована: выделять текст нельзя, можно рисовать пером')}</span> : null}
      </div>

      {toolMenu ? (
        <div className="rd-toolmenu" role="menu" id="rdToolMenu" aria-label={tt('Тағы құралдар', 'Ещё инструменты')} onClick={() => setToolMenu(false)}>
          {mode === 'page' ? <button type="button" role="menuitemcheckbox" id="rdBookmarkM" aria-checked={!!bookmark} onClick={toggleBookmark}><RIcon n="bookmark" s={20} /> {bookmark ? tt('Бетбелгіні алу', 'Убрать закладку') : tt('Бетбелгі қою', 'Добавить закладку')}</button> : null}
          <button type="button" role="menuitem" id="rdRedoM" disabled={!redo.length} onClick={doRedo}><RIcon n="redo" s={20} /> {tt('Қайтару', 'Повторить')}</button>
          {mode === 'page' ? (
            <>
              <button type="button" role="menuitem" onClick={() => setZoom(z => Math.min(4, z * 1.2))}><RIcon n="zoomIn" s={20} /> {tt('Үлкейту', 'Увеличить')}</button>
              <button type="button" role="menuitem" onClick={() => setZoom(z => Math.max(0.3, z / 1.2))}><RIcon n="zoomOut" s={20} /> {tt('Кішірейту', 'Уменьшить')}</button>
            </>
          ) : null}
          <button type="button" role="menuitem" id="rdExportM" disabled={exporting} onClick={() => void exportPdf()}><RIcon n="download" s={20} /> {tt('Белгілерімен PDF жүктеу', 'Скачать PDF с пометками')}</button>
        </div>
      ) : null}

      {sel ? (
        <div className="rd-pop" role="toolbar" aria-label={tt('Белгіленген мәтін', 'Выделенный текст')} id="rdPop"
          style={{ left: Math.max(8, Math.min(sel.x - 150, window.innerWidth - 320)), top: Math.min(sel.y + 10, window.innerHeight - 120) }}>
          {HIGHLIGHT_COLORS.map(c => <button key={c} type="button" className="rd-dot" data-c={c} aria-label={tt(`Бояу: ${colorName(c, tt)}`, `Выделить: ${colorName(c, tt)}`)} onClick={() => { setHlColor(c); highlightFrom(sel, c); }} />)}
          <span className="rd-sep" aria-hidden="true" />
          <IB n="note" label={tt('Жазбамен белгілеу', 'Выделить с заметкой')} onClick={() => { const m = highlightFrom(sel, hlColor); setDialog({ kind: 'note', page: m.page, mark: m }); }} />
          <IB n="card" label={tt('Карточка жаса', 'Сделать карточку')} onClick={() => { setDialog({ kind: 'card', page: sel.page, quote: sel.quote }); window.getSelection()?.removeAllRanges(); setSel(null); }} />
          <IB n="copy" label={tt('Көшіру', 'Копировать')} onClick={() => { copyText(sel.quote, toast, tt); setSel(null); }} />
        </div>
      ) : null}

      {dialog ? (
        <MarkDialog dialog={dialog} marks={marks} onClose={() => setDialog(null)}
          onNote={(text) => {
            if (dialog.mark) {
              const cur = marks.find(m => m.id === dialog.mark!.id) ?? dialog.mark;
              if (cur.kind === 'note') { if (text.trim()) edit(cur, { data: { ...(cur.data as NoteData), text: text.trim().slice(0, 2000) } }); else remove(cur); }
              else edit(cur, { data: { ...(cur.data as HighlightData), note: text.trim().slice(0, 2000) || undefined } });
            } else if (text.trim()) create('note', dialog.page, 'yellow', { x: dialog.x ?? 0.5, y: dialog.y ?? 0.1, text: text.trim().slice(0, 2000) });
            setDialog(null);
          }}
          onDelete={m => { remove(m); setDialog(null); }}
          onCard={(f, b) => { saveCard(f, b, dialog.page); setDialog(null); }}
          onMakeCard={m => setDialog({ kind: 'card', page: m.page, quote: (m.data as HighlightData).quote, mark: m })} />
      ) : null}
    </div>
  );
}

function colorName(c: MarkColor, tt: (kk: string, ru: string) => string) {
  switch (c) {
    case 'yellow': return tt('сары', 'жёлтый');
    case 'green': return tt('жасыл', 'зелёный');
    case 'blue': return tt('көк', 'синий');
    case 'pink': return tt('қызғылт', 'розовый');
    case 'red': return tt('қызыл', 'красный');
    case 'black': return tt('қара', 'чёрный');
    default: return tt('күлгін', 'фиолетовый');
  }
}

function MarkDialog({ dialog, marks, onClose, onNote, onDelete, onCard, onMakeCard }: {
  dialog: Dialog; marks: Mark[]; onClose: () => void; onNote: (text: string) => void; onDelete: (m: Mark) => void;
  onCard: (front: string, back: string) => void; onMakeCard: (m: Mark) => void;
}) {
  const { tt } = useApp();
  const cur = dialog.mark ? marks.find(m => m.id === dialog.mark!.id) ?? dialog.mark : null;
  const initial = cur?.kind === 'note' ? (cur.data as NoteData).text : cur?.kind === 'highlight' ? (cur.data as HighlightData).note ?? '' : '';
  const [text, setText] = useState(initial);
  const [front, setFront] = useState(dialog.quote ?? '');
  const [backText, setBack] = useState(cur?.kind === 'highlight' ? (cur.data as HighlightData).note ?? '' : '');
  const ref = useRef<HTMLTextAreaElement>(null);
  useEffect(() => { ref.current?.focus(); }, []);
  const { ref: dlgRef, onKeyDown: dlgKey } = useDialog<HTMLDivElement>(onClose);
  if (dialog.kind === 'card') {
    return (
      <div className="rd-dialog" onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
        <div role="dialog" aria-modal="true" aria-labelledby="rdCardH" id="rdCardDialog" ref={dlgRef} tabIndex={-1} onKeyDown={dlgKey}>
          <h2 id="rdCardH">{tt('Карточка жаса', 'Новая карточка')}</h2>
          <div className="rd-field"><label htmlFor="rdCardQ">{tt('Алдыңғы жағы (сұрақ)', 'Лицевая сторона (вопрос)')}</label>
            <textarea id="rdCardQ" className="input" value={front} onChange={e => setFront(e.target.value)} maxLength={1000} /></div>
          <div className="rd-field"><label htmlFor="rdCardA">{tt('Артқы жағы (жауап, мағынасы)', 'Обратная сторона (ответ, значение)')}</label>
            <textarea id="rdCardA" ref={ref} className="input" value={backText} onChange={e => setBack(e.target.value)} maxLength={1000} /></div>
          <p className="small muted">{tt(`Дереккөзі: кітап, ${dialog.page}-бет. Карточка «Карточкалар» бөліміндегі осы кітаптың жиынына түседі.`, `Источник: книга, с. ${dialog.page}. Карточка попадёт в набор этой книги в «Карточках».`)}</p>
          <div className="rd-row">
            <button className="btn" type="button" id="rdCardSave" disabled={!front.trim() || !backText.trim()} onClick={() => onCard(front, backText)}>{tt('Сақтау', 'Сохранить')}</button>
            <button className="btn ghost" type="button" onClick={onClose}>{tt('Бас тарту', 'Отмена')}</button>
          </div>
        </div>
      </div>
    );
  }
  const isHl = cur?.kind === 'highlight';
  return (
    <div className="rd-dialog" onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
      <div role="dialog" aria-modal="true" aria-labelledby="rdNoteH" id="rdNoteDialog" ref={dlgRef} tabIndex={-1} onKeyDown={dlgKey}>
        <h2 id="rdNoteH">{isHl ? tt('Бояуға жазба', 'Заметка к выделению') : cur ? tt('Жазба', 'Заметка') : tt('Жаңа жазба', 'Новая заметка')}</h2>
        {isHl ? <p className="small muted">«{(cur!.data as HighlightData).quote.slice(0, 200)}»</p> : null}
        <div className="rd-field"><label htmlFor="rdNoteText">{tt('Мәтін', 'Текст')}</label>
          <textarea id="rdNoteText" ref={ref} className="input" value={text} onChange={e => setText(e.target.value)} maxLength={2000} /></div>
        <div className="rd-row">
          <button className="btn" type="button" id="rdNoteSave" onClick={() => onNote(text)} disabled={!cur && !text.trim()}>{tt('Сақтау', 'Сохранить')}</button>
          {isHl ? <button className="btn ghost" type="button" onClick={() => onMakeCard(cur!)}>{tt('Карточка жаса', 'Сделать карточку')}</button> : null}
          {cur ? <button className="btn danger" type="button" onClick={() => onDelete(cur)}>{tt('Өшіру', 'Удалить')}</button> : null}
          <button className="btn ghost" type="button" onClick={onClose}>{tt('Жабу', 'Закрыть')}</button>
        </div>
      </div>
    </div>
  );
}

/** the desktop sidebar of page pictures: each one is drawn when it scrolls into view */
function Thumbs({ doc, pages, current, onPick, onFail, label }: { doc: PDFDocumentProxy; pages: number; current: number; onPick: (n: number) => void; onFail: (e: unknown) => void; label: (n: number) => string }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const root = ref.current;
    if (!root) return;
    const done = new Set<number>();
    const io = new IntersectionObserver(async entries => {
      for (const e of entries) {
        if (!e.isIntersecting) continue;
        const n = Number((e.target as HTMLElement).dataset.n);
        if (done.has(n)) continue;
        done.add(n);
        try {
          const pg = await doc.getPage(n);
          const vp = pg.getViewport({ scale: 1 });
          const v2 = pg.getViewport({ scale: 260 / vp.width });
          const cv = (e.target as HTMLElement).querySelector('canvas');
          if (!cv) continue;
          cv.width = v2.width; cv.height = v2.height;
          const ctx = cv.getContext('2d');
          if (ctx) await pg.render({ canvasContext: ctx, viewport: v2 }).promise;
        } catch (err) { if ((err as { name?: string })?.name !== 'RenderingCancelledException') onFail(err); }
      }
    }, { root: root.parentElement, rootMargin: '400px 0px' });
    root.querySelectorAll('[data-n]').forEach(el => io.observe(el));
    return () => io.disconnect();
  }, [doc, pages, onFail]);
  useEffect(() => { ref.current?.querySelector(`[data-n="${current}"]`)?.scrollIntoView({ block: 'nearest' }); }, [current]);
  return (
    <div ref={ref}>
      {Array.from({ length: pages }, (_, i) => i + 1).map(n => (
        <button key={n} type="button" className="rd-thumb" data-n={n} aria-current={n === current ? 'page' : undefined} aria-label={label(n)} onClick={() => onPick(n)}>
          <canvas width={130} height={180} aria-hidden="true" /><span>{n}</span>
        </button>
      ))}
    </div>
  );
}

export default Reader;
