import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  clampZoom, currentPage, denormRect, fitScale, hitsRects, hitsStroke, mergeLineRects, normPoint, normRect, pinchZoom,
  simplify, strokePath, strokePx, visiblePages, type NPoint, type NRect,
} from './geometry';
import { findQuote, itemRects, locateInBlocks, normalize, quoteOf, spanRanges } from './anchor';
import { MAX_BATCH, Queue, SyncError, backoff, memoryKV, type Batch } from './queue';
import { mergeMarks, newId, nextRev, type Mark } from './types';
import { burnIn, displayedWidth, toPdfPoint, toPdfRect } from './export';
import { bookIdOf, bookUrl, textUrl } from './books';

/* ---------- geometry: page coordinates are 0..1, so zoom does not matter ---------- */

test('normRect is zoom-independent: the same words at 1x and 2.5x give the same rectangle', () => {
  const at = (zoom: number) => {
    const page = { left: 40, top: 100, width: 600 * zoom, height: 800 * zoom };
    // a word 120..240 px across, 200..218 down, in unscaled page px
    return normRect({ left: 40 + 120 * zoom, top: 100 + 200 * zoom, width: 120 * zoom, height: 18 * zoom }, page);
  };
  assert.deepEqual(at(1), [0.2, 0.25, 0.2, 0.0225]);
  assert.deepEqual(at(2.5), at(1));
  assert.deepEqual(at(0.5), at(1));
});

test('normRect clips to the page and drops what lies outside', () => {
  const page = { left: 0, top: 0, width: 100, height: 200 };
  assert.deepEqual(normRect({ left: 90, top: 190, width: 50, height: 50 }, page), [0.9, 0.95, 0.1, 0.05]);
  assert.equal(normRect({ left: 120, top: 10, width: 10, height: 10 }, page), null);
  assert.equal(normRect({ left: 10, top: 10, width: 10, height: 10 }, { left: 0, top: 0, width: 0, height: 0 }), null);
});

test('denormRect inverts normRect at any page size', () => {
  const r: NRect = [0.25, 0.5, 0.5, 0.1];
  assert.deepEqual(denormRect(r, 400, 600), { left: 100, top: 300, width: 200, height: 60 });
  assert.deepEqual(denormRect(r, 800, 1200), { left: 200, top: 600, width: 400, height: 120 });
  const back = normRect({ left: 10 + 200, top: 20 + 600, width: 400, height: 120 }, { left: 10, top: 20, width: 800, height: 1200 });
  assert.deepEqual(back, r);
});

test('normPoint keeps pressure, defaults a mouse to 0.5 and clamps to the page', () => {
  const page = { left: 0, top: 0, width: 200, height: 400 };
  assert.deepEqual(normPoint(50, 100, page, 0.8), [0.25, 0.25, 0.8]);
  assert.deepEqual(normPoint(50, 100, page, 0), [0.25, 0.25, 0.5]);
  assert.deepEqual(normPoint(-10, 500, page), [0, 1, 0.5]);
});

test('mergeLineRects joins the fragments of each line and keeps lines apart', () => {
  const line1: NRect[] = [[0.1, 0.1, 0.1, 0.02], [0.205, 0.1, 0.1, 0.02], [0.31, 0.101, 0.05, 0.019]];
  const line2: NRect[] = [[0.1, 0.13, 0.3, 0.02]];
  const out = mergeLineRects([...line2, ...line1, [0.5, 0.5, 0, 0]]);
  assert.equal(out.length, 2);
  assert.deepEqual(out[0], [0.1, 0.1, 0.26, 0.02]);
  assert.deepEqual(out[1], line2[0]);
  // a far fragment on the same line stays separate (two columns)
  assert.equal(mergeLineRects([[0.1, 0.1, 0.1, 0.02], [0.6, 0.1, 0.1, 0.02]]).length, 2);
});

test('simplify drops near-duplicate points but keeps the ends', () => {
  const pts: NPoint[] = Array.from({ length: 100 }, (_, i) => [0.1 + i * 0.0001, 0.1, 0.5]);
  const s = simplify(pts);
  assert.ok(s.length < 15);
  assert.deepEqual(s[0], pts[0]);
  assert.deepEqual(s.at(-1), pts.at(-1));
  assert.equal(simplify([[0, 0, 0.5]]).length, 1);
});

