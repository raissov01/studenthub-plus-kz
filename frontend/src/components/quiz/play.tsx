'use client';
import { quizRange } from './split-links';
import { useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { useApp } from '@/components/app';
import { useConfig } from '@/lib/config';
import { useStudy } from '@/lib/studydb';
import { subjectsFrom } from '@/lib/subjects';
import { cardsFromAnswers, ensureMistakeDeck, subjectIdFor, wrongCount } from '@/lib/mistake-cards';
import { useAccount } from '@/lib/account';
import { quizApi, type Answer, type AnswerInput, type QuizPlay, type QuizResult } from '@/lib/quiz-api';
import { AnswerControl, QuestionMedia, ReviewAnswer, Timer } from './answer';
import { ErrorText, Loading, useTask } from './common';
import { awardText, newKey, pointsChanged } from '@/lib/points';
import { reportGuestAction } from '@/lib/guestxp';
import { usePwaReloadDeferral } from '@/lib/pwa';
import { QuizStage } from './stage';
export function QuizPlayScreen({
  id,
  share = '',
  attempt = '',
}: {
  id: string;
  share?: string;
  attempt?: string;
}) {
  const { tt, lang, toast, update, go, S } = useApp();
  const cfg = useConfig();
  const study = useStudy();
  const account = useAccount();
  const [initialLang] = useState(lang);
  const [data, setData] = useState<QuizPlay | null>(null),
    [result, setResult] = useState<QuizResult | null>(null),
    [loadError, setLoadError] = useState('');
  const [index, setIndex] = useState(0),
    [answers, setAnswers] = useState<AnswerInput[]>([]),
    [answer, setAnswer] = useState<Answer>(null),
    [deadline, setDeadline] = useState(0),
    [expired, setExpired] = useState(false);
  const start = useRef(0),
    heading = useRef<HTMLHeadingElement>(null);
  const task = useTask();
  // Reloading this URL would start a new practice and discard the current answers or result.
  usePwaReloadDeferral(!!data && !loadError);
  useEffect(() => {
    let active = true;
    // ?retry=<attempt>: play that attempt's wrong questions again (the «Менің әлсіз жерлерім» link)
    const retryOf = Number(new URLSearchParams(window.location.search).get('retry')) || 0;
    const p = attempt
      ? quizApi.result(attempt, initialLang).then((r) => {
          if (active) setResult(r);
        })
      : retryOf
      ? quizApi.retry(retryOf, initialLang).then((r) => {
          if (!active) return;
          if (!r.questions.length) throw new Error(initialLang === 'ru' ? 'Нет вопросов для повторения.' : 'Қайталайтын сұрақ жоқ.');
          setData(r);
          start.current = Date.now();
          setDeadline(Date.now() + (r.questions[0].timeLimit || r.quiz.timePerQuestion) * 1000);
        })
      : quizApi.play(id, initialLang, share).then((r) => {
          if (active) {
            r.questions = quizRange(r.questions, window.location.search);
            if (!r.questions.length) throw new Error(initialLang === 'ru' ? 'Неверный диапазон вопросов. Выберите диапазон на странице квиза.' : initialLang === 'en' ? 'Invalid question range. Choose a range on the quiz page.' : 'Сұрақтар аралығы жарамсыз. Квиз бетінен аралықты қайта таңдаңыз.');
            setData(r);
            start.current = Date.now();
            setDeadline(Date.now() + (r.questions[0]?.timeLimit || r.quiz.timePerQuestion) * 1000);
          }
        });
    p.catch((e) => {
      if (active) setLoadError(e.message);
    });
    return () => {
      active = false;
    };
  }, [id, share, attempt, initialLang]);
  useEffect(() => {
    if (!result) return;
    heading.current?.focus({ preventScroll: true });
    window.scrollTo({ top: 0, behavior: 'instant' });
  }, [result]);
  useEffect(() => {
    if (index === 0) return;
    const current = heading.current;
    const scrollArea = current?.closest<HTMLElement>('.quiz-stage-scroll');
    if (scrollArea) scrollArea.scrollTop = 0;
    current?.focus({ preventScroll: true });
  }, [index]);
  const expire = useCallback(() => setExpired(true), []);
  const retry = () =>
    void task.run(async () => {
      if (!result) return;
      let r: QuizPlay;
      if (result.attemptId) r = await quizApi.retry(result.attemptId, lang);
      else {
        r = await quizApi.play(id, lang, share);
        const wrong = new Set(
          result.answers.filter((a) => a.graded && !a.isCorrect).map((a) => a.questionId),
        );
        r.questions = r.questions.filter((q) => wrong.has(q.id));
      }
      if (!r.questions.length) throw new Error(tt('Қайталайтын сұрақ жоқ.', 'Нет вопросов для повторения.'));
      setData(r);
      setIndex(0);
      setAnswers([]);
      setAnswer(null);
      setExpired(false);
      start.current = Date.now();
      setDeadline(Date.now() + (r.questions[0].timeLimit || r.quiz.timePerQuestion) * 1000);
      setResult(null);
    });
  const [carded, setCarded] = useState<string | null>(null);
  const toCards = () => {
    if (!result) return;
    const { cards } = cardsFromAnswers(result.answers, tt);
    if (!cards.length) return;
    const subject = subjectIdFor(subjectsFrom(S.timetable, study.subjects), data?.quiz.subject);
    let out = { id: '', added: 0 };
    update((st) => { out = ensureMistakeDeck(st.decks, result.quizId, result.quizTitle, cards, subject); });
    setCarded(out.id);
    toast(out.added
      ? tt(`${out.added} карточка қосылды`, `Добавлено карточек: ${out.added}`)
      : tt('Бұл карточкалар колодада бар', 'Эти карточки уже в наборе'));
  };
  if (loadError) return <ErrorText error={loadError} />;
  const resultShare = share || (data?.quiz.visibility === 'unlisted' ? data.quiz.shareCode : '');
  if (result)
    return (
      <>
        <header className="quiz-stack">
          <h1 ref={heading} tabIndex={-1} aria-describedby="quiz-result-score">{tt('Нәтиже', 'Результат')}</h1>
          <p>{result.quizTitle}</p>
          <p className="quiz-score" id="quiz-result-score">{result.percentage}%</p>
          <p>
            {tt(
              `Дұрыс: ${result.correctCount} / ${result.maxScore}`,
              `Верно: ${result.correctCount} / ${result.maxScore}`,
            )}
          </p>
        </header>
        <div className="quiz-actions">
          {result.wrongCount > 0 && (
            <button className="btn" disabled={task.busy} onClick={retry}>
              {tt('Қате жауаптарды қайталау', 'Повторить ошибки')}
            </button>
          )}
          <Link
            className="btn ghost"
            href={resultShare
              ? `/quiz/s/${encodeURIComponent(resultShare)}`
              : data ? `/quiz/${result.quizId}` : '/quiz'}
          >
            {data || share ? tt('Квизге оралу', 'К квизу') : tt('Квиздерге оралу', 'К квизам')}
          </Link>
          <Link className="btn ghost" href="/quiz?tab=history">
            {tt('Тарих', 'История')}
          </Link>
        </div>
        {cfg.features.mistakecards && result.attemptId != null && wrongCount(result.answers) > 0 && (() => {
          const wrong = wrongCount(result.answers);
          const { cards, skipped } = cardsFromAnswers(result.answers, tt);
          return (
            <section className="card quiz-stack" aria-label={tt('Қателерді карточкаға', 'Ошибки в карточки')}>
              <p>
                {tt(
                  `Қателер: ${wrong}. Карточкаға қосуға болады: ${cards.length}.`,
                  `Ошибок: ${wrong}. Можно добавить в карточки: ${cards.length}.`,
                )}
                {skipped > 0 && ' ' + tt(
                  `Өткізілді: ${skipped} (бұл сұрақ түрі қысқа жауапқа келмейді).`,
                  `Пропущено: ${skipped} (этот тип вопроса не сводится к короткому ответу).`,
                )}
              </p>
              <div className="quiz-actions">
                <button className="btn" type="button" disabled={!cards.length} onClick={toCards}>
                  {tt(`Қателерді карточкаға (${cards.length})`, `Ошибки в карточки (${cards.length})`)}
                </button>
                {carded && (
                  <button className="btn ghost" type="button" onClick={() => go('deck:' + carded)}>
                    {tt('Колоданы ашу', 'Открыть набор')}
                  </button>
                )}
              </div>
            </section>
          );
        })()}
        {!account.user && (
          <p className="note">
            {tt(
              'Қонақ нәтижесі сақталмайды. Қателерді осы бетте қайталауға болады.',
              'Результат гостя не сохраняется. Ошибки можно повторить на этой странице.',
            )}
          </p>
        )}
        <ErrorText error={task.error} />
        {result.answers.map((a, i) => (
          <ReviewAnswer key={i} a={a} attemptId={result.attemptId} />
        ))}
      </>
    );
  if (!data) return <Loading />;
  const q = data.questions[index];
  if (!q) return <p>{tt('Сұрақтар жоқ.', 'Нет вопросов.')}</p>;
  const exit = resultShare ? `/quiz/s/${encodeURIComponent(resultShare)}` : `/quiz/${id}`;
  const next = () =>
    void task.run(async () => {
      const all = [
        ...answers,
        { questionId: q.id, answer, timeSpent: Math.round((Date.now() - start.current) / 1000) },
      ];
      if (index + 1 === data.questions.length) {
        const res = await quizApi.submit(
          data.quiz.id,
          all,
          lang,
          data.questions.map((x) => x.id),
          data.retryOf,
          share || data.quiz.shareCode || '',
        );
        setResult(res);
        // a signed-out student: the first finished quiz counts toward guest XP (lib/guestxp.ts)
        if (!account.user) reportGuestAction('quiz', newKey);
        const earned = awardText(res.points, tt);
        if (earned) {
          toast(earned);
          pointsChanged();
        }
        return;
      }
      setAnswers(all);
      setIndex(index + 1);
      setAnswer(null);
      setExpired(false);
      start.current = Date.now();
      setDeadline(Date.now() + (data.questions[index + 1].timeLimit || data.quiz.timePerQuestion) * 1000);
    });
  return <QuizStage active>
    <div className="quiz-stage-layout quiz-practice-stage">
      <header className="quiz-stage-bar">
        <Link className="quiz-stage-exit" href={exit}>{tt('Шығу', 'Выйти')}</Link>
        <div className="quiz-stage-meta">
          <span className="quiz-stage-title">{data.quiz.title}</span>
          <span>{tt('Сұрақ', 'Вопрос')} {index + 1}/{data.questions.length}</span>
          <progress className="quiz-progress" value={index + 1} max={data.questions.length} aria-label={tt('Орындалуы', 'Прогресс')} />
        </div>
        {deadline > 0 && <Timer key={q.id} deadline={deadline} expire={expire} />}
      </header>
      <div className="quiz-stage-scroll">
        <header className="quiz-stage-question"><h1 ref={heading} tabIndex={-1} data-stage-focus>{q.prompt}</h1></header>
        {!['hotspot', 'labeling'].includes(q.type) && <QuestionMedia q={q} />}
        <AnswerControl key={q.id} q={q} value={answer} change={setAnswer} disabled={task.busy} shuffle={data.quiz.shuffle} />
        {expired && <p role="status">{tt('Уақыт бітті. Жаттығуда жауап беруді жалғастыра аласыз.', 'Время вышло. В тренировке можно продолжить отвечать.')}</p>}
      </div>
      <footer className={`quiz-stage-footer${answer === null ? ' quiz-practice-footer--skip' : ''}`}>
        {answer === null && <p className="quiz-practice-skip-note">{tt('Жауапсыз жалғастырсаңыз, сұрақ өткізіледі.', 'Если продолжить без ответа, вопрос будет пропущен.')}</p>}
        <button type="button" className="btn quiz-stage-primary" disabled={task.busy} onClick={next}>
          {index + 1 === data.questions.length ? tt('Аяқтау', 'Завершить') : tt('Келесі', 'Далее')}
        </button>
        <ErrorText error={task.error} />
      </footer>
    </div>
  </QuizStage>;
}
