'use client';
/* Quiz homework (FEATURE_QUIZHW, lib/quizhw.ts): the owner's «assign» form, the student's homework page (solo play
   before the deadline, right / wrong per question — never the answer key) and the owner's report. */
import { useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { useApp } from '@/components/app';
import { Empty } from '@/components/ui';
import { useDeviceSession, type DeviceSession } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { useMyGroups } from '@/lib/groupstore';
import { homeworkChanged } from '@/lib/homeworkstore';
import { locale } from '@/lib/i18n';
import { usePwaReloadDeferral } from '@/lib/pwa';
import { hwApi, type Answer, type AnswerInput, type PlayQuestion, type QuizMeta } from '@/lib/quiz-api';
import { attemptsLeft, BUCKETS, dueInput, type Homework, type HomeworkMine, type HomeworkReport, type HomeworkResult } from '@/lib/quizhw';
import { addDays, almatyYmd } from '@/lib/calendar';
import { AnswerControl, QuestionMedia, Timer } from './answer';
import { AccountGate, ErrorText, Field, Loading, Modal, Select, useTask } from './common';

function useDue() {
  const { lang } = useApp();
  return (h: Pick<Homework, 'dueAt'>) =>
    new Date(h.dueAt).toLocaleString(locale(lang), { timeZone: 'Asia/Almaty', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' });
}

/** the owner's form: a group they are starosta of, or a link; the deadline (Almaty), attempts, subject, note */
export function AssignHomework({ quiz, close }: { quiz: QuizMeta; close: () => void }) {
  const { tt, lang } = useApp();
  const groups = useMyGroups();
  const mine = (groups?.groups ?? []).filter(g => g.role === 'starosta');
  const [group, setGroup] = useState(mine[0] ? String(mine[0].id) : ''),
    [date, setDate] = useState(() => addDays(almatyYmd(Date.now()), 7)),
    [time, setTime] = useState('23:59'),
    [attempts, setAttempts] = useState('1'),
    [subject, setSubject] = useState(quiz.subject),
    [note, setNote] = useState(''),
    [made, setMade] = useState<{ homework: Homework; url: string } | null>(null),
    [copied, setCopied] = useState(false);
  const task = useTask();
  if (made)
    return (
      <Modal title={tt('Тапсырма берілді', 'Задание выдано')} close={close}>
        <p>
          {made.homework.groupName
            ? tt(`«${made.homework.groupName}» тобының мүшелеріне хабарлама жіберілді.`, `Участникам группы «${made.homework.groupName}» отправлено уведомление.`)
            : tt('Сілтемені студенттерге жіберіңіз: ашқан студенттің тапсырмалар тізіміне түседі.', 'Отправьте ссылку студентам: у открывших она появится в списке заданий.')}
        </p>
        <label className="field">
          {tt('Сілтеме', 'Ссылка')}
          <input className="input" readOnly value={made.url} onFocus={(e) => e.target.select()} />
        </label>
        <button
          type="button"
          className="btn"
          onClick={() =>
            void task.run(async () => {
              try {
                await navigator.clipboard.writeText(made.url);
                setCopied(true);
              } catch {
                throw new Error(tt('Сілтемені белгілеп, қолмен көшіріңіз.', 'Выделите ссылку и скопируйте вручную.'));
              }
            })
          }
        >
          {copied ? tt('Көшірілді', 'Скопировано') : tt('Сілтемені көшіру', 'Копировать ссылку')}
        </button>
        <Link className="btn ghost" href={`/quiz/homework/${made.homework.id}`}>
          {tt('Есепті ашу', 'Открыть отчёт')}
        </Link>
        <ErrorText error={task.error} />
      </Modal>
    );
  return (
    <Modal title={tt('Үй тапсырмасы ретінде беру', 'Выдать как домашнее задание')} close={close}>
      <form
        className="quiz-stack"
        onSubmit={(e) => {
          e.preventDefault();
          void task.run(async () => {
            const dueAt = dueInput(date, time);
            if (!dueAt) throw new Error(tt('Мерзімнің күні мен уақытын толтырыңыз.', 'Укажите дату и время срока.'));
            const r = await hwApi.create(
              quiz.id,
              { groupId: group ? Number(group) : null, dueAt, maxAttempts: Number(attempts) || 1, subject: subject.trim(), note: note.trim() },
              lang,
            );
            setMade(r);
          });
        }}
      >
        <Select label={tt('Кімге', 'Кому')} value={group} onChange={setGroup}>
          {mine.map((g) => (
            <option key={g.id} value={g.id}>
              {tt(`${g.name} тобы`, `Группа ${g.name}`)}
            </option>
          ))}
          <option value="">{tt('Тек сілтеме арқылы', 'Только по ссылке')}</option>
        </Select>
        {!mine.length && (
          <p className="note">
            {tt('Топқа тек оның старостасы бере алады. Оқытушы сілтемені жібереді.', 'Группе может выдать только её староста. Преподаватель отправляет ссылку.')}
          </p>
        )}
        <Field label={tt('Мерзімі: күні', 'Срок: дата')} type="date" value={date} onChange={setDate} required />
        <Field label={tt('Мерзімі: уақыты (Алматы)', 'Срок: время (Алматы)')} type="time" value={time} onChange={setTime} required />
        <Field label={tt('Әрекет саны', 'Число попыток')} type="number" min={1} max={10} value={attempts} onChange={setAttempts} required />
        <Field label={tt('Пән', 'Предмет')} value={subject} onChange={setSubject} maxLength={80} />
        <Field label={tt('Түсініктеме', 'Комментарий')} value={note} onChange={setNote} maxLength={500} multiline />
        <button type="submit" className="btn" disabled={task.busy}>
          {tt('Тапсырма беру', 'Выдать задание')}
        </button>
        <ErrorText error={task.error} />
      </form>
    </Modal>
  );
}

/** /quiz/hw/[code]: the homework for a student (or the owner's view with the report link) */
export function HomeworkScreen({ code }: { code: string }) {
  return (
    <AccountGate>
      <HomeworkInner code={code} />
    </AccountGate>
  );
}

function HomeworkInner({ code }: { code: string }) {
  const { tt, lang } = useApp();
  const due = useDue();
  const [hw, setHw] = useState<Homework | null>(null),
    [questions, setQuestions] = useState<PlayQuestion[]>([]),
    [loadError, setLoadError] = useState(''),
    [playing, setPlaying] = useState(false),
    [result, setResult] = useState<HomeworkResult | null>(null),
    [reload, setReload] = useState(0);
  usePwaReloadDeferral(playing || result !== null);
  useEffect(() => {
    let active = true;
    hwApi.open(code, lang).then(
      async (r) => {
        if (!active) return;
        setHw(r.homework);
        setQuestions(r.questions);
        // a link homework lands in the student's own list on the first visit
        if (!r.homework.isOwner && r.homework.groupId == null) {
          try { await hwApi.join(code, lang); homeworkChanged(); } catch { /* the page still works */ }
        }
      },
      (e) => { if (active) setLoadError(e.message); },
    );
    return () => { active = false; };
  }, [code, lang, reload]);
  if (loadError) return <ErrorText error={loadError} />;
  if (!hw) return <Loading />;
  if (playing)
    return (
      <HomeworkPlay
        hw={hw}
        questions={questions}
        done={(r) => {
          setResult(r);
          setPlaying(false);
          homeworkChanged();
          setReload((n) => n + 1);
        }}
      />
    );
  const left = attemptsLeft(hw);
  return (
    <>
      <header className="quiz-stack">
        <p className="eyebrow">{[tt('Тест-тапсырма', 'Тест-задание'), hw.subject, hw.groupName].filter(Boolean).join(' · ')}</p>
        <h1>{hw.title}</h1>
        {hw.note && <p>{hw.note}</p>}
        <p>
          {hw.closed ? tt('Мерзімі өтті: ', 'Срок истёк: ') : tt('Мерзімі: ', 'Срок: ')}
          <b>{due(hw)}</b>
        </p>
        {!hw.isOwner && (
          <p>
            {tt(`Әрекет: ${hw.attemptsUsed} / ${hw.maxAttempts}`, `Попытки: ${hw.attemptsUsed} / ${hw.maxAttempts}`)}
            {hw.bestPercentage != null && <> · {tt(`Ең жақсы нәтиже: ${hw.bestPercentage}%`, `Лучший результат: ${hw.bestPercentage}%`)}</>}
          </p>
        )}
      </header>
      {result && <HomeworkResultView r={result} />}
      <div className="quiz-actions">
        {hw.isOwner ? (
          <Link className="btn" href={`/quiz/homework/${hw.id}`}>
            {tt('Есепті ашу', 'Открыть отчёт')}
          </Link>
        ) : left > 0 && questions.length > 0 ? (
          <button type="button" className="btn" onClick={() => { setResult(null); setPlaying(true); }}>
            {hw.attemptsUsed ? tt('Қайта тапсыру', 'Пройти ещё раз') : tt('Бастау', 'Начать')}
          </button>
        ) : (
          <p className="note" role="status">
            {hw.closed ? tt('Тапсырма жабылды.', 'Задание закрыто.') : tt('Барлық әрекет жұмсалды.', 'Все попытки использованы.')}
          </p>
        )}
        <Link className="btn ghost" href="/quiz?tab=homework">
          {tt('Барлық тапсырмалар', 'Все задания')}
        </Link>
      </div>
      {!hw.isOwner && (
        <p className="note">
          {tt('Жауап кілттері көрсетілмейді: тек қай сұраққа дұрыс жауап бергеніңіз.', 'Ключи ответов не показываются: только на какие вопросы вы ответили верно.')}
        </p>
      )}
    </>
  );
}

function HomeworkPlay({ hw, questions, done }: { hw: Homework; questions: PlayQuestion[]; done: (r: HomeworkResult) => void }) {
  const { tt, lang } = useApp();
  const [index, setIndex] = useState(0),
    [answers, setAnswers] = useState<AnswerInput[]>([]),
    [answer, setAnswer] = useState<Answer>(null),
    [deadline, setDeadline] = useState(() => Date.now() + (questions[0]?.timeLimit || hw.timePerQuestion) * 1000),
    [expired, setExpired] = useState(false);
  const start = useRef(0),
    heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { start.current = Date.now(); }, []);
  const task = useTask();
  const expire = useCallback(() => setExpired(true), []);
  const q = questions[index];
  if (!q) return <p>{tt('Сұрақтар жоқ.', 'Нет вопросов.')}</p>;
  const next = () =>
    void task.run(async () => {
      const all = [...answers, { questionId: q.id, answer, timeSpent: Math.round((Date.now() - start.current) / 1000) }];
      if (index + 1 === questions.length) {
        done(await hwApi.submit(hw.code, all, lang));
        return;
      }
      setAnswers(all);
      setIndex(index + 1);
      setAnswer(null);
      setExpired(false);
      start.current = Date.now();
      setDeadline(Date.now() + (questions[index + 1].timeLimit || hw.timePerQuestion) * 1000);
      heading.current?.focus();
    });
  return (
    <>
      <p className="eyebrow">{hw.title}</p>
      <div className="quiz-inline">
        <p>
          {tt('Сұрақ', 'Вопрос')} {index + 1} / {questions.length}
        </p>
        <Timer key={q.id} deadline={deadline} expire={expire} />
      </div>
      <progress className="quiz-progress" value={index + 1} max={questions.length} aria-label={tt('Орындалуы', 'Прогресс')} />
      <h1 ref={heading} tabIndex={-1}>
        {q.prompt}
      </h1>
      {!['hotspot', 'labeling'].includes(q.type) && <QuestionMedia q={q} />}
      <AnswerControl key={q.id} q={q} value={answer} change={setAnswer} disabled={task.busy} shuffle={hw.shuffle} />
      {expired && <p role="status">{tt('Уақыт бітті. Жауап беріп, жалғастырыңыз.', 'Время вышло. Ответьте и продолжайте.')}</p>}
      <button type="button" className="btn" disabled={task.busy} onClick={next}>
        {index + 1 === questions.length ? tt('Тапсыру', 'Сдать') : tt('Келесі', 'Далее')}
      </button>
      <ErrorText error={task.error} />
    </>
  );
}

function HomeworkResultView({ r }: { r: HomeworkResult }) {
  const { tt } = useApp();
  return (
    <section className="card quiz-stack" aria-live="polite">
      <h2>{tt('Нәтиже', 'Результат')}</h2>
      <p className="quiz-score">{r.percentage}%</p>
      <p>{tt(`Дұрыс: ${r.correctCount} / ${r.maxScore}`, `Верно: ${r.correctCount} / ${r.maxScore}`)}</p>
      <ol className="quiz-hw-marks">
        {r.answers.filter((a) => a.graded).map((a) => (
          <li key={a.position}>
            {tt(`${a.position}-сұрақ`, `Вопрос ${a.position}`)}: <b>{a.isCorrect ? tt('дұрыс', 'верно') : tt('қате', 'неверно')}</b>
          </li>
        ))}
      </ol>
      <p className="note">
        {r.attemptsLeft > 0
          ? tt(`Тағы ${r.attemptsLeft} әрекет бар.`, `Осталось попыток: ${r.attemptsLeft}.`)
          : tt('Әрекет қалмады.', 'Попыток не осталось.')}
      </p>
    </section>
  );
}

/** /quiz/homework/[id]: the owner's report — who completed, the distribution, the hardest questions */
export function HomeworkReportScreen({ id }: { id: string }) {
  return (
    <AccountGate>
      <ReportInner id={id} />
    </AccountGate>
  );
}

function ReportInner({ id }: { id: string }) {
  const { tt, lang } = useApp();
  const due = useDue();
  const [rep, setRep] = useState<HomeworkReport | null>(null),
    [error, setError] = useState(''),
    [gone, setGone] = useState(false);
  const task = useTask();
  useEffect(() => {
    let active = true;
    hwApi.report(id, lang).then((r) => { if (active) setRep(r); }, (e) => { if (active) setError(e.message); });
    return () => { active = false; };
  }, [id, lang]);
  if (gone) return <Empty icon="check">{tt('Тапсырма алынып тасталды.', 'Задание отозвано.')}</Empty>;
  if (error) return <ErrorText error={error} />;
  if (!rep) return <Loading />;
  const h = rep.homework;
  const url = typeof window !== 'undefined' ? `${window.location.origin}/quiz/hw/${h.code}` : `/quiz/hw/${h.code}`;
  const top = Math.max(1, ...rep.distribution);
  return (
    <>
      <header className="quiz-stack">
        <p className="eyebrow">{[tt('Тапсырма есебі', 'Отчёт по заданию'), h.subject, h.groupName].filter(Boolean).join(' · ')}</p>
        <h1>{h.title}</h1>
        <p>
          {h.closed ? tt('Мерзімі өтті: ', 'Срок истёк: ') : tt('Мерзімі: ', 'Срок: ')}
          <b>{due(h)}</b>
        </p>
        <p>
          {tt(`Орындағандар: ${rep.completed} / ${rep.assigned}`, `Выполнили: ${rep.completed} / ${rep.assigned}`)}
          {rep.average != null && <> · {tt(`Орташа: ${rep.average}%`, `Средний: ${rep.average}%`)}</>}
        </p>
        <label className="field">
          {tt('Студенттерге сілтеме', 'Ссылка для студентов')}
          <input className="input" readOnly value={url} onFocus={(e) => e.target.select()} />
        </label>
      </header>
      <section className="quiz-stack" aria-labelledby="hw-dist">
        <h2 id="hw-dist">{tt('Нәтижелердің таралуы', 'Распределение результатов')}</h2>
        {rep.completed ? (
          <ul className="quiz-hw-dist">
            {rep.distribution.map((n, i) => (
              <li key={i}>
                <span>{BUCKETS[i]}</span>
                <progress value={n} max={top} aria-label={BUCKETS[i]} />
                <b>{n}</b>
              </li>
            ))}
          </ul>
        ) : (
          <p className="note">{tt('Әзірге ешкім тапсырған жоқ.', 'Пока никто не сдал.')}</p>
        )}
      </section>
      {rep.hardest.length > 0 && (
        <section className="quiz-stack" aria-labelledby="hw-hard">
          <h2 id="hw-hard">{tt('Ең қиын сұрақтар', 'Самые трудные вопросы')}</h2>
          <ol className="quiz-hw-hard">
            {rep.hardest.map((q) => (
              <li key={q.questionId}>
                <span>{q.prompt}</span>{' '}
                <b>{tt(`${q.rate}% дұрыс (${q.correct} / ${q.answered})`, `${q.rate}% верно (${q.correct} / ${q.answered})`)}</b>
              </li>
            ))}
          </ol>
        </section>
      )}
      <section className="quiz-stack" aria-labelledby="hw-who">
        <h2 id="hw-who">{tt('Кім орындады', 'Кто выполнил')}</h2>
        {rep.students.length ? (
          <ul className="quiz-hw-students">
            {rep.students.map((s, i) => (
              <li key={i}>
                <span>{s.name}</span>
                <b>{s.best == null ? tt('орындамады', 'не выполнил(а)') : tt(`${s.best}% · ${s.attempts} әрекет`, `${s.best}% · попыток: ${s.attempts}`)}</b>
              </li>
            ))}
          </ul>
        ) : (
          <p className="note">{tt('Сілтемені әлі ешкім ашқан жоқ.', 'Ссылку ещё никто не открыл.')}</p>
        )}
      </section>
      <div className="quiz-actions">
        <button
          type="button"
          className="btn ghost"
          disabled={task.busy}
          onClick={() =>
            void task.run(async () => {
              if (!window.confirm(tt('Тапсырманы және оның нәтижелерін өшіру керек пе?', 'Удалить задание и его результаты?'))) return;
              await hwApi.remove(h.id, lang);
              setGone(true);
            })
          }
        >
          {tt('Тапсырманы алып тастау', 'Отозвать задание')}
        </button>
      </div>
      <ErrorText error={task.error} />
    </>
  );
}

/** the «Тапсырмалар» tab of /quiz: homework given to me and homework I gave */
export function HomeworkList() {
  const session = useDeviceSession();
  return <StudentHomeworkList key={session.generation} session={session} />;
}

function StudentHomeworkList({ session }: { session: DeviceSession }) {
  const { tt, lang } = useApp();
  const due = useDue();
  const on = !!useConfig().features.quizhw;
  const [data, setData] = useState<HomeworkMine | null>(null),
    [error, setError] = useState('');
  useEffect(() => {
    let active = true;
    if (!on) return;
    hwApi.mine(lang, session).then((r) => { if (active) setData(r); }, (e) => { if (active) setError(e.message); });
    return () => { active = false; };
  }, [session, on, lang]);
  if (!on) return <Empty icon="cards">{tt('Тапсырмалар әзірге қолжетімсіз.', 'Задания пока недоступны.')}</Empty>;
  if (error) return <ErrorText error={error} />;
  if (!data) return <Loading />;
  return (
    <>
      <h2>{tt('Маған берілгендер', 'Выданные мне')}</h2>
      {data.assigned.length ? (
        data.assigned.map((h) => (
          <Link className="card quiz-stack" key={h.id} href={`/quiz/hw/${h.code}`}>
            <span className="eyebrow">{[h.subject, h.groupName].filter(Boolean).join(' · ') || tt('Тест-тапсырма', 'Тест-задание')}</span>
            <b>{h.title}</b>
            <span>
              {h.closed ? tt('мерзімі өтті', 'срок истёк') : tt('мерзімі ', 'срок ') + due(h)}
              {' · '}
              {h.bestPercentage != null ? `${h.bestPercentage}%` : tt('орындалмаған', 'не выполнено')}
            </span>
          </Link>
        ))
      ) : (
        <Empty icon="cards">{tt('Сізге тапсырма берілмеген.', 'Вам не выдано заданий.')}</Empty>
      )}
      <h2>{tt('Мен бергендер', 'Выданные мной')}</h2>
      {data.created.length ? (
        data.created.map((h) => (
          <Link className="card quiz-stack" key={h.id} href={`/quiz/homework/${h.id}`}>
            <span className="eyebrow">{h.groupName || tt('Сілтеме арқылы', 'По ссылке')}</span>
            <b>{h.title}</b>
            <span>
              {h.closed ? tt('мерзімі өтті', 'срок истёк') : tt('мерзімі ', 'срок ') + due(h)}
              {' · '}
              {tt(`орындағандар ${h.completed ?? 0} / ${h.assigned ?? 0}`, `выполнили ${h.completed ?? 0} / ${h.assigned ?? 0}`)}
            </span>
          </Link>
        ))
      ) : (
        <p className="note">{tt('Квиз бетінде «Үй тапсырмасы ретінде беру» батырмасы бар.', 'На странице квиза есть кнопка «Выдать как домашнее задание».')}</p>
      )}
    </>
  );
}
