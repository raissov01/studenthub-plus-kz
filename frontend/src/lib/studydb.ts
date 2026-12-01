/* Device storage for the study core: notes, note images, subject settings and spaced-repetition states.
   IndexedDB database "studenthub-study" (not localStorage: notes with photos outgrow its ~5 MB, and losing a note is
   the worst thing a notes app can do). Stores:
     notes    {id, subject, template, title, blocks[], date, classT, created, updated}   (lib/notes.ts Note)
     images   {id, blob: WebP, created}                                                  (a note's image block points here)
     subjects {id, name, custom, exam, hidden?}                                          (lib/subjects.ts SubjectMeta)
     srs      {key: '<deckId>:<hash>', v: 2, stability, difficulty, phase, reps, interval, due, lapses, last}  (lib/srs.ts SrState,
              FSRS; rows of the old SM-2 shape are migrated on load and written back, device-only: no account sync)
   Write-ahead: every edit of a note is first written synchronously to localStorage "studenthub.notes.wal"
   (text only, small), then to IndexedDB after a short debounce; the WAL entry is dropped once IndexedDB has it.
   On start, a revision can replace a predecessor it was based on. Independent drafts are kept for the student
   to compare. Older records without a revision are ordered by edit time.
   Where IndexedDB is unavailable the WAL itself keeps the notes. If neither write succeeds, the note stays in
   memory for retry or export.
   Everything loads into memory once; screens read it with useStudy(). */
import { useEffect, useSyncExternalStore } from 'react';
import { cleanNote, type Note } from '@/lib/notes';
import { cleanState, isLegacyState, type SrState } from '@/lib/srs';
import { cleanMeta, type SubjectMeta } from '@/lib/subjects';

const DB_NAME = 'studenthub-study';
const DB_VERSION = 1;
export const WAL_KEY = 'studenthub.notes.wal';
type StoreName = 'notes' | 'images' | 'subjects' | 'srs';
type NoteWrite = 'saving' | 'error';
interface NoteRevision { order: number; token: string; writer?: string; parents?: string[] }
interface NoteRecord { note: Note; revision?: NoteRevision }
interface NoteBase { visible: NoteRecord; indexedToken?: string }
const noteOrders = new Map<string, number>();
const stagedNotes = new WeakMap<Note, NoteRecord>();
const noteBases = new Map<string, NoteBase>();
let noteWriter: string | undefined;

export interface StudySnap {
  /** the first load finished */
  ready: boolean;
  /** IndexedDB works on this device */
  durable: boolean;
  notes: Note[];
  /** Notes without a confirmed write yet, or whose last write failed in both stores */
  noteWrites: ReadonlyMap<string, NoteWrite>;
  /** Durable write-ahead drafts that diverged from the IndexedDB version */
  noteConflicts: ReadonlyMap<string, NoteRecord>;
  subjects: SubjectMeta[];
  srs: Record<string, SrState>;
}

let snap: StudySnap = { ready: false, durable: true, notes: [], noteWrites: new Map(), noteConflicts: new Map(), subjects: [], srs: {} };
const SERVER: StudySnap = snap;
const listeners = new Set<() => void>();
const set = (patch: Partial<StudySnap>) => { snap = { ...snap, ...patch }; listeners.forEach(l => l()); };
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

/* ---------- IndexedDB, promisified ---------- */
let dbp: Promise<IDBDatabase> | null = null;
function db(): Promise<IDBDatabase> {
  if (dbp) return dbp;
  dbp = new Promise<IDBDatabase>((resolve, reject) => {
    if (typeof indexedDB === 'undefined') { reject(new Error('no indexedDB')); return; }
    const req = indexedDB.open(DB_NAME, DB_VERSION);
    req.onupgradeneeded = () => {
      const d = req.result;
      if (!d.objectStoreNames.contains('notes')) d.createObjectStore('notes', { keyPath: 'id' });
      if (!d.objectStoreNames.contains('images')) d.createObjectStore('images', { keyPath: 'id' });
      if (!d.objectStoreNames.contains('subjects')) d.createObjectStore('subjects', { keyPath: 'id' });
      if (!d.objectStoreNames.contains('srs')) d.createObjectStore('srs', { keyPath: 'key' });
    };
    req.onsuccess = () => {
      const d = req.result;
      d.onversionchange = () => { d.close(); dbp = null; }; // another tab deletes or upgrades the database
      resolve(d);
    };
    req.onerror = () => reject(req.error);
    req.onblocked = () => reject(new Error('blocked'));
  });
  dbp.catch(() => { dbp = null; });
  return dbp;
}

