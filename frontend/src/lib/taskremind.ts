/* Spec 02: keeps the server's reminder copies (internal/tasks, PUT/DELETE /api/me/task-reminders/{key}) in step with
   the assignments on this device. Only the title and the due moment leave the device, only for a signed-in student,
   only while FEATURE_ASSIGNMENTS is on. What the server already holds is remembered in localStorage
   "studenthub.taskrem.<user id>" ({key: signature}); a failed call is simply tried again on the next change, page load or
   reconnect, so offline edits catch up by themselves. */
import { useEffect } from 'react';
import { api, ApiError, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { reminderDiff, reminderOf, reminderSig } from '@/lib/assignments';
import type { OwnDeadline } from '@/lib/calendar';

const KEY = 'studenthub.taskrem';

function readSynced(uid: number): Record<string, string> {
  try {
    const v = JSON.parse(window.localStorage.getItem(`${KEY}.${uid}`) || '{}');
    return v && typeof v === 'object' && !Array.isArray(v) ? v : {};
  } catch { return {}; }
}
function writeSynced(uid: number, m: Record<string, string>) {
  try { window.localStorage.setItem(`${KEY}.${uid}`, JSON.stringify(m)); } catch { /* storage unavailable: resent next time */ }
}

let running: Promise<void> | null = null;
let again = false;
let latest: { uid: number; list: OwnDeadline[] } = { uid: 0, list: [] };

/** one pass: send what changed; resolves when done (errors are kept for the next pass) */
export async function syncTaskReminders(uid: number, list: OwnDeadline[], now = Date.now()): Promise<void> {
  latest = { uid, list };
  if (running) { again = true; return running; }
  running = (async () => {
    const synced = readSynced(uid);
    const wanted = list.map(d => reminderOf(d, now)).filter((r): r is NonNullable<typeof r> => !!r);
    const { put, del } = reminderDiff(wanted, synced);
    for (const r of put) {
      try {
        await api(`/api/me/task-reminders/${encodeURIComponent(r.key)}`, { method: 'PUT', body: { title: r.title, dueAt: r.dueAt, allDay: r.allDay } });
        synced[r.key] = reminderSig(r);
      } catch (e) {
        // due in the past by the server's clock, or refused for good: do not retry this version
        if (e instanceof ApiError && e.status === 400) synced[r.key] = reminderSig(r);
        else if (e instanceof ApiError && (e.status === 401 || e.status === 404)) break; // signed out or switched off
      }
      writeSynced(uid, synced);
    }
    for (const k of del) {
      try {
        await api(`/api/me/task-reminders/${encodeURIComponent(k)}`, { method: 'DELETE' });
        delete synced[k];
      } catch (e) {
        if (e instanceof ApiError && e.status === 404 && e.code === 'not_found') delete synced[k]; // already gone
        else if (e instanceof ApiError && e.status === 400) delete synced[k];
      }
      writeSynced(uid, synced);
    }
  })();
  try { await running; } finally {
    running = null;
    if (again) { again = false; void syncTaskReminders(latest.uid, latest.list); }
  }
}

/** mounted once in the app shell: syncs after every change of the assignments, on sign-in and when back online */
export function useTaskReminderSync(list: OwnDeadline[]) {
  const acc = useAccount();
  const cfg = useConfig();
  const uid = acc.user && cfg.features.assignments === true ? acc.user.id : 0;
  useEffect(() => {
    if (!uid) return;
    const t = setTimeout(() => { void syncTaskReminders(uid, list); }, 1500);
    const online = () => { void syncTaskReminders(uid, list); };
    window.addEventListener('online', online);
    return () => { clearTimeout(t); window.removeEventListener('online', online); };
  }, [uid, list]);
}
