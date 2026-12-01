/* Device-local state. One store, persisted to localStorage "studenthub.v1" in exactly the legacy shape so existing
   users keep their data; a one-time move from the old "studygo.v1" key runs before the first read.
   A second, in-memory store keeps transient UI state (filters, search text, chat draft) for the session. */
import { useSyncExternalStore } from 'react';
import { emptyRoadmap, migrateDone, ROADMAP_V, type RoadmapState } from '@/features/roadmap/logic';
import { cleanDeadlines, cleanPins } from '@/lib/calendar';
import { COOKIE_OWNER, getDeviceSession, retireDeviceWork, subscribeAccount } from '@/lib/account';
import { isHomeworkTask } from '@/lib/quizhw';
import { deviceCerts, forgetDeviceCerts } from '@/lib/certstore';
import { deviceKV } from '@/features/reader/storage';
import type { AppState, LText } from '@/lib/types';
import { defaults, dropDemo, UI_INIT, type UiState } from '@/lib/defaults';
import { clearTickets } from '@/lib/tickets';
import { clearReadCache } from '@/lib/offline';
import { clearStudyData } from '@/lib/studydb';
import { clearDrafts } from '@/lib/draft';
import { cleanScores } from '@/lib/scores';
import { cleanGpaSim } from '@/lib/gpa-sim';
import { cleanApplications } from '@/lib/applications';
import { cleanDocChecks, isEmpty, legacyOppChecks, MAX_LISTS, type DocCheck } from '@/features/doccheck/logic';
import { guessSubject } from '@/lib/assignments';
import { subjectsFrom } from '@/lib/subjects';
import { browserLang } from '@/lib/device-lang';

export { defaults, type UiState };

export const KEY = 'studenthub.v1';
export const OLD_KEYS = ['studygo.v1'];
/** roadmap migration stamp, kept outside the state blob: an old cached bundle's cleanRoadmap can rewrite the blob
    without `v`, and that must not trigger a second migration */
export const ROADMAP_STAMP_KEY = 'studenthub.roadmapV';
function readStamp(): number {
  try { const n = Number(window.localStorage.getItem(ROADMAP_STAMP_KEY)); return Number.isInteger(n) && n > 0 ? n : 1; } catch { return 1; }
}
function writeStamp() {
  try { window.localStorage.setItem(ROADMAP_STAMP_KEY, String(ROADMAP_V)); } catch { /* storage unavailable */ }
}

/** one-time move from the app's old storage name; the old copy is removed only after the new one is written */
export function migrateStorage() {
  try {
    const ls = window.localStorage;
    if (ls.getItem(KEY) != null) return;
    for (const k of OLD_KEYS) {
      const v = ls.getItem(k);
      if (v == null) continue;
      ls.setItem(KEY, v);
      if (ls.getItem(KEY) === v) ls.removeItem(k);
      return;
    }
  } catch { /* storage unavailable */ }
}

function lsGet(): string | null {
  try { return window.localStorage.getItem(KEY); } catch { return null; }
}
function lsSet(v: string) {
  try { window.localStorage.setItem(KEY, v); } catch { /* storage unavailable */ }
}

function load(): AppState {
  migrateStorage();
  const d = defaults();
  let s: Partial<AppState> & { ai?: unknown } | null = null;
  let raw: string | null = null;
  try { raw = lsGet(); if (raw) s = JSON.parse(raw); } catch { s = null; }
  // a first visit (nothing stored) follows the browser language; a stored state always keeps its own choice
  if (raw === null) d.lang = browserLang();
  if (!s || typeof s !== 'object') return d;
  const merged = Object.assign(d, s, { profile: Object.assign(d.profile, s.profile || {}), roadmap: cleanRoadmap(s.roadmap, readStamp()), deadlines: cleanDeadlines(s.deadlines, timetableGuess(s.timetable)), calendarPins: cleanPins(s.calendarPins), scores: cleanScores(s.scores), gpaSim: cleanGpaSim(s.gpaSim), applications: cleanApplications(s.applications, s.applied), docChecks: cleanDocChecks(s.docChecks) }) as AppState & { ai?: unknown };
  writeStamp();
  delete merged.ai; // old client-side API key setting, no longer used
  return dropDemo(merged);
}

/** spec 02 migration: an old to-do item gets the timetable subject its title names (custom subjects live in IndexedDB,
    which is not read yet at this point) */
function timetableGuess(tt: unknown): (title: string) => string {
  const list = Array.isArray(tt) ? tt.filter((c): c is AppState['timetable'][number] => !!c && typeof c === 'object' && typeof (c as { name?: unknown }).name === 'string') : [];
  const subjects = subjectsFrom(list, []);
  return title => guessSubject(title, subjects);
}

/** stored roadmap (absent in data saved before the feature) -> a valid RoadmapState; v1 step ticks are moved to the
    guides' step list (features/roadmap/logic.ts migrateDone) */
