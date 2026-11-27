/* «Кітаптан сұра» (FEATURE_NOTEBOOK, docs/NOTEBOOK.md): the pure parts, tested in logic.test.ts. A book is named by its
   ref: a library file id ("147") or an own upload ("u12"). The API answers in segments (text, or a citation of one
   page), so a citation is a real link and never parsed back out of the model's text here. */
import type { Card, Deck } from '@/lib/types';

export type BookRef = string;
export const isRef = (r: string) => /^(?:\d{1,12}|u\d{1,12})$/.test(r);
export const isUpload = (r: string) => /^u\d{1,12}$/.test(r);

export interface Cite { book: BookRef; page: number; snippet?: string }
export interface Segment { text?: string; cite?: Cite }
export interface Answer { found: boolean; text: string; segments: Segment[]; citations: Cite[] }

export type BookStatus = 'none' | 'pending' | 'indexing' | 'ready' | 'failed';
export interface BookState { book: BookRef; kind: 'library' | 'upload'; title: string; status: BookStatus; pages: number; donePages: number; chunks: number; note?: string; bytes?: number; createdAt?: string }

export interface Point { text: string; page: number; quote: string }
export interface StudyCard { q: string; a: string; page: number; quote: string }
export interface Question { q: string; options: string[]; answer: number; explain: string; page: number; quote: string }
export type StudyKind = 'summary' | 'cards' | 'quiz';
export interface Study { kind: StudyKind; found: boolean; book: BookRef; from: number; to: number; title?: string; points?: Point[]; cards?: StudyCard[]; questions?: Question[]; dropped: number; message?: string }

/** keep only well-formed segments: a citation needs a ref and a page number (the panel turns it into a link) */
export function cleanSegments(segs: unknown): Segment[] {
  if (!Array.isArray(segs)) return [];
  const out: Segment[] = [];
  for (const s of segs as Segment[]) {
    if (s && typeof s.text === 'string' && s.text) out.push({ text: s.text });
    else if (s?.cite && isRef(String(s.cite.book)) && Number.isInteger(s.cite.page) && s.cite.page > 0 && s.cite.page <= 5000) out.push({ cite: { book: String(s.cite.book), page: s.cite.page } });
  }
  return out;
}

/** «12-бет» / «с. 12» / «p. 12» */
export const pageLabel = (tt: (kk: string, ru: string) => string, n: number) => tt(`${n}-бет`, `с. ${n}`);

/** indexing progress, 0..1 (a book that has not started is 0) */
export function progress(s: Pick<BookState, 'status' | 'pages' | 'donePages'>): number {
  if (s.status === 'ready') return 1;
  if (!s.pages) return 0;
  return Math.max(0, Math.min(0.95, s.donePages / s.pages));
}

/** the page range a study output is made from: from..to, inside the book, at most 30 pages */
export function clampRange(from: number, to: number, pages: number, max = 30): [number, number] {
  const last = Math.max(1, pages || 1);
  let a = Math.round(Number.isFinite(from) ? from : 1);
  let b = Math.round(Number.isFinite(to) ? to : a);
  a = Math.min(Math.max(1, a), last);
  b = Math.min(Math.max(a, b), last);
  if (b - a + 1 > max) b = a + max - 1;
  return [a, b];
}

/** the deck flashcards from a book go to: the reader's own «book-<id>» deck for a library book, «nb-u<id>» for an upload */
export const deckId = (ref: BookRef) => (isUpload(ref) ? `nb-${ref}` : `book-${ref}`);

/** add the cards to the book's deck (created when missing), skipping cards that are already there; how many were added */
export function addCards(decks: Deck[], ref: BookRef, name: string, cards: StudyCard[], src: (page: number) => string): number {
  const id = deckId(ref);
  let d = decks.find(x => x.id === id);
  if (!d) { d = { id, name: name.slice(0, 120), cards: [] }; decks.push(d); }
  const have = new Set(d.cards.map(c => c.q.trim().toLowerCase() + '\u0000' + c.a.trim().toLowerCase()));
  let n = 0;
  for (const c of cards) {
    const card: Card = { q: c.q.trim().slice(0, 1000), a: c.a.trim().slice(0, 1000), src: src(c.page) };
    const key = card.q.toLowerCase() + '\u0000' + card.a.toLowerCase();
    if (!card.q || !card.a || have.has(key)) continue;
    have.add(key);
    d.cards.push(card);
    n++;
  }
  return n;
}

/** the reader's «#page=N» anchor (a citation link, /read/<id>#page=N); null when there is none */
export function pageFromHash(hash: string): number | null {
  const m = /^#(?:.*&)?page=(\d{1,5})(?:&|$)/.exec(hash || '');
  if (!m) return null;
  const n = Number(m[1]);
  return n >= 1 ? n : null;
}

/** the link a citation opens: the reader at the page (library) */
export const readerHref = (ref: BookRef, page: number) => `/read/${ref}#page=${page}`;
