'use client';
import { useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import { useApp } from '@/components/app';
import { useDesktop } from '@/lib/desktop';
import { ApiError } from '@/lib/account';
import { quizApi, type QuizInput, type QuestionType, type QuizLang } from '@/lib/quiz-api';
import { ErrorText, Field, Loading, Select, TYPE_NAMES, useTask } from './common';
import { emptyQuestion, QuestionEditor } from './question-editor';
import { hasAnswerSelection } from './answer-key';
import { ReadyImport, MAX_QUIZ_QUESTIONS } from './ready-import';
import { useDraft } from '@/lib/draft';
import { DraftNote } from '@/components/draft-note';
const blank = (): QuizInput => ({
  title: '',
  description: '',
  subject: '',
  visibility: 'private',
  isDraft: false,
  timePerQuestion: 30,
  shuffle: true,
  version: 0,
  questions: [emptyQuestion()],
});
export function QuizEditor({ id, notes = false, importCode = '', ready = false }: { id?: string; notes?: boolean; importCode?: string; ready?: boolean }) {
  const { tt, lang } = useApp();
  const router = useRouter();
  const task = useTask();
  const [initialLang] = useState(lang),
    [doc, setDoc] = useState<QuizInput>(blank),
    [savedId, setSavedId] = useState(id ? Number(id) : undefined);
  const [loaded, setLoaded] = useState(!id),
    [loadError, setLoadError] = useState(''),
    [review, setReview] = useState(false),
    [dirty, setDirty] = useState(false);
  const desktop = useDesktop();
  const [sel, setSel] = useState(0);
  const [invalidQuestion, setInvalidQuestion] = useState(0),
    [conflict, setConflict] = useState(false);
  const [mode, setMode] = useState<'manual' | 'text' | 'files' | 'ready'>(importCode || ready ? 'ready' : notes ? 'files' : 'manual');
  const [importSource, setImportSource] = useState('');
  const [text, setText] = useState(''),
    [files, setFiles] = useState<File[]>([]),
    [notice, setNotice] = useState('');
  const [count, setCount] = useState(5),
    [difficulty, setDifficulty] = useState<'easy' | 'medium' | 'hard'>('medium'),
    [types, setTypes] = useState<QuestionType[]>(['mcq']),
    [outputLang, setOutputLang] = useState<QuizLang>(lang);
  const textDraft = useDraft('quiz.text', text, setText);
  // a new quiz written by hand survives a tab/Back navigation inside the app (beforeunload covers only a page unload);
  // an existing quiz loads from the server, so it keeps no local copy
  const docValue = useMemo(() => (id ? null : { doc, sid: savedId ?? 0 }), [id, doc, savedId]);
  const docDraft = useDraft('quiz.doc', docValue, (v) => {
    if (!v) return;
    setDoc(v.doc);
    if (v.sid) setSavedId(v.sid);
    setDirty(true);
  });
  useEffect(() => {
    if (!id) return;
    let active = true;
    quizApi.edit(id, initialLang).then(
      (r) => {
        if (active) {
          setDoc({ ...r.quiz, questions: r.questions });
          setReview(r.quiz.isDraft && r.quiz.source.startsWith('ai_'));
          setImportSource(r.quiz.source === 'ai_topic' ? 'ai_topic' : '');
          setLoaded(true);
        }
      },
      (e) => {
        if (active) setLoadError(e.message);
      },
    );
    return () => {
      active = false;
    };
  }, [id, initialLang]);
  useEffect(() => {
    if (!dirty) return;
    const on = (e: BeforeUnloadEvent) => {
      e.preventDefault();
    };
    window.addEventListener('beforeunload', on);
    return () => window.removeEventListener('beforeunload', on);
  }, [dirty]);
  const patch = (v: Partial<QuizInput>) => {
    setDoc((d) => ({ ...d, ...v }));
    setDirty(true);
  };
  const generate = () =>
    void task.run(async () => {
      const opts = { count, difficulty, types, lang: outputLang, title: doc.title };
      const r =
        mode === 'text' ? await quizApi.generateText(text, opts) : await quizApi.generateFiles(files, opts);
      if (mode === 'text') textDraft.clear();
      const draft = await quizApi.edit(r.id, lang);
      setDoc({ ...draft.quiz, questions: draft.questions });
      setSavedId(r.id);
      setReview(true);
      setMode('manual');
      setDirty(true);
      setNotice(
        tt(
          `Жасалды: ${r.generated}. Алып тасталды: ${r.dropped}.`,
          `Создано: ${r.generated}. Отброшено: ${r.dropped}.`,
        ) + (r.truncated ? tt(' Ұзын мәтін қысқартылды.', ' Длинный текст был сокращён.') : ''),
      );
    });
  if (loadError) return <ErrorText error={loadError} />;
  if (!loaded) return <Loading />;
  const cur = Math.min(sel, Math.max(0, doc.questions.length - 1));
  const showInvalidQuestion = (n: number) => {
    if (!Number.isInteger(n) || n <= 0) return;
    setInvalidQuestion(n);
    setSel(n - 1);
    // The question may only mount after its selection changes on a laptop or in a large quiz.
    setTimeout(() => {
      const section = document.getElementById(`quiz-question-${n}`);
      const control = section?.querySelector<HTMLInputElement>(
        'fieldset[aria-invalid="true"] :is(input[type="radio"], input[type="checkbox"])',
      );
      const target = control ?? section;
      target?.focus();
      target?.scrollIntoView({ block: 'center' });
    }, 0);
  };
  // one question's card: every question on a phone; the selected one in the middle column on a laptop
  const questionSection = (q: QuizInput['questions'][number], i: number) => (
              <section
                className="card quiz-stack"
                key={`${savedId || 'new'}-${i}`}
                id={`quiz-question-${i + 1}`}
                tabIndex={-1}
                style={invalidQuestion === i + 1 ? { borderColor: 'var(--danger)' } : undefined}
              >
                <h2>
                  {tt('Сұрақ', 'Вопрос')} {i + 1}
                </h2>
                <QuestionEditor
                  index={i}
                  review={review}
                  q={q}
                  change={(v) => patch({ questions: doc.questions.map((x, n) => (n === i ? v : x)) })}
                />
                <div className="quiz-actions">
                  <button
                    type="button"
                    className="btn ghost"
                    onClick={() => patch({ questions: doc.questions.filter((_, n) => n !== i) })}
                  >
                    {tt('Сұрақты жою', 'Удалить вопрос')}
                  </button>
                  <button
                    type="button"
                    className="btn ghost"
                    disabled={i === 0}
                    onClick={() => {
                      const qs = [...doc.questions];
                      [qs[i - 1], qs[i]] = [qs[i], qs[i - 1]];
                      patch({ questions: qs });
                    }}
                  >
                    {tt('Жоғары жылжыту', 'Выше')}
                  </button>
                </div>
              </section>
            
  );
  return (
    <>
      <header className="quiz-stack">
        <h1>
          {review
            ? tt('Жобаны тексеру', 'Проверка черновика')
            : id
              ? tt('Квизді өңдеу', 'Редактировать квиз')
              : tt('Квиз жасау', 'Создать квиз')}
        </h1>
        <p className="muted">
          {review && importSource === 'ai_topic' ? tt('ЖИ құрастырған сұрақтар мен дұрыс жауаптарды тексеріп, қажет болса түзетіңіз.', 'Проверьте вопросы и правильные ответы ИИ, при необходимости исправьте.') : review && importSource === 'document' ? tt('Таңдалған сұрақтар импортталды. Атауын, дұрыс жауаптарын және көріну баптауын тексеріп, сақтаңыз.', 'Выбранные вопросы импортированы. Проверьте название, ответы и доступ, затем сохраните.') : review
            ? tt(
                'Әр жауапты конспект үзіндісімен салыстырыңыз. Сұрақтарды өзгертіп не жойып, содан кейін сақтаңыз.',
                'Сверьте каждый ответ с цитатой из конспекта. Измените или удалите вопросы, затем сохраните.',
              )
            : tt(
                'Өзіңіз құрастырыңыз немесе конспектіңізді пайдаланыңыз.',
                'Составьте сами или используйте свой конспект.',
              )}
        </p>
        {mode === 'manual' && <div className="quiz-actions"><button className="btn" type="submit" form="quiz-editor-form" disabled={task.busy || !doc.questions.length} aria-busy={task.busy}>
          {tt('Сақтау', 'Сохранить')}
        </button></div>}
      </header>
      {!id && !review && (
        <div className="quiz-actions qe-modes" role="group" aria-label={tt('Жасау тәсілі', 'Способ создания')}>
          {(
            [
              ['manual', 'Қолмен', 'Вручную'],
              ['files', 'Конспектіден квиз', 'Квиз из конспекта'],
              ['text', 'Мәтінді қою', 'Вставить текст'],
              ['ready', 'Дайын сұрақ-жауап', 'Готовые вопросы и ответы'],
            ] as const
          ).map(([v, kk, ru]) => (
            <button
              className="chip"
              type="button"
              key={v}
              aria-pressed={mode === v}
              disabled={task.busy}
              onClick={() => setMode(v)}
            >
              {tt(kk, ru)}
            </button>
          ))}
        </div>
      )}
      {mode === 'text' || mode === 'files' ? (
        <form
          className="card quiz-stack"
          onSubmit={(e) => {
            e.preventDefault();
            generate();
          }}
        >
          <Field
            label={tt('Квиз атауы (міндетті емес)', 'Название квиза (необязательно)')}
            value={doc.title}
            maxLength={200}
            onChange={(title) => patch({ title })}
          />
          {mode === 'text' ? (
            <>
              <Field
                label={tt('Дәріс мәтіні', 'Текст лекции')}
                value={text}
                multiline
                required
                maxLength={60000}
                onChange={setText}
              />
              <p className="note">
                {tt('200–60 000 таңба.', '200–60 000 символов.')} {text.length}
              </p>
              <DraftNote d={textDraft} onDiscard={() => setText('')} />
            </>
          ) : (
            <>
              <label className="field">
                {tt('Конспект файлдары', 'Файлы конспекта')}
                <input
                  type="file"
                  className="input"
                  multiple
                  accept=".pdf,.docx,.pptx,.txt,image/jpeg,image/png,image/webp"
                  onChange={(e) => setFiles(Array.from(e.target.files || []))}
                />
              </label>
              <label className="field">
                {tt('Камерамен түсіру', 'Снять на камеру')}
                <input
                  className="input"
                  type="file"
                  accept="image/jpeg,image/png,image/webp"
                  capture="environment"
                  onChange={(e) => setFiles((f) => [...f, ...Array.from(e.target.files || [])].slice(0, 5))}
                />
              </label>
              <p className="note">
                {tt(
                  'PDF, DOCX, PPTX, TXT немесе фото. 5 файлға, барлығы 4 МБ және 30 бетке дейін. Үлкен фотолар автоматты түрде кішірейтіледі. Мәтінсіз PDF үшін беттерді фотоға түсіріңіз.',
                  'PDF, DOCX, PPTX, TXT или фото. До 5 файлов, всего до 4 МБ и 30 страниц. Большие фото автоматически уменьшаются. Для PDF без текста сфотографируйте страницы.',
                )}
              </p>
              {files.map((f, i) => (
                <div className="quiz-inline" key={i}>
                  <span>{f.name}</span>
                  <button
                    type="button"
                    className="link-btn"
                    onClick={() => setFiles(files.filter((_, n) => n !== i))}
                  >
                    {tt('Жою', 'Удалить')}
                  </button>
                </div>
              ))}
            </>
          )}
          <div className="quiz-pair">
            <Select
              label={tt('Сұрақ саны', 'Количество вопросов')}
              value={count}
              onChange={(s) => setCount(Number(s))}
            >
              {[5, 10, 20].map((n) => (
                <option key={n}>{n}</option>
              ))}
            </Select>
            <Select
              label={tt('Қиындық', 'Сложность')}
              value={difficulty}
              onChange={(s) => setDifficulty(s as typeof difficulty)}
            >
              <option value="easy">{tt('Жеңіл', 'Легко')}</option>
              <option value="medium">{tt('Орташа', 'Средне')}</option>
              <option value="hard">{tt('Қиын', 'Сложно')}</option>
            </Select>
          </div>
          <Select
            label={tt('Сұрақтар тілі', 'Язык вопросов')}
            value={outputLang}
            onChange={(s) => setOutputLang(s as QuizLang)}
          >
            <option value="kk">Қазақша</option>
            <option value="ru">Русский</option>
            <option value="en">English</option>
          </Select>
          <fieldset>
            <legend>{tt('Сұрақ түрлері', 'Типы вопросов')}</legend>
            {(['mcq', 'mcq_multi', 'true_false'] as const).map((t) => (
              <label className="quiz-check" key={t}>
                <input
                  type="checkbox"
                  checked={types.includes(t)}
                  onChange={() => setTypes(types.includes(t) ? types.filter((x) => x !== t) : [...types, t])}
                />
                {tt(...TYPE_NAMES[t])}
              </label>
            ))}
          </fieldset>
          <button
            className="btn"
            disabled={
              task.busy ||
              !types.length ||
              (mode === 'text' ? text.trim().length < 200 : !files.length || files.length > 5)
            }
          >
            {tt('Квиз құрастыру', 'Составить квиз')}
          </button>
        </form>
      ) : mode === 'ready' ? (
        <ReadyImport code={importCode} capacity={MAX_QUIZ_QUESTIONS - doc.questions.filter(q => q.prompt.trim()).length} apply={(questions, name) => {
          patch({ questions: [...doc.questions.filter(q => q.prompt.trim()), ...questions], title: doc.title || name.slice(0, 200) });
          setImportSource('document'); setReview(true); setMode('manual'); setSel(0);
          setNotice(tt(`Қосылды: ${questions.length} сұрақ. Сақтар алдында тексеріңіз.`, `Добавлено: ${questions.length} вопросов. Проверьте перед сохранением.`));
        }} />
      ) : (
        <>
        <DraftNote d={docDraft} onDiscard={() => { setDoc(blank()); setSavedId(undefined); setDirty(false); setSel(0); }} />
        <form
          id="quiz-editor-form"
          className="quiz-stack"
          onSubmit={(e) => {
            e.preventDefault();
            void task.run(async () => {
              setInvalidQuestion(0);
              setConflict(false);
              const missing = doc.questions.findIndex(q => !hasAnswerSelection(q));
              if (missing !== -1) {
                showInvalidQuestion(missing + 1);
                return;
              }
              try {
                const r = await quizApi.save({ ...doc, isDraft: false }, lang, savedId, importSource);
                setDirty(false);
                docDraft.clear();
                router.push(`/quiz/${r.quiz.id}`);
              } catch (e) {
                if (e instanceof ApiError) {
                  if (e.code === 'version_conflict') setConflict(true);
                  if (e.code === 'invalid_quiz') {
                    showInvalidQuestion(Number(e.detail.question));
                  }
                }
                throw e;
              }
            });
          }}
        >
          {desktop ? (
            <fieldset disabled={task.busy} className="qe-desk">
              <legend className="sr-only">{tt('Квиз баптаулары', 'Настройки квиза')}</legend>
              <nav className="qe-list card" aria-label={tt('Сұрақтар', 'Вопросы')}>
                <h2 className="rail-h">{tt('Сұрақтар', 'Вопросы')} <span className="badge b-line num">{doc.questions.length}</span></h2>
                <ol>
                  {doc.questions.map((q, i) => (
                    <li key={i}>
                      <button type="button" className="qe-item" aria-current={i === cur ? 'true' : undefined}
                        style={invalidQuestion === i + 1 ? { borderColor: 'var(--danger)' } : undefined} onClick={() => setSel(i)}>
                        <span className="qe-num num">{i + 1}</span>
                        <span className="qe-txt">{q.prompt.trim() || tt('Сұрақ мәтіні жоқ', 'Нет текста вопроса')}</span>
                      </button>
                    </li>
                  ))}
                </ol>
            <button
              type="button"
              className="btn ghost"
              disabled={doc.questions.length >= MAX_QUIZ_QUESTIONS}
              onClick={() => { patch({ questions: [...doc.questions, emptyQuestion()] }); setSel(doc.questions.length); }}
            >
              {tt('Сұрақ қосу', 'Добавить вопрос')}
            </button>
              </nav>
              <div className="qe-main">{doc.questions[cur] ? questionSection(doc.questions[cur], cur) : null}</div>
              <aside className="qe-side card" aria-label={tt('Квиз баптаулары', 'Настройки квиза')}>
                <h2 className="rail-h">{tt('Квиз баптаулары', 'Настройки квиза')}</h2>
            <Field
              label={tt('Атауы', 'Название')}
              value={doc.title}
              required
              maxLength={200}
              onChange={(title) => patch({ title })}
            />
            <Field
              label={tt('Сипаттама', 'Описание')}
              value={doc.description}
              multiline
              maxLength={1000}
              onChange={(description) => patch({ description })}
            />
            <Field
              label={tt('Пән', 'Предмет')}
              value={doc.subject}
              maxLength={80}
              onChange={(subject) => patch({ subject })}
            />
            <Select
              label={tt('Кім көре алады', 'Кто может видеть')}
              value={doc.visibility}
              onChange={(v) => patch({ visibility: v as QuizInput['visibility'] })}
            >
              <option value="private">{tt('Тек өзім', 'Только я')}</option>
              <option value="unlisted">{tt('Сілтеме арқылы', 'По ссылке')}</option>
              <option value="public">{tt('Барлығына ашық', 'Для всех')}</option>
            </Select>
            <Field
              label={tt('Бір сұраққа уақыт (секунд)', 'Время на вопрос (секунды)')}
              type="number"
              min={5}
              max={300}
              required
              value={doc.timePerQuestion}
              onChange={(v) => patch({ timePerQuestion: Number(v) })}
            />
            <label className="quiz-check">
              <input
                type="checkbox"
                checked={doc.shuffle}
                onChange={(e) => patch({ shuffle: e.target.checked })}
              />
              {tt('Жауап нұсқаларын араластыру', 'Перемешивать варианты ответов')}
            </label>
            <button className="btn" type="submit" disabled={!doc.questions.length}>
              {tt('Сақтау', 'Сохранить')}
            </button>
              </aside>
            </fieldset>
          ) : (
            <fieldset disabled={task.busy} className="quiz-stack qe-mobile">
            <legend className="sr-only">{tt('Квиз баптаулары', 'Настройки квиза')}</legend>
            <section className="card quiz-stack"><h2>{tt('Квиз баптаулары', 'Настройки квиза')}</h2>
            <Field
              label={tt('Атауы', 'Название')}
              value={doc.title}
              required
              maxLength={200}
              onChange={(title) => patch({ title })}
            />
            <Field
              label={tt('Сипаттама', 'Описание')}
              value={doc.description}
              multiline
              maxLength={1000}
              onChange={(description) => patch({ description })}
            />
            <Field
              label={tt('Пән', 'Предмет')}
              value={doc.subject}
              maxLength={80}
              onChange={(subject) => patch({ subject })}
            />
            <Select
              label={tt('Кім көре алады', 'Кто может видеть')}
              value={doc.visibility}
              onChange={(v) => patch({ visibility: v as QuizInput['visibility'] })}
            >
              <option value="private">{tt('Тек өзім', 'Только я')}</option>
              <option value="unlisted">{tt('Сілтеме арқылы', 'По ссылке')}</option>
              <option value="public">{tt('Барлығына ашық', 'Для всех')}</option>
            </Select>
            <Field
              label={tt('Бір сұраққа уақыт (секунд)', 'Время на вопрос (секунды)')}
              type="number"
              min={5}
              max={300}
              required
              value={doc.timePerQuestion}
              onChange={(v) => patch({ timePerQuestion: Number(v) })}
            />
            <label className="quiz-check">
              <input
                type="checkbox"
                checked={doc.shuffle}
                onChange={(e) => patch({ shuffle: e.target.checked })}
              />
              {tt('Жауап нұсқаларын араластыру', 'Перемешивать варианты ответов')}
            </label>
            </section>
            {doc.questions.length > 30 ? <>
              <Select label={tt('Сұрақты таңдау', 'Выбрать вопрос')} value={cur} onChange={v => setSel(Number(v))}>
                {doc.questions.map((q, i) => <option key={i} value={i}>{i + 1}. {q.prompt.slice(0, 60)}</option>)}
              </Select>
              {doc.questions[cur] && questionSection(doc.questions[cur], cur)}
            </> : doc.questions.map((q, i) => questionSection(q, i))}
            <button
              type="button"
              className="btn ghost"
              disabled={doc.questions.length >= MAX_QUIZ_QUESTIONS}
              onClick={() => patch({ questions: [...doc.questions, emptyQuestion()] })}
            >
              {tt('Сұрақ қосу', 'Добавить вопрос')}
            </button>
            <button className="btn" type="submit" disabled={!doc.questions.length}>
              {tt('Сақтау', 'Сохранить')}
            </button>
          </fieldset>
          )}
        </form>
        </>
      )}
      {task.busy && (
        <div className="card" role="status">
          <p>
            {mode === 'files' || mode === 'text'
              ? tt(
                  'Конспект оқылып, сұрақтар құрастырылуда… Бұл бірнеше минут алуы мүмкін.',
                  'Читаем конспект и составляем вопросы… Это может занять несколько минут.',
                )
              : tt('Сақталуда…', 'Сохранение…')}
          </p>
          <progress aria-label={tt('Өңдеу', 'Обработка')} />
        </div>
      )}
      {notice && (
        <p role="status" className="note">
          {notice}
        </p>
      )}
      <ErrorText error={task.error} />
      {conflict && savedId && (
        <button
          type="button"
          className="btn ghost"
          disabled={task.busy}
          onClick={() => void task.run(async () => {
            const latest = await quizApi.edit(savedId, lang);
            setDoc({ ...latest.quiz, questions: latest.questions });
            setDirty(false);
            setConflict(false);
          })}
        >
          {tt('Соңғы нұсқаны жүктеу (осы өзгерістер жойылады)', 'Загрузить последнюю версию (эти изменения будут потеряны)')}
        </button>
      )}
    </>
  );
}
