/* Quiz homework in the assignments list: mounted once in the app shell. For a signed-in student, while FEATURE_QUIZ and
   FEATURE_QUIZHW are on, it reads GET /api/quiz/homework/mine on load, when back online and after a homework attempt
   (homeworkChanged()), and merges the assigned homework into AppState.deadlines (lib/quizhw.ts mergeHomework), so it
   shows on the calendar, in «Тапсырмалар» and gets the usual reminders. */
import { useEffect } from 'react';
import { getDeviceSession, useDeviceSession, type DeviceSession } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { hwApi } from '@/lib/quiz-api';
import { mergeHomework } from '@/lib/quizhw';
import { getState, update } from '@/lib/store';
import { subjectsFrom } from '@/lib/subjects';

const EVENT = 'siva:homework';
/** ask the shell to read the homework list again (after an attempt, a new link opened) */
export const homeworkChanged = () => { try { window.dispatchEvent(new Event(EVENT)); } catch { /* no window */ } };

export async function pullHomework(session: DeviceSession) {
  const mine = await hwApi.mine('kk', session);
  if (getDeviceSession() !== session) return;
  const S = getState();
  const next = mergeHomework(S.deadlines ?? [], mine.assigned, subjectsFrom(S.timetable ?? [], []), Date.now(), window.location.origin);
  if (next) update(s => { s.deadlines = next; });
}

export function useHomeworkSync() {
  const session = useDeviceSession();
  const f = useConfig().features;
  const enabled = session.canSync && f.quiz && f.quizhw;
  useEffect(() => {
    if (!enabled) return;
    let busy = false;
    const run = () => {
      if (busy) return;
      busy = true;
      pullHomework(session).catch(() => { /* offline or switched off: try again next time */ }).finally(() => { busy = false; });
    };
    const t = setTimeout(run, 800);
    window.addEventListener('online', run);
    window.addEventListener(EVENT, run);
    return () => { clearTimeout(t); window.removeEventListener('online', run); window.removeEventListener(EVENT, run); };
  }, [enabled, session]);
}
