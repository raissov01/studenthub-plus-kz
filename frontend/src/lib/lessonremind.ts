/* «Сабаққа 15 минут қалды» on the client (docs/PUSH.md → «Сабақ пен баға»). The server sends the push
   (backend internal/lessonremind) from the student's official / group timetable; the timetable kept on this device
   is copied there too, because otherwise only the device knows it. The copy is sent when it changed since the last
   copy this account sent (a signature in localStorage), and only when this browser has a push subscription, the
   reminder is on and the timetable is this account's (not right after another account signed in on the device).
   Turning the reminder off drops the server's copy. */
import { useEffect } from 'react';
import { api, ApiError, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { currentSubscription } from '@/lib/push';
import type { TimetableEntry } from '@/lib/types';

export interface LessonPrefs { enabled: boolean; minutes: number; choices: number[]; ownCount: number; ownSyncedAt: string | null }
export interface OwnClass { wd: number; t: string; end: string; name: string; room: string }

const HHMM = /^([01]\d|2[0-3]):[0-5]\d$/;

/** what the server stores of the device timetable: valid rows only (the server refuses the whole list on a bad one) */
export function ownClasses(tt: TimetableEntry[]): OwnClass[] {
  const out: OwnClass[] = [];
  for (const e of tt) {
    const name = (e.name || '').replace(/\s+/g, ' ').trim().slice(0, 120);
    const room = (e.room || '').replace(/\s+/g, ' ').trim().slice(0, 40);
    if (!Number.isInteger(e.wd) || e.wd < 0 || e.wd > 6 || !HHMM.test(e.t) || !HHMM.test(e.end) || e.end <= e.t || !name) continue;
    out.push({ wd: e.wd, t: e.t, end: e.end, name, room });
    if (out.length === 120) break;
  }
  return out.sort((a, b) => a.wd - b.wd || a.t.localeCompare(b.t) || a.name.localeCompare(b.name));
}

/** a short stable signature of the list (FNV-1a), so an unchanged timetable is not sent again */
export function ownSignature(list: OwnClass[]): string {
  let h = 0x811c9dc5;
  const s = JSON.stringify(list);
  for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 0x01000193) >>> 0; }
  return `${list.length}:${h.toString(36)}`;
}

const KEY = 'siva.lessonsync';
/** the account the device timetable was last seen with: after A signs out and B signs in on this device, the timetable
    on it is A's, so it is not uploaded to B on its own (only a later change, or B turning the reminder on here) */
const OWNER = 'siva.lessonsync.device';
function readSig(uid: number): string {
  try { return window.localStorage.getItem(`${KEY}.${uid}`) || ''; } catch { return ''; }
}
function writeSig(uid: number, sig: string) {
  try { window.localStorage.setItem(`${KEY}.${uid}`, sig); } catch { /* sent again next time */ }
}
export function clearLessonSig(uid: number) {
  try { window.localStorage.removeItem(`${KEY}.${uid}`); } catch { /* ignore */ }
}
function readOwner(): number {
  try { return Number(window.localStorage.getItem(OWNER)) || 0; } catch { return 0; }
}
function writeOwner(uid: number) {
  try { window.localStorage.setItem(OWNER, String(uid)); } catch { /* ignore */ }
}

export const getLessonPrefs = (lang: 'kk' | 'ru' | 'en') => api<LessonPrefs>('/api/me/lesson-reminders', { lang, cache: 'no-store' });
export const putLessonPrefs = (body: Partial<{ enabled: boolean; minutes: number; own: OwnClass[] }>, lang: 'kk' | 'ru' | 'en') =>
  api<LessonPrefs>('/api/me/lesson-reminders', { method: 'PUT', body, lang });

/** «Сабақ туралы еске салу» turned on here: the device timetable goes with it when it is this account's */
export async function enableLessons(uid: number, timetable: TimetableEntry[], lang: 'kk' | 'ru' | 'en'): Promise<LessonPrefs> {
  const own = ownClasses(timetable);
  const mine = readOwner() === uid;
  const r = await putLessonPrefs(mine ? { enabled: true, own } : { enabled: true }, lang);
  if (mine) writeSig(uid, ownSignature(own));
  return r;
}
/** turned off: the server drops its copy, so turning it on again sends the timetable again */
export async function disableLessons(uid: number, lang: 'kk' | 'ru' | 'en'): Promise<LessonPrefs> {
  const r = await putLessonPrefs({ enabled: false }, lang);
  clearLessonSig(uid);
  return r;
}

/** ask the shell's sync to run now (browser notifications were just turned on) */
export const requestLessonSync = () => { try { window.dispatchEvent(new Event('siva:lessonsync')); } catch { /* ignore */ } };

/** one check: upload the device timetable when it changed, this browser has a push subscription, the reminder is on
    and the timetable belongs to this account (not the first look after an account switch) */
export async function syncLessonTimetable(uid: number, timetable: TimetableEntry[], hasSubscription: () => Promise<boolean>): Promise<'sent' | 'same' | 'switched' | 'skipped'> {
  const own = ownClasses(timetable);
  const sig = ownSignature(own);
  const owner = readOwner();
  if (owner !== uid) {
    writeOwner(uid);
    if (owner) { writeSig(uid, sig); return 'switched'; } // another account's timetable: a baseline, not an upload
  }
  if (readSig(uid) === sig) return 'same';
  if (!(await hasSubscription())) return 'skipped';
  const prefs = await getLessonPrefs('kk').catch(() => null);
  if (!prefs?.enabled) return 'skipped';
  try {
    await putLessonPrefs({ own }, 'kk');
    writeSig(uid, sig);
    return 'sent';
  } catch (e) {
    if (e instanceof ApiError && e.status === 400) writeSig(uid, sig); // refused for good; 404 = push off: retried later
    return 'skipped';
  }
}

/** mounted once in the app shell: after a change of the device timetable, on sign-in, back online, push turned on */
export function useLessonTimetableSync(timetable: TimetableEntry[]) {
  const acc = useAccount();
  const cfg = useConfig();
  const uid = acc.user && !acc.needsConsent ? acc.user.id : 0;
  const on = cfg.webPush.enabled;
  useEffect(() => {
    if (!uid || !on) return;
    const run = () => { void syncLessonTimetable(uid, timetable, async () => !!(await currentSubscription().catch(() => null))); };
    const t = setTimeout(run, 2000);
    window.addEventListener('online', run);
    window.addEventListener('siva:lessonsync', run);
    return () => { clearTimeout(t); window.removeEventListener('online', run); window.removeEventListener('siva:lessonsync', run); };
  }, [uid, on, timetable]);
}
