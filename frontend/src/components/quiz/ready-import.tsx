'use client';
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { quizApi, type Question, type ReadyImportItem } from '@/lib/quiz-api';
import { ErrorText, Field, useTask } from './common';
import { QuestionEditor } from './question-editor';

export const MAX_QUIZ_QUESTIONS = 1000;
export function readyQuestionValid(q: Question): boolean {
  if (!q.prompt.trim() || [...q.prompt].length > 1000) return false;
  if (['mcq', 'mcq_multi', 'dropdown'].includes(q.type)) {
    const opts = q.options || [];
    if (opts.length < 2 || opts.length > 6 || opts.some(o => !o.trim() || [...o].length > 200) || new Set(opts.map(o => o.trim().toLowerCase())).size !== opts.length) return false;
    if (q.type === 'mcq_multi') return !!q.correctIndexes?.length && q.correctIndexes.every(i => Number.isInteger(i) && i >= 0 && i < opts.length);
    return q.correctIndex !== undefined && Number.isInteger(q.correctIndex) && q.correctIndex >= 0 && q.correctIndex < opts.length;
  }
  if (q.type === 'true_false') return typeof q.correctBool === 'boolean';
  if (q.type === 'fill_blank') return !!q.answers?.length && q.answers.every(a => !!a.trim());
  return true; // Other Excel types have already passed server validation; Save validates every type again.
}

function hasUnreadWordObject(item: ReadyImportItem): boolean {
  if (!item.issues?.includes('unsupported_word_object')) return false;
  return [item.question.prompt, ...(item.question.options || []), ...(item.question.answers || [])]
    .some(text => text.includes('⟦Word object⟧') || text.includes('⟦Word equation⟧'));
}

