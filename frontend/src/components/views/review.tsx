'use client';
/* «Қайталау»: today's spaced-repetition session over the student's own decks (/review), or one subject's
   (/review?id=<subject id>). Scheduler: lib/srs.ts (FSRS); states are kept on the device (lib/studydb.ts). */
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { Empty, Icon } from '@/components/ui';
import { ActivityGrid } from '@/components/views/activity';
import { useFeature } from '@/components/views/common';
import { subjectDecks, todayYmd, useQueryId, useSubjects } from '@/components/views/subjects';
import { plural } from '@/lib/format';
import { dueQueue, GRADES, RETENTIONS, type Grade, type QueueCard } from '@/lib/srs';
// the scheduler (ts-fsrs) is loaded only here, on demand: lib/srs-engine.ts
type Engine = typeof import('@/lib/srs-engine');
import { readRetention, writeRetention } from '@/lib/srs-prefs';
import { saveReview, useStudy, type StudySnap } from '@/lib/studydb';
import { bump } from '@/lib/studylog';

export function ReviewScreen() {
  const id = useQueryId() ?? '';
  const { tt } = useApp();
  const study = useStudy();
  const [engine, setEngine] = useState<Engine | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => { import('@/lib/srs-engine').then(setEngine, () => setFailed(true)); }, []);
  if (failed) {
    return (
      <div role="alert" style={{ display: 'grid', gap: 8, justifyItems: 'start' }}>
        <p className="small muted">{tt('Қайталау жүктелмеді. Бетті жаңартыңыз.', 'Не удалось загрузить повторение. Обновите страницу.')}</p>
        <button className="btn" type="button" onClick={() => window.location.reload()}>{tt('Қайта жүктеу', 'Перезагрузить')}</button>
      </div>
    );
  }
  if (!study.ready || !engine) return <p className="small muted" role="status">{tt('Жүктелуде…', 'Загрузка…')}</p>;
  return <Session key={id} subject={id} study={study} engine={engine} />;
}

const GRADE_LABEL: Record<Grade, [string, string]> = {
  again: ['Қайта', 'Снова'], hard: ['Қиын', 'Трудно'], good: ['Жақсы', 'Хорошо'], easy: ['Оңай', 'Легко'],
};
const GRADE_CLASS: Record<Grade, string> = { again: 'btn danger', hard: 'btn ghost', good: 'btn', easy: 'btn secondary' };