async function tx<T>(store: StoreName, mode: IDBTransactionMode, run: (s: IDBObjectStore) => IDBRequest<T> | void): Promise<T | undefined> {
  const d = await db();
  return new Promise<T | undefined>((resolve, reject) => {
    const t = d.transaction(store, mode);
    let out: T | undefined;
    const req = run(t.objectStore(store));
    if (req) req.onsuccess = () => { out = req.result; };
    t.oncomplete = () => resolve(out); // resolved only once the data is committed
    t.onerror = () => reject(t.error);
    t.onabort = () => reject(t.error || new Error('aborted'));
  });
}
const getAll = <T,>(store: StoreName) => tx<T[]>(store, 'readonly', s => s.getAll() as IDBRequest<T[]>).then(v => v ?? []);

/* ---------- write-ahead copy ---------- */
function readWal(): Record<string, unknown> {
  try { const v = JSON.parse(window.localStorage.getItem(WAL_KEY) || '{}'); return v && typeof v === 'object' ? v : {}; } catch { return {}; }
}
function writeWal(m: Record<string, unknown>): boolean {
  try {
    if (Object.keys(m).length) window.localStorage.setItem(WAL_KEY, JSON.stringify(m));
    else window.localStorage.removeItem(WAL_KEY);
    return true;
  } catch { return false; }
}
function readNoteRecord(raw: unknown): NoteRecord | null {
  const note = cleanNote(raw);
  if (!note) return null;
  const revision = (raw as { revision?: NoteRevision }).revision;
  if (revision && Number.isSafeInteger(revision.order) && revision.order > 0 && typeof revision.token === 'string' && revision.token) {
    noteOrders.set(note.id, Math.max(noteOrders.get(note.id) ?? 0, revision.order));
    const { order, token } = revision;
    const writer = typeof revision.writer === 'string' ? revision.writer : undefined;
    const parents = Array.isArray(revision.parents) ? revision.parents.filter(p => typeof p === 'string').slice(0, 3) : [];
    return { note, revision: { order, token, writer, parents } };
  }
  return { note };
}
function compareNoteRecords(a: NoteRecord, b: NoteRecord): number {
  if (!a.revision && !b.revision) return a.note.updated - b.note.updated;
  if (!a.revision || !b.revision) return a.revision ? 1 : -1;
  return a.revision.order - b.revision.order || (a.revision.token > b.revision.token ? 1 : a.revision.token < b.revision.token ? -1 : 0);
}
function matchesNoteRecord(a: NoteRecord | null, b: NoteRecord): boolean {
  return !!a && compareNoteRecords(a, b) === 0 && JSON.stringify(a.note) === JSON.stringify(cleanNote(b.note));
}
function includesPredecessor(newer: NoteRecord, older: NoteRecord): boolean {
  const a = newer.revision, b = older.revision;
  if (!a || !b) return compareNoteRecords(newer, older) >= 0;
  if (a.token === b.token) return matchesNoteRecord(newer, older);
  return !!a.parents?.includes(b.token) || (!!a.writer && a.writer === b.writer && a.order > b.order);
}
function packNoteRecord({ note, revision }: NoteRecord) {
  return revision ? { ...note, revision } : note;
}
const noteToken = () => globalThis.crypto?.randomUUID?.() ?? Math.random().toString(36).slice(2);
function nextNoteRecord(note: Note, parents: (string | undefined)[]): NoteRecord {
  const order = (noteOrders.get(note.id) ?? 0) + 1;
  noteOrders.set(note.id, order);
  return { note, revision: { order, token: noteToken(), writer: noteWriter ??= noteToken(), parents: parents.filter((p): p is string => !!p) } };
}
function stageNote(n: Note): NoteRecord {
  const m = readWal();
  const previous = readNoteRecord(m[n.id]);
  const base = noteBases.get(n.id);
  const visibleToken = base?.visible.revision?.token;
  // Reading another editor's WAL does not make it part of this editor's draft.
  const canReplace = !previous?.revision || previous.revision.token === visibleToken || (!!noteWriter && previous.revision.writer === noteWriter);
  let record = stagedNotes.get(n);
  if (!record) {
    record = nextNoteRecord(n, [visibleToken, base?.indexedToken, canReplace ? previous?.revision?.token : undefined]);
    stagedNotes.set(n, record);
  }
  if (!snap.noteConflicts.has(n.id) && (!previous || (canReplace && compareNoteRecords(previous, record) < 0))) {
    m[n.id] = packNoteRecord(record);
    writeWal(m);
  }
  return record;
}
/** Stage the draft synchronously on every edit, then use the same revision for the IndexedDB write. */
export function walPut(n: Note): void { stageNote(n); }

