'use client';
import { useState } from 'react';
import Link from 'next/link';
import { useApp } from '@/components/app';
import type { QuizMeta } from '@/lib/quiz-api';
import { ErrorText, Field } from './common';

export function quizRange<T>(questions: T[], search: string): T[] {
  const params = new URLSearchParams(search);
  if (!params.has('from') && !params.has('limit')) return questions;
  const from = Number(params.get('from') || '1'), limit = Number(params.get('limit') || questions.length);
  if (!Number.isInteger(from) || !Number.isInteger(limit) || from < 1 || limit < 1 || from > questions.length) return [];
  return questions.slice(from - 1, from - 1 + limit);
}
export function QuizSplitLinks({ quiz, share = '' }: { quiz: QuizMeta; share?: string }) {
  const { tt } = useApp();
  const [size, setSize] = useState(Math.min(50, quiz.questionCount)), [from, setFrom] = useState(1), [to, setTo] = useState(Math.min(50, quiz.questionCount));
  const [status, setStatus] = useState(''), [error, setError] = useState('');
  const [game,setGame]=useState(false);
  const code = share || (quiz.visibility === 'unlisted' ? quiz.shareCode : '');
  const link = (start: number, count: number) => {
    const p = new URLSearchParams({ from: String(start), limit: String(count) });
    if (code) p.set('share', code);
    return `/quiz/${quiz.id}/${game ? 'game' : 'play'}?${p}`;
  };
  const validSize = Number.isInteger(size) && size > 0 && size <= quiz.questionCount;
  const parts = validSize ? Array.from({ length: Math.ceil(quiz.questionCount / size) }, (_, i) => ({ start: i * size + 1, count: Math.min(size, quiz.questionCount - i * size) })) : [];
  const validRange = Number.isInteger(from) && Number.isInteger(to) && from > 0 && to >= from && to <= quiz.questionCount;
  const copy = async (text: string) => {
    try { await navigator.clipboard.writeText(text); setError(''); setStatus(tt('Сілтеме көшірілді.', 'Ссылка скопирована.')); }
    catch { setError(tt('Көшіру мүмкін болмады. Сілтемені ашып, мекенжайын көшіріңіз.', 'Не удалось скопировать. Откройте ссылку и скопируйте адрес.')); }
  };
  return <details className="card quiz-stack">
    <summary>{tt('Бөліктерге бөлу және аралықпен жаттығу', 'Разделить на части и пройти диапазон')}</summary>
    <div className="quiz-stack">
      <p className="muted">{tt('Әр бөлік — осы квиздің таңдалған сұрақтарына сілтеме. Нәтиже тек сол сұрақтар бойынша есептеледі.', 'Каждая часть — ссылка на выбранные вопросы этого квиза. Результат считается только по ним.')}</p>
      {quiz.visibility === 'private' && <p className="note">{tt('Квиз тек өзіңізге ашық. Басқаларға жіберу үшін көріну баптауын өзгертіңіз.', 'Квиз доступен только вам. Для других измените настройки доступа.')}</p>}
      <label className="quiz-check"><input type="checkbox" checked={game} onChange={e=>setGame(e.target.checked)} />{tt('Ойын режимі', 'Игровой режим')}</label>
      <Field label={tt('Бір бөліктегі сұрақ саны', 'Вопросов в одной части')} type="number" min={1} max={quiz.questionCount} value={size} onChange={v => setSize(Number(v))} />
      <button className="btn ghost" type="button" disabled={!parts.length} onClick={() => void copy(parts.map(p => `${p.start}–${p.start + p.count - 1}: ${window.location.origin}${link(p.start, p.count)}`).join('\n'))}>{tt('Барлық бөлік сілтемесін көшіру', 'Скопировать ссылки на все части')}</button>
      <ol className="ready-parts">{parts.map(p => <li key={p.start}><Link className="link-btn" href={link(p.start, p.count)}>{p.start}–{p.start + p.count - 1}</Link><button className="btn ghost" type="button" aria-label={tt(`${p.start}–${p.start + p.count - 1} сілтемесін көшіру`, `Скопировать ссылку ${p.start}–${p.start + p.count - 1}`)} onClick={() => void copy(window.location.origin + link(p.start, p.count))}>{tt('Көшіру', 'Копировать')}</button></li>)}</ol>
      <fieldset className="quiz-stack"><legend>{tt('Өз аралығыңыз', 'Свой диапазон')}</legend><div className="quiz-pair">
        <Field label={tt('Бастапқы сұрақ', 'С вопроса')} type="number" min={1} max={quiz.questionCount} value={from} onChange={v => setFrom(Number(v))} />
        <Field label={tt('Соңғы сұрақ', 'По вопрос')} type="number" min={1} max={quiz.questionCount} value={to} onChange={v => setTo(Number(v))} />
      </div><div className="quiz-actions">
        {validRange && <Link className="btn" href={link(from, to - from + 1)}>{tt('Осы аралықты бастау', 'Начать этот диапазон')}</Link>}
        <button className="btn ghost" type="button" disabled={!validRange} onClick={() => void copy(window.location.origin + link(from, to - from + 1))}>{tt('Аралық сілтемесін көшіру', 'Скопировать ссылку на диапазон')}</button>
      </div></fieldset>
      {status && <p role="status">{status}</p>}<ErrorText error={error} />
    </div>
  </details>;
}
