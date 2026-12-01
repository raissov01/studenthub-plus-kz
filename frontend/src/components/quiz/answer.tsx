'use client';
import { useEffect, useId, useState } from 'react';
import { useApp } from '@/components/app';
import { quizApi, type Answer, type PlayQuestion, type ReviewedAnswer } from '@/lib/quiz-api';
import { useConfig } from '@/lib/config';
import { citeLabel } from '@/lib/study-files';
import { Field, Select, QuizMedia } from './common';
export function Timer({ deadline, expire }: { deadline: number; expire?: () => void }) {
  const { tt } = useApp();
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const tick = () => {
      const n = Date.now();
      setNow(n);
      if (n >= deadline) expire?.();
    };
    const t = setInterval(tick, 250);
    return () => clearInterval(t);
  }, [deadline, expire]);
  const left = Math.max(0, Math.ceil((deadline - now) / 1000));
  return (
    <p className="quiz-timer" role="timer" data-low={left <= 5 || undefined}>
      {tt('Қалған уақыт', 'Осталось времени')}: <b>{left}</b>{' '}
      {tt('с', 'с')}
    </p>
  );
}
export function QuestionMedia({ q }: { q: Pick<PlayQuestion, 'imageUrl' | 'audioUrl' | 'prompt'> }) {
  return (
    <>
      {q.imageUrl && (
        <div className="quiz-image">
          <QuizMedia src={q.imageUrl!} alt={q.prompt} />
        </div>
      )}
      {q.audioUrl && <QuizMedia src={q.audioUrl} alt={q.prompt} audio />}
    </>
  );
}
export function AnswerControl({
  q,
  value,
  change,
  disabled = false,
  shuffle = false,
  hiddenOptions = [],
}: {
  q: PlayQuestion;
  value: Answer;
  change: (v: Answer) => void;
  disabled?: boolean;
  shuffle?: boolean;
  hiddenOptions?: number[];
}) {
  const { tt } = useApp();
  const id = useId();
  // Shuffle only the visual order. The API grades the original option indexes.
  const [optionOrder] = useState(() => {
    const indexes = (q.options || []).map((_, i) => i);
    if (shuffle) {
      for (let i = indexes.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [indexes[i], indexes[j]] = [indexes[j], indexes[i]];
      }
    }
    return indexes;
  });
  const map = (value && typeof value === 'object' && !Array.isArray(value) ? value : {}) as Record<
    string,
    Answer
  >;
  const choose = tt('Таңдаңыз', 'Выберите');
  const mapping = (keys: string[], choices: string[]) =>
    keys.map((k) => (
      <Select
        key={k}
        label={k}
        value={typeof map[k] === 'string' ? (map[k] as string) : ''}
        onChange={(v) => change({ ...map, [k]: v })}
      >
        <option value="">{choose}</option>
        {choices.map((s) => (
          <option key={s}>{s}</option>
        ))}
      </Select>
    ));
  return (
    <fieldset className="quiz-answers" disabled={disabled}>
      <legend className="sr-only">{tt('Сіздің жауабыңыз', 'Ваш ответ')}</legend>
      {['mcq', 'mcq_multi', 'poll'].includes(q.type) &&
        optionOrder.filter(i => !hiddenOptions.includes(i)).map((i) => (
          <label className="quiz-choice" key={i}>
            <input
              type={q.type === 'mcq_multi' ? 'checkbox' : 'radio'}
              name={id}
              checked={
                q.type === 'mcq_multi' ? Array.isArray(value) && (value as number[]).includes(i) : value === i
              }
              onChange={() => {
                if (q.type === 'mcq_multi') {
                  const a = (Array.isArray(value) ? value : []) as number[];
                  change(a.includes(i) ? a.filter((x) => x !== i) : [...a, i]);
                } else change(i);
              }}
            />
            <span>{q.options![i]}</span>
          </label>
        ))}
      {q.type === 'dropdown' && (
        <Select
          label={tt('Жауап', 'Ответ')}
          value={typeof value === 'number' ? value : ''}
          onChange={(v) => change(v === '' ? null : Number(v))}
        >
          <option value="">{choose}</option>
          {optionOrder.map((i) => (
            <option value={i} key={i}>
              {q.options![i]}
            </option>
          ))}
        </Select>
      )}
      {q.type === 'true_false' &&
        [true, false].map((b) => (
          <label key={String(b)} className="quiz-choice">
            <input type="radio" name={id} checked={value === b} onChange={() => change(b)} />
            <span>{b ? tt('Дұрыс', 'Верно') : tt('Бұрыс', 'Неверно')}</span>
          </label>
        ))}
      {q.type === 'fill_blank' && (
        <Field
          label={tt('Жауабыңыз', 'Ваш ответ')}
          value={typeof value === 'string' ? value : ''}
          maxLength={200}
          onChange={change}
        />
      )}
      {q.type === 'reorder' && (
        <>
          <p className="note">
            {tt(
              'Элементтерді жоғары / төмен батырмаларымен реттеңіз.',
              'Расположите элементы кнопками выше / ниже.',
            )}
          </p>
          <ol className="quiz-order">
            {(((Array.isArray(value) ? value : q.items) as string[]) || []).map((s, i, all) => (
              <li key={s}>
                <span>{s}</span>
                <div className="quiz-actions">
                  {[-1, 1].map((d) => (
                    <button
                      className="btn ghost"
                      key={d}
                      type="button"
                      disabled={disabled || i + d < 0 || i + d >= all.length}
                      aria-label={`${s}: ${d < 0 ? tt('Жоғары', 'Выше') : tt('Төмен', 'Ниже')}`}
                      onClick={() => {
                        const a = [...all];
                        [a[i], a[i + d]] = [a[i + d], a[i]];
                        change(a);
                      }}
                    >
                      {d < 0 ? '↑' : '↓'}
                    </button>
                  ))}
                </div>
              </li>
            ))}
          </ol>
          <button
            type="button"
            className="btn ghost"
            onClick={() => change((Array.isArray(value) ? value : q.items || []) as string[])}
          >
            {tt('Ретті растау', 'Подтвердить порядок')}
          </button>
        </>
      )}
      {q.type === 'matching' && mapping(q.lefts || [], q.rights || [])}
      {q.type === 'categorization' && mapping(q.items || [], q.categories || [])}
      {(q.type === 'hotspot' || q.type === 'labeling') && (
        <>
          <div className="quiz-image">
            <QuizMedia src={q.imageUrl!} alt={q.prompt} />
            {q.zones?.map((z, i) =>
              q.type === 'hotspot' ? (
                <button
                  type="button"
                  key={z.id}
                  className="quiz-zone"
                  style={{ left: `${z.x}%`, top: `${z.y}%`, width: `${z.w}%`, height: `${z.h}%` }}
                  aria-pressed={value === z.id}
                  aria-label={`${tt('Аймақ', 'Область')} ${i + 1}`}
                  onClick={() => change(z.id)}
                >
                  {i + 1}
                </button>
              ) : (
                <span
                  className="quiz-zone"
                  key={z.id}
                  style={{ left: `${z.x}%`, top: `${z.y}%`, width: `${z.w}%`, height: `${z.h}%` }}
                >
                  {i + 1}
                </span>
              ),
            )}
          </div>
          {q.type === 'hotspot' ? (
            <Select
              label={tt('Аймақ нөмірі', 'Номер области')}
              value={typeof value === 'string' ? value : ''}
              onChange={change}
            >
              <option value="">{choose}</option>
              {q.zones?.map((z, i) => (
                <option key={z.id} value={z.id}>
                  {i + 1}
                </option>
              ))}
            </Select>
          ) : (
            q.zones?.map((z, i) => (
              <Select
                key={z.id}
                label={`${tt('Аймақ', 'Область')} ${i + 1}`}
                value={String(map[z.id] || '')}
                onChange={(v) => change({ ...map, [z.id]: v })}
              >
                <option value="">{choose}</option>
                {q.labels?.map((l) => (
                  <option key={l}>{l}</option>
                ))}
              </Select>
            ))
          )}
        </>
      )}
      {q.type === 'comprehension' && (
        <>
          <p className="quiz-passage">{q.passage}</p>
          {q.subQuestions?.map((s, i) => (
            <section className="quiz-stack" key={s.id}>
              <h3>{s.prompt}</h3>
              <AnswerControl
                q={{ ...s, id: i, position: i, timeLimit: 0 }}
                value={map[s.id] ?? null}
                change={(v) => change({ ...map, [s.id]: v })}
                disabled={disabled}
                shuffle={shuffle}
              />
            </section>
          ))}
        </>
      )}
    </fieldset>
  );
}
export function answerText(
  value: Answer,
  q: Partial<PlayQuestion>,
  tt: (a: string, b: string) => string,
): string {
  if (value === null || value === undefined || value === '') return tt('Жауап жоқ', 'Нет ответа');
  if (typeof value === 'boolean') return value ? tt('Дұрыс', 'Верно') : tt('Бұрыс', 'Неверно');
  if (typeof value === 'number') return q.options?.[value] || String(value + 1);
  if (Array.isArray(value))
    return value.map((v) => (typeof v === 'number' ? q.options?.[v] || String(v + 1) : v)).join(' · ');
  if (typeof value === 'object')
    return Object.entries(value)
      .map(([k, v]) => {
        const sub = q.subQuestions?.find((s) => s.id === k);
        return `${sub?.prompt || k}: ${answerText(v, sub ? { ...sub, id: undefined } : {}, tt)}`;
      })
      .join('; ');
  if (q.type === 'hotspot')
    return `${tt('Аймақ', 'Область')} ${(q.zones?.findIndex((z) => z.id === value) ?? -1) + 1}`;
  return value;
}
export function ReviewAnswer({ a, attemptId = null }: { a: ReviewedAnswer; attemptId?: number | null }) {
  const { tt, lang } = useApp();
  const cite = a.sourcePage || a.sourceFile ? citeLabel(a.sourcePage, a.sourceFile || '', true, lang) : '';
  return (
    <article className="card quiz-stack" data-state={!a.graded ? 'neutral' : a.isCorrect ? 'correct' : 'wrong'}>
      <h3>
        {a.position}. {a.prompt}
      </h3>
      <p className="quiz-result-label">
        {!a.graded
          ? tt('Сауалнама · бағаланбайды', 'Опрос · без оценки')
          : a.isCorrect
            ? tt('Дұрыс жауап', 'Верный ответ')
            : tt('Қате жауап', 'Неверный ответ')}
      </p>
      <QuestionMedia q={{ imageUrl: a.imageUrl, prompt: a.prompt }} />
      <p>
        {tt('Сіздің жауабыңыз:', 'Ваш ответ:')} {answerText(a.given, { ...a.view, type: a.type }, tt)}
      </p>
      {a.graded && (
        <p>
          <b>{tt('Дұрыс жауап:', 'Верный ответ:')}</b>{' '}
          {answerText(a.correct, { ...a.view, type: a.type }, tt)}
        </p>
      )}
      {a.explanation && <p>{a.explanation}</p>}
      {a.sourceQuote && (
        <blockquote className="quiz-quote">
          {tt('Жауап конспектіде мына жерде:', 'Ответ в конспекте находится здесь:')} {a.sourceQuote}
          {cite ? <span className="cite-tag"> ({cite})</span> : null}
        </blockquote>
      )}
      {a.graded && !a.isCorrect && attemptId ? <WhyWrong attemptId={attemptId} position={a.position} /> : null}
    </article>
  );
}

