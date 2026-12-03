'use client';
import { useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useApp } from '@/components/app';
import { Qr } from '@/components/ui';
import {
  quizApi,
  readLiveIdentity,
  saveLiveIdentity,
  type Answer,
  type Leader,
  type LiveIdentity,
  type LiveMessage,
  type LivePlayer,
  type PlayQuestion,
} from '@/lib/quiz-api';
import { connectQuizLive, type ConnectionState } from '@/lib/quiz-live';
import { usePwaReloadDeferral } from '@/lib/pwa';
import { AnswerControl, answerText, QuestionMedia, Timer } from './answer';
import { ErrorText, Field, Loading, useTask } from './common';
import { GameAudioControls, GamePowers, useGameAudio } from './game-controls';
import { emptyGame } from '@/lib/quiz-game';
import { QuizStage } from './stage';
import './live-stage.css';
export function QuizJoin({ initialCode = '' }: { initialCode?: string }) {
  const { tt, lang } = useApp();
  const router = useRouter();
  const heading = useRef<HTMLHeadingElement>(null);
  const task = useTask();
  const [code, setCode] = useState(initialCode),
    [nickname, setNickname] = useState('');
  useEffect(() => {
    if (new URLSearchParams(window.location.search).get('stageExit') === '1') {
      heading.current?.focus({ preventScroll: true });
    }
  }, []);
  return (
    <>
      <h1 ref={heading} tabIndex={-1}>{tt('Ойынға қосылу', 'Присоединиться к игре')}</h1>
      <p>
        {tt('Жүргізуші көрсеткен 6 таңбалы кодты енгізіңіз.', 'Введите шестизначный код с экрана ведущего.')}
      </p>
      <form
        className="card quiz-stack"
        onSubmit={(e) => {
          e.preventDefault();
          void task.run(async () => {
            const t = await quizApi.join(code, nickname.trim(), lang);
            saveLiveIdentity({ role: 'player', code, nickname: t.nickname, rejoinKey: t.rejoinKey });
            router.push(`/quiz/live/${code}`);
          });
        }}
      >
        <label className="field">
          {tt('Ойын коды', 'Код игры')}
          <input
            className="input quiz-code-input"
            inputMode="numeric"
            autoComplete="off"
            pattern="[0-9]{6}"
            maxLength={6}
            required
            value={code}
            onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
          />
        </label>
        <Field
          label={tt('Лақап ат', 'Никнейм')}
          value={nickname}
          required
          maxLength={24}
          onChange={setNickname}
        />
        <button className="btn" disabled={task.busy || !/^\d{6}$/.test(code) || nickname.trim().length < 2}>
          {tt('Қосылу', 'Присоединиться')}
        </button>
        <ErrorText error={task.error} />
      </form>
    </>
  );
}
export function QuizHost({ id }: { id: string }) {
  const { tt, lang } = useApp();
  const task = useTask();
  const [identity, setIdentity] = useState<LiveIdentity | null>(null),
    [title, setTitle] = useState('');
  useEffect(() => {
    const code = sessionStorage.getItem(`studenthub.quiz.host.${id}`);
    const i = code ? readLiveIdentity('host', code) : null;
    if (i) queueMicrotask(() => setIdentity(i));
  }, [id]);
  if (identity)
    return (
      <LiveBoard identity={identity} restart={() => {
        sessionStorage.removeItem(`studenthub.quiz.host.${id}`);
        sessionStorage.removeItem(`studenthub.quiz.live.host.${identity.code}`);
        setIdentity(null);
      }} />
    );
  return (
    <>
      <h1>{tt('Тікелей ойын', 'Игра в прямом эфире')}</h1>
      <p>
        {tt(
          'Экранды проекторға шығарыңыз. Қатысушылар телефоннан кодпен қосылады.',
          'Выведите экран на проектор. Участники присоединятся с телефонов по коду.',
        )}
      </p>
      <button
        className="btn"
        disabled={task.busy}
        onClick={() =>
          void task.run(async () => {
            const t = await quizApi.host(Number(id), lang);
            const i: LiveIdentity = { role: 'host', code: t.code };
            saveLiveIdentity(i);
            sessionStorage.setItem(`studenthub.quiz.host.${id}`, t.code);
            setTitle(t.title);
            setIdentity(i);
          })
        }
      >
        {tt('Ойын бөлмесін ашу', 'Открыть игровую комнату')}
      </button>
      {title && <p>{title}</p>}
      <ErrorText error={task.error} />
    </>
  );
}
export function QuizPlayer({ code }: { code: string }) {
  const [identity, setIdentity] = useState<LiveIdentity | null | undefined>(undefined);
  const { tt } = useApp();
  useEffect(() => {
    queueMicrotask(() => setIdentity(readLiveIdentity('player', code)));
  }, [code]);
  if (identity === undefined) return <Loading />;
  if (!identity)
    return (
      <>
        <h1>{tt('Ойынға қосылыңыз', 'Присоединитесь к игре')}</h1>
        <Link className="btn" href={`/quiz/join?code=${encodeURIComponent(code)}`}>
          {tt('Лақап атты енгізу', 'Ввести никнейм')}
        </Link>
      </>
    );
  return <LiveBoard identity={identity} />;
}
function LiveBoard({ identity, restart }: { identity: LiveIdentity; restart?: () => void }) {
  // The room spans lobby, question and reveal. Its final leaderboard also lives in this document.
  usePwaReloadDeferral(true);
  const { tt, lang } = useApp();
  const router = useRouter();
  const [initialLang] = useState(lang);
  const host = identity.role === 'host';
  const [connection, setConnection] = useState<ConnectionState>('connecting'),
    [phase, setPhase] = useState('lobby'),
    [title, setTitle] = useState('');
  const [players, setPlayers] = useState<LivePlayer[]>([]),
    [leaders, setLeaders] = useState<Leader[]>([]),
    [question, setQuestion] = useState<PlayQuestion | null>(null);
  const [index, setIndex] = useState(0),
    [total, setTotal] = useState(0),
    [deadline, setDeadline] = useState(0),
    [answer, setAnswer] = useState<Answer>(null),
    [acked, setAcked] = useState(false),
    [pending, setPending] = useState(false);
  const [reveal, setReveal] = useState<Extract<LiveMessage, { type: 'reveal' }>['data'] | null>(null),
    [errorCode, setErrorCode] = useState(''),
    [progress, setProgress] = useState(0),
    [url, setUrl] = useState('');
  const [game, setGame] = useState(emptyGame);
  const stageQuestionId = question?.id;
  const audio = useGameAudio(deadline, phase === 'question' && !acked);
  const sounds = useRef(audio);
  const stageQuestionPane = useRef<HTMLElement | null>(null);
  useEffect(() => { sounds.current = audio; }, [audio]);
  useEffect(() => {
    if (host || stageQuestionId == null) return;
    const pane = stageQuestionPane.current;
    if (pane) pane.scrollTop = 0;
    pane?.querySelector<HTMLElement>('[data-live-question-focus]')?.focus({ preventScroll: true });
  }, [host, index, stageQuestionId]);
  const socket = useRef<ReturnType<typeof connectQuizLive> | null>(null);
  useEffect(() => {
    queueMicrotask(() => setUrl(new URL(`/quiz/join?code=${identity.code}`, window.location.origin).href));
    const receive = (m: LiveMessage) => {
      switch (m.type) {
        case 'hello':
          setTitle(m.data.title);
          setTotal(m.data.total);
          setPhase(m.data.status);
          setAcked(!!m.data.you?.answered);
          if (m.data.you?.game) setGame(m.data.you.game);
          setPending(false);
          break;
        case 'lobby':
          setPlayers(m.data.players);
          break;
        case 'power_state':
          setGame(m.data); setPending(false);
          break;
        case 'time_added':
          setDeadline(Date.now() + m.data.deadline - m.data.serverTime);
          break;
        case 'question':
          setGame(g => ({ ...g, hidden: [], double: false }));
          setQuestion(m.data.question);
          setIndex(m.data.index);
          setTotal(m.data.total);
          setDeadline(Date.now() + m.data.deadline - m.data.serverTime);
          setPhase('question');
          setReveal(null);
          setAnswer(null);
          setPending(false);
          setProgress(0);
          setErrorCode('');
          break;
        case 'progress':
          setProgress(m.data.answered);
          break;
        case 'answer_ack':
          setAcked(true);
          setPending(false);
          break;
        case 'answer_rejected':
          setErrorCode(m.data.reason);
          setPending(false);
          if (m.data.reason === 'duplicate') setAcked(true);
          break;
        case 'reveal':
          if (m.data.you?.game) setGame(m.data.you.game);
          if (m.data.you) sounds.current.play(m.data.you.isCorrect ? ((m.data.you.streak || 0) >= 3 ? 'streak' : 'correct') : 'wrong');
          setReveal(m.data);
          setPhase('reveal');
          setLeaders(m.data.leaderboard);
          setPending(false);
          setAcked(false);
          break;
        case 'ended':
          sounds.current.stop('lobby-loop'); sounds.current.play('streak');
          setPhase('ended');
          setLeaders(m.data.leaderboard);
          setPending(false);
          break;
        case 'kicked':
          setPhase('ended');
          break;
        case 'error':
          setErrorCode(m.data.code);
          setPending(false);
          break;
      }
    };
    socket.current = connectQuizLive(
      async () => {
        if (host) {
          const ticket = await quizApi.hostToken(identity.code, initialLang);
          return { token: ticket.hostToken, wsUrl: ticket.wsUrl };
        }
        return quizApi.join(identity.code, identity.nickname!, initialLang, identity.rejoinKey);
      },
      receive,
      setConnection,
    );
    return () => {
      socket.current?.close();
      socket.current = null;
    };
  }, [identity, host, initialLang]);
  const ended = phase === 'ended' || phase === 'finished' || connection === 'ended';
  const send = (type: 'start' | 'next' | 'end') => {
    if (!socket.current?.send({ type })) setErrorCode('offline');
  };
  const messages: Record<string, [string, string]> = {
    power_unavailable: ['Бұл күшейткіш қазір қолжетімсіз.', 'Это усиление сейчас недоступно.'],
    late: ['Уақыт бітті.', 'Время истекло.'],
    bad_answer: ['Жауапты толықтырыңыз.', 'Заполните ответ полностью.'],
    duplicate: ['Жауап қабылданған.', 'Ответ уже принят.'],
    no_players: ['Қатысушыларды күтіңіз.', 'Дождитесь участников.'],
    offline: ['Қайта қосылуды күтіңіз.', 'Дождитесь переподключения.'],
    not_active: ['Келесі сұрақты күтіңіз.', 'Дождитесь следующего вопроса.'],
  };
  // Keep an active player's whole turn in a dedicated viewport. The question area
  // can scroll independently when a prompt, passage, media item, or answer is long.
  if (!host && (phase === 'question' || phase === 'reveal') && !ended) {
    return (
      <QuizStage active>
        <div className="quiz-stack quiz-player quiz-live-stage quiz-stage-layout">
          <header className="quiz-live-stage__top quiz-stage-bar">
            <button className="quiz-stage-exit quiz-live-stage__exit" type="button" onClick={() => router.push(`/quiz/join?code=${encodeURIComponent(identity.code)}&stageExit=1`)}>
              {tt('Артқа', 'Назад')}
            </button>
            <div className="quiz-live-stage__identity">
              <h1 data-stage-focus tabIndex={-1}>{title || tt('Тікелей ойын', 'Игра в прямом эфире')}</h1>
              <p className="muted">{identity.nickname}</p>
            </div>
            <p className="quiz-live-stage__connection" role="status">
              {connection === 'connected'
                ? tt('Байланыс орнатылды', 'Соединение установлено')
                : connection === 'reconnecting'
                  ? tt('Қайта қосылуда… Жауабыңыз серверде сақталады.', 'Переподключение… Ваш ответ сохранён на сервере.')
                  : tt('Қосылуда…', 'Подключение…')}
            </p>
            <div className="quiz-live-stage__stats quiz-game-stats">
              <p><strong>{game.score}</strong><span>{tt('Ойын ұпайы', 'Игровые баллы')}</span></p>
              <p><strong>{game.streak}</strong><span>{tt('Дұрыс жауап сериясы', 'Серия верных ответов')}</span></p>
            </div>
            <div className="quiz-live-stage__header-audio"><GameAudioControls audio={audio} compact /></div>
          </header>

          {question ? (
            <section ref={stageQuestionPane} className="quiz-live-stage__content quiz-stage-scroll" aria-label={tt('Сұрақ', 'Вопрос')}>
              <div className="quiz-stage-card">
                <div className="quiz-live-stage__question-meta">
                  <p>{tt('Сұрақ', 'Вопрос')} {index + 1} / {total}</p>
                  {phase === 'question' && <Timer key={`${index}-${deadline}`} deadline={deadline} />}
                </div>
                <h2 tabIndex={-1} data-live-question-focus>{question.prompt}</h2>
                {!['hotspot', 'labeling'].includes(question.type) && <QuestionMedia q={question} />}
                {question.passage && question.type !== 'comprehension' && <p className="quiz-passage">{question.passage}</p>}
                {phase === 'question' && (
                  <AnswerControl
                    key={question.id}
                    q={question}
                    value={answer}
                    change={setAnswer}
                    hiddenOptions={game.hidden}
                    disabled={acked || pending || connection !== 'connected'}
                  />
                )}
              </div>
              {phase !== 'question' && reveal && (
                <div className="card quiz-stack quiz-live-stage__feedback" aria-live="polite">
                  <p><b>{tt('Дұрыс жауап:', 'Верный ответ:')}</b> {answerText(reveal.correct, question, tt)}</p>
                  {reveal.explanation && <p>{reveal.explanation}</p>}
                  {reveal.you && <p>{tt(`Осы жауапқа: +${reveal.you.points} ұпай`, `За этот ответ: +${reveal.you.points} баллов`)}</p>}
                  {reveal.you && <p>{tt(`Ұпай: ${reveal.you.score} · орын: ${reveal.you.rank}`, `Баллы: ${reveal.you.score} · место: ${reveal.you.rank}`)}</p>}
                </div>
              )}
            </section>
          ) : (
            <section className="quiz-live-stage__content quiz-live-stage__waiting quiz-stage-scroll" aria-live="polite">
              <h2>{tt('Сұрақ аяқталды. Келесі сұрақты күтіңіз.', 'Вопрос завершён. Ожидайте следующий вопрос.')}</h2>
              {leaders.length > 0 && (
                <ol className="quiz-ranking">
                  {leaders.slice(0, 5).map((p) => <li key={p.id}><b>{p.rank}. {p.nickname}</b><span>{p.score} {tt('ұпай', 'баллов')}</span></li>)}
                </ol>
              )}
            </section>
          )}

          <footer className="quiz-live-stage__footer quiz-stage-footer">
            <GameAudioControls audio={audio} compact />
            {question && phase === 'question' && (
              <>
                <GamePowers state={game} busy={acked || pending || connection !== 'connected'} mcq={question.type === 'mcq' && (question.options?.length || 0) >= 3} live compact activate={power => {
                  audio.start();
                  if (socket.current?.send({ type: 'power', index, power })) setPending(true); else setErrorCode('offline');
                }} />
                {acked ? (
                  <p className="quiz-live-stage__ack" role="status">{tt('Жауап қабылданды. Нәтижені күтіңіз.', 'Ответ принят. Дождитесь результата.')}</p>
                ) : (
                  <button
                    className="btn quiz-live-stage__submit"
                    disabled={answer === null || pending || connection !== 'connected'}
                    onClick={() => {
                      audio.start();
                      if (socket.current?.send({ type: 'answer', index, answer })) setPending(true);
                      else setErrorCode('offline');
                    }}
                  >
                    {pending ? tt('Жіберілуде…', 'Отправка…') : tt('Жауап беру', 'Ответить')}
                  </button>
                )}
              </>
            )}
            {question && phase === 'reveal' && (
              <p className="quiz-live-stage__ack" role="status">{reveal?.last ? tt('Ойын аяқталуда…', 'Игра завершается…') : tt('Келесі сұрақты күтіңіз.', 'Ожидайте следующий вопрос.')}</p>
            )}
            <ErrorText error={errorCode ? tt(...(messages[errorCode] || ['Әрекет орындалмады. Қайталап көріңіз.', 'Действие не выполнено. Попробуйте снова.'])) : ''} />
          </footer>
        </div>
      </QuizStage>
    );
  }
  return (
    <div className={`quiz-stack ${host ? 'quiz-projector' : 'quiz-player'}`}>
      <header className="quiz-stack">
        <h1>{title || tt('Тікелей ойын', 'Игра в прямом эфире')}</h1>
        <p className="muted">{host ? tt('Жүргізуші', 'Ведущий') : identity.nickname}</p>
        <p role="status">
          {ended
            ? tt('Ойын аяқталды', 'Игра завершена')
            : connection === 'connected'
              ? tt('Байланыс орнатылды', 'Соединение установлено')
              : connection === 'reconnecting'
                ? tt(
                    'Қайта қосылуда… Жауабыңыз серверде сақталады.',
                    'Переподключение… Ваш ответ сохранён на сервере.',
                  )
                : tt('Қосылуда…', 'Подключение…')}
        </p>
      </header>
      <GameAudioControls audio={audio} />
      {!host && phase !== 'lobby' && <div className="quiz-game-stats"><p><strong>{game.score}</strong><span>{tt('Ойын ұпайы', 'Игровые баллы')}</span></p><p><strong>{game.streak}</strong><span>{tt('Дұрыс жауап сериясы', 'Серия верных ответов')}</span></p></div>}
      {!ended && phase === 'lobby' && (
        <>
          {host ? (
            <div className="card quiz-lobby">
              <div>
                <p>{tt('Ойын коды', 'Код игры')}</p>
                <strong className="quiz-live-code">{identity.code}</strong>
                <p>
                  <a href={url}>{url}</a>
                </p>
              </div>
              {url && <Qr text={url} big />}
            </div>
          ) : (
            <p>{tt('Жүргізуші ойынды бастағанша күтіңіз.', 'Дождитесь, пока ведущий начнёт игру.')}</p>
          )}
          <h2>
            {tt('Қатысушылар', 'Участники')} · {players.length}
          </h2>
          <ul className="quiz-players">
            {players.map((p) => (
              <li key={p.id}>
                {p.nickname}
                {!p.online && <span> · {tt('байланыс жоқ', 'нет связи')}</span>}
              </li>
            ))}
          </ul>
          {host && (
            <button
              className="btn"
              disabled={!players.length || connection !== 'connected'}
              onClick={() => send('start')}
            >
              {tt('Бастау', 'Начать')}
            </button>
          )}
        </>
      )}
      {!ended && question && (phase === 'question' || phase === 'reveal') && host && (
        // the projector: the question and its options (with how the room answered after the reveal) on the left;
        // answered count, the correct answer, the next step and the leaders on the right
        <div className="qh-grid">
          <div className="qh-main">
            <p className="qh-count">
              {tt('Сұрақ', 'Вопрос')} {index + 1} / {total}
              {phase === 'question' && <Timer key={`${index}-${deadline}`} deadline={deadline} />}
            </p>
            <h2>{question.prompt}</h2>
            {!['hotspot', 'labeling'].includes(question.type) && <QuestionMedia q={question} />}
            {question.passage && <p>{question.passage}</p>}
            {question.options && (
              <ol className="quiz-host-options">
                {question.options.map((o, i) => {
                  const n = reveal?.distribution?.[String(i)] ?? 0;
                  const all = reveal?.answered ?? 0;
                  return (
                    <li key={i} className={reveal && JSON.stringify(reveal.correct) === String(i) ? 'is-right' : undefined}>
                      <span className="qh-opt">{o}</span>
                      {reveal?.distribution ? (
                        <span className="qh-bar" aria-label={tt(`${n} жауап`, `ответов: ${n}`)}>
                          <i style={{ width: `${all ? Math.round((n / all) * 100) : 0}%` }} /><b className="num">{n}</b>
                        </span>
                      ) : null}
                    </li>
                  );
                })}
              </ol>
            )}
          </div>
          <aside className="qh-side card" aria-label={tt('Ойын барысы', 'Ход игры')}>
            <p className="qh-big num">{reveal?.answered ?? progress} / {players.length}</p>
            <p className="small muted">{tt('Жауап берді', 'Ответили')}{reveal?.correctCount != null ? ` · ${tt('дұрыс', 'верно')}: ${reveal.correctCount}` : ''}</p>
            {reveal && (
              <div className="quiz-stack">
                <p><b>{tt('Дұрыс жауап:', 'Верный ответ:')}</b> {answerText(reveal.correct, question, tt)}</p>
                {reveal.explanation ? <p className="small">{reveal.explanation}</p> : null}
              </div>
            )}
            <button className="btn" disabled={connection !== 'connected'} onClick={() => send('next')}>
              {phase === 'question'
                ? tt('Жауаптарды көрсету', 'Показать ответы')
                : reveal?.last
                  ? tt('Қорытынды', 'Итоги')
                  : tt('Келесі сұрақ', 'Следующий вопрос')}
            </button>
            {phase === 'reveal' && leaders.length ? (
              <ol className="quiz-ranking qh-leaders">
                {leaders.slice(0, 5).map((p) => (
                  <li key={p.id}><b>{p.rank}. {p.nickname}</b><span className="num">{p.score}</span></li>
                ))}
              </ol>
            ) : null}
          </aside>
        </div>
      )}
      {!ended && question && (phase === 'question' || phase === 'reveal') && !host && (
        <>
          <p>
            {tt('Сұрақ', 'Вопрос')} {index + 1} / {total}
          </p>
          <h2>{question.prompt}</h2>
          {phase === 'question' && <Timer key={`${index}-${deadline}`} deadline={deadline} />}
          {!['hotspot', 'labeling'].includes(question.type) && <QuestionMedia q={question} />}
          {host ? (
            <>
              {question.passage && <p>{question.passage}</p>}
              {question.options && (
                <ol className="quiz-host-options">
                  {question.options.map((o, i) => (
                    <li key={i}>{o}</li>
                  ))}
                </ol>
              )}
              <p>
                {tt('Жауап берді', 'Ответили')}: {progress} / {players.length}
              </p>
            </>
          ) : (
            phase === 'question' && (
              <>
                <AnswerControl
                  key={question.id}
                  q={question}
                  value={answer}
                  change={setAnswer}
                  hiddenOptions={game.hidden}
                  disabled={acked || pending || connection !== 'connected'}
                />
                <GamePowers state={game} busy={acked || pending || connection !== 'connected'} mcq={question.type === 'mcq' && (question.options?.length || 0) >= 3} live activate={power => {
                  audio.start();
                  if (socket.current?.send({ type: 'power', index, power })) setPending(true); else setErrorCode('offline');
                }} />
                {acked ? (
                  <p role="status">
                    {tt('Жауап қабылданды. Нәтижені күтіңіз.', 'Ответ принят. Дождитесь результата.')}
                  </p>
                ) : (
                  <button
                    className="btn"
                    disabled={answer === null || pending || connection !== 'connected'}
                    onClick={() => {
                      audio.start();
                      if (socket.current?.send({ type: 'answer', index, answer })) setPending(true);
                      else setErrorCode('offline');
                    }}
                  >
                    {pending ? tt('Жіберілуде…', 'Отправка…') : tt('Жауап беру', 'Ответить')}
                  </button>
                )}
              </>
            )
          )}
          {reveal && (
            <div className="card quiz-stack">
              <p>
                <b>{tt('Дұрыс жауап:', 'Верный ответ:')}</b> {answerText(reveal.correct, question, tt)}
              </p>
              <p>{reveal.explanation}</p>
              {reveal.you && <p>{tt(`Осы жауапқа: +${reveal.you.points} ұпай`, `За этот ответ: +${reveal.you.points} баллов`)}</p>}
              {reveal.you && (
                <p>
                  {tt(
                    `Ұпай: ${reveal.you.score} · орын: ${reveal.you.rank}`,
                    `Баллы: ${reveal.you.score} · место: ${reveal.you.rank}`,
                  )}
                </p>
              )}
            </div>
          )}
          {host && (
            <button className="btn" disabled={connection !== 'connected'} onClick={() => send('next')}>
              {phase === 'question'
                ? tt('Жауаптарды көрсету', 'Показать ответы')
                : reveal?.last
                  ? tt('Қорытынды', 'Итоги')
                  : tt('Келесі сұрақ', 'Следующий вопрос')}
            </button>
          )}
        </>
      )}
      {!ended && phase === 'reveal' && !question && (
        <>
          <p>{tt('Сұрақ аяқталды. Келесі сұрақты күтіңіз.', 'Вопрос завершён. Ожидайте следующий вопрос.')}</p>
          {host && (
            <button className="btn" disabled={connection !== 'connected'} onClick={() => send('next')}>
              {tt('Жалғастыру', 'Продолжить')}
            </button>
          )}
        </>
      )}
      {(ended || (phase === 'reveal' && !(host && question))) && (
        <section className="quiz-stack">
          <h2>{ended ? tt('Қорытынды орындар', 'Итоговый пьедестал') : tt('Көшбасшылар', 'Лидеры')}</h2>
          <ol className={ended ? 'quiz-podium' : 'quiz-ranking'}>
            {leaders.map((p) => (
              <li key={p.id}>
                <b>
                  {p.rank}. {p.nickname}
                </b>
                <span>
                  {p.score} {tt('ұпай', 'баллов')}
                </span>
              </li>
            ))}
          </ol>
        </section>
      )}
      <ErrorText
        error={
          errorCode
            ? tt(
                ...(messages[errorCode] || [
                  'Әрекет орындалмады. Қайталап көріңіз.',
                  'Действие не выполнено. Попробуйте снова.',
                ]),
              )
            : ''
        }
      />
      {host && !ended && (
        <button className="btn ghost" disabled={connection !== 'connected'} onClick={() => send('end')}>
          {tt('Ойынды аяқтау', 'Завершить игру')}
        </button>
      )}
      {ended && (
        <>
          {restart && (
            <button className="btn" onClick={restart}>{tt('Жаңа ойын', 'Новая игра')}</button>
          )}
          <Link className="btn" href="/quiz">
            {tt('Квиздерге оралу', 'К квизам')}
          </Link>
        </>
      )}
    </div>
  );
}
