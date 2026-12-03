'use client';
import { useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { useApp } from '@/components/app';
import { quizApi, type Answer, type AnswerInput, type QuizPlay, type QuizResult, type ReviewedAnswer } from '@/lib/quiz-api';
import { emptyGame, gameOutcome, type GamePower } from '@/lib/quiz-game';
import { awardText, newKey, pointsChanged } from '@/lib/points';
import { reportGuestAction } from '@/lib/guestxp';
import { useAccount } from '@/lib/account';
import { usePwaReloadDeferral } from '@/lib/pwa';
import { AnswerControl, answerText, QuestionMedia, ReviewAnswer, Timer } from './answer';
import { ErrorText, Loading, useTask } from './common';
import { GameAudioControls, GamePowers, useGameAudio } from './game-controls';
import { quizRange } from './split-links';
import { QuizStage } from './stage';

export function QuizGame({ id, share = '', guest = '' }: { id: string; share?: string; guest?: string }) {
  const { tt, lang, toast } = useApp(), account = useAccount();
  const [data, setData] = useState<QuizPlay | null>(null), [loadError, setLoadError] = useState('');
  const [phase, setPhase] = useState<'ready' | 'question' | 'feedback' | 'result'>('ready');
  const [hasPlayed, setHasPlayed] = useState(false);
  const [index, setIndex] = useState(0), [answer, setAnswer] = useState<Answer>(null), [answers, setAnswers] = useState<AnswerInput[]>([]);
  const [feedback, setFeedback] = useState<ReviewedAnswer | null>(null), [result, setResult] = useState<QuizResult | null>(null);
  const [game, setGame] = useState(emptyGame), [deadline, setDeadline] = useState(0), [notice, setNotice] = useState('');
  const [gain, setGain] = useState(0), [timed, setTimed] = useState(true);
  const start = useRef(0), active = useRef(false), heading = useRef<HTMLHeadingElement>(null);
  const task = useTask(), audio = useGameAudio(deadline, phase === 'question' && timed);
  // Results and an in-place replay can still depend on the answers from this game.
  usePwaReloadDeferral(hasPlayed && !loadError);
  useEffect(() => {
    let keep = true;
    (guest ? quizApi.guest(guest,lang) : quizApi.play(id, lang, share)).then(r => {
      r.questions = quizRange(r.questions, window.location.search);
      if (!r.questions.length) throw new Error(tt('Сұрақтар жоқ.', 'Нет вопросов.'));
      if (keep) setData(r);
    }).catch(e => { if (keep) setLoadError(e.message); });
    return () => { keep = false; };
  }, [id, lang, share, guest, tt]);
  useEffect(() => {
    if (phase !== 'result') return;
    requestAnimationFrame(() => {
      heading.current?.focus({ preventScroll: true });
      window.scrollTo({ top: 0, behavior: 'instant' });
    });
  }, [phase]);
  const begin = () => {
    if (!data) return;
    setHasPlayed(true);
    start.current = Date.now(); setDeadline(start.current + (data.questions[index].timeLimit || data.quiz.timePerQuestion) * 1000);
    setPhase('question'); audio.start();
    requestAnimationFrame(() => { heading.current?.focus({ preventScroll: true }); });
  };
  const check = useCallback((skip = false) => {
    if (!data || phase !== 'question' || active.current) return;
    active.current = true;
    const q = data.questions[index], chosen = skip ? null : answer;
    void task.run(async () => {
      try {
        const r = await (guest ? quizApi.guestFeedback(guest,q.id,chosen,lang) : quizApi.feedback(data.quiz.id, q.id, chosen, lang, share || data.quiz.shareCode || ''));
        const elapsed = Math.max(0, (Date.now() - start.current) / 1000), limit = q.timeLimit || data.quiz.timePerQuestion;
        const outcome = gameOutcome(game, r.answer.credit, r.answer.graded, elapsed, limit);
        setGame(previous => ({ ...outcome.state, used: previous.used })); setGain(outcome.gain); setFeedback(r.answer);
        setAnswers(prev => [...prev, { questionId: q.id, answer: chosen, timeSpent: Math.round(elapsed) }]);
        setPhase('feedback'); audio.stop('ticktock');
        setNotice(outcome.saved ? tt('Серия сақталды!', 'Серия сохранена!') : outcome.bonus ? tt(`Серия бонусы: +${outcome.bonus}`, `Бонус серии: +${outcome.bonus}`) : '');
        if (r.answer.graded) audio.play(r.answer.isCorrect ? (outcome.state.streak >= 3 ? 'streak' : 'correct') : 'wrong');
        requestAnimationFrame(() => heading.current?.focus({ preventScroll: true }));
      } finally { active.current = false; }
    });
  }, [data, phase, index, answer, task, lang, share, guest, game, audio, tt]);
  const expire = useCallback(() => { check(true); }, [check]);
  const activate = (power: GamePower) => {
    if (!data || active.current || phase !== 'question' || game.used.includes(power)) return;
    if (power === 'skip') { setGame(g => ({ ...g, used: [...g.used, power] })); check(true); return; }
    if (power === 'fifty_fifty') {
      active.current = true;
      void task.run(async () => {
        try {
          const r = await (guest ? quizApi.guestFeedback(guest,data.questions[index].id,null,lang,true) : quizApi.feedback(data.quiz.id, data.questions[index].id, null, lang, share || data.quiz.shareCode || '', true));
          if (!r.eliminated?.length) return;
          setGame(g => ({ ...g, hidden: r.eliminated!, used: [...g.used, power] }));
          if (typeof answer === 'number' && r.eliminated.includes(answer)) setAnswer(null);
        } finally { active.current = false; }
      }); return;
    }
    setGame(g => ({ ...g, used: [...g.used, power], double: g.double || power === 'double_score', shield: g.shield || power === 'streak_shield' }));
    if (power === 'plus_time') setDeadline(d => d + 10000);
  };
  const next = () => {
    if (!data) return;
    if (index + 1 < data.questions.length) {
      setIndex(i => i + 1); setAnswer(null); setFeedback(null); setNotice(''); setPhase('question');
      start.current = Date.now(); setDeadline(start.current + (data.questions[index + 1].timeLimit || data.quiz.timePerQuestion) * 1000);
      requestAnimationFrame(() => { heading.current?.focus({ preventScroll: true }); });
      return;
    }
    if (active.current) return; active.current = true;
    void task.run(async () => {
      try {
        const res = await (guest ? quizApi.guestSubmit(guest,answers,lang,data.questions.map(q=>q.id)) : quizApi.submit(data.quiz.id, answers, lang, data.questions.map(q => q.id), data.retryOf, share || data.quiz.shareCode || ''));
        setResult(res); setPhase('result'); audio.stop('lobby-loop'); audio.play('streak');
        if (!account.user) reportGuestAction('quiz', newKey);
        const earned = awardText(res.points, tt); if (earned) { toast(earned); pointsChanged(); }
      } finally { active.current = false; }
    });
  };
  const restart = (wrong = false) => {
    if (!data) return;
    if (wrong && result) {
      const ids = new Set(result.answers.filter(a => a.graded && !a.isCorrect).map(a => a.questionId));
      setData({ ...data, questions: data.questions.filter(q => ids.has(q.id)), retryOf: result.attemptId || undefined });
    }
    setIndex(0); setAnswers([]); setAnswer(null); setFeedback(null); setResult(null); setGame(emptyGame()); setPhase('ready'); setNotice(''); setDeadline(0);
    window.scrollTo({ top: 0, behavior: 'instant' });
  };
  if (loadError) return <ErrorText error={loadError} />;
  if (!data) return <Loading />;
  const q = data.questions[index];
  const backCode = share || (data.quiz.visibility === 'unlisted' ? data.quiz.shareCode : '');
  const back = guest ? '/quiz' : backCode ? `/quiz/s/${encodeURIComponent(backCode)}` : `/quiz/${id}`;
  if (phase === 'question' || phase === 'feedback') return <QuizStage active>
    <div className="quiz-stage-layout quiz-game-stage">
      <header className="quiz-stage-bar">
        <Link className="quiz-stage-exit" href={back}>{tt('Шығу', 'Выйти')}</Link>
        <div className="quiz-stage-meta">
          <span className="quiz-stage-title">{data.quiz.title}</span>
          <span>{tt('Сұрақ', 'Вопрос')} {index + 1}/{data.questions.length}</span>
          <progress className="quiz-progress" value={index + 1} max={data.questions.length} aria-label={tt('Орындалуы', 'Прогресс')} />
        </div>
        <div className="quiz-stage-score" aria-label={tt('Ойын ұпайы', 'Игровые баллы')}><strong>{game.score}</strong><span>{tt('ұпай', 'баллов')}</span></div>
        {timed && <Timer key={`${q.id}-${deadline}`} deadline={deadline} expire={expire} />}
        <GameAudioControls audio={audio} compact />
      </header>
      <div className="quiz-stage-scroll">
        <div className="quiz-stage-card">
          <header className="quiz-stage-question">
            <h1 ref={heading} tabIndex={-1} data-stage-focus>{q.prompt}</h1>
          </header>
          {!['hotspot', 'labeling'].includes(q.type) && <QuestionMedia q={q} />}
          {phase === 'question' && <AnswerControl key={q.id} q={q} value={answer} change={setAnswer} shuffle={data.quiz.shuffle} hiddenOptions={game.hidden} disabled={task.busy} />}
        </div>
        {phase === 'feedback' && feedback && <section className={`card quiz-stack quiz-game-feedback ${feedback.isCorrect ? 'is-correct' : ''}`} data-state={!feedback.graded ? 'neutral' : feedback.isCorrect ? 'correct' : 'wrong'} role="status">
          <h2>{!feedback.graded ? tt('Жауап қабылданды', 'Ответ принят') : feedback.isCorrect ? tt('Дұрыс!', 'Верно!') : tt('Келесі жолы болады', 'В следующий раз получится')}</h2>
          <p className="quiz-game-gain">+{gain} {tt('ойын ұпайы', 'игровых баллов')}</p>
          {notice && <p>{notice}</p>}
          {feedback.graded && <p><b>{tt('Дұрыс жауап:', 'Верный ответ:')}</b> {answerText(feedback.correct, q, tt)}</p>}
          {feedback.explanation && <p>{feedback.explanation}</p>}
        </section>}
      </div>
      <footer className="quiz-stage-footer">
        {phase === 'question' ? <>
          <GamePowers state={game} busy={task.busy} mcq={q.type === 'mcq' && (q.options?.length || 0) >= 3} activate={activate} compact />
          <button className="btn quiz-stage-primary" disabled={task.busy || answer === null} onClick={() => check()}>{tt('Жауап беру', 'Ответить')}</button>
        </> : <button className="btn quiz-stage-primary" disabled={task.busy} onClick={next}>{index + 1 < data.questions.length ? tt('Келесі сұрақ', 'Следующий вопрос') : tt('Нәтижені көру', 'Посмотреть результат')}</button>}
        <ErrorText error={task.error} />
      </footer>
    </div>
  </QuizStage>;

  return <>
    <header className="quiz-stack quiz-game-header" data-phase={phase}>
      <h1 ref={heading} tabIndex={-1}>{phase === 'ready' ? tt('Ойын режимі', 'Игровой режим') : tt('Ойын нәтижесі', 'Результат игры')}</h1>
      <p className="muted">{data.quiz.title}</p>
    </header>
    {(phase === 'ready' || phase === 'result') && <GameAudioControls audio={audio} />}
    {phase === 'ready' ? <section className="card quiz-stack">
      <h2>{tt('Білім мен жылдамдық', 'Знания и скорость')}</h2>
      {guest && <p className="note">{tt('Бұл квиз аккаунтсыз ойналады. Сілтеме 24 сағатқа жарамды. ЖИ жауаптарын тексеріңіз.', 'Этот квиз доступен без аккаунта. Ссылка действует 24 часа. Проверьте ответы ИИ.')}</p>}
      <p>{tt(`${data.questions.length} сұрақ. Әр жауаптан кейін дұрыс жауабы мен түсіндірмесін көресіз.`, `${data.questions.length} вопросов. После каждого ответа увидите правильный вариант и объяснение.`)}</p>
      <p>{tt('Үш дұрыс жауаптан бастап серия бонусы беріледі. Күшейткіштер ойын ұпайын өзгертеді, жауаптың дұрыстығына әсер етпейді.', 'От трёх верных ответов подряд начисляется бонус серии. Усиления меняют игровые баллы, но не точность ответов.')}</p>
      <label className="quiz-check"><input type="checkbox" checked={timed} onChange={e => setTimed(e.target.checked)} />{tt('Таймермен ойнау', 'Играть с таймером')}</label>
      <button className="btn" onClick={begin}>{tt('Ойынды бастау', 'Начать игру')}</button>
      <Link className="link-btn" href={back}>{tt('Квизге оралу', 'К квизу')}</Link>
    </section> : phase === 'result' && result ? <>
        <div className="quiz-game-stats" aria-label={tt('Ойын барысы', 'Ход игры')}><p><strong>{game.score}</strong><span>{tt('Ойын ұпайы', 'Игровые баллы')}</span></p><p><strong>{game.streak}</strong><span>{tt('Дұрыс жауап сериясы', 'Серия верных ответов')}</span></p></div>
        <section className="card quiz-stack"><h2>{tt('Жауаптардың дұрыстығы', 'Точность ответов')}</h2><p className="quiz-score">{result.percentage}%</p><p>{tt(`Дұрыс: ${result.correctCount} / ${result.maxScore}`, `Верно: ${result.correctCount} / ${result.maxScore}`)}</p><p className="note">{tt('Ойын ұпайы мен күшейткіштер осы пайызды өзгертпейді.', 'Игровые баллы и усиления не меняют этот процент.')}</p></section>
        <div className="quiz-actions"><button className="btn" onClick={() => restart()}>{tt('Қайта ойнау', 'Сыграть ещё')}</button>{result.wrongCount > 0 && <button className="btn ghost" onClick={() => restart(true)}>{tt('Қате жауаптарды қайталау', 'Повторить ошибки')}</button>}<Link className="btn ghost" href={back}>{tt('Квизге оралу', 'К квизу')}</Link></div>
        {!account.user && <p className="note">{tt('Қонақ нәтижесі сақталмайды.', 'Результат гостя не сохраняется.')}</p>}
        {result.answers.map((a, i) => <ReviewAnswer key={i} a={a} attemptId={result.attemptId} />)}
      </> : null}
    <ErrorText error={task.error} />
  </>;
}
