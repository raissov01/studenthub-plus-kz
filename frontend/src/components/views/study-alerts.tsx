'use client';
/* Settings → «Хабарламалар» → «Сабақ пен баға» (docs/PUSH.md → «Сабақ пен баға»): two separate switches.
   - «Сабақ туралы еске салу» + the minutes (10 / 15 / 30): a browser push before each class of the student's
     timetable (GET/PUT /api/me/lesson-reminders). Only with Web Push on the server; it reaches the browsers where the
     student turned «Браузер хабарламалары» on, so nothing is sent before they allowed notifications.
   - «Жаңа бағалар»: the notify category «grades» (PUT /api/me/notifications), a new mark in the Platonus gradebook.
   Both are on by default; one tap turns each off. No counters, no badges. */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { ErrorLine, errText, useLoad } from '@/components/views/common';
import { useConfig } from '@/lib/config';
import { useAccount } from '@/lib/account';
import { disableLessons, enableLessons, putLessonPrefs, type LessonPrefs } from '@/lib/lessonremind';

export function StudyAlerts({ grades, disabled, onGrades }: { grades: boolean; disabled: boolean; onGrades: (on: boolean) => void }) {
  const { tt } = useApp();
  const cfg = useConfig();
  return (
    <div className="group" id="study-alerts">
      {cfg.webPush.enabled ? <LessonReminder /> : null}
      <label className="row toggle-row">
        <span className="row-main"><span className="row-title">{tt('Жаңа бағалар', 'Новые оценки')}</span>
          <span className="row-sub">{tt('Platonus журналында жаңа баға қойылғанда: «Жаңа баға: Математика — 90»', 'Когда в журнале Platonus появится новая оценка: «Новая оценка: Математика — 90»')}</span></span>
        <input type="checkbox" id="gradesToggle" checked={grades} disabled={disabled} onChange={e => onGrades(e.target.checked)} />
      </label>
    </div>
  );
}

function LessonReminder() {
  const { tt, lang, S } = useApp();
  const acc = useAccount();
  const uid = acc.user?.id ?? 0;
  const { data, err } = useLoad<LessonPrefs>('/api/me/lesson-reminders');
  const [local, setLocal] = useState<LessonPrefs | null>(null);
  const prefs = local ?? data;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (!prefs) return err ? <ErrorLine err={err} /> : null;

  const save = async (patch: { enabled?: boolean; minutes?: number }) => {
    const before = prefs;
    setLocal({ ...prefs, ...patch });
    setBusy(true);
    setError('');
    try {
      const r = patch.enabled === true ? await enableLessons(uid, S.timetable, lang)
        : patch.enabled === false ? await disableLessons(uid, lang) : await putLessonPrefs(patch, lang);
      setLocal(r);
    } catch (e) {
      setLocal(before);
      setError(errText(e, tt('Сақталмады', 'Не сохранилось')));
    } finally { setBusy(false); }
  };
  return (
    <>
      <label className="row toggle-row">
        <span className="row-main"><span className="row-title">{tt('Сабақ туралы еске салу', 'Напоминание о паре')}</span>
          <span className="row-sub">{tt('Сабақ басталар алдында: «Сабаққа 15 минут қалды: пән, аудитория». Браузер хабарламалары қосылған құрылғыға келеді.', 'Перед началом пары: «До пары 15 минут: предмет, аудитория». Приходит на устройства, где включены уведомления в браузере.')}</span></span>
        <input type="checkbox" id="lessonToggle" checked={prefs.enabled} disabled={busy} onChange={e => { void save({ enabled: e.target.checked }); }} />
      </label>
      {prefs.enabled ? (
        <div className="field lesson-minutes">
          <label htmlFor="lessonMinutes">{tt('Қанша минут бұрын', 'За сколько минут')}</label>
          <select className="input" id="lessonMinutes" value={prefs.minutes} disabled={busy} onChange={e => { void save({ minutes: Number(e.target.value) }); }}>
            {(prefs.choices?.length ? prefs.choices : [10, 15, 30]).map(n => <option key={n} value={n}>{tt(`${n} минут`, `${n} минут`)}</option>)}
          </select>
        </div>
      ) : null}
      <ErrorLine err={error} />
    </>
  );
}
