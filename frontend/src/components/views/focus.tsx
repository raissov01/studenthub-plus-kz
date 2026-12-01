'use client';
/* «Фокус» (/focus, FEATURE_FOCUS): a work / rest timer tied to a subject, 25 + 5, 50 + 10 or an own length, and how
   many minutes were studied today and this week. No points, no tree, no penalty: a stopped session simply does not
   count below 90 % (said on the screen). The timer is the absolute end instant of lib/focus.ts: setInterval only
   repaints, so a locked screen, a throttled background page or a closed tab show the right time on return. The state
   lives in localStorage (lib/focus-store.ts) and the minutes go to the device's study log; nothing is sent to the
   server. Browser features, all optional: the title shows the time left, a Notification when the student switched it on
   and allowed it (a local one, not push), the screen wake lock while the page is open and running. /focus?id=<subject>. */
import { useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { Feature } from '@/components/views/common';
import { useQueryId, useSubjects } from '@/components/views/subjects';
import { almatyYmd } from '@/lib/calendar';
import { clock, countsNow, CUSTOM_MAX, CUSTOM_MIN, PRESETS, progress, remainingMs, restFor, validWork, type Phase } from '@/lib/focus';
import { advance, dismiss, setPlan, startSession, stopSession, useFocusState, useNotifyOn, writeNotify } from '@/lib/focus-store';
import { fmtDuration, todayTotals, useStudyLog, weekTotals } from '@/lib/studylog';

export function FocusScreen() {
  return <Feature name="focus"><Focus /></Feature>;
}

/** the clock for repainting: re-read on a timer, and at once when the page comes back (visible, shown, focused) */
function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const tick = () => { const t = Date.now(); advance(t); setNow(t); };
    tick();
    if (!active) return;
    const id = window.setInterval(tick, 500);
    document.addEventListener('visibilitychange', tick);
    window.addEventListener('pageshow', tick);
    window.addEventListener('focus', tick);
    return () => {
      window.clearInterval(id);
      document.removeEventListener('visibilitychange', tick);
      window.removeEventListener('pageshow', tick);
      window.removeEventListener('focus', tick);
    };
  }, [active]);
  return now;
}

type WakeLockSentinelLike = { release: () => Promise<void> };
/** keeps the screen on while a session runs and the page is in front; any failure is ignored */
function useWakeLock(on: boolean) {
  useEffect(() => {
    if (!on) return;
    const nav = navigator as Navigator & { wakeLock?: { request: (t: 'screen') => Promise<WakeLockSentinelLike> } };
    if (!nav.wakeLock) return;
    let lock: WakeLockSentinelLike | null = null, alive = true;
    const take = () => {
      if (document.visibilityState !== 'visible' || lock) return;
      nav.wakeLock!.request('screen').then(l => { if (alive) lock = l; else void l.release().catch(() => {}); }, () => { /* refused: the screen may sleep, the time stays right */ });
    };
    const onVis = () => { if (document.visibilityState === 'visible') take(); else lock = null; };
    take();
    document.addEventListener('visibilitychange', onVis);
    return () => { alive = false; document.removeEventListener('visibilitychange', onVis); const l = lock; lock = null; if (l) void l.release().catch(() => {}); };
  }, [on]);
}

const canNotify = () => typeof window !== 'undefined' && 'Notification' in window;