export function cleanRoadmap(r: unknown, stamp = 1): RoadmapState {
  const e = emptyRoadmap();
  if (!r || typeof r !== 'object') return e;
  const x = r as Partial<RoadmapState>;
  const strs = (a: unknown) => (Array.isArray(a) ? a.filter((v): v is string => typeof v === 'string') : []);
  const done: RoadmapState['done'] = {};
  if (x.done && typeof x.done === 'object') {
    for (const [k, v] of Object.entries(x.done)) if (Array.isArray(v)) done[k] = v.filter((n): n is number => Number.isInteger(n));
  }
  return {
    v: ROADMAP_V, chosen: strs(x.chosen), done: (typeof x.v === 'number' ? x.v : 1) < ROADMAP_V && stamp < ROADMAP_V ? migrateDone(done) : done, activeWeeks: strs(x.activeWeeks), pausedWeeks: strs(x.pausedWeeks),
    ...(typeof x.pausedUntil === 'string' ? { pausedUntil: x.pausedUntil } : {}),
  };
}

/* ---------- persisted store ---------- */
let state: AppState | null = null;
const ERASE_KEY = 'studenthub.deviceErase';
const HOMEWORK_PREFIX = 'studenthub.homework.v1.';
const homeworkFallback = new Map<number, AppState['deadlines']>();
const DOC_CHECK_PREFIX = 'studenthub.doccheck.';
const DOC_OWNER_PREFIX = DOC_CHECK_PREFIX + 'owner.';
const docCheckFallback = new Map<number, DocCheck[]>();
const docCheckDirty = new Set<number>();
let guestDocWork: Pick<AppState, 'docChecks' | 'oppDocs'> = { docChecks: [], oppDocs: {} };
let stateOwner = 0;
const SERVER_STATE = defaults('kk');
const listeners = new Set<() => void>();
const emit = () => listeners.forEach(l => l());
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

export function getState(): AppState {
  const session = getDeviceSession();
  const uid = session.canSync ? session.uid : 0;
  if (state === null || stateOwner !== uid) {
    const base = state ?? load();
    // Older bundles stored unowned checklist work in the shared device blob. Keep it available as guest work.
    if (!state) guestDocWork = { docChecks: base.docChecks, oppDocs: base.oppDocs };
    // Older versions mixed unowned qhw records into the device list. Recover confirmed assignments from the API.
    const manual = base.deadlines.filter(d => !isHomeworkTask(d));
    let homework = uid ? homeworkFallback.get(uid) ?? [] : [];
    let docChecks = uid ? docCheckFallback.get(uid) ?? [] : guestDocWork.docChecks;
    if (uid) {
      try {
        const raw = window.localStorage.getItem(HOMEWORK_PREFIX + uid);
        if (raw !== null) homework = cleanDeadlines(JSON.parse(raw)).filter(isHomeworkTask);
      } catch { /* unavailable storage: keep the in-memory working copy */ }
      if (!docCheckDirty.has(uid)) {
        try {
          const raw = window.localStorage.getItem(DOC_OWNER_PREFIX + uid);
          if (raw !== null) docChecks = cleanDocChecks(JSON.parse(raw));
        } catch { /* unavailable storage */ }
      }
    }
    state = { ...base, deadlines: [...manual, ...homework], docChecks, oppDocs: uid ? {} : guestDocWork.oppDocs };
    stateOwner = uid;
  }
  return state;
}

/** Unowned device lists the account does not hold yet: the guest checklists, then the old per-index marks of
    opportunity pages (oppDocs) that have no checklist of their own. */
export function deviceDocChecksToImport(state: AppState, wasCleared: (key: string) => boolean,
  opps: { id: string; title: LText; docs: LText[] }[] = [], now = Date.now()): DocCheck[] {
  const keys = new Set(state.docChecks.map(c => c.key));
  const room = Math.max(0, MAX_LISTS - state.docChecks.filter(c => !isEmpty(c)).length);
  const guest = guestDocWork.docChecks.filter(c => !isEmpty(c));
  const own = new Set(guestDocWork.docChecks.map(c => c.key));
  const legacy = legacyOppChecks(guestDocWork.oppDocs, opps, now).filter(c => !own.has(c.key));
  return [...guest, ...legacy].filter(c => !keys.has(c.key) && !wasCleared(c.key)).slice(0, room);
}

