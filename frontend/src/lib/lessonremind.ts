/* «Сабаққа 15 минут қалды» on the client (docs/PUSH.md → «Сабақ пен баға»). The server sends the push
   (backend internal/lessonremind) from the student's official / group timetable; the timetable kept on this device
   is copied there too, because otherwise only the device knows it. The copy is sent when it changed since the last
   copy this account sent (a signature in localStorage), only while Web Push is on and the student is signed in. */
import { useEffect } from 'react';
import { api, ApiError, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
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
function readSig(uid: number): string {
  try { return window.localStorage.getItem(`${KEY}.${uid}`) || ''; } catch { return ''; }
}
function writeSig(uid: number, sig: string) {
  try { window.localStorage.setItem(`${KEY}.${uid}`, sig); } catch { /* sent again next time */ }
}

export const getLessonPrefs = (lang: 'kk' | 'ru' | 'en') => api<LessonPrefs>('/api/me/lesson-reminders', { lang, cache: 'no-store' });
export const putLessonPrefs = (body: Partial<{ enabled: boolean; minutes: number; own: OwnClass[] }>, lang: 'kk' | 'ru' | 'en') =>
  api<LessonPrefs>('/api/me/lesson-reminders', { method: 'PUT', body, lang });

/** mounted once in the app shell: copies the device timetable to the server after a change, on sign-in, back online */
export function useLessonTimetableSync(timetable: TimetableEntry[]) {
  const acc = useAccount();
  const cfg = useConfig();
  const uid = acc.user && !acc.needsConsent ? acc.user.id : 0;
  const on = cfg.webPush.enabled;
  useEffect(() => {
    if (!uid || !on) return;
    const run = () => {
      const own = ownClasses(timetable);
      const sig = ownSignature(own);
      if (readSig(uid) === sig) return;
      putLessonPrefs({ own }, 'kk').then(() => writeSig(uid, sig), e => {
        if (e instanceof ApiError && e.status === 400) writeSig(uid, sig); // refused for good; 404 = push off: retried later
      });
    };
    const t = setTimeout(run, 2000);
    window.addEventListener('online', run);
    return () => { clearTimeout(t); window.removeEventListener('online', run); };
  }, [uid, on, timetable]);
}