function Focus() {
  const app = useApp();
  const { tt } = app;
  const st = useFocusState();
  const notifyOn = useNotifyOn();
  const log = useStudyLog();
  const { list, study } = useSubjects();
  const queryId = useQueryId();
  const live = st.phase === 'running' || st.phase === 'break';
  const now = useNow(live);
  const [note, setNote] = useState('');
  /** what is typed in the own-length box; null follows the saved length */
  const [draft, setDraft] = useState<string | null>(null);
  const [perm, setPerm] = useState<NotificationPermission | 'none'>(() => (canNotify() ? Notification.permission : 'none'));
  const prev = useRef<Phase>(st.phase);

  // a subject chosen on its page: /focus?id=<subject>
  const queryDone = useRef(false);
  useEffect(() => {
    if (queryDone.current || !study.ready || !queryId) return;
    queryDone.current = true;
    if (st.phase === 'idle' && list.some(s => s.id === queryId)) setPlan({ subject: queryId });
  }, [study.ready, queryId, list, st.phase]);

  const left = remainingMs(st, now);
  const shown = st.phase === 'running' || st.phase === 'break' ? clock(left) : st.phase === 'done' ? '00:00' : clock(st.work * 60_000);
  const subjectName = list.find(s => s.id === st.subject)?.name ?? '';

  // «24:59 · Фокус» in the tab title while it runs
  useEffect(() => {
    if (!live) return;
    const root = document.documentElement;
    root.dataset.titleOverride = `${shown} · ${tt('Фокус', 'Фокус')}`;
    document.title = root.dataset.titleOverride;
    return () => { delete root.dataset.titleOverride; document.title = `${tt('Фокус', 'Фокус')} — SIVA`; };
  }, [live, shown, tt]);
  useWakeLock(st.phase === 'running');

  // an end seen while the page is hidden: a local notification, only when switched on here and allowed in the browser
  useEffect(() => {
    const was = prev.current;
    prev.current = st.phase;
    if (was === st.phase || !(was === 'running' || was === 'break')) return;
    if (document.visibilityState === 'visible' || !notifyOn || !canNotify() || Notification.permission !== 'granted') return;
    try {
      new Notification(tt('Фокус', 'Фокус'), { body: st.phase === 'break' ? tt('Жұмыс бөлігі аяқталды. Үзіліс басталды.', 'Рабочая часть закончилась. Начался перерыв.') : tt('Сессия аяқталды.', 'Сессия завершена.'), tag: 'siva-focus' });
    } catch { /* some browsers only allow it from a service worker */ }
  }, [st.phase, notifyOn, tt]);

  const today = almatyYmd(now);
  const dayMin = todayTotals(log, today).focusMin, weekMin = weekTotals(log, today).focusMin;

  const pickPreset = (work: number, rest: number) => { setDraft(null); setPlan({ work, rest }); };
  const isOwn = !PRESETS.some(p => p.work === st.work && p.rest === st.rest);
  const custom = isOwn || draft !== null;
  const ownText = draft ?? String(st.work);
  const onOwn = (v: string) => {
    const t = v.replace(/\D/g, '').slice(0, 3);
    setDraft(t);
    const n = Number(t);
    if (validWork(n)) setPlan({ work: n, rest: restFor(n) });
  };
  const onStart = () => { setNote(''); startSession(Date.now()); };
  const onStop = () => {
    const r = stopSession(Date.now());
    setNote(r.counted ? tt(`Сессия есептелді: ${r.minutes} мин`, `Сессия засчитана: ${r.minutes} мин`) : tt('Сессия есептелмеді: 90 %-ға жетпеді.', 'Сессия не засчитана: не дошла до 90 %.'));
  };
  const askNotify = async () => {
    if (!canNotify()) return;
    if (notifyOn) { writeNotify(false); return; }
    const p = Notification.permission === 'default' ? await Notification.requestPermission() : Notification.permission;
    setPerm(p);
    if (p === 'granted') writeNotify(true);
  };

  const phaseLabel = st.phase === 'running' ? tt('Фокус уақыты', 'Время фокуса') : st.phase === 'break' ? tt('Үзіліс', 'Перерыв') : st.phase === 'done' ? tt('Сессия аяқталды', 'Сессия завершена') : tt('Бастауға дайын', 'Готов к старту');
  const counts = st.phase === 'running' && countsNow(st, now);

  return (
    <div className="focus" id="focusScreen">
      <p className="small muted">{tt('Таймер құрылғы сағатымен жұмыс істейді: бетті жапсаңыз да, экран құлыпталса да уақыт дұрыс қалады.', 'Таймер считает по часам устройства: закрытая страница и заблокированный экран его не сбивают.')}</p>

      <div className="field">
        <label htmlFor="focusSubject">{tt('Пән', 'Предмет')}</label>
        <select id="focusSubject" className="input" value={list.some(s => s.id === st.subject) ? st.subject : ''} disabled={st.phase !== 'idle'}
          onChange={e => setPlan({ subject: e.target.value })}>
          <option value="">{tt('Пәнсіз', 'Без предмета')}</option>
          {list.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}
        </select>
      </div>

      {st.phase === 'idle' ? (
        <div className="field">
          <span className="lbl" id="focusLenLbl">{tt('Ұзақтығы', 'Длительность')}</span>
          <div className="focus-opts" role="group" aria-labelledby="focusLenLbl">
            {PRESETS.map(p => (
              <button key={p.work} type="button" aria-pressed={!custom && st.work === p.work} data-work={p.work} onClick={() => pickPreset(p.work, p.rest)}>
                <span className="num">{p.work} + {p.rest}</span> {tt('мин', 'мин')}
              </button>
            ))}
            <button type="button" aria-pressed={custom} onClick={() => setDraft(String(st.work))}>{tt('Өз уақытым', 'Своё время')}</button>
          </div>
          {custom ? (
            <div className="focus-own">
              <label className="small muted" htmlFor="focusOwn">{tt(`Жұмыс, мин (${CUSTOM_MIN}–${CUSTOM_MAX})`, `Работа, мин (${CUSTOM_MIN}–${CUSTOM_MAX})`)}</label>
              <input id="focusOwn" className="input num" inputMode="numeric" value={ownText} onChange={e => onOwn(e.target.value)} aria-invalid={!validWork(Number(ownText))} />
            </div>
          ) : null}
          {isOwn ? <span className="tiny muted num">{tt(`Үзіліс: ${st.rest} мин`, `Перерыв: ${st.rest} мин`)}</span> : null}
        </div>
      ) : null}

      <div>
        <p className="focus-phase" id="focusPhase" role="status">{phaseLabel}{subjectName && st.phase !== 'idle' ? ` · ${subjectName}` : ''}</p>
        <div className="focus-clock num" role="timer" aria-label={tt('Қалған уақыт', 'Осталось времени')} data-phase={st.phase} id="focusClock">{shown}</div>
        {live ? <div className="focus-bar" aria-hidden="true"><i style={{ width: `${Math.round(progress(st, now) * 100)}%` }} /></div> : null}
      </div>

      {st.phase === 'idle' ? (
        <button className="btn block" type="button" id="focusStart" onClick={onStart}><Icon n="clock" s={18} /> {tt('Бастау', 'Начать')}</button>
      ) : null}
      {st.phase === 'running' ? (
        <>
          <button className="btn secondary block" type="button" id="focusStop" onClick={onStop}>{tt('Сессияны тоқтату', 'Остановить сессию')}</button>
          <p className="small muted" id="focusRule">{counts
            ? tt('Қазір тоқтатсаңыз да, өткен минуттар есептеледі.', 'Если остановить сейчас, пройденные минуты засчитаются.')
            : tt('Қазір тоқтатсаңыз, сессия есептелмейді: кемінде 90 % өтуі керек.', 'Если остановить сейчас, сессия не засчитается: нужно пройти не меньше 90 %.')}</p>
        </>
      ) : null}
      {st.phase === 'break' ? (
        <>
          <p className="small">{tt(`Журналға ${st.credited} мин жазылды. Тұрыңыз, су ішіңіз.`, `В журнал записано ${st.credited} мин. Встаньте, выпейте воды.`)}</p>
          <button className="btn ghost block" type="button" id="focusSkip" onClick={() => stopSession(Date.now())}>{tt('Үзілісті өткізу', 'Пропустить перерыв')}</button>
        </>
      ) : null}
      {st.phase === 'done' ? (
        <>
          <p className="small" id="focusDone">{tt(`Сессия аяқталды: журналға ${st.credited} мин жазылды.`, `Сессия завершена: в журнал записано ${st.credited} мин.`)}</p>
          <button className="btn block" type="button" id="focusAgain" onClick={() => { setNote(''); dismiss(Date.now()); }}>{tt('Жаңа сессия', 'Новая сессия')}</button>
        </>
      ) : null}
      {note && st.phase === 'idle' ? <p className="small" role="status" id="focusNote">{note}</p> : null}

      <p className="focus-total small" id="focusTotals">
        <span>{tt('Бүгін', 'Сегодня')}: <b className="num">{fmtDuration(dayMin, tt)}</b></span>
        <span>{tt('Осы апта', 'Эта неделя')}: <b className="num">{fmtDuration(weekMin, tt)}</b></span>
      </p>

      {canNotify() && perm !== 'denied' ? (
        <label className="row" style={{ alignItems: 'flex-start' }}>
          <input type="checkbox" checked={notifyOn && perm === 'granted'} onChange={() => { void askNotify(); }} />
          <span className="row-main">
            <span className="row-title">{tt('Аяқталғанда ескерту', 'Напомнить по окончании')}</span>
            <span className="row-sub">{tt('Бет жасырын болса, браузер хабарламасы шығады. Тек осы құрылғыда, сервер ештеңе білмейді.', 'Если страница скрыта, придёт уведомление браузера. Только на этом устройстве, сервер ничего не знает.')}</span>
          </span>
        </label>
      ) : null}
      <p className="tiny muted">{tt('Деректер тек осы құрылғыда сақталады.', 'Данные хранятся только на этом устройстве.')}</p>
    </div>
  );
}
