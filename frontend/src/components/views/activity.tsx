'use client';
/* «Оқу белсенділігі»: the last 12 weeks as a grid of days and a short line about this week (FEATURE_STUDYLOG).
   Counts what this device wrote into lib/studylog.ts (cards reviewed, focus minutes); the quizzes of the week come from
   the server's own attempt history and are named in the line only. Shows, never scores: no points, no league, no
   pressure. The grid is drawn with solid colour tokens (--act-1…4) and a 1px line, and its whole content is also in
   text: the label of the figure and the list of days under «Күндер бойынша». */
import { useEffect, useState } from 'react';
import { useApp, type App } from '@/components/app';
import { useFeature } from '@/components/views/common';
import { useAccount } from '@/lib/account';
import { almatyYmd } from '@/lib/calendar';
import { plural } from '@/lib/format';
import { quizApi } from '@/lib/quiz-api';
import { fmtDuration, FOCUS_MIN_PER_UNIT, GRID_WEEKS, gridWeeks, isEmptyLog, lastDays, periodTotals, quizDays, quizzesThisWeek, useStudyLog, weekTotals, type Level } from '@/lib/studylog';

type TT = App['tt'];

const cardsText = (n: number, tt: TT) => tt(`${n} карточка`, `${n} ${plural(n, ['карточка', 'карточки', 'карточек'])}`);
const quizText = (n: number, tt: TT) => tt(`${n} квиз`, `${n} ${plural(n, ['квиз', 'квиза', 'квизов'])}`);

/** «48 карточка, 3 сағ 20 мин фокус»: only the parts that are not zero */
function partsText(cards: number, focusMin: number, tt: TT): string {
  const parts: string[] = [];
  if (cards > 0) parts.push(cardsText(cards, tt));
  if (focusMin > 0) parts.push(`${fmtDuration(focusMin, tt)} ${tt('фокус', 'фокус')}`);
  return parts.join(', ');
}

/** the quizzes taken, for signed-in students only; nothing is asked of a guest, a failure just leaves the quizzes out */
function useQuizDays(on: boolean): Record<string, number> | null {
  const acc = useAccount();
  const { lang } = useApp();
  const [days, setDays] = useState<Record<string, number> | null>(null);
  const signedIn = !!acc.user;
  useEffect(() => {
    if (!on || !signedIn) return;
    let alive = true;
    quizApi.history(lang).then(r => { if (alive) setDays(quizDays(r.attempts)); }, () => { /* the quizzes stay out of the line */ });
    return () => { alive = false; };
  }, [on, signedIn, lang]);
  return signedIn ? days : null;
}

export function ActivityGrid() {
  const on = useFeature('studylog');
  const { tt, I } = useApp();
  const log = useStudyLog();
  const quizzes = useQuizDays(on);
  const [todayRef] = useState(() => almatyYmd(Date.now()));
  if (!on) return null;

  const today = todayRef;
  const weeks = gridWeeks(log, today);
  const wk = weekTotals(log, today);
  const quizzesWeek = quizzes ? quizzesThisWeek(quizzes, today) : 0;
  const period = periodTotals(log, GRID_WEEKS * 7, today);
  const empty = isEmptyLog(log);

  const weekParts = [partsText(wk.cards, wk.focusMin, tt), quizzesWeek > 0 ? quizText(quizzesWeek, tt) : ''].filter(Boolean).join(', ');
  const weekLine = empty ? tt('Әзірге жазба жоқ', 'Пока записей нет')
    : weekParts ? `${tt('Осы аптада', 'На этой неделе')}: ${weekParts}`
    : tt('Осы аптада әзірге жазба жоқ', 'На этой неделе записей пока нет');
  const title = tt('Оқу белсенділігі', 'Учебная активность');
  const figure = `${title}. ${weekLine}. ${tt(`Соңғы ${GRID_WEEKS} аптада белсенді күн: ${period.days}`, `Активных дней за ${GRID_WEEKS} недель: ${period.days}`)}.`;
  const dayList = lastDays(log, GRID_WEEKS * 7, today).filter(d => d.cards || d.focusMin).reverse().slice(0, 30);
  const dateOf = (ymd: string) => I.fDate(new Date(ymd + 'T00:00:00'));

  return (
    <div className="card act" id="activityGrid">
      <h3 className="row-title">{title}</h3>
      <p className="small" id="activityWeek">{weekLine}</p>
      <div className="act-grid" role="img" aria-label={figure}>
        {weeks.flat().map(c => (
          <span key={c.ymd} className="act-cell" data-l={c.level} data-future={c.future ? 1 : undefined} data-today={c.ymd === today ? 1 : undefined}
            data-ymd={c.ymd} title={c.future ? undefined : `${dateOf(c.ymd)}: ${partsText(c.cards, c.focusMin, tt) || '0'}`} />
        ))}
      </div>
      <div className="act-legend tiny muted" aria-hidden="true">
        <span>{tt('Аз', 'Меньше')}</span>
        {([0, 1, 2, 3, 4] as Level[]).map(l => <span key={l} className="act-cell" data-l={l} />)}
        <span>{tt('Көп', 'Больше')}</span>
      </div>
      <p className="tiny muted">{tt(`1 бірлік = 1 карточка немесе ${FOCUS_MIN_PER_UNIT} мин фокус. Ұпай жоқ, тек көрсетеміз.`, `1 единица = 1 карточка или ${FOCUS_MIN_PER_UNIT} мин фокуса. Баллов нет, только показываем.`)}</p>
      {dayList.length ? (
        <details>
          <summary className="link-btn">{tt('Күндер бойынша', 'По дням')}</summary>
          <ul className="act-days small">
            {dayList.map(d => <li key={d.ymd}><span className="num">{dateOf(d.ymd)}</span>: {partsText(d.cards, d.focusMin, tt)}</li>)}
          </ul>
        </details>
      ) : null}
    </div>
  );
}
