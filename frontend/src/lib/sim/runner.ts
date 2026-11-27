/* Pure state of one module in the runner: the student's responses, the navigator cells and their counts, and the
   merge of the server's saved responses with ops still waiting in the outbox (resume after a reload: an op wins
   when its seq is past the server's last_seq). No React, no DOM: tested in runner.test.ts. */
import type { AnswerValue, Item, Op, ResponseView } from '@/lib/exam-api';

export interface Resp { value: AnswerValue; marked: boolean; eliminated: string[] }
export type Responses = Record<number, Resp>;

export const EMPTY: Resp = { value: null, marked: false, eliminated: [] };
export const respOf = (r: Responses, itemId: number): Resp => r[itemId] ?? EMPTY;

/** an answer counts when it says something: a non-blank text or option id, a non-empty choice list */
export function isAnswered(v: AnswerValue | undefined): boolean {
  if (v === null || v === undefined) return false;
  if (Array.isArray(v)) return v.length > 0;
  return v.trim() !== '';
}

/** apply one op to the responses (the same thing the server does with it) */
export function applyOp(r: Responses, op: Pick<Op, 'type' | 'payload'>): Responses {
  const p = op.payload as { item_id?: number; value?: AnswerValue; on?: boolean; ids?: string[] };
  if (typeof p.item_id !== 'number') return r;
  const cur = respOf(r, p.item_id);
  switch (op.type) {
    case 'answer': return { ...r, [p.item_id]: { ...cur, value: p.value ?? null } };
    case 'mark': return { ...r, [p.item_id]: { ...cur, marked: !!p.on } };
    case 'eliminate': return { ...r, [p.item_id]: { ...cur, eliminated: [...new Set(p.ids ?? [])].sort() } };
    default: return r;
  }
}

/** the responses of one run after a reload: the server's rows, then every queued op the server has not seen */
export function mergeResponses(server: ResponseView[], runId: number, queued: Op[], serverLastSeq: number): Responses {
  let r: Responses = {};
  for (const x of server) {
    if (x.run_id !== runId) continue;
    r[x.item_id] = { value: x.value ?? null, marked: !!x.marked, eliminated: [...(x.eliminated ?? [])].sort() };
  }
  for (const op of [...queued].sort((a, b) => a.seq - b.seq)) {
    if (op.run_id === runId && op.seq > serverLastSeq) r = applyOp(r, op);
  }
  return r;
}

export interface Cell { index: number; itemId: number; number: number; answered: boolean; flagged: boolean; current: boolean }

/** navigator cells: answered = filled, unanswered = dashed, current = ring, flagged = badge (design.md, never colour alone) */
export function cells(items: Item[], r: Responses, current: number): Cell[] {
  return items.map((it, index) => {
    const x = respOf(r, it.id);
    return { index, itemId: it.id, number: it.number, answered: isAnswered(x.value), flagged: x.marked, current: index === current };
  });
}

export interface Counts { answered: number; flagged: number; unanswered: number; total: number }
export function counts(items: Item[], r: Responses): Counts {
  let answered = 0, flagged = 0;
  for (const it of items) {
    const x = respOf(r, it.id);
    if (isAnswered(x.value)) answered++;
    if (x.marked) flagged++;
  }
  return { answered, flagged, unanswered: items.length - answered, total: items.length };
}

/** where a resumed module opens: the saved question if it is valid, else the first unanswered, else the first */
export function startIndex(items: Item[], r: Responses, saved: number | null): number {
  if (saved !== null && Number.isInteger(saved) && saved >= 0 && saved < items.length) return saved;
  const i = items.findIndex(it => !isAnswered(respOf(r, it.id).value));
  return i < 0 ? 0 : i;
}

/** arrow-key movement in the navigator grid (a list laid out in rows of `cols`) */
export function moveIndex(index: number, key: string, total: number, cols: number): number {
  const c = Math.max(1, cols);
  switch (key) {
    case 'ArrowRight': return Math.min(total - 1, index + 1);
    case 'ArrowLeft': return Math.max(0, index - 1);
    case 'ArrowDown': return Math.min(total - 1, index + c);
    case 'ArrowUp': return Math.max(0, index - c);
    case 'Home': return 0;
    case 'End': return total - 1;
    default: return index;
  }
}

/** toggle one option in the eliminator list */
export function toggleEliminated(list: string[], id: string): string[] {
  return (list.includes(id) ? list.filter(x => x !== id) : [...list, id]).sort();
}

/** a choose-N answer: add or remove an option, never more than n */
export function toggleMulti(value: AnswerValue, id: string, n: number): string[] {
  const cur = Array.isArray(value) ? value : [];
  if (cur.includes(id)) return cur.filter(x => x !== id);
  if (n > 0 && cur.length >= n) return cur;
  return [...cur, id].sort();
}

/** SAT student-produced response: what a grid-in accepts (digits, one '.', one '/', a leading '-'; ≤ 5 chars, 6 with '-') */
export function sprInput(raw: string): string {
  let s = raw.replace(/[^0-9./-]/g, '');
  s = s.replace(/(?!^)-/g, '');
  const firstDot = s.indexOf('.');
  if (firstDot >= 0) s = s.slice(0, firstDot + 1) + s.slice(firstDot + 1).replace(/\./g, '');
  const firstSlash = s.indexOf('/');
  if (firstSlash >= 0) s = s.slice(0, firstSlash + 1) + s.slice(firstSlash + 1).replace(/\//g, '');
  return s.slice(0, s.startsWith('-') ? 6 : 5);
}

/** words in a gap answer (IELTS «NO MORE THAN TWO WORDS» warns, never blocks) */
export const wordCount = (s: string) => s.trim().split(/\s+/).filter(Boolean).length;