/** Apply a change. The mutator gets a deep copy, so React sees a new object and nothing shared is mutated. */
export function update(mutate: (s: AppState) => void) {
  const previous = getState();
  const next = structuredClone(previous);
  mutate(next);
  const manual = next.deadlines.filter(d => !isHomeworkTask(d));
  if (stateOwner) {
    const homework = next.deadlines.filter(isHomeworkTask);
    if (JSON.stringify(homework) !== JSON.stringify(previous.deadlines.filter(isHomeworkTask))) {
      homeworkFallback.set(stateOwner, homework);
      try { window.localStorage.setItem(HOMEWORK_PREFIX + stateOwner, JSON.stringify(homework)); } catch { /* memory only */ }
    }
    if (docCheckDirty.has(stateOwner) || JSON.stringify(next.docChecks) !== JSON.stringify(previous.docChecks)) {
      docCheckFallback.set(stateOwner, next.docChecks);
      try {
        window.localStorage.setItem(DOC_OWNER_PREFIX + stateOwner, JSON.stringify(next.docChecks));
        docCheckDirty.delete(stateOwner);
      } catch { docCheckDirty.add(stateOwner); }
    }
  } else {
    next.deadlines = manual;
    guestDocWork = { docChecks: next.docChecks, oppDocs: next.oppDocs };
  }
  state = next;
  lsSet(JSON.stringify({ ...next, deadlines: manual, ...guestDocWork }));
  emit();
}

/** wipe everything (settings → delete all data) */
export async function resetState() {
  retireDeviceWork();
  homeworkFallback.clear();
  docCheckFallback.clear();
  docCheckDirty.clear();
  guestDocWork = { docChecks: [], oppDocs: {} };
  try {
    const ls = window.localStorage;
    for (let i = ls.length - 1; i >= 0; i--) {
      const key = ls.key(i);
      if (key && (key === KEY || key === COOKIE_OWNER || OLD_KEYS.includes(key) || key.startsWith(HOMEWORK_PREFIX)
        || key.startsWith('studenthub.taskrem.') || key.startsWith(DOC_CHECK_PREFIX))) ls.removeItem(key);
    }
    ls.setItem(ERASE_KEY, String(Date.now()));
  } catch { /* no storage */ }
  clearTickets();
  try { clearReadCache(window.localStorage); } catch { /* no storage */ } // saved API answers (lib/offline.ts)
  const cleared = Promise.all([clearStudyData(), deviceCerts.clear(), deviceKV().then(db => db.clear())]);
  clearDrafts(); // unsent form drafts (lib/draft.ts)
  state = defaults();
  state.onboarded = false;
  lsSet(JSON.stringify(state));
  emit();
  await cleared;
}

if (typeof window !== 'undefined') {
  // another tab changed the data
  subscribeAccount(() => {
    const session = getDeviceSession();
    if (stateOwner !== (session.canSync ? session.uid : 0)) emit();
  });
  window.addEventListener('storage', e => {
    if (e.key === ERASE_KEY) {
      retireDeviceWork();
      homeworkFallback.clear();
      docCheckFallback.clear();
      docCheckDirty.clear();
      guestDocWork = { docChecks: [], oppDocs: {} };
      forgetDeviceCerts();
    }
    if (e.key?.startsWith(DOC_OWNER_PREFIX)) {
      const owner = Number(e.key.slice(DOC_OWNER_PREFIX.length));
      if (!docCheckDirty.has(owner)) docCheckFallback.delete(owner);
    }
    if (e.key === null || e.key === ERASE_KEY || e.key === KEY || e.key === HOMEWORK_PREFIX + stateOwner || e.key === DOC_OWNER_PREFIX + stateOwner) {
      if (e.key === null || e.key === HOMEWORK_PREFIX + stateOwner) homeworkFallback.delete(stateOwner);
      if (e.key === null) {
        docCheckFallback.clear();
        docCheckDirty.clear();
      }
      state = null;
      emit();
    }
  });
}

export function useAppState(): AppState {
  return useSyncExternalStore(subscribe, getState, () => SERVER_STATE);
}

/* ---------- transient UI state (lives for the tab session, like the legacy `ui` object) ---------- */
let ui: UiState = UI_INIT;
const uiListeners = new Set<() => void>();
const subscribeUi = (l: () => void) => { uiListeners.add(l); return () => { uiListeners.delete(l); }; };
export const getUi = () => ui;
export function setUi(patch: Partial<UiState> | ((u: UiState) => Partial<UiState>)) {
  // Give functional updates the effective default, not the empty transient flags.
  const current = { ...ui, jf: { ...ui.jf, noexp: getState().jobNoExperience ?? false } };
  const p = typeof patch === 'function' ? patch(current) : patch;
  if (p.jf) update(s => { s.jobNoExperience = !!p.jf!.noexp; });
  ui = { ...ui, ...p };
  uiListeners.forEach(l => l());
}
export function useUi(): UiState {
  return useSyncExternalStore(subscribeUi, getUi, () => UI_INIT);
}

/* ---------- "has the client taken over" flag ---------- */
const noop = () => () => {};
export function useHydrated(): boolean {
  return useSyncExternalStore(noop, () => true, () => false);
}
