/* «Құжаттарды дайындау»: the student's own checklist of the documents an opportunity or a programme asks for.
   One checklist per list key: 'prog-<programme key>' (the vetted programmes of features/doccheck/data.ts, page
   /prep/<programme key>) or 'opp-<opportunity id>' (an opportunity of the feed whose `docs` are filled, its own page).
   Stored on the device (AppState.docChecks); a signed-in student's lists are also kept on the server
   (backend internal/doccheck, features/doccheck/sync.ts). Pure functions only; tested in logic.test.ts. */
import type { LText } from '@/lib/types';

type Tr = { kk: string; ru: string };
export type Ymd = string;

/** what a programme's document is, so the general guide and the Platonus shortcut can find it */
export type DocKind =
  | 'passport' | 'id_card' | 'study_cert' | 'transcript' | 'transcript_en' | 'diploma' | 'language_cert' | 'cv'
  | 'motivation' | 'recommendation' | 'research_plan' | 'photo' | 'medical' | 'bank' | 'offer' | 'visa' | 'form' | 'other';

/** one document of a vetted programme: the name, a short note the official page states, where it is stated and when */
export interface DocEntry { key: string; name: LText; note?: LText; kind: DocKind; url: string; checked: Ymd }
export interface StepEntry { text: LText; url: string; checked: Ymd }
export type ProgType = 'masters' | 'internship' | 'exchange' | 'wat';
export interface ProgrammeDocs {
  /** 'sch-<scholarship id>' | 'gi-<grad internship id>' | 'g-<guide key>' */
  key: string;
  type: ProgType;
  name: string;
  /** the official page the student applies on */
  url: string;
  docs: DocEntry[];
  steps: StepEntry[];
}

/** one checklist of the student */
export interface DocCheck {
  /** 'prog-<programme key>' | 'opp-<opportunity id>' */
  key: string;
  /** copied when the list is started, so «Менің өтінімдерім» shows it without the data or the feed */
  title: Tr;
  /** item keys ticked */
  done: string[];
  /** the number of items when it last changed (the list screens show done/total without loading the data) */
  total: number;
  /** the student's own target date when the programme has no official one ('' = none) */
  deadline: Ymd | '';
  /** last change, ms */
  at: number;
}

export const MAX_LISTS = 100;
export const MAX_ITEMS = 60;
const KEY_RE = /^(prog|opp)-[A-Za-z0-9_.-]{1,80}$/;
const ITEM_RE = /^[A-Za-z0-9_.-]{1,40}$/;
const isYmd = (s: unknown): s is Ymd => typeof s === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(Date.parse(s + 'T00:00:00Z'));
const str = (v: unknown, max: number) => (typeof v === 'string' ? v.slice(0, max) : '');

export const progKey = (programme: string) => 'prog-' + programme;
export const oppKey = (id: string) => 'opp-' + id;
export const validListKey = (k: string) => KEY_RE.test(k);

/** the screen a list opens: 'prog-sch-chevening' -> 'prep:sch-chevening', 'opp-adm-3' -> 'opp:adm-3' */
export function viewOfList(key: string): string {
  if (key.startsWith('prog-')) return 'prep:' + key.slice(5);
  if (key.startsWith('opp-')) return 'opp:' + key.slice(4);
  return 'applications';
}

/** a stable key for a free-text document of a feed opportunity (its Kazakh text), so a reorder keeps the ticks */
export function textKey(t: Tr): string {
  const s = (t.kk || t.ru).trim().toLowerCase().replace(/\s+/g, ' ');
  let h = 5381;
  for (let i = 0; i < s.length; i++) h = ((h * 33) ^ s.charCodeAt(i)) >>> 0;
  return 't' + h.toString(36);
}

/** the checklist items of a feed opportunity: its `docs`, one per line, duplicates once */
export function oppItems(docs: LText[]): { key: string; name: LText }[] {
  const out: { key: string; name: LText }[] = [];
  const seen = new Set<string>();
  for (const d of docs) {
    if (!d || !(d.kk || d.ru).trim()) continue;
    const key = textKey(d);
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ key, name: d });
  }
  return out;
}

/** the ticks of a list: the stored ones, or — before the student touched the new checklist — the old index marks of
    the opportunity page (AppState.oppDocs[id] = {index: true}). Those indexes point into the opportunity's raw `docs`
    (`rawDocs`), which may hold empty or repeated lines oppItems drops, so each mark goes through its own line's key */
