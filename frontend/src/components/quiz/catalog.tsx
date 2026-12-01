'use client';
import { QuizSplitLinks } from './split-links';
import { useEffect, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useApp } from '@/components/app';
import { Empty, Icon, Qr } from '@/components/ui';
import { useAccount } from '@/lib/account';
import { locale } from '@/lib/i18n';
import { quizApi, type AttemptSummary, type QuizMeta } from '@/lib/quiz-api';
import { AccountGate, ErrorText, Loading, Modal, useTask } from './common';
import { AssignHomework, HomeworkList } from './homework';
import { useConfig } from '@/lib/config';
import { WeakSpotsBlock } from './weak';
export function QuizCatalog({ initialTab = 'discover' }: { initialTab?: string }) {
  const { tt, lang } = useApp();
  const acc = useAccount();
  const hwOn = !!useConfig().features.quizhw;
  const [tab, setTab] = useState(['discover', 'mine', 'history', 'homework'].includes(initialTab) ? initialTab : 'discover'),
    [query, setQuery] = useState(''),
    [search, setSearch] = useState(''),
    [page, setPage] = useState(0);
  const [quizzes, setQuizzes] = useState<QuizMeta[]>([]),
    [history, setHistory] = useState<AttemptSummary[]>([]),
    [busy, setBusy] = useState(true),
    [error, setError] = useState(''),
    [more, setMore] = useState(false),
    [reload, setReload] = useState(0);
  useEffect(() => {
    let active = true;
    if (tab !== 'discover' && !acc.user) return;
    if (tab === 'homework') return; // HomeworkList loads its own data
    const p =
      tab === 'history'
        ? quizApi.history(lang).then((r) => {
            if (active) setHistory(r.attempts);
          })
        : (tab === 'mine' ? quizApi.mine(lang) : quizApi.browse(lang, search, page)).then((r) => {
            if (active) {
              setQuizzes(r.quizzes);
              setMore('hasMore' in r && r.hasMore === true);
            }
          });
    p.then(
      () => {
        if (active) setBusy(false);
      },
      (e) => {
        if (active) {
          // a failed request is an error state: no cards from the previous answer, no «no quizzes found»
          setQuizzes([]);
          setHistory([]);
          setMore(false);
          setError(e.message);
          setBusy(false);
        }
      },
    );
    return () => {
      active = false;
    };
  }, [tab, search, page, lang, acc.user, reload]);
  const body = (
    <>
      <ErrorText error={error} />
      {tab === 'homework' ? (
        <HomeworkList />
      ) : error ? (
        <div className="quiz-actions">
          <button
            type="button"
            className="btn ghost"
            id="quiz-catalog-retry"
            onClick={() => {
              setBusy(true);
              setError('');
              setReload((n) => n + 1);
            }}
          >
            {tt('Қайталау', 'Повторить')}
          </button>
        </div>
      ) : busy ? (
        <div className="quiz-loading">
          <Loading />
          <div className="quiz-grid" aria-hidden="true">{[0, 1, 2].map(n => <div className="card quiz-skeleton" key={n}><span /><span /><span /></div>)}</div>
        </div>
      ) : tab === 'history' ? (
        <>
          <WeakSpotsBlock />
          <h2>{tt('Соңғы нәтижелер', 'Последние результаты')}</h2>
          {history.length ? (
            history.map((a) => (
              <Link className="card quiz-stack" key={a.id} href={`/quiz/${a.quizId}/play?attempt=${a.id}`}>
                <b>{a.quizTitle || tt('Квиз', 'Квиз')}</b>
                <span>
                  {a.percentage}% ·{' '}
                  {new Date(a.createdAt).toLocaleDateString(locale(lang))}
                </span>
              </Link>
            ))
          ) : (
            <Empty icon="history">{tt('Әзірге нәтижелер жоқ.', 'Пока нет результатов.')}</Empty>
          )}
        </>
      ) : (
        <>
          <div className="quiz-grid">
            {quizzes.map((q) => (
              <Link
                className="card quiz-stack quiz-library-card"
                key={q.id}
                href={q.isDraft ? `/quiz/${q.id}/edit` : `/quiz/${q.id}`}
              >
                <span className="quiz-card-icon" aria-hidden="true"><Icon n="cards" s={22} /></span>
                <h2>{q.title}</h2>
                <p className="quiz-card-meta">{q.subject || tt('Квиз', 'Квиз')}{q.isDraft ? ` · ${tt('Жоба', 'Черновик')}` : ''}</p>
                {q.description && <p className="muted">{q.description}</p>}
                <span className="quiz-card-bottom"><span>
                  {tt(
                    `${q.questionCount} сұрақ · ${q.plays} өту`,
                    `${q.questionCount} вопросов · ${q.plays} прохождений`,
                  )}
                </span><span aria-hidden="true">→</span></span>
              </Link>
            ))}
          </div>
          {!quizzes.length && (
            <Empty icon="cards">{search ? tt('Квиз табылмады. Басқа сөзбен іздеп көріңіз.', 'Квизы не найдены. Попробуйте другое слово.') : tt('Квиз табылмады. Жаңасын жасаңыз.', 'Квизы не найдены. Создайте новый.')}</Empty>
          )}
          {tab === 'discover' && (
            <div className="quiz-actions">
              {page > 0 && (
                <button
                  className="btn ghost"
                  onClick={() => {
                    setBusy(true);
                    setPage(page - 1);
                  }}
                >
                  {tt('Алдыңғы бет', 'Предыдущая страница')}
                </button>
              )}
              {more && (
                <button
                  className="btn ghost"
                  onClick={() => {
                    setBusy(true);
                    setPage(page + 1);
                  }}
                >
                  {tt('Келесі бет', 'Следующая страница')}
                </button>
              )}
            </div>
          )}
        </>
      )}
    </>
  );
  return (
    <>
      <div className="quiz-intro">
      <header className="quiz-stack">
        <h1 className="quiz-hero-h">{tt('Біліміңді тексер', 'Проверь свои знания')}</h1>
        <p className="muted">
          {tt(
            'Өз қарқыныңмен жаттық немесе достарыңмен бірге ойна.',
            'Тренируйся в своём темпе или играй вместе с друзьями.',
          )}
        </p>
        <div className="quiz-actions">
          <Link className="btn" href="/quiz/new">
            {tt('Квиз жасау', 'Создать квиз')}
          </Link>
          <Link className="btn ghost" href="/quiz/join">
            {tt('Кодпен қосылу', 'Войти по коду')}
          </Link>
        </div>
      </header>
      <div className="quiz-start-options">
        <Link className="quiz-start-option" href="/quiz/new?ready=1">
          <span className="quiz-shortcut-icon" aria-hidden="true"><Icon n="file" s={24} /></span>
          <span className="quiz-shortcut-copy"><strong>{tt('Дайын тест', 'Готовый тест')}</strong>
          <span className="muted">Word, PDF, Excel</span></span>
          <span className="quiz-shortcut-action"><span className="sr-only">{tt('Жүктеу және таңдау', 'Загрузить и выбрать')}</span><span aria-hidden="true">›</span></span>
        </Link>
        <Link className="quiz-start-option" href="/quiz/new?notes=1">
          <span className="quiz-shortcut-icon" aria-hidden="true"><Icon n="spark" s={24} /></span>
          <span className="quiz-shortcut-copy"><strong>{tt('Конспектіден', 'Из конспекта')}</strong>
          <span className="muted">{tt('Мәтіннен сұрақтар', 'Вопросы из текста')}</span></span>
          <span className="quiz-shortcut-action"><span className="sr-only">{tt('Құрастыру', 'Составить')}</span><span aria-hidden="true">›</span></span>
        </Link>
      </div>
      </div>
      {/* the same sub-tabs and search box as the sections (Жұмыс, Іс-шаралар…) */}
      <div className="subtabs" role="tablist" aria-label={tt('Квиздер', 'Квизы')} onKeyDown={e => {
        if (e.altKey || e.ctrlKey || e.metaKey || !['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key)) return;
        const tabs = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'));
        const at = tabs.indexOf(document.activeElement as HTMLButtonElement);
        if (at < 0) return;
        const next = e.key === 'Home' ? 0 : e.key === 'End' ? tabs.length - 1 : (at + (e.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length;
        e.preventDefault(); tabs[next].focus(); tabs[next].click();
      }}>
        {[
          ['discover', 'Шолу', 'Обзор'],
          ['mine', 'Менің квиздерім', 'Мои квизы'],
          ['history', 'Тарих', 'История'],
          ...(hwOn ? [['homework', 'Тапсырмалар', 'Задания']] : []),
        ].map(([v, kk, ru]) => (
          <button
            type="button"
            role="tab"
            className="subtab"
            aria-selected={tab === v}
            aria-label={tt(kk, ru)}
            id={`quiz-tab-${v}`}
            aria-controls="quiz-catalog-panel"
            tabIndex={tab === v ? 0 : -1}
            key={v}
            onClick={() => {
              if (v === tab) return;
              setBusy(true);
              setError('');
              setTab(v);
              setPage(0);
            }}
          >
            {v === 'mine' ? tt('Менің', 'Мои') : v === 'homework' ? tt('Тапсырма', 'Задания') : tt(kk, ru)}
          </button>
        ))}
      </div>
      {tab === 'discover' && (
        <form
          className="search"
          role="search"
          onSubmit={(e) => {
            e.preventDefault();
            setBusy(true);
            setError('');
            setSearch(query);
            setPage(0);
            if (query === search && page === 0) setBusy(false);
          }}
        >
          <Icon n="search" s={18} />
          <input className="input" type="search" enterKeyHint="search" autoComplete="off" maxLength={100} value={query}
            onChange={(e) => setQuery(e.target.value)} placeholder={tt('Квиз, пән…', 'Квиз, предмет…')} aria-label={tt('Квиз іздеу', 'Поиск квиза')} />
        </form>
      )}
      <section id="quiz-catalog-panel" className="quiz-stack" role="tabpanel" tabIndex={0} aria-labelledby={`quiz-tab-${tab}`} aria-busy={tab === 'homework' ? undefined : busy}>
        {tab !== 'discover' ? <AccountGate>{body}</AccountGate> : body}
      </section>
    </>
  );
}
export function ShareQuiz({ quiz, close }: { quiz: QuizMeta; close: () => void }) {
  const { tt } = useApp();
  const [copied, setCopied] = useState(false);
  const task = useTask();
  const path = quiz.shareCode ? `/quiz/s/${quiz.shareCode}` : `/quiz/${quiz.id}`;
  const url = typeof window !== 'undefined' ? new URL(path, window.location.origin).href : path;
  return (
    <Modal title={tt('Квизбен бөлісу', 'Поделиться квизом')} close={close}>
      {quiz.visibility === 'private' || quiz.isDraft ? (
        <>
          <p>
            {tt(
              'Квиз тек сізге көрінеді. Бөлісу үшін қолжетімділікті өзгертіп, сақтаңыз.',
              'Квиз виден только вам. Для публикации измените доступ и сохраните.',
            )}
          </p>
          <Link className="btn" href={`/quiz/${quiz.id}/edit`} onClick={close}>
            {tt('Қолжетімділікті өзгерту', 'Изменить доступ')}
          </Link>
        </>
      ) : (
        <>
          <Qr text={url} />
          <label className="field">
            {tt('Сілтеме', 'Ссылка')}
            <input className="input" readOnly value={url} onFocus={(e) => e.target.select()} />
          </label>
          <button
            className="btn"
            onClick={() =>
              void task.run(async () => {
                try {
                  await navigator.clipboard.writeText(url);
                  setCopied(true);
                } catch {
                  throw new Error(
                    tt('Сілтемені белгілеп, қолмен көшіріңіз.', 'Выделите ссылку и скопируйте вручную.'),
                  );
                }
              })
            }
          >
            {copied ? tt('Көшірілді', 'Скопировано') : tt('Сілтемені көшіру', 'Копировать ссылку')}
          </button>
          <a
            className="btn ghost"
            href={`https://t.me/share/url?url=${encodeURIComponent(url)}&text=${encodeURIComponent(quiz.title)}`}
            target="_blank"
            rel="noopener noreferrer"
          >
            Telegram
          </a>
          <ErrorText error={task.error} />
        </>
      )}
    </Modal>
  );
}
export function QuizDetail({ id, share = '' }: { id: string; share?: string }) {
  const { tt, lang } = useApp();
  const [quiz, setQuiz] = useState<QuizMeta | null>(null),
    [error, setError] = useState(''),
    [sharing, setSharing] = useState(false),
    [assigning, setAssigning] = useState(false);
  const task = useTask();
  const router = useRouter();
  const acc = useAccount();
  const hwOn = !!useConfig().features.quizhw;
  useEffect(() => {
    let active = true;
    quizApi.play(id, lang, share).then(
      (r) => {
        if (active) setQuiz(r.quiz);
      },
      (e) => {
        if (active) setError(e.message);
      },
    );
    return () => {
      active = false;
    };
  }, [id, lang, share]);
  if (error) return <ErrorText error={error} />;
  if (!quiz) return <Loading />;
  return (
    <>
      <header className="quiz-stack">
        <p className="eyebrow">{quiz.subject}</p>
        <h1>{quiz.title}</h1>
        <p>{quiz.description}</p>
        <p>
          {tt(
            `${quiz.questionCount} сұрақ · әр сұраққа ${quiz.timePerQuestion} с`,
            `${quiz.questionCount} вопросов · ${quiz.timePerQuestion} с на вопрос`,
          )}
        </p>
      </header>
      <div className="quiz-actions">
        <Link className="btn" href={`/quiz/${quiz.id}/game${share ? '?share=' + encodeURIComponent(share) : ''}`}>{tt('Ойын режимі', 'Игровой режим')}</Link>
        <Link
          className="btn ghost"
          href={`/quiz/${quiz.id}/play${share ? '?share=' + encodeURIComponent(share) : ''}`}
        >
          {tt('Жаттығуды бастау', 'Начать тренировку')}
        </Link>
        <button className="btn ghost" onClick={() => setSharing(true)}>
          {tt('Бөлісу', 'Поделиться')}
        </button>
        {quiz.isMine && (
          <>
            <Link className="btn ghost" href={`/quiz/${quiz.id}/edit`}>
              {tt('Өңдеу', 'Редактировать')}
            </Link>
            <Link className="btn ghost" href={`/quiz/${quiz.id}/host`}>
              {tt('Тікелей ойын өткізу', 'Провести игру')}
            </Link>
            {hwOn && !quiz.isDraft && (
              <button type="button" className="btn ghost" onClick={() => setAssigning(true)}>
                {tt('Үй тапсырмасы ретінде беру', 'Выдать как домашнее задание')}
              </button>
            )}
          </>
        )}
        {acc.user && !acc.needsConsent && (
          <button
            className="btn ghost"
            disabled={task.busy}
            onClick={() =>
              void task.run(async () => {
                const r = await quizApi.clone(quiz.id, lang, share);
                router.push(`/quiz/${r.id}/edit`);
              })
            }
          >
            {tt('Көшірме жасау', 'Создать копию')}
          </button>
        )}
        <Link className="btn ghost" href="/quiz?tab=history">
          {tt('Нәтижелер тарихы', 'История результатов')}
        </Link>
      </div>
      <ErrorText error={task.error} />
      {quiz.questionCount > 1 && <QuizSplitLinks quiz={quiz} share={share} />}
      {sharing && <ShareQuiz quiz={quiz} close={() => setSharing(false)} />}
      {assigning && <AssignHomework quiz={quiz} close={() => setAssigning(false)} />}
    </>
  );
}