test('stroke width scales with the page, a pen follows pressure, a marker does not', () => {
  assert.equal(strokePx(0.01, 500, 0.5, 'pen'), 5);
  assert.equal(strokePx(0.01, 1000, 0.5, 'pen'), 10);
  assert.equal(strokePx(0.01, 500, 1, 'pen'), 7.5);
  assert.equal(strokePx(0.01, 500, 1, 'marker'), 5);
});

test('eraser and highlight hit tests are in page coordinates', () => {
  const stroke: NPoint[] = [[0.1, 0.1, 0.5], [0.5, 0.1, 0.5]];
  assert.ok(hitsStroke(stroke, 0.3, 0.105, 0.01));
  assert.ok(!hitsStroke(stroke, 0.3, 0.2, 0.01));
  assert.ok(hitsStroke([[0.5, 0.5, 0.5]], 0.505, 0.5, 0.01));
  assert.ok(hitsRects([[0.1, 0.1, 0.2, 0.02]], 0.2, 0.11));
  assert.ok(!hitsRects([[0.1, 0.1, 0.2, 0.02]], 0.2, 0.15));
});

test('fit width / fit page, zoom limits and pinch', () => {
  assert.equal(fitScale('width', 600, 800, 632, 900, 16), 1);
  assert.equal(fitScale('page', 600, 800, 1432, 832, 16), 1);
  assert.equal(fitScale('width', 600, 800, 10032, 900, 16), 6);
  assert.equal(clampZoom(0.01), 0.25);
  assert.equal(clampZoom(NaN), 1);
  assert.equal(pinchZoom(1, 100, 200), 2);
  assert.equal(pinchZoom(2, 100, 50), 1);
  assert.equal(pinchZoom(1, 0, 50), 1);
});

test('virtualization: only the pages near the viewport, and the current page', () => {
  const heights = Array(100).fill(1000), tops = heights.map((_, i) => i * 1010);
  assert.deepEqual(visiblePages(tops, heights, 0, 800, 0), [1]);
  assert.deepEqual(visiblePages(tops, heights, 5050, 800, 1), [5, 6, 7]);
  assert.equal(currentPage(tops, 0, 800), 1);
  assert.equal(currentPage(tops, 5050, 900), 6);
  assert.equal(currentPage([], 0, 800), 1);
});

test('strokePath draws through every point at the page size', () => {
  assert.match(strokePath([[0, 0, 0.5], [0.5, 0.5, 0.5], [1, 1, 0.5]], 100, 200), /^M 0\.0 0\.0 Q 50\.0 100\.0 75\.0 150\.0 L 100\.0 200\.0$/);
  assert.equal(strokePath([], 1, 1), '');
});

/* ---------- anchoring between page mode and text mode ---------- */

test('normalize collapses whitespace and soft hyphens and maps back', () => {
  const { text, map } = normalize('  a\n\tb­c  ');
  assert.equal(text, 'a bc');
  assert.deepEqual(map, [2, 3, 5, 7]);
});

test('findQuote finds the words across different line breaks and picks the repeat by context', () => {
  const page = 'The city was\nbuilt in 1850. Later the city\ngrew fast.';
  const f = findQuote(page, 'the  city grew', 'Later ', ' fast');
  assert.ok(f);
  assert.equal(page.slice(f.start, f.end), 'the city\ngrew');
  // «city» twice: the context picks the second
  const g = findQuote(page, 'city', 'Later the ', '');
  assert.equal(g?.start, page.lastIndexOf('city'));
  const h = findQuote(page, 'city', 'The ', ' was');
  assert.equal(h?.start, page.indexOf('city'));
  assert.equal(findQuote(page, 'absent words'), null);
  // case-insensitive fallback
  assert.ok(findQuote(page, 'THE CITY WAS'));
});

