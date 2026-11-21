/* The reader's marks as the device keeps them and the API (backend/internal/reader) stores them. */
import type { NPoint, NRect } from './geometry';

export type MarkKind = 'highlight' | 'ink' | 'note' | 'bookmark';
export type MarkColor = 'yellow' | 'green' | 'blue' | 'pink' | 'red' | 'black' | 'violet';
/** the four highlighter colours, in toolbar order */
export const HIGHLIGHT_COLORS: MarkColor[] = ['yellow', 'green', 'blue', 'pink'];
/** the pen colours */
export const PEN_COLORS: MarkColor[] = ['black', 'red', 'blue', 'violet'];

/** a place in the text-mode version: block id + character offsets in its text */
export interface TextAnchor { block: string; start: number; end: number }

export interface HighlightData {
  /** page-mode rectangles, one per line; empty when the highlight was made in text mode and not yet placed */
  rects: NRect[];
  /** the highlighted words, and a little context, so either mode can find them again */
  quote: string; prefix?: string; suffix?: string;
  anchor?: TextAnchor;
  note?: string;
}
export interface InkData { tool: 'pen' | 'marker'; width: number; points: NPoint[] }
export interface NoteData { x: number; y: number; text: string }
export interface BookmarkData { label: string }
export type MarkData = HighlightData | InkData | NoteData | BookmarkData;

export interface Mark {
  /** made on the device: random, 8–40 of [A-Za-z0-9_-] */
  id: string;
  page: number;
  kind: MarkKind;
  color: MarkColor | null;
  data: MarkData;
  /** the device's edit time (ms): the newest revision wins on every device */
  rev: number;
  /** a tombstone: kept so other devices drop the mark too */
  deleted?: boolean;
  createdAt?: string;
}

export interface Progress { page: number; pages?: number; zoom: number; mode: 'page' | 'text'; at: number }

/** a random mark id (crypto when available) */
export function newId(): string {
  const a = new Uint8Array(12);
  try { crypto.getRandomValues(a); } catch { for (let i = 0; i < a.length; i++) a[i] = Math.floor(Math.random() * 256); }
  return 'm' + Array.from(a, b => 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_'[b & 63]).join('');
}

/** a revision later than both now and `prev`, so two edits in the same millisecond still order */
export const nextRev = (prev = 0, now = Date.now()) => Math.max(now, prev + 1);

/** merge two copies of a book's marks: per id the higher revision wins (a tombstone is a revision too) */
export function mergeMarks(a: Mark[], b: Mark[]): Mark[] {
  const by = new Map<string, Mark>();
  for (const m of [...a, ...b]) {
    const cur = by.get(m.id);
    if (!cur || m.rev > cur.rev) by.set(m.id, m);
  }
  return [...by.values()].sort((x, y) => x.page - y.page || x.rev - y.rev);
}

/** the marks to show (no tombstones) */
export const live = (ms: Mark[]) => ms.filter(m => !m.deleted);
