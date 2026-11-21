/* Single active tab (architecture §5): each tab has its own session id (sessionStorage, so a reload keeps it and a
   new tab gets a new one), sent as X-Exam-Session on every write. A takeover is announced on a BroadcastChannel so
   the other tab of the same browser locks at once; the server's 409 session_taken covers other devices. */

const key = (attemptId: number) => `siva.sim.session.${attemptId}`;

export function newSessionId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  const b = new Uint8Array(16);
  crypto.getRandomValues(b);
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  const h = [...b].map(x => x.toString(16).padStart(2, '0')).join('');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** this tab's session for the attempt (made on first use) */
export function tabSession(attemptId: number): string {
  try {
    const s = window.sessionStorage.getItem(key(attemptId));
    if (s) return s;
    const n = newSessionId();
    window.sessionStorage.setItem(key(attemptId), n);
    return n;
  } catch { return newSessionId(); }
}

/** the tab that created the attempt keeps the session it created it with */
export function rememberSession(attemptId: number, session: string) {
  try { window.sessionStorage.setItem(key(attemptId), session); } catch { /* private mode */ }
}

/** the current question of a run survives a reload of this tab (client-only, architecture «Resume») */
export function savedIndex(runId: number): number | null {
  try {
    const v = window.sessionStorage.getItem(`siva.sim.q.${runId}`);
    return v === null ? null : Number(v);
  } catch { return null; }
}
export function saveIndex(runId: number, i: number) {
  try { window.sessionStorage.setItem(`siva.sim.q.${runId}`, String(i)); } catch { /* ignore */ }
}

/** «another tab took over»: calls onTaken when a tab with a different session takes the attempt */
export function watchTakeover(attemptId: number, mySession: string, onTaken: () => void): { announce: () => void; close: () => void } {
  if (typeof BroadcastChannel === 'undefined') return { announce: () => {}, close: () => {} };
  const ch = new BroadcastChannel(`siva-sim-attempt-${attemptId}`);
  ch.onmessage = e => {
    const d = e.data as { type?: string; session?: string } | null;
    if (d?.type === 'taken' && d.session !== mySession) onTaken();
  };
  return { announce: () => ch.postMessage({ type: 'taken', session: mySession }), close: () => ch.close() };
}
