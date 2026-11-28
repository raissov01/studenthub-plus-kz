/* «Қайталау қарқыны»: the desired retention of the flashcard scheduler (lib/srs.ts RETENTIONS), kept on the device in
   localStorage "studenthub.retention". Anything else than a listed value reads as the default 0.9. */
import { DEFAULT_RETENTION, RETENTIONS } from '@/lib/srs';

export const RETENTION_KEY = 'studenthub.retention';

export function readRetention(): number {
  try {
    const n = Number(window.localStorage.getItem(RETENTION_KEY));
    return (RETENTIONS as readonly number[]).includes(n) ? n : DEFAULT_RETENTION;
  } catch { return DEFAULT_RETENTION; }
}

export function writeRetention(r: number) {
  try { window.localStorage.setItem(RETENTION_KEY, String(r)); } catch { /* storage unavailable: kept for this session only */ }
}
