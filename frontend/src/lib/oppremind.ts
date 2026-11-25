/* «Дедлайнды еске сал»: the one switch that makes an opportunity's deadline matter to the student.
   Only an opportunity the student switched on (AppState.remind[id]) shows its deadline in the calendar, on the home
   strips «Жақын дедлайндар» / «Осы апта», and is reminded about (push, inbox, Telegram) — saving an item («Сақтау») does
   none of that. The switch lives on the device; for a signed-in student the server keeps a copy (backend
   internal/oppremind, PUT/DELETE /api/me/opp-reminders/{id}) that its daily job reads, so the device and the server
   agree. Pure helpers first (tested in oppremind.test.ts), the network part below. */
import { useEffect } from 'react';
import { api, ApiError, useAccount } from '@/lib/account';
import { almatyYmd } from '@/lib/calendar';
import type { LText, Opportunity } from '@/lib/types';

const YMD = /^\d{4}-\d{2}-\d{2}$/;

/** the opportunities whose switch is on */
export const remindedIds = (remind: Record<string, boolean> | undefined): string[] =>
  Object.keys(remind ?? {}).filter(id => remind![id]);

export const isReminded = (remind: Record<string, boolean> | undefined, id: string): boolean => !!remind?.[id];

/** does a catalogue item belong in the calendar and the home strips: only when the student asked for it. `key` is the
    calendar key ('opp:<id>', 'job:<id>', 'event:<id>'); an opportunity needs its «Дедлайнды еске сал» switch or a pin
    («Күнтізбеге қосу»), a vacancy or an event needs the pin. Saving (♥ / «Сақтау») is neither. */
export function catalogueVisible(key: string, remind: Record<string, boolean> | undefined, pinned: boolean): boolean {
  if (pinned) return true;
  return key.startsWith('opp:') && isReminded(remind, key.slice(4));
}

/** can the switch do anything: the opportunity has a real deadline that has not passed */
export function remindable(o: Pick<Opportunity, 'deadline'>, today: string): boolean {
  const d = (o.deadline ?? '').slice(0, 10);
  return YMD.test(d) && d >= today;
}

/** what the server needs for one reminder */
export interface OppReminder { id: string; deadline: string; title: LText }
export function reminderOf(o: Pick<Opportunity, 'id' | 'deadline' | 'title'>, today: string): OppReminder | null {
  return remindable(o, today) ? { id: o.id, deadline: o.deadline!.slice(0, 10), title: o.title } : null;
}
export const reminderSig = (r: OppReminder) => `${r.deadline}|${r.title.kk}|${r.title.ru}`;

/** what to send: the switched-on opportunities the server does not hold yet (or holds with another deadline / title).
    Turning a switch off is sent when it happens (setOppReminder), never guessed from an absent item, so a feed that has
    not loaded yet cannot switch anything off. */
export function reminderPuts(remind: Record<string, boolean> | undefined, opps: Pick<Opportunity, 'id' | 'deadline' | 'title'>[], synced: Record<string, string>, today: string): OppReminder[] {
  const on = new Set(remindedIds(remind));
  const out: OppReminder[] = [];
  for (const o of opps) {
    if (!on.has(o.id)) continue;
    const r = reminderOf(o, today);
    if (r && synced[r.id] !== reminderSig(r)) out.push(r);
  }
  return out;
}

/* ---------- the server copy ---------- */
const KEY = 'studenthub.oppremind';
function readSynced(uid: number): Record<string, string> {
  try {
    const v = JSON.parse(window.localStorage.getItem(`${KEY}.${uid}`) || '{}');
    return v && typeof v === 'object' && !Array.isArray(v) ? v : {};
  } catch { return {}; }
}
function writeSynced(uid: number, m: Record<string, string>) {
  try { window.localStorage.setItem(`${KEY}.${uid}`, JSON.stringify(m)); } catch { /* resent next time */ }
}

/** the switch was turned off: tell the server now (a failed call is not retried; the daily job only ever reads rows the
    student switched on, and a row that stays is dropped by the next sync of this device) */
export async function sendOppReminderOff(uid: number, id: string): Promise<void> {
  const synced = readSynced(uid);
  delete synced[id];
  writeSynced(uid, synced);
  try { await api(`/api/me/opp-reminders/${encodeURIComponent(id)}`, { method: 'DELETE' }); } catch { /* offline: see above */ }
}

let running: Promise<void> | null = null;
export async function syncOppReminders(uid: number, puts: OppReminder[]): Promise<void> {
  if (running) return running;
  running = (async () => {
    const synced = readSynced(uid);
    for (const r of puts) {
      try {
        await api(`/api/me/opp-reminders/${encodeURIComponent(r.id)}`, { method: 'PUT', body: { title: { kk: r.title.kk, ru: r.title.ru }, deadline: r.deadline } });
        synced[r.id] = reminderSig(r);
      } catch (e) {
        if (e instanceof ApiError && e.status === 400) synced[r.id] = reminderSig(r); // refused for good (past, too many)
        else if (e instanceof ApiError && e.status === 401) break;
      }
      writeSynced(uid, synced);
    }
  })();
  try { await running; } finally { running = null; }
}

/** mounted once in the app shell: after a change of the switches, on sign-in, when the feed arrives and back online */
export function useOppReminderSync(remind: Record<string, boolean>, opps: Pick<Opportunity, 'id' | 'deadline' | 'title'>[]) {
  const acc = useAccount();
  const uid = acc.user ? acc.user.id : 0;
  useEffect(() => {
    if (!uid) return;
    const run = () => { void syncOppReminders(uid, reminderPuts(remind, opps, readSynced(uid), almatyYmd(Date.now()))); };
    const t = setTimeout(run, 1500);
    window.addEventListener('online', run);
    return () => { clearTimeout(t); window.removeEventListener('online', run); };
  }, [uid, remind, opps]);
}