test('quoteOf + locateInBlocks: a page-mode highlight found in text-mode blocks (and back)', () => {
  const pageText = 'Unit 1\nCollocations with make: make a decision, make an effort.';
  const s = pageText.indexOf('make a decision'), e = s + 'make a decision'.length;
  const q = quoteOf(pageText, s, e);
  assert.equal(q.quote, 'make a decision');
  assert.equal(q.suffix.startsWith(', make an effort'), true);
  const blocks = [{ id: 'p3-1', page: 3, text: 'Unit 1' }, { id: 'p3-2', page: 3, text: 'Collocations with make: make a decision, make an effort.' }];
  const at = locateInBlocks(blocks, 3, q.quote, q.prefix, q.suffix);
  assert.deepEqual(at, { block: 'p3-2', start: 24, end: 39 });
  // a paragraph the converter put on the previous page is still found
  assert.equal(locateInBlocks([{ id: 'p2-9', page: 2, text: 'x make a decision y' }], 3, 'make a decision')?.block, 'p2-9');
  assert.equal(locateInBlocks(blocks, 9, 'make a decision'), null);
});

test('spanRanges maps offsets of the joined text layer back to span pieces', () => {
  const spans = ['The city', 'was built', 'in 1850.'];
  const joined = spans.join(' ');
  const s = joined.indexOf('city was'), e = s + 'city was built in'.length;
  assert.deepEqual(spanRanges(spans, s, e), [[0, 4, 8], [1, 0, 9], [2, 0, 2]]);
  assert.deepEqual(spanRanges(spans, 0, 3), [[0, 0, 3]]);
});

test('itemRects cuts text items in proportion to the characters covered', () => {
  const items = [{ str: 'abcd', x: 0.1, y: 0.2, w: 0.4, h: 0.02 }, { str: 'efgh', x: 0.1, y: 0.25, w: 0.2, h: 0.02 }];
  // «cd ef»: the last half of item 1 and the first half of item 2
  assert.deepEqual(itemRects(items, 2, 7), [[0.3, 0.2, 0.2, 0.02], [0.1, 0.25, 0.1, 0.02]]);
  assert.deepEqual(itemRects(items, 20, 30), []);
});

/* ---------- marks ---------- */

const mark = (id: string, rev: number, extra: Partial<Mark> = {}): Mark =>
  ({ id, page: 1, kind: 'bookmark', color: null, data: { label: '' }, rev, ...extra });

test('ids and revisions', () => {
  const a = newId(), b = newId();
  assert.match(a, /^[A-Za-z0-9_-]{8,40}$/);
  assert.notEqual(a, b);
  assert.equal(nextRev(100, 50), 101);
  assert.equal(nextRev(100, 500), 500);
});

test('mergeMarks: per id the newer revision wins, tombstones included', () => {
  const local = [mark('aaaaaaaa1', 5), mark('aaaaaaaa2', 9, { deleted: true }), mark('aaaaaaaa3', 1)];
  const server = [mark('aaaaaaaa1', 7, { data: { label: 'server' } }), mark('aaaaaaaa2', 8), mark('aaaaaaaa4', 2)];
  const m = mergeMarks(local, server);
  assert.equal(m.length, 4);
  assert.deepEqual(m.find(x => x.id === 'aaaaaaaa1')?.data, { label: 'server' });
  assert.equal(m.find(x => x.id === 'aaaaaaaa2')?.deleted, true);
});

/* ---------- offline queue ---------- */

function server() {
  const calls: Batch[] = [];
  let fail: SyncError | null = null;
  const refuse = new Set<string>();
  const send = async (_file: string, b: Batch) => {
    calls.push(structuredClone(b));
    if (fail) throw fail;
    if (b.upserts.some(m => refuse.has(m.id))) throw new SyncError('invalid');
    return [...b.upserts, ...b.deletes.map(d => mark(d.id, d.rev, { deleted: true }))];
  };
  return { calls, send, setFail: (e: SyncError | null) => { fail = e; }, refuse };
}

