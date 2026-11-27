'use client';
/* «Кітаптан сұра»: questions answered only from this book, every claim with its page (a citation opens the page), and
   study outputs from a page range: «Конспект», «Карточкалар» (into the book's deck, like the reader's «Карточка жаса»)
   and «Тест». A book that is not indexed yet is prepared on the first request: the panel shows the progress and asks
   again by itself. Used in the reader (library books) and in «Менің кітаптарым» (own uploads). */
import { useCallback, useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { useAccount } from '@/lib/account';
import { ask, bookState, study, ApiError } from './api';
import { addCards, clampRange, pageLabel, progress, type Answer, type BookRef, type BookState, type Cite, type Study, type StudyKind } from './logic';
import './notebook.css';

type Tab = 'ask' | StudyKind;
interface Turn { q: string; a: Answer }

export function AskPanel({ book, name, pages, page, onCite }: {
  book: BookRef; name: string; pages: number; page: number; onCite: (c: Cite) => void;
}) {
  const { tt, lang, toast, update, go } = useApp();
  const acc = useAccount();
  const [tab, setTab] = useState<Tab>('ask');
  const [q, setQ] = useState('');
  const [turns, setTurns] = useState<Turn[]>([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [indexing, setIndexing] = useState<BookState | null>(null);
  const [wanted, setRange] = useState<[number, number]>(() => clampRange(page, page + 9, pages));
  /** inside the book once its page count is known (the reader learns it after the panel may have opened) */
  const range = pages ? clampRange(wanted[0], wanted[1], pages) : wanted;
  const [result, setResult] = useState<Study | null>(null);
  const [picked, setPicked] = useState<Record<number, number>>({});
  const live = useRef(true);
  useEffect(() => { live.current = true; return () => { live.current = false; }; }, []);

  /** wait for the book to be indexed (polling its state), then run again */
  const waitReady = useCallback(async (s: BookState) => {
    let cur = s;
    setIndexing(cur);
    while (live.current && cur.status !== 'ready' && cur.status !== 'failed') {
      await new Promise(r => setTimeout(r, 2500));
      try { cur = await bookState(book, lang); } catch { /* a blip: keep polling */ }
      if (live.current) setIndexing(cur);
    }
    if (live.current) setIndexing(null);
    return cur.status === 'ready';
  }, [book, lang]);

  const fail = (e: unknown) => setErr(e instanceof ApiError ? e.message : tt('Болмады. Кейінірек қайталаңыз.', 'Не получилось. Попробуйте позже.'));

  const runAsk = async (question: string) => {
    if (busy) return;
    setBusy(true); setErr('');
    try {
      for (let i = 0; i < 2; i++) {
        const r = await ask(book, question, lang);
        if (r.kind === 'answer') { if (live.current) { setTurns(t => [...t, { q: question, a: r.answer }]); setQ(''); } return; }
        if (!(await waitReady(r.state))) { setErr(tt('Кітапты дайындау мүмкін болмады.', 'Не удалось подготовить книгу.')); return; }
      }
    } catch (e) { fail(e); } finally { if (live.current) setBusy(false); }
  };

  const runStudy = async (kind: StudyKind) => {
    if (busy) return;
    setBusy(true); setErr(''); setResult(null); setPicked({});
    try {
      for (let i = 0; i < 2; i++) {
        const r = await study(book, kind, range[0], range[1], lang);
        if (r.kind === 'study') { if (live.current) setResult(r.study); return; }
        if (!(await waitReady(r.state))) { setErr(tt('Кітапты дайындау мүмкін болмады.', 'Не удалось подготовить книгу.')); return; }
      }
    } catch (e) { fail(e); } finally { if (live.current) setBusy(false); }
  };

  const saveCards = () => {
    if (!result?.cards?.length) return;
    let n = 0;
    update(s => { n = addCards(s.decks, book, name, result.cards!, p => `${name}, ${pageLabel(tt, p)}`); });
    toast(n ? tt(`${n} карточка «Карточкалар» бөліміне қосылды`, `Добавлено карточек: ${n}`) : tt('Бұл карточкалар бұрын қосылған', 'Эти карточки уже добавлены'));
  };

  const citeBtn = (c: Cite, key: string | number) => (
    <button key={key} type="button" className="nb-cite" onClick={() => onCite(c)} aria-label={tt(`${c.page}-бетті ашу`, `Открыть страницу ${c.page}`)}>
      {pageLabel(tt, c.page)}
    </button>
  );

  if (acc.loaded && !acc.user) {
    return (
      <div className="nb" id="nbPanel">
        <p className="small muted">{tt('«Кітаптан сұра» — аккаунтқа кірген студентке. ИИ тек осы кітаптан жауап береді және бетін көрсетеді.', '«Спросить у книги» — для вошедших студентов. ИИ отвечает только по этой книге и показывает страницу.')}</p>
        <button className="btn" type="button" onClick={() => go('profile')}>{tt('Кіру', 'Войти')}</button>
      </div>
    );
  }

  return (
    <div className="nb" id="nbPanel">
      <div className="seg nb-tabs" role="tablist" aria-label={tt('Кітаптан сұра', 'Спросить у книги')}>
        {([['ask', tt('Сұрақ', 'Вопрос')], ['summary', tt('Конспект', 'Конспект')], ['cards', tt('Карточкалар', 'Карточки')], ['quiz', tt('Тест', 'Тест')]] as [Tab, string][]).map(([k, label]) => (
          <button key={k} type="button" role="tab" id={`nbTab-${k}`} aria-selected={tab === k} onClick={() => { setTab(k); setErr(''); }}>{label}</button>
        ))}
      </div>

      {indexing ? (
        <div className="nb-indexing" role="status" id="nbIndexing">
          <p>{tt('Кітап алғаш рет дайындалып жатыр: беттері оқылып, іздеуге қосылады. Бір-екі минут.', 'Книга готовится впервые: страницы читаются и добавляются в поиск. Минута-две.')}</p>
          <div className="nb-bar"><i style={{ width: `${Math.round(progress(indexing) * 100)}%` }} /></div>
          {indexing.pages ? <small className="muted num">{tt(`${indexing.donePages} / ${indexing.pages} бет`, `${indexing.donePages} / ${indexing.pages} стр.`)}</small> : null}
        </div>
      ) : null}

      {tab === 'ask' ? (
        <>
          <p className="small muted">{tt('Жауап тек осы кітаптан, әр сөйлемнен кейін беті көрсетіледі. Кітапта жоқ болса — «Бұл кітапта жоқ» дейді.', 'Ответ только по этой книге, после каждого утверждения — страница. Если в книге нет — так и скажет.')}</p>
          <div className="nb-turns" aria-live="polite">
            {turns.map((t, i) => (
              <div key={i} className="nb-turn">
                <p className="nb-q">{t.q}</p>
                <div className={'nb-answer' + (t.a.found ? '' : ' nb-none')} data-found={t.a.found ? '1' : '0'}>
                  {t.a.segments.map((s, j) => (s.cite ? citeBtn(s.cite, j) : <span key={j}>{s.text}</span>))}
                </div>
                {t.a.found && t.a.citations.length ? (
                  <details className="nb-src"><summary>{tt(`Дереккөз: ${t.a.citations.length} бет`, `Источники: страниц ${t.a.citations.length}`)}</summary>
                    {t.a.citations.map((c, j) => (
                      <button key={j} type="button" className="nb-srcitem" onClick={() => onCite(c)}><small>{pageLabel(tt, c.page)}</small><span>{c.snippet}</span></button>
                    ))}
                  </details>
                ) : null}
              </div>
            ))}
          </div>
          <form className="nb-form" onSubmit={e => { e.preventDefault(); const v = q.trim(); if (v) void runAsk(v); }}>
            <textarea id="nbQ" className="input" rows={2} maxLength={1000} value={q} onChange={e => setQ(e.target.value)}
              placeholder={tt('Кітап туралы сұрақ', 'Вопрос по книге')} aria-label={tt('Кітап туралы сұрақ', 'Вопрос по книге')}
              onKeyDown={e => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); const v = q.trim(); if (v) void runAsk(v); } }} />
            <button className="btn" type="submit" id="nbAsk" disabled={busy || !q.trim()}>{busy && !indexing ? tt('Ойланып жатыр…', 'Думаю…') : tt('Сұрау', 'Спросить')}</button>
          </form>
        </>
      ) : (
        <>
          <div className="nb-range">
            <label htmlFor="nbFrom">{tt('Беттер', 'Страницы')}</label>
            <input id="nbFrom" className="input num" type="number" inputMode="numeric" min={1} max={pages || undefined} value={range[0]}
              onChange={e => setRange(() => clampRange(Number(e.target.value), Math.max(range[1], Number(e.target.value)), pages))} aria-label={tt('Бастапқы бет', 'С страницы')} />
            <span aria-hidden="true">–</span>
            <input id="nbTo" className="input num" type="number" inputMode="numeric" min={1} max={pages || undefined} value={range[1]}
              onChange={e => setRange(() => clampRange(range[0], Number(e.target.value), pages))} aria-label={tt('Соңғы бет', 'По страницу')} />
            <button className="btn" type="button" id="nbMake" disabled={busy} onClick={() => void runStudy(tab)}>
              {busy && !indexing ? tt('Жасалып жатыр…', 'Готовим…') : tab === 'summary' ? tt('Конспект жасау', 'Сделать конспект') : tab === 'cards' ? tt('Карточка жасау', 'Сделать карточки') : tt('Тест жасау', 'Сделать тест')}
            </button>
          </div>
          <p className="small muted">{tt('Бір ретте 30 бетке дейін. Әр тармақтың беті көрсетіледі, кітапта жоқ нәрсе қосылмайды.', 'До 30 страниц за раз. У каждого пункта — страница, ничего сверх книги не добавляется.')}</p>
          {result && result.kind === tab ? (
            <div className="nb-result" id="nbResult">
              {!result.found ? <p className="nb-none">{result.message || tt('Бұл беттерде жоқ.', 'На этих страницах этого нет.')}</p> : null}
              {result.title ? <h3>{result.title}</h3> : null}
              {result.points?.length ? (
                <ul className="nb-points">{result.points.map((p, i) => <li key={i}>{p.text} {citeBtn({ book, page: p.page }, 'c')}</li>)}</ul>
              ) : null}
              {result.cards?.length ? (
                <>
                  <ul className="nb-cards">{result.cards.map((c, i) => <li key={i}><b>{c.q}</b><span>{c.a}</span>{citeBtn({ book, page: c.page }, 'c')}</li>)}</ul>
                  <button className="btn" type="button" id="nbSaveCards" onClick={saveCards}>{tt('«Карточкалар» бөліміне қосу', 'Добавить в «Карточки»')}</button>
                </>
              ) : null}
              {result.questions?.length ? (
                <ol className="nb-quiz">
                  {result.questions.map((x, i) => {
                    const chosen = picked[i];
                    return (
                      <li key={i}>
                        <p>{x.q}</p>
                        <div className="nb-opts" role="group" aria-label={x.q}>
                          {x.options.map((o, j) => (
                            <button key={j} type="button" disabled={chosen !== undefined} aria-pressed={chosen === j}
                              data-state={chosen === undefined ? '' : j === x.answer ? 'right' : chosen === j ? 'wrong' : ''}
                              onClick={() => setPicked(p => ({ ...p, [i]: j }))}>{o}</button>
                          ))}
                        </div>
                        {chosen !== undefined ? (
                          <p className="small" role="status">{chosen === x.answer ? tt('Дұрыс.', 'Верно.') : tt('Қате.', 'Неверно.')} {x.explain} {citeBtn({ book, page: x.page }, 'c')}</p>
                        ) : null}
                      </li>
                    );
                  })}
                </ol>
              ) : null}
            </div>
          ) : null}
        </>
      )}
      {err ? <p className="nb-err" role="alert">{err}</p> : null}
    </div>
  );
}
