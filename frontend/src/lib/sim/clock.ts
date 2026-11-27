/* Exam clock (architecture §5 «Client clock"). The server owns the time: every answer carries server_now and the
   module's deadline_at. The client keeps offset = server_now − midpoint(send, receive) and shows
   deadline_at − (now + offset), so a wrong device clock never decides anything. Pure: the time is an argument. */

/** server − client clock difference (ms) from one round trip */
export function clockOffset(serverNow: string | number, sentAt: number, receivedAt: number): number {
  const server = typeof serverNow === 'number' ? serverNow : Date.parse(serverNow);
  if (!Number.isFinite(server)) return 0;
  return Math.round(server - (sentAt + receivedAt) / 2);
}

/** the server's time now, by this device's clock plus the offset */
export const serverTime = (now: number, offset: number) => now + offset;

/** ms left until the deadline (never negative); null when the module has no deadline */
export function remainingMs(deadlineAt: string | null | undefined, now: number, offset: number): number | null {
  if (!deadlineAt) return null;
  const d = Date.parse(deadlineAt);
  if (!Number.isFinite(d)) return null;
  return Math.max(0, d - serverTime(now, offset));
}

/** ms since the module started by the server clock: the elapsed_ms of a sync op */
export function elapsedMs(startedAt: string | null | undefined, now: number, offset: number): number {
  if (!startedAt) return 0;
  const s = Date.parse(startedAt);
  return Number.isFinite(s) ? Math.max(0, Math.round(serverTime(now, offset) - s)) : 0;
}

/** «41:26», «1:04:05»; seconds are rounded up so 00:00 shows only when the time is really over */
export function formatClock(ms: number): string {
  const total = Math.max(0, Math.ceil(ms / 1000));
  const h = Math.floor(total / 3600), m = Math.floor((total % 3600) / 60), s = total % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

/** warning thresholds (minutes) per exam: SAT at 5, IELTS at 10 and 5 (design.md «Timer») */
export const warnMinutes = (exam: string): number[] => (exam === 'ielts_academic' ? [10, 5] : [5]);

/** the timer is in the warning state (warn colour, forced visible even when hidden) */
export function isWarning(ms: number | null, exam: string): boolean {
  if (ms === null) return false;
  return ms <= Math.max(...warnMinutes(exam)) * 60_000;
}

/** the threshold (minutes) crossed between two readings, for the one polite announcement «5 минут қалды»; null if none.
    A reload that lands below a threshold does not announce it again (prev = null). */
export function crossedThreshold(prev: number | null, next: number | null, exam: string): number | null {
  if (prev === null || next === null || next >= prev) return null;
  for (const m of warnMinutes(exam)) {
    const t = m * 60_000;
    if (prev > t && next <= t && next > 0) return m;
  }
  return null;
}

/** IELTS cannot hide the timer; SAT can (design.md «Timer») */
export const canHideTimer = (exam: string) => exam !== 'ielts_academic';