export function doneOf(check: DocCheck | undefined, items: { key: string }[], legacy?: Record<string, boolean>, rawDocs?: LText[]): Set<string> {
  if (check) return new Set(check.done);
  const out = new Set<string>();
  const keys = new Set(items.map(i => i.key));
  for (const [i, on] of Object.entries(legacy ?? {})) {
    const d = rawDocs?.[+i];
    if (!on || !d || !(d.kk || d.ru).trim()) continue;
    const k = textKey(d);
    if (keys.has(k)) out.add(k);
  }
  return out;
}

/** Old per-index marks of the opportunity pages (AppState.oppDocs) as checklists, for copying unowned device work into
    an account. Only opportunities that still exist and whose marks still point at a document line produce a list. */
export function legacyOppChecks(oppDocs: Record<string, Record<string, boolean>>, opps: { id: string; title: LText; docs: LText[] }[], now: number): DocCheck[] {
  const out: DocCheck[] = [];
  for (const o of opps) {
    const marks = oppDocs[o.id];
    if (!marks) continue;
    const items = oppItems(o.docs);
    const done = [...doneOf(undefined, items, marks, o.docs)].slice(0, MAX_ITEMS);
    if (done.length) out.push({ key: 'opp-' + o.id, title: { kk: o.title.kk, ru: o.title.ru || o.title.kk }, done, total: items.length, deadline: '', at: now });
  }
  return out;
}

export interface Progress { done: number; total: number; pct: number }
/** ticks that are still items of the list (an item that left the list does not count) */
export function progressOf(items: { key: string }[], done: Set<string> | string[]): Progress {
  const set = done instanceof Set ? done : new Set(done);
  const n = items.filter(i => set.has(i.key)).length;
  const total = items.length;
  return { done: n, total, pct: total ? Math.round((n / total) * 100) : 0 };
}

/** whole days from `today` to `deadline` (both Almaty 'YYYY-MM-DD'); negative when it has passed, null without a date */
export function daysLeft(deadline: string | null | undefined, today: Ymd): number | null {
  const d = (deadline ?? '').slice(0, 10);
  if (!isYmd(d) || !isYmd(today)) return null;
  return Math.round((Date.parse(d + 'T00:00:00Z') - Date.parse(today + 'T00:00:00Z')) / 86_400_000);
}

/** can this list change: an existing list always; a new one only under the cap (MAX_LISTS started lists — the
    server keeps no more, so dropping an old list here would only make the server bring it back) */
export function canStart(list: DocCheck[], key: string): boolean {
  const active = list.filter(c => !isEmpty(c));
  return active.some(c => c.key === key) || active.length < MAX_LISTS;
}

/** tick or untick one item; the list is created on the first change (unchanged when the cap is reached: canStart) */
export function toggleItem(list: DocCheck[], key: string, base: { title: Tr; total: number }, item: string, on: boolean, now: number, seed?: Set<string>): DocCheck[] {
  const cur = list.find(c => c.key === key);
  const done = new Set(cur ? cur.done : seed ?? []);
  if (on) done.add(item); else done.delete(item);
  const next: DocCheck = { key, title: base.title, done: [...done].slice(0, MAX_ITEMS), total: base.total, deadline: cur?.deadline ?? '', at: nextChange(cur, now) };
  return changeList(list, cur, next);
}

/** the student's own target date ('' clears it) */
export function setDeadline(list: DocCheck[], key: string, base: { title: Tr; total: number }, deadline: string, now: number, seed?: Set<string>): DocCheck[] {
  const d = isYmd(deadline) ? deadline : '';
  const cur = list.find(c => c.key === key);
  const next: DocCheck = { key, title: base.title, done: cur ? cur.done : [...(seed ?? [])], total: base.total, deadline: d, at: nextChange(cur, now) };
  return changeList(list, cur, next);
}

function changeList(list: DocCheck[], current: DocCheck | undefined, next: DocCheck): DocCheck[] {
  if (isEmpty(next) && !current) return list;
  if (!isEmpty(next) && !canStart(list, next.key)) return list;
  return current ? list.map(c => c.key === next.key ? next : c) : [...list, next];
}

const nextChange = (current: DocCheck | undefined, now: number) => current ? Math.max(now, current.at + 1) : now;

/** «Тізімді тазалау»: the list becomes an empty tombstone with a fresh change time, so the clearing reaches the server
    and the other devices (a later empty copy wins the merge); it leaves the device once the server holds it (pruneSynced) */
export function clearList(list: DocCheck[], key: string, now: number): DocCheck[] {
  return list.map(c => (c.key === key ? { ...c, done: [], deadline: '', at: nextChange(c, now) } : c));
}

/** an empty list: nothing ticked, no date */
export const isEmpty = (c: Pick<DocCheck, 'done' | 'deadline'>) => !c.done.length && !c.deadline;