/** «Неге қате?»: a short step-by-step explanation, asked once per question (the server caches it) */
function WhyWrong({ attemptId, position }: { attemptId: number; position: number }) {
  const { tt, lang } = useApp();
  const cfg = useConfig();
  const [text, setText] = useState(''),
    [busy, setBusy] = useState(false),
    [err, setErr] = useState(''),
    [open, setOpen] = useState(false);
  const id = useId();
  if (!cfg.features.studyai) return null;
  const ask = async () => {
    if (text) { setOpen((o) => !o); return; }
    if (busy) return;
    setBusy(true);
    setErr('');
    try {
      const r = await quizApi.explain(attemptId, position, lang, lang);
      setText(r.text);
      setOpen(true);
    } catch (e) {
      setErr(e instanceof Error ? e.message : tt('Қате. Қайталап көріңіз.', 'Ошибка. Попробуйте ещё раз.'));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="why-wrong">
      <button type="button" className="btn ghost" aria-expanded={open} aria-controls={id} disabled={busy} onClick={() => void ask()}>
        {busy ? tt('ЖИ түсіндіруде…', 'AI объясняет…') : tt('Неге қате?', 'Почему неверно?')}
      </button>
      <div id={id} aria-live="polite">
        {open && text ? (
          <p className="why-wrong-text">
            {text}
            <span className="tiny muted block-line">{tt('ЖИ түсіндірмесі — тексеріп оқыңыз.', 'Объяснение AI — проверяйте.')}</span>
          </p>
        ) : null}
        {err ? <p className="small ai-err" role="alert">{err}</p> : null}
      </div>
    </div>
  );
}
