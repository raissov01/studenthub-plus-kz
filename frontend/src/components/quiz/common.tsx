'use client';
import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { useAccount } from '@/lib/account';
import { Feature, SignInCard } from '@/components/views/common';
import { quizApi, type QuestionType } from '@/lib/quiz-api';
export const TYPE_NAMES: Record<QuestionType, [string, string]> = {
  mcq: ['Бір жауап', 'Один ответ'],
  mcq_multi: ['Бірнеше жауап', 'Несколько ответов'],
  true_false: ['Дұрыс / бұрыс', 'Верно / неверно'],
  fill_blank: ['Қысқа жауап', 'Короткий ответ'],
  reorder: ['Ретімен қою', 'Порядок'],
  matching: ['Сәйкестендіру', 'Соответствие'],
  categorization: ['Топтарға бөлу', 'Категории'],
  dropdown: ['Тізімнен таңдау', 'Выпадающий список'],
  poll: ['Сауалнама', 'Опрос'],
  hotspot: ['Суреттегі аймақ', 'Область на изображении'],
  labeling: ['Суретке атау қою', 'Подписи к изображению'],
  comprehension: ['Мәтінді түсіну', 'Понимание текста'],
};
export function QuizGate({ children, account = false }: { children: ReactNode; account?: boolean }) {
  // the app header already has «back» and the title, and the language lives in Settings: no second navigation bar here
  return (
    <Feature name="quiz">
      <div className="quiz">
        {account ? <AccountGate>{children}</AccountGate> : children}
      </div>
    </Feature>
  );
}
export function AccountGate({ children }: { children: ReactNode }) {
  const acc = useAccount();
  const { tt } = useApp();
  if (!acc.loaded) return <Loading />;
  if (!acc.user || acc.needsConsent)
    return (
      <SignInCard
        wall={{
          title: tt('Квиз жасау үшін аккаунт керек', 'Чтобы создавать квизы, нужен аккаунт'),
          perks: [
            tt('Сұрақтарды өзің жазасың: бір жауапты, бірнеше жауапты, дұрыс/бұрыс, қысқа жауап және т.б.', 'Вопросы пишете сами: один ответ, несколько ответов, верно/неверно, короткий ответ и другие типы.'),
            tt('Квизді тобыңмен бірге ойнайсың немесе үй тапсырмасы етіп бересің.', 'Квиз можно играть всей группой или задать как домашнее задание.'),
            tt('Квиздерің мен нәтиже тарихы аккаунтта сақталады.', 'Ваши квизы и история результатов сохраняются в аккаунте.'),
          ],
          example: tt('Мысалы: «Философия, 3-апта» — 10 сұрақ жазасың, топқа квизді ашасың.', 'Например: «Философия, неделя 3» — пишете 10 вопросов и открываете квиз для группы.'),
          label: tt('Кіру немесе аккаунт ашу', 'Войти или создать аккаунт'),
        }}
      />
    );
  return children;
}
export function Loading() {
  const { tt } = useApp();
  return <p role="status">{tt('Жүктелуде…', 'Загрузка…')}</p>;
}
export function ErrorText({ error }: { error: string }) {
  return error ? (
    <p className="quiz-error" role="alert">
      {error}
    </p>
  ) : null;
}
export function useTask() {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState('');
  const lock = useRef(false);
  const { tt } = useApp();
  const run = async (fn: () => Promise<void>) => {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError('');
    try {
      await fn();
    } catch (e) {
      setError(e instanceof Error ? e.message : tt('Қате. Қайталап көріңіз.', 'Ошибка. Попробуйте ещё раз.'));
    } finally {
      lock.current = false;
      setBusy(false);
    }
  };
  return { busy, error, run, setError };
}
export function Field({
  label,
  value,
  onChange,
  multiline = false,
  required = false,
  maxLength,
  type = 'text',
  min,
  max,
}: {
  label: string;
  value: string | number;
  onChange: (s: string) => void;
  multiline?: boolean;
  required?: boolean;
  maxLength?: number;
  type?: string;
  min?: number;
  max?: number;
}) {
  const id = useId();
  const props = {
    id,
    className: 'input',
    value,
    required,
    maxLength,
    onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => onChange(e.target.value),
  };
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {multiline ? <textarea {...props} rows={3} /> : <input {...props} type={type} min={min} max={max} />}
    </div>
  );
}
export function Select({
  label,
  value,
  onChange,
  children,
}: {
  label: string;
  value: string | number;
  onChange: (v: string) => void;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <select id={id} className="input" value={value} onChange={(e) => onChange(e.target.value)}>
        {children}
      </select>
    </div>
  );
}
export function Modal({ title, children, close }: { title: string; children: ReactNode; close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const { tt } = useApp();
  useEffect(() => {
    const prev = document.activeElement as HTMLElement;
    ref.current?.showModal();
    return () => {
      prev?.focus();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className="quiz-dialog quiz"
      aria-labelledby={id}
      onCancel={close}
      onClick={(e) => {
        if (e.target === e.currentTarget) close();
      }}
    >
      <h2 id={id}>{title}</h2>
      {children}
      <button type="button" className="btn ghost" onClick={close}>
        {tt('Жабу', 'Закрыть')}
      </button>
    </dialog>
  );
}

/** Blob URLs preserve cookie + Mini App Bearer auth for private/draft media. */
export function QuizMedia({ src, alt, audio = false }: { src: string; alt: string; audio?: boolean }) {
  const { lang, tt } = useApp();
  const [media, setMedia] = useState<{ src: string; url: string } | null>(null),
    [error, setError] = useState('');
  useEffect(() => {
    let active = true,
      objectUrl = '';
    quizApi.media(src, lang).then(
      (blob) => {
        if (!active) return;
        objectUrl = URL.createObjectURL(blob);
        setMedia({ src, url: objectUrl });
        setError('');
      },
      (e) => {
        if (active) setError(e.message);
      },
    );
    return () => {
      active = false;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [src, lang]);
  if (error) return <ErrorText error={error} />;
  if (media?.src !== src) return <span role="status">{tt('Медиа жүктелуде…', 'Загрузка медиа…')}</span>;
  if (audio) return <audio controls src={media.url} aria-label={alt} />;
  // Go already resizes media; Next's image proxy cannot forward the in-memory Bearer token.
  // eslint-disable-next-line @next/next/no-img-element
  return <img src={media.url} alt={alt} />;
}