export function ReadyImport({ capacity, apply, code = '' }: { code?: string; capacity: number; apply: (questions: Question[], name: string) => void }) {
  const { tt, lang } = useApp();
  const task = useTask();
  const [items, setItems] = useState<ReadyImportItem[]>([]);
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [name, setName] = useState('');
  const [page, setPage] = useState(0);
  const [from, setFrom] = useState(1), [to, setTo] = useState(50);
  const [edited, setEdited] = useState<Set<number>>(new Set());
  const [loadingPreview, setLoadingPreview] = useState(!!code), [previewError, setPreviewError] = useState('');
  useEffect(() => {
    if (!code) return;
    let active = true;
    quizApi.importDraft(code, lang).then(result => {
      if (!active) return;
      setItems(result.items); setName((result.name || '').replace(/\.[^.]+$/, ''));
      setSelected(new Set(result.items.length <= capacity ? result.items.map((_, i) => i) : []));
      setPage(0); setFrom(1); setTo(Math.min(50, result.items.length)); setEdited(new Set());
    }, e => { if (active) setPreviewError(e.message); }).finally(() => { if (active) setLoadingPreview(false); });
    return () => { active = false; };
  }, [code, lang, capacity]);
  const valid = (item: ReadyImportItem, i: number) => readyQuestionValid(item.question) && !hasUnreadWordObject(item) && (edited.has(i) || !item.issues?.some(s => !['missing_answer', 'conflicting_answers'].includes(s)));
  const invalid = [...selected].filter(i => !valid(items[i], i));
  const pages = Math.ceil(items.length / 10);
  const rangeOK = Number.isInteger(from) && Number.isInteger(to) && from >= 1 && to >= from && to <= items.length;
  return <section className="card quiz-stack" aria-busy={task.busy || loadingPreview}>
    <h2>{tt('Дайын сұрақтар мен жауаптар', 'Готовые вопросы и ответы')}</h2>
    <p className="muted" id="ready-upload-help">{tt('Word (.docx), PDF немесе Excel (.xlsx), 4 МБ-қа дейін. Мәтіні таңдалатын PDF қажет. Сұрақтар құрастырылмайды: файлдағы мәтін мен жауаптар оқылады.', 'Word (.docx), PDF или Excel (.xlsx), до 4 МБ. Нужен PDF с текстовым слоем. Вопросы не генерируются: читаем текст и ответы из файла.')}</p>
    <a className="link-btn" href={quizApi.templateUrl}>{tt('Excel үлгісін жүктеу', 'Скачать шаблон Excel')}</a>
    <label>{tt('Дайын тест файлы', 'Файл готового теста')}
      <input type="file" className="input" accept=".docx,.pdf,.xlsx" disabled={task.busy || loadingPreview} aria-describedby="ready-upload-help" onChange={e => {
        const file = e.currentTarget.files?.[0];
        if (!file) return;
        setItems([]); setSelected(new Set()); setName(''); setPreviewError('');
        void task.run(async () => {
          const result = await quizApi.importReady(file, lang);
          setItems(result.items);
          setName(file.name.replace(/\.[^.]+$/, ''));
          setSelected(new Set(result.items.length <= capacity ? result.items.map((_, i) => i) : []));
          setPage(0); setFrom(1); setTo(Math.min(50, result.items.length)); setEdited(new Set());
        });
      }} />
    </label>
    {(task.busy || loadingPreview) && <p role="status">{tt('Файл оқылуда…', 'Читаем файл…')}</p>}
    <ErrorText error={task.error || previewError} />
    {items.length > 0 && <>
      <p role="status">{tt(`Табылды: ${items.length}. Таңдалды: ${selected.size}.`, `Найдено: ${items.length}. Выбрано: ${selected.size}.`)}</p>
      <p className="muted">{tt(`Осы квизге тағы ${capacity} сұрақ қосуға болады. Белгісіз дұрыс жауаптарды өзіңіз белгілеңіз.`, `В этот квиз можно добавить ещё ${capacity} вопросов. Отметьте правильные ответы, которые не удалось определить.`)}</p>
      <div className="quiz-actions">
        <button type="button" className="btn ghost" disabled={items.length > capacity || task.busy} onClick={() => setSelected(new Set(items.map((_, i) => i)))}>{tt('Бәрін таңдау', 'Выбрать все')}</button>
        <button type="button" className="btn ghost" disabled={task.busy || loadingPreview} onClick={() => setSelected(new Set())}>{tt('Таңдауды тазарту', 'Снять выбор')}</button>
      </div>
      <fieldset className="quiz-stack" disabled={task.busy || loadingPreview}>
        <legend>{tt('Сұрақтар аралығы', 'Диапазон вопросов')}</legend>
        <div className="quiz-pair">
          <Field label={tt('Бастапқы сұрақ', 'С вопроса')} type="number" min={1} max={items.length} value={from} onChange={v => setFrom(Number(v))} />
          <Field label={tt('Соңғы сұрақ', 'По вопрос')} type="number" min={1} max={items.length} value={to} onChange={v => setTo(Number(v))} />
        </div>
        <button type="button" className="btn ghost" disabled={!rangeOK || to - from + 1 > capacity} onClick={() => { setSelected(new Set(Array.from({ length: to - from + 1 }, (_, i) => from - 1 + i))); setPage(Math.floor((from - 1) / 10)); }}>{tt('Аралықты таңдау', 'Выбрать диапазон')}</button>
      </fieldset>
      {items.slice(page * 10, (page + 1) * 10).map((item, n) => {
        const i = page * 10 + n, q = item.question;
        let review = '';
        if (hasUnreadWordObject(item)) {
          review = tt('Word файлындағы сурет немесе формула оқылмады. ⟦…⟧ белгісінің орнына түпнұсқадағы мазмұнды енгізіңіз.', 'Не удалось прочитать рисунок или формулу Word. Замените метку ⟦…⟧ содержимым из оригинала.');
        } else if (!valid(item, i)) {
          review = item.issues?.includes('duplicate_option') && !edited.has(i)
            ? tt('Жауап нұсқалары немесе олардың белгілері қайталанады. Нұсқаларды түпнұсқамен салыстырыңыз.', 'Варианты ответа или их обозначения повторяются. Сверьте варианты с оригиналом.')
            : tt('Тексеру қажет: сұрақты, нұсқаларды және дұрыс жауапты түзетіңіз.', 'Нужна проверка: исправьте вопрос, варианты и правильный ответ.');
        }
        return <section key={i} className="quiz-stack ready-question">
          <label className="quiz-check"><input type="checkbox" disabled={task.busy || loadingPreview} checked={selected.has(i)} aria-label={tt(`${i + 1}-сұрақты таңдау`, `Выбрать вопрос ${i + 1}`)} onChange={e => setSelected(prev => { const next = new Set(prev); if (e.target.checked) next.add(i); else next.delete(i); return next; })} /><strong>{i + 1}. {q.prompt || tt('Сұрақ мәтіні жоқ', 'Нет текста вопроса')}</strong></label>
          {item.page ? <small className="muted">{tt(`Түпнұсқа: ${item.page}-бет, №${item.number}`, `Источник: стр. ${item.page}, №${item.number}`)}</small> : null}
          {q.options && <ol type="A" className="ready-options">{q.options.map((o, j) => <li key={j}>{o}{(q.correctIndex === j || q.correctIndexes?.includes(j)) && <strong> — {tt('дұрыс', 'верно')}</strong>}</li>)}</ol>}
          {q.type === 'fill_blank' && <p>{tt('Жауап', 'Ответ')}: {q.answers?.join(' / ') || '—'}</p>}
          {review && <p className="note">{review}</p>}
          <details><summary>{tt('Тексеру және түзету', 'Проверить и исправить')}</summary><div className="quiz-stack">
            <QuestionEditor q={q} index={i} change={question => { setItems(prev => prev.map((x, j) => j === i ? { ...x, question } : x)); setEdited(prev => new Set(prev).add(i)); }} />
          </div></details>
        </section>;
      })}
      <nav className="quiz-actions" aria-label={tt('Импорт беттері', 'Страницы импорта')}>
        <button className="btn ghost" type="button" disabled={page === 0} onClick={() => setPage(p => p - 1)}>{tt('Алдыңғы', 'Назад')}</button>
        <span>{page + 1} / {pages}</span>
        <button className="btn ghost" type="button" disabled={page + 1 >= pages} onClick={() => setPage(p => p + 1)}>{tt('Келесі', 'Далее')}</button>
      </nav>
      {invalid.length > 0 && <p role="status">{tt(`Таңдалған сұрақтардың ${invalid.length} жауабын тексеру қажет.`, `Проверьте ответы в ${invalid.length} выбранных вопросах.`)} <button type="button" className="link-btn" onClick={() => setPage(Math.floor(invalid[0] / 10))}>{tt('Біріншісін көрсету', 'Показать первый')}</button></p>}
      {selected.size > capacity && <p role="alert">{tt('Таңдалған сұрақтар квиз шегінен асады. Аралықты қысқартыңыз.', 'Выбрано больше вопросов, чем вмещает квиз. Уменьшите диапазон.')}</p>}
      <button className="btn" type="button" disabled={task.busy || !selected.size || selected.size > capacity || !!invalid.length} onClick={() => apply(items.filter((_, i) => selected.has(i)).map(i => i.question), name)}>{tt(`Таңдалған ${selected.size} сұрақты қосу`, `Добавить выбранные вопросы: ${selected.size}`)}</button>
    </>}
  </section>;
}
