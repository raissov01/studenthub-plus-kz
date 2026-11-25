/* Text anchoring shared by both reading modes. A highlight keeps the quoted words with a little context
   (prefix / suffix, as in the W3C TextQuoteSelector), plus where it was made: rectangles on the page (page mode) or a
   block id + offsets (text mode). The other mode finds it again by searching the quote on the same page, the
   context deciding between repeats. Whitespace and soft hyphens never count (the PDF's line breaks differ from the
   text mode's). Pure functions, no DOM. */

export interface Found { start: number; end: number }

const SOFT = /[­​]/;

/** the text with whitespace runs collapsed to one space and soft hyphens removed, and for every kept character its
    index in the original */
export function normalize(s: string): { text: string; map: number[] } {
  let text = '';
  const map: number[] = [];
  let space = true;
  for (let i = 0; i < s.length; i++) {
    const ch = s[i];
    if (SOFT.test(ch)) continue;
    if (/\s/.test(ch)) {
      if (!space) { text += ' '; map.push(i); space = true; }
      continue;
    }
    text += ch; map.push(i); space = false;
  }
  if (text.endsWith(' ')) { text = text.slice(0, -1); map.pop(); }
  return { text, map };
}

const CONTEXT = 32;

/** the quote and its context for the range [start, end) of `text` */
export function quoteOf(text: string, start: number, end: number): { quote: string; prefix: string; suffix: string } {
  return {
    quote: normalize(text.slice(start, end)).text.slice(0, 2000),
    prefix: normalize(text.slice(Math.max(0, start - CONTEXT * 2), start)).text.slice(-CONTEXT),
    suffix: normalize(text.slice(end, end + CONTEXT * 2)).text.slice(0, CONTEXT),
  };
}

/** common characters at the end of a and the start of… (context scoring) */
function tailMatch(a: string, b: string): number {
  let n = 0;
  while (n < a.length && n < b.length && a[a.length - 1 - n] === b[b.length - 1 - n]) n++;
  return n;
}
function headMatch(a: string, b: string): number {
  let n = 0;
  while (n < a.length && n < b.length && a[n] === b[n]) n++;
  return n;
}

/** Finds the quote in `text` (offsets into the original `text`); among repeats the one whose surroundings match the
    prefix and suffix best. Case-sensitive first, then case-insensitive. null when absent. */
export function findQuote(text: string, quote: string, prefix = '', suffix = ''): Found | null {
  const { text: t, map } = normalize(text);
  const q = normalize(quote).text;
  if (!q) return null;
  for (const fold of [false, true]) {
    const hay = fold ? t.toLowerCase() : t, needle = fold ? q.toLowerCase() : q;
    let best: { at: number; score: number } | null = null;
    for (let at = hay.indexOf(needle); at >= 0; at = hay.indexOf(needle, at + 1)) {
      const before = t.slice(Math.max(0, at - CONTEXT - 1), at).trimEnd();
      const after = t.slice(at + q.length, at + q.length + CONTEXT + 1).trimStart();
      const score = tailMatch(before, prefix.trimEnd()) + headMatch(after, suffix.trimStart());
      if (!best || score > best.score) best = { at, score };
    }
    if (best) return { start: map[best.at], end: map[best.at + q.length - 1] + 1 };
  }
  return null;
}

export interface TextBlock { id: string; page: number; text?: string }

/** the quote in text-mode blocks: searched on the given page first, then its neighbours (the conversion may put a
    paragraph that runs over a page break on either page) */
export function locateInBlocks(blocks: TextBlock[], page: number, quote: string, prefix = '', suffix = ''): { block: string; start: number; end: number } | null {
  for (const p of [page, page - 1, page + 1]) {
    for (const b of blocks) {
      if (b.page !== p || !b.text) continue;
      const f = findQuote(b.text, quote, prefix, suffix);
      if (f) return { block: b.id, ...f };
    }
  }
  return null;
}

/** Pieces of consecutive text nodes (the text layer's spans) covered by [start, end) of their concatenation with
    `joiner` between them: [node index, from, to] in each node's own text. */
export function spanRanges(texts: string[], start: number, end: number, joiner = ' '): [number, number, number][] {
  const out: [number, number, number][] = [];
  let pos = 0;
  texts.forEach((s, i) => {
    const a = pos, b = pos + s.length;
    const from = Math.max(start, a), to = Math.min(end, b);
    if (to > from) out.push([i, from - a, to - a]);
    pos = b + joiner.length;
  });
  return out;
}

/** the concatenation spanRanges expects */
export const joinSpans = (texts: string[], joiner = ' ') => texts.join(joiner);

/** a text item of a page, page-relative (pdf.ts pageItems) */
export interface ItemBox { str: string; x: number; y: number; w: number; h: number }

/** Rectangles (page-relative) covering [start, end) of the items' joined text, each item cut in proportion to its
    characters. Used where the text layer is not on screen: placing a text-mode highlight on the page for the PDF
    export. Less exact than the browser's own selection rectangles, enough for a highlighter stroke. */
export function itemRects(items: ItemBox[], start: number, end: number, joiner = ' '): [number, number, number, number][] {
  const r4 = (v: number) => Math.round(v * 1e4) / 1e4;
  const out: [number, number, number, number][] = [];
  for (const [i, from, to] of spanRanges(items.map(it => it.str), start, end, joiner)) {
    const it = items[i];
    const n = it.str.length || 1;
    const x = it.x + (it.w * from) / n, w = (it.w * (to - from)) / n;
    if (w > 0 && it.h > 0) out.push([r4(x), r4(it.y), r4(w), r4(it.h)]);
  }
  return out;
}