test('queue coalesces changes of one mark and survives a reload', async () => {
  const kv = memoryKV();
  const q = new Queue(kv);
  await q.push('374', { op: 'up', mark: mark('aaaaaaaa1', 1) });
  await q.push('374', { op: 'up', mark: mark('aaaaaaaa1', 3, { data: { label: 'v3' } }) });
  await q.push('374', { op: 'up', mark: mark('aaaaaaaa1', 2) }); // older: ignored
  await q.push('374', { op: 'del', id: 'aaaaaaaa2', rev: 4 });
  const again = new Queue(kv); // a reload: a new queue over the same storage
  const ops = await again.pending('374');
  assert.equal(ops.length, 2);
  assert.deepEqual(ops[0].op === 'up' && ops[0].mark.data, { label: 'v3' });
  assert.deepEqual(await again.books(), ['374']);
});

test('flush sends batches of at most MAX_BATCH and empties the queue', async () => {
  const q = new Queue(memoryKV());
  for (let i = 0; i < 250; i++) await q.push('1', { op: 'up', mark: mark(`mark${String(i).padStart(6, '0')}`, 1) });
  await q.push('1', { op: 'del', id: 'gone00001', rev: 2 });
  const s = server();
  const r = await q.flush('1', s.send);
  assert.equal(r.sent, 251);
  assert.equal(r.left, 0);
  assert.equal(s.calls.length, 3);
  assert.ok(s.calls.every(c => c.upserts.length <= MAX_BATCH && c.deletes.length <= MAX_BATCH));
  assert.equal(r.server.length, 251);
  assert.deepEqual(await q.books(), []);
});

test('a failed send keeps everything; offline then online delivers once', async () => {
  const q = new Queue(memoryKV());
  await q.push('1', { op: 'up', mark: mark('aaaaaaaa1', 1) });
  const s = server();
  s.setFail(new SyncError('network'));
  let r = await q.flush('1', s.send);
  assert.equal(r.error, 'network');
  assert.equal(r.left, 1);
  s.setFail(new SyncError('auth'));
  r = await q.flush('1', s.send);
  assert.equal(r.error, 'auth');
  s.setFail(new SyncError('rate', 30));
  r = await q.flush('1', s.send);
  assert.equal(r.retryAfter, 30);
  s.setFail(null);
  r = await q.flush('1', s.send);
  assert.equal(r.sent, 1);
  assert.equal(r.left, 0);
  assert.equal(backoff(0), 1);
  assert.equal(backoff(3), 8);
  assert.equal(backoff(20), 300);
  assert.equal(backoff(1, 60), 60);
});

test('an edit made while a batch is in flight stays queued', async () => {
  const q = new Queue(memoryKV());
  await q.push('1', { op: 'up', mark: mark('aaaaaaaa1', 1) });
  let release!: () => void;
  const gate = new Promise<void>(r => { release = r; });
  let n = 0;
  const send = async (_f: string, b: Batch) => {
    n++;
    if (n === 1) await gate;
    return b.upserts;
  };
  const p = q.flush('1', send);
  await new Promise(r => setTimeout(r, 0));
  await q.push('1', { op: 'up', mark: mark('aaaaaaaa1', 2, { data: { label: 'edited' } }) });
  // a second flush while the first runs joins it
  assert.equal(q.flush('1', send), q.flush('1', send));
  release();
  const r = await p;
  assert.equal(n, 2); // the newer revision went in a second batch
  assert.equal(r.left, 0);
});

test('a refused mark is dropped alone; the rest go through', async () => {
  const q = new Queue(memoryKV());
  for (const id of ['goodmark1', 'badmark01', 'goodmark2']) await q.push('1', { op: 'up', mark: mark(id, 1) });
  const s = server();
  s.refuse.add('badmark01');
  const r = await q.flush('1', s.send);
  assert.equal(r.dropped, 1);
  assert.equal(r.sent, 2);
  assert.equal(r.left, 0);
  assert.deepEqual(r.server.map(m => m.id).sort(), ['goodmark1', 'goodmark2']);
});

test('the per-book limit (409) keeps the queue and reports it', async () => {
  const q = new Queue(memoryKV());
  await q.push('1', { op: 'up', mark: mark('aaaaaaaa1', 1) });
  const s = server();
  s.setFail(new SyncError('limit'));
  const r = await q.flush('1', s.send);
  assert.equal(r.error, 'limit');
  assert.equal(r.left, 1);
});