function walDrop(record: NoteRecord): boolean {
  const { id } = record.note;
  const m = readWal();
  if (!matchesNoteRecord(readNoteRecord(m[id]), record)) return false;
  delete m[id];
  return writeWal(m);
}

/** Verify the current revision in the same transaction that writes its successor. */
async function commitNote(record: NoteRecord, permit?: (current: NoteRecord | null) => boolean) {
  let committed = false;
  let current: NoteRecord | null = null;
  await tx('notes', 'readwrite', store => {
    const req = store.get(record.note.id);
    req.onsuccess = () => {
      current = readNoteRecord(req.result);
      if ((current && !includesPredecessor(record, current)) || (permit && !permit(current))) return;
      try {
        store.put(packNoteRecord(record));
        committed = true;
      } catch { store.transaction.abort(); }
    };
  });
  return { committed, current };
}

/* ---------- load ---------- */
let loading: Promise<void> | null = null;
export function loadStudy(): Promise<void> {
  if (loading) return loading;
  loading = (async () => {
    let notes: NoteRecord[] = [], subjects: SubjectMeta[] = [], durable = true;
    const srs: Record<string, SrState> = {};
    try {
      const [n, s, r] = await Promise.all([getAll<unknown>('notes'), getAll<unknown>('subjects'), getAll<{ key?: unknown }>('srs')]);
      notes = n.map(readNoteRecord).filter((x): x is NoteRecord => !!x);
      subjects = cleanMeta(s);
      const upgraded: { key: string; st: SrState }[] = [];
      for (const x of r) {
        const st = cleanState(x);
        if (!st || typeof x.key !== 'string') continue;
        srs[x.key] = st;
        if (isLegacyState(x)) upgraded.push({ key: x.key, st }); // SM-2 row -> FSRS (lib/srs.ts), written back below
      }
      if (upgraded.length) void tx('srs', 'readwrite', s => { for (const u of upgraded) s.put({ key: u.key, ...u.st }); }).catch(() => {});
    } catch {
      durable = false;
    }
    // replay the write-ahead copy
    const wal = readWal();
    const indexed = new Map(notes.map(n => [n.note.id, n]));
    const records = new Map(indexed);
    const noteConflicts = new Map<string, NoteRecord>();
    for (const raw of Object.values(wal)) {
      const w = readNoteRecord(raw);
      if (!w) continue;
      const id = w.note.id;
      const cur = records.get(id);
      if (snap.notes.some(n => n.id === id)) continue; // an in-session write already owns this draft
      if (cur && includesPredecessor(cur, w)) { if (durable) walDrop(w); continue; }
      if (cur && !includesPredecessor(w, cur)) {
        noteConflicts.set(id, w);
        continue;
      }
      records.set(id, w);
      if (durable) void commitNote(w).then(({ committed }) => { if (committed) walDrop(w); }, () => {});
    }
    const byId = new Map(snap.notes.map(n => [n.id, n])); // a note can be created while the first load is pending
    for (const [id, record] of records) {
      if (byId.has(id)) continue;
      byId.set(id, record.note);
      noteBases.set(id, { visible: record, indexedToken: indexed.get(id)?.revision?.token });
    }
    set({ ready: true, durable, notes: [...byId.values()], noteConflicts, subjects, srs });
  })();
  return loading;
}

/** the study data; starts loading on first use */
export function useStudy(): StudySnap {
  useEffect(() => { void loadStudy(); }, []);
  return useSyncExternalStore(subscribe, () => snap, () => SERVER);
}
export const getStudy = () => snap;

/* ---------- notes ---------- */
/** Keep the draft in memory and resolve true when either store has this version. */
export async function saveNote(n: Note): Promise<boolean> {
  if (snap.noteConflicts.has(n.id)) return false;
  const record = stageNote(n);
  const i = snap.notes.findIndex(x => x.id === n.id);
  const notes = snap.notes.slice();
  if (i < 0) notes.push(n); else notes[i] = n;
  set({ notes, noteWrites: new Map(snap.noteWrites).set(n.id, 'saving') });
  let committed = false;
  let superseded = false;
  try {
    const result = await commitNote(record);
    committed = result.committed;
    superseded = !!result.current && includesPredecessor(result.current, record);
    if (committed || superseded) walDrop(record);
  } catch { /* verify the active draft in the other store */ }
  const saved = committed || (!superseded && matchesNoteRecord(readNoteRecord(readWal()[n.id]), record));
  if (snap.notes.find(x => x.id === n.id) === n) {
    const noteWrites = new Map(snap.noteWrites);
    if (saved) {
      noteWrites.delete(n.id);
      if (committed) noteBases.set(n.id, { visible: record, indexedToken: record.revision?.token });
    } else noteWrites.set(n.id, 'error');
    set({ noteWrites, durable: snap.durable || committed });
  }
  return saved;
}