/** after a sync: empty lists the server already holds in this version are dropped from the device */
export function pruneSynced(list: DocCheck[], synced: Record<string, string>): DocCheck[] {
  return list.filter(c => !(isEmpty(c) && synced[c.key] === checkSig(c)));
}

/** stored lists (absent before the feature) -> valid ones, one per key */
export function cleanDocChecks(raw: unknown): DocCheck[] {
  const out: DocCheck[] = [];
  const seen = new Set<string>();
  for (const x of Array.isArray(raw) ? raw : []) {
    const c = cleanOne(x);
    if (!c || seen.has(c.key)) continue;
    seen.add(c.key);
    out.push(c);
  }
  return out;
}

export function cleanOne(x: unknown): DocCheck | null {
  if (!x || typeof x !== 'object') return null;
  const r = x as Partial<DocCheck>;
  if (typeof r.key !== 'string' || !KEY_RE.test(r.key)) return null;
  const t = r.title && typeof r.title === 'object' ? r.title : { kk: '', ru: '' };
  const done = [...new Set((Array.isArray(r.done) ? r.done : []).filter((d): d is string => typeof d === 'string' && ITEM_RE.test(d)))].slice(0, MAX_ITEMS);
  const total = typeof r.total === 'number' && Number.isInteger(r.total) && r.total >= 0 ? Math.min(r.total, MAX_ITEMS) : 0;
  return {
    key: r.key, title: { kk: str(t.kk, 200), ru: str(t.ru, 200) }, done, total,
    deadline: isYmd(r.deadline) ? r.deadline : '', at: typeof r.at === 'number' && r.at > 0 ? r.at : 0,
  };
}

/** device lists + the server's: per key the later change wins (an empty copy too: that is how a cleared list travels);
    a list only one side has is kept, except a server-only empty copy (a list cleared elsewhere this device never had,
    or already dropped) */
export function mergeChecks(local: DocCheck[], server: DocCheck[]): DocCheck[] {
  const byKey = new Map(local.map(c => [c.key, c]));
  for (const s of server) {
    const l = byKey.get(s.key);
    if (!l ? !isEmpty(s) : s.at > l.at || (s.at === l.at && (isEmpty(s) || !isEmpty(l)))) {
      byKey.set(s.key, s);
    }
  }
  return [...byKey.values()];
}

/** one job at a time: a call while it runs is not dropped, it asks for one more run after the current one */
export function serialRunner(job: () => Promise<void>): () => Promise<void> {
  let running: Promise<void> | null = null;
  let again = false;
  return () => {
    if (running) { again = true; return running; }
    running = (async () => {
      try { do { again = false; await job(); } while (again); } finally { running = null; }
    })();
    return running;
  };
}

export const checkSig = (c: DocCheck) => JSON.stringify([c.at, c.deadline, c.total, [...c.done].sort(), c.title.kk, c.title.ru]);

/** what to send: lists the server does not hold in this version yet */
export function checkPuts(list: DocCheck[], synced: Record<string, string>): DocCheck[] {
  return list.filter(c => synced[c.key] !== checkSig(c));
}

/** «Менің өтінімдерім»: started lists (a tick or a date), the nearest date first, then the latest change */
export function startedLists(list: DocCheck[], today: Ymd, deadlineOf: (c: DocCheck) => string | null = c => c.deadline || null): (DocCheck & { left: number | null })[] {
  return list
    .filter(c => c.done.length || c.deadline)
    .map(c => ({ ...c, left: daysLeft(deadlineOf(c), today) }))
    .sort((a, b) => {
      const ua = a.left != null && a.left >= 0, ub = b.left != null && b.left >= 0;
      if (ua && ub) return a.left! - b.left! || b.at - a.at;
      if (ua || ub) return ua ? -1 : 1;
      return b.at - a.at;
    });
}

/** the documents SIVA can order from Platonus: a certificate of study and a transcript (the student opens the form and
    sends it themselves; nothing is submitted from the checklist) */
export function platonusShortcut(kind: DocKind | undefined, name?: Tr): 'study_cert' | 'transcript' | null {
  if (kind === 'study_cert') return 'study_cert';
  if (kind === 'transcript' || kind === 'transcript_en') return 'transcript';
  if (kind && kind !== 'other') return null;
  const t = `${name?.kk ?? ''} ${name?.ru ?? ''}`.toLowerCase();
  if (/транскрипт|transcript/.test(t)) return 'transcript';
  if (/(оқу орнынан|оқитыны туралы|с места учёбы|с места учебы|об обучении).*(анықтама|справк)|(анықтама|справк)[а-яё]*.*(оқу орнынан|оқитыны|с места уч|об обучении)/.test(t)) return 'study_cert';
  return null;
}
