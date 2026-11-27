/* Device-local state. One store, persisted to localStorage "studenthub.v1" in exactly the legacy shape so existing
   users keep their data; a one-time move from the old "studygo.v1" key runs before the first read.
   A second, in-memory store keeps transient UI state (filters, search text, chat draft) for the session. */
import { useSyncExternalStore } from 'react';
import { emptyRoadmap, migrateDone, ROADMAP_V, type RoadmapState } from '@/features/roadmap/logic';
import { cleanDeadlines, cleanPins } from '@/lib/calendar';
import type { AppState } from '@/lib/types';
import { defaults, dropDemo, UI_INIT, type UiState } from '@/lib/defaults';
import { clearTickets } from '@/lib/tickets';
import { clearReadCache } from '@/lib/offline';
import { clearStudyData } from '@/lib/studydb';
import { clearDrafts } from '@/lib/draft';
import { cleanScores } from '@/lib/scores';
import { cleanGpaSim } from '@/lib/gpa-sim';
import { cleanApplications } from '@/lib/applications';
import { cleanDocChecks } from '@/features/doccheck/logic';
import { guessSubject } from '@/lib/assignments';
import { subjectsFrom } from '@/lib/subjects';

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
  try { const raw = lsGet(); if (raw) s = JSON.parse(raw); } catch { s = null; }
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
const SERVER_STATE = defaults('kk');
const listeners = new Set<() => void>();
const emit = () => listeners.forEach(l => l());
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

export function getState(): AppState {
  if (state == null) state = load();
  return state;
}

/** Apply a change. The mutator gets a deep copy, so React sees a new object and nothing shared is mutated. */
export function update(mutate: (s: AppState) => void) {
  const next = structuredClone(getState());
  mutate(next);
  state = next;
  lsSet(JSON.stringify(next));
  emit();
}

/** wipe everything (settings → delete all data) */
export function resetState() {
  try { window.localStorage.removeItem(KEY); } catch { /* ignore */ }
  clearTickets();
  try { clearReadCache(window.localStorage); } catch { /* no storage */ } // saved API answers (lib/offline.ts)
  void clearStudyData(); // notes, photos, subjects, review states (IndexedDB)
  clearDrafts(); // unsent form drafts (lib/draft.ts)
  state = defaults();
  state.onboarded = false;
  lsSet(JSON.stringify(state));
  emit();
}

if (typeof window !== 'undefined') {
  // another tab changed the data
  window.addEventListener('storage', e => { if (e.key === KEY) { state = load(); emit(); } });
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