/* ---------- export ---------- */

test('page-relative → PDF user space through the crop box and /Rotate', () => {
  const box = { x: 10, y: 20, width: 600, height: 800 };
  assert.deepEqual(toPdfPoint(0, 0, box, 0), [10, 820]);
  assert.deepEqual(toPdfPoint(1, 1, box, 0), [610, 20]);
  assert.deepEqual(toPdfPoint(0, 0, box, 90), [10, 20]);
  assert.deepEqual(toPdfPoint(0, 0, box, 180), [610, 20]);
  assert.deepEqual(toPdfPoint(0, 0, box, 270), [610, 820]);
  assert.deepEqual(toPdfPoint(0.5, 0.5, box, 450), toPdfPoint(0.5, 0.5, box, 90));
  assert.deepEqual(toPdfRect([0.1, 0.1, 0.5, 0.25], box, 0), { x: 70, y: 540, width: 300, height: 200 });
  assert.equal(displayedWidth(box, 90), 800);
  assert.equal(displayedWidth(box, 0), 600);
});

test('burnIn draws highlights, ink and Cyrillic notes into a copy of the PDF', async () => {
  const { PDFDocument, PDFName, PDFArray } = await import('pdf-lib');
  const src = await PDFDocument.create();
  src.addPage([600, 800]);
  src.addPage([600, 800]);
  const bytes = await src.save();
  const marks: Mark[] = [
    { id: 'hhhhhhhh1', page: 1, kind: 'highlight', color: 'yellow', rev: 1, data: { rects: [[0.1, 0.1, 0.3, 0.02]], quote: 'x', note: 'Ескерту' } },
    { id: 'hhhhhhhh2', page: 2, kind: 'highlight', color: 'green', rev: 1, data: { rects: [], quote: 'placed later' } },
    { id: 'iiiiiiii1', page: 2, kind: 'ink', color: 'red', rev: 1, data: { tool: 'pen', width: 0.004, points: [[0.1, 0.1, 0.5], [0.2, 0.2, 0.9], [0.3, 0.2, 0.5]] } },
    { id: 'nnnnnnnn1', page: 2, kind: 'note', color: null, rev: 1, data: { x: 0.5, y: 0.5, text: 'Қазақша жазба — тексеру' } },
    { id: 'gone00001', page: 1, kind: 'note', color: null, rev: 2, deleted: true, data: { x: 0.5, y: 0.5, text: 'deleted' } },
  ];
  const placed: string[] = [];
  const out = await burnIn(bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer, marks, async m => { placed.push(m.id); return [[0.2, 0.3, 0.2, 0.02]]; });
  assert.deepEqual(placed, ['hhhhhhhh2']);
  const doc = await PDFDocument.load(out);
  assert.equal(doc.getPageCount(), 2);
  const annots = (i: number) => doc.getPage(i).node.lookupMaybe(PDFName.of('Annots'), PDFArray)?.size() ?? 0;
  assert.equal(annots(0), 1); // the highlight's note
  assert.equal(annots(1), 1); // the sticky note; the deleted one is not drawn
  assert.ok(out.length > bytes.length);
});

test('books open only from our own /files/swr/: the catalogue name as stored (already URL-encoded), nothing that escapes', () => {
  const id = (path: string) => bookIdOf({ name: 'x', path } as Parameters<typeof bookIdOf>[0]);
  assert.equal(id('147_Writing%20IELTS.pdf'), '147');
  assert.equal(bookUrl('147_Writing%20IELTS.pdf'), '/files/swr/147_Writing%20IELTS.pdf', 'not encoded twice');
  assert.equal(id('374_IELTS-Trainer.pdf'), '374');
  for (const bad of ['1_..%2F..%2Fetc.pdf', '2_a%2Fb.pdf', '3_a/b.pdf', '4_x.pdf?y', '5_%E0%A4%A.pdf', 'https://evil.example/6_x.pdf', '7_x.docx', 'x.pdf'])
    assert.equal(id(bad), null, bad);
  assert.equal(textUrl('147'), '/files/swr-text/147.json');
});
