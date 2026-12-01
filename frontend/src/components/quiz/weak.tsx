'use client';
import { useEffect, useState } from 'react';
import Link from 'next/link';
import { useApp } from '@/components/app';
import { useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { quizApi, type WeakSpots } from '@/lib/quiz-api';
import { cardsFromAnswers, ensureMistakeDeck } from '@/lib/mistake-cards';

/* «Менің әлсіз жерлерім» (FEATURE_WEAKSPOTS): the student's own most-missed subjects and questions, from
   GET /api/quiz/me/weak. Hidden while loading, on an error, and when there is nothing to show (no quizzes yet).
   «Карточкаға» needs FEATURE_MISTAKECARDS too. */
export function WeakSpotsBlock() {
  const cfg = useConfig();
  const acc = useAccount();
  if (!cfg.features.weakspots || !acc.user) return null;
  return <WeakSpotsBody cards={!!cfg.features.mistakecards} />;
}

function WeakSpotsBody({ cards }: { cards: boolean }) {
  const { tt, lang, update, toast } = useApp();
  const [data, setData] = useState<WeakSpots | null>(null);
  const [busy, setBusy] = useState<number | null>(null);
  useEffect(() => {
    let active = true;
    quizApi.weak(60, lang).then(
      (r) => { if (active) setData(r); },
      () => { /* the block is optional: stay hidden */ },
    );
    return () => { active = false; };
  }, [lang]);
  if (!data || (!data.subjects.length && !data.questions.length)) return null;
  const toCards = async (i: number) => {
    const x = data.questions[i];
    setBusy(i);
    try {
      const res = await quizApi.result(x.lastAttemptId, lang);
      const a = res.answers.find((y) => y.position === x.position);
      const made = a ? cardsFromAnswers([a], tt) : { cards: [], skipped: 1 };
      if (!made.cards.length) {
        toast(tt('Бұл сұрақ түрін карточкаға айналдыру мүмкін емес', 'Этот тип вопроса нельзя превратить в карточку'));
        return;
      }
      let added = 0;
      update((st) => { added = ensureMistakeDeck(st.decks, res.quizId, res.quizTitle, made.cards).added; });
      toast(added ? tt('Карточка қосылды', 'Карточка добавлена') : tt('Бұл карточка колодада бар', 'Эта карточка уже в наборе'));
    } catch {
      toast(tt('Қате. Қайталап көріңіз.', 'Ошибка. Попробуйте ещё раз.'));
    } finally {
      setBusy(null);
    }
  };
  return (
    <section className="card quiz-stack" aria-labelledby="weak-title">
      <h2 id="weak-title">{tt('Менің әлсіз жерлерім', 'Мои слабые места')}</h2>
      <p className="small muted">{tt(`Соңғы ${data.days} күн, тек өз нәтижелеріңіз.`, `Последние ${data.days} дней, только ваши результаты.`)}</p>
      {data.subjects.length > 0 && (
        <ul className="quiz-stack" aria-label={tt('Пәндер', 'Предметы')}>
          {data.subjects.map((s) => (
            <li key={s.subject}>
              <b>{s.subject}</b>{' '}
              <span className="small muted">
                {s.percent === null
                  ? tt(`Әзірге аз дерек (жауап: ${s.answered})`, `Пока мало данных (ответов: ${s.answered})`)
                  : tt(`${s.percent}% дұрыс · жауап: ${s.answered}`, `${s.percent}% верно · ответов: ${s.answered}`)}
              </span>
            </li>
          ))}
        </ul>
      )}
      {data.questions.length > 0 && (
        <>
          <h3>{tt('Бірнеше рет қателескен сұрақтар', 'Вопросы, где вы ошибались несколько раз')}</h3>
          <ul className="quiz-stack">
            {data.questions.map((x, i) => (
              <li key={`${x.quizId}-${x.lastAttemptId}-${x.position}`} className="quiz-stack">
                <span>{x.prompt}</span>
                <span className="small muted">
                  {x.quizTitle ? x.quizTitle + ' · ' : ''}{tt(`қате: ${x.wrongCount}`, `ошибок: ${x.wrongCount}`)}
                </span>
                <div className="quiz-actions">
                  <Link className="btn ghost" href={`/quiz/${x.quizId}/play?retry=${x.lastAttemptId}`}>{tt('Қайталау', 'Повторить')}</Link>
                  {cards && (
                    <button className="btn ghost" type="button" disabled={busy === i} onClick={() => void toCards(i)}>
                      {tt('Карточкаға', 'В карточки')}
                    </button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}