function Session({ subject, study, engine }: { subject: string; study: StudySnap; engine: Engine }) {
  const { previewIntervals, review } = engine;
  const { S, tt, go, back } = useApp();
  const { list } = useSubjects();
  const logOn = useFeature('studylog');
  const s = subject ? list.find(x => x.id === subject) : undefined;
  const decks = s ? subjectDecks(S, s) : S.decks;
  // the queue is fixed when the session starts; «Қайта» puts a card back at the end once more
  const [queue, setQueue] = useState<QueueCard[]>(() => dueQueue(decks, study.srs, todayYmd()));
  const [flipped, setFlipped] = useState(false);
  const [done, setDone] = useState(0);
  const [retention, setRetention] = useState(readRetention);
  const pace = <PaceChoice value={retention} onChange={r => { setRetention(r); writeRetention(r); }} />;
  const days = (n: number) => (n === 0 ? tt('бүгін', 'сегодня') : tt(`${n} күн`, `${n} ${plural(n, ['день', 'дня', 'дней'])}`));

  if (!queue.length) {
    return (
      <>
      <Empty icon="check" action={
        <div className="btn-row">
          {s ? <button className="btn secondary" type="button" onClick={() => go('subjects:' + s.id, { replace: true })}>{s.name}</button> : null}
          <button className="btn ghost" type="button" onClick={back}>{tt('Артқа', 'Назад')}</button>
        </div>
      }>
        {done ? tt(`Бүгінге бітті: ${done} жауап. Келесі қайталау күні сақталды.`, `На сегодня всё: ответов ${done}. Дата следующего повтора сохранена.`)
          : tt('Бүгін қайталайтын карточка жоқ.', 'Сегодня повторять нечего.')}
      </Empty>
      {done ? <ActivityGrid /> : null}
      {pace}
      </>
    );
  }
  const c = queue[0];
  const opts = { key: c.key, retention };
  const pre = previewIntervals(study.srs[c.key], todayYmd(), opts);
  const answer = (g: Grade) => {
    const st = review(study.srs[c.key], g, todayYmd(), opts);
    void saveReview(c.key, st);
    // «Оқу белсенділігі»: a graded card is one unit of today's activity (device-only, FEATURE_STUDYLOG)
    if (logOn) bump(todayYmd(), { cards: 1 });
    setDone(n => n + 1);
    setFlipped(false);
    const rest = queue.slice(1);
    setQueue(g === 'again' && !rest.some(x => x.key === c.key) ? [...rest, c] : rest);
    // TODO(points): pay XP for a finished session through POST /api/points/claim (like the roadmap step) once
    // backend/internal/points knows a device-only reason for it; today claim accepts only 'roadmap_step' and rejects the rest.
  };
  return (
    <>
      <div className="card-row" style={{ justifyContent: 'space-between' }}>
        <span className="tiny muted num" id="reviewLeft">{tt('Қалды', 'Осталось')}: {queue.length}</span>
        <span className="tiny muted">{s ? s.name : tt('Барлық жиындар', 'Все наборы')}{c.isNew ? ' · ' + tt('жаңа', 'новая') : ''}</span>
      </div>
      <button className={`flash ${flipped ? 'back' : ''}`} type="button" aria-live="polite" onClick={() => setFlipped(f => !f)}>
        <span className="eyebrow">{flipped ? tt('Жауап', 'Ответ') : tt('Сұрақ', 'Вопрос')}</span>
        <span className="q">{flipped ? c.a : c.q}</span>
        {flipped && c.src ? <span className="cite-tag">{c.src}</span> : null}
        {flipped ? null : <span className="tiny muted">{tt('Ойша жауап беріп, түртіңіз', 'Ответьте мысленно и нажмите')}</span>}
      </button>
      {flipped ? (
        <div className="sr-grades" role="group" aria-label={tt('Қаншалықты есте қалды?', 'Насколько хорошо помните?')}>
          {GRADES.map(g => (
            <button key={g} className={GRADE_CLASS[g]} type="button" onClick={() => answer(g)}>
              <span>{tt(...GRADE_LABEL[g])}</span><span className="tiny num">{days(pre[g])}</span>
            </button>
          ))}
        </div>
      ) : (
        <button className="btn block" type="button" onClick={() => setFlipped(true)}>{tt('Жауапты көрсету', 'Показать ответ')}</button>
      )}
      <p className="tiny muted">{tt('Аралықпен қайталау (FSRS): жақсы білетін карточка сирек, қиыны жиі шығады.', 'Интервальное повторение (FSRS): то, что знаете хорошо, — реже, трудное — чаще.')}</p>
      {pace}
    </>
  );
}

/** «Қайталау қарқыны»: the desired retention of the scheduler (lib/srs.ts RETENTIONS) */
function PaceChoice({ value, onChange }: { value: number; onChange: (r: number) => void }) {
  const { tt } = useApp();
  return (
    <div id="reviewPace" role="group" aria-label={tt('Қайталау қарқыны', 'Темп повторения')} style={{ display: 'grid', gap: 6 }}>
      <span className="tiny muted">{tt('Қайталау қарқыны', 'Темп повторения')}</span>
      <div className="btn-row">
        {RETENTIONS.map(r => (
          <button key={r} type="button" className={r === value ? 'btn secondary' : 'btn ghost'} aria-pressed={r === value} data-retention={r} onClick={() => onChange(r)}>
            {Math.round(r * 100)}%
          </button>
        ))}
      </div>
      <span className="tiny muted">{tt('Қанша пайызын есте сақтағыңыз келеді: жоғары болса карточка жиірек қайталанады, төмен болса сирегірек.', 'Сколько хотите помнить: чем выше процент, тем чаще повторяются карточки; чем ниже, тем реже.')}</span>
    </div>
  );
}

/** home: one short row, only when something is due today */
export function HomeReviewDue() {
  const { S, tt, go } = useApp();
  const study = useStudy();
  if (!study.ready || !S.decks.length) return null;
  const n = dueQueue(S.decks, study.srs, todayYmd()).length;
  if (!n) return null;
  return (
    <button className="row review-home" type="button" id="homeReview" onClick={() => go('review')}>
      <span className="ico"><Icon n="cards" /></span>
      <span className="row-main">
        <span className="row-title">{tt(`Бүгін қайталау: ${n} карточка`, `Повторить сегодня: ${n} ${plural(n, ['карточка', 'карточки', 'карточек'])}`)}</span>
      </span>
      <span className="chev"><Icon n="chev" s={18} /></span>
    </button>
  );
}