/** Keep both versions until the student chooses, and check that choice still identifies the stored versions. */
export async function resolveNoteConflict(id: string, choice: 'stored' | 'draft'): Promise<boolean> {
  const stored = noteBases.get(id)?.visible;
  const draft = snap.noteConflicts.get(id);
  if (!stored || !draft || !matchesNoteRecord(readNoteRecord(readWal()[id]), draft)) return false;
  let kept = stored;
  try {
    if (choice === 'draft') {
      kept = nextNoteRecord(draft.note, [stored.revision?.token, draft.revision?.token]);
      const { committed } = await commitNote(kept, current => (
        matchesNoteRecord(current, stored) && matchesNoteRecord(readNoteRecord(readWal()[id]), draft)
      ));
      if (!committed) return false;
      walDrop(draft);
    } else {
      const current = readNoteRecord(await tx('notes', 'readonly', s => s.get(id)));
      if (!matchesNoteRecord(current, stored) || !walDrop(draft)) return false;
    }
  } catch { return false; }
  noteBases.set(id, { visible: kept, indexedToken: kept.revision?.token });
  const noteConflicts = new Map(snap.noteConflicts);
  noteConflicts.delete(id);
  set({ noteConflicts, notes: snap.notes.map(n => n.id === id ? kept.note : n) });
  return true;
}

export async function deleteNote(id: string): Promise<void> {
  const n = snap.notes.find(x => x.id === id);
  const noteWrites = new Map(snap.noteWrites);
  noteWrites.delete(id);
  const noteConflicts = new Map(snap.noteConflicts);
  noteConflicts.delete(id);
  noteBases.delete(id);
  set({ notes: snap.notes.filter(x => x.id !== id), noteWrites, noteConflicts });
  const m = readWal(); delete m[id]; writeWal(m);
  try {
    await tx('notes', 'readwrite', s => { s.delete(id); });
    for (const b of n?.blocks ?? []) if (b.img) await deleteImage(b.img);
  } catch { /* nothing more to do */ }
}

/* ---------- images ---------- */
const urls = new Map<string, string>();
export async function putImage(id: string, blob: Blob): Promise<boolean> {
  try { await tx('images', 'readwrite', s => { s.put({ id, blob, created: Date.now() }); }); return true; } catch { return false; }
}
/** an object URL for a stored image (cached for the session), or '' */
export async function imageUrl(id: string): Promise<string> {
  const hit = urls.get(id);
  if (hit) return hit;
  try {
    const rec = await tx<{ blob?: Blob }>('images', 'readonly', s => s.get(id) as IDBRequest<{ blob?: Blob }>);
    if (!rec?.blob) return '';
    const u = URL.createObjectURL(rec.blob);
    urls.set(id, u);
    return u;
  } catch { return ''; }
}
export async function deleteImage(id: string) {
  const u = urls.get(id);
  if (u) { URL.revokeObjectURL(u); urls.delete(id); }
  try { await tx('images', 'readwrite', s => { s.delete(id); }); } catch { /* ignore */ }
}

/* ---------- subjects ---------- */
/** true once the subject is committed to the device; false: it lives in memory for this session only (no IndexedDB), so
    the caller must not say «added» as if it were kept */
export async function saveSubject(m: SubjectMeta): Promise<boolean> {
  const list = snap.subjects.filter(x => x.id !== m.id).concat(m);
  set({ subjects: list });
  try { await tx('subjects', 'readwrite', s => { s.put(m); }); return true; } catch { return false; /* memory only this session */ }
}

/* ---------- spaced repetition ---------- */
export async function saveReview(key: string, st: SrState): Promise<void> {
  set({ srs: { ...snap.srs, [key]: st } });
  try { await tx('srs', 'readwrite', s => { s.put({ key, ...st }); }); } catch { /* memory only this session */ }
}

/* ---------- «delete all data» ---------- */
export async function clearStudyData(): Promise<void> {
  try { window.localStorage.removeItem(WAL_KEY); } catch { /* ignore */ }
  urls.forEach(u => URL.revokeObjectURL(u));
  urls.clear();
  noteOrders.clear();
  noteBases.clear();
  set({ notes: [], noteWrites: new Map(), noteConflicts: new Map(), subjects: [], srs: {} });
  try {
    const d = await dbp?.catch(() => null);
    d?.close();
    dbp = null;
    await new Promise<void>(resolve => {
      if (typeof indexedDB === 'undefined') { resolve(); return; }
      const r = indexedDB.deleteDatabase(DB_NAME);
      r.onsuccess = r.onerror = r.onblocked = () => resolve();
    });
  } catch { /* ignore */ }
}
