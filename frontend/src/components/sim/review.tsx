'use client';
/* S24 «Жауапты талдау»: filters (Барлығы / Қате / Белгіленген / Жауапсыз), the list of questions with their status,
   and one question replayed with my answer, the key, «Түсіндірме» and a rationale per option when the bundle has
   one. Desktop: list | detail; phone: list → detail. Opened only after the attempt is finished (403 not_finished). */
import Link from 'next/link';
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { ApiError, examApi, type AnswerValue, type ReviewItemResp, type ReviewRow } from '@/lib/exam-api';
import { cleanHtml } from '@/lib/sim/html';
import { G, MathText, NeedAccount, useSectionName } from './common';

type Filter = '' | 'wrong' | 'marked' | 'skipped';

export function SimReview({ attemptId }: { attemptId: number }) {
  return <NeedAccount><Review attemptId={attemptId} /></NeedAccount>;
}

const show = (v: AnswerValue) => (v === null || v === undefined ? '' : Array.isArray(v) ? v.join(', ') : v);

function Review({ attemptId }: { attemptId: number }) {
  const { tt, lang } = useApp();
  const sec = useSectionName();
  const [filter, setFilter] = useState<Filter>('');
  const [list, setList] = useState<{ filter: Filter; rows: ReviewRow[] } | null>(null);
  const rows = list && list.filter === filter ? list.rows : null;
  const [cur, setCur] = useState<number | null>(null);
  const [loaded, setDetail] = useState<ReviewItemResp | null>(null);
  const detail = loaded && loaded.item.id === cur ? loaded : null;
  const [error, setError] = useState('');
  const [mobileDetail, setMobileDetail] = useState(false);

  useEffect(() => {
    let live = true;
    examApi.review(attemptId, lang, filter).then(r => {
      if (!live) return;
      setList({ filter, rows: r.rows });
      setCur(c => (c !== null && r.rows.some(x => x.item_id === c) ? c : r.rows[0]?.item_id ?? null));
    }, (e: unknown) => { if (live) setError(e instanceof ApiError && e.code === 'not_finished' ? tt('Талдау сынақ аяқталған соң ашылады.', 'Разбор откроется после завершения теста.') : (e as Error).message); });
    return () => { live = false; };
  }, [attemptId, lang, filter, tt]);

  useEffect(() => {
    if (cur === null) return;
    let live = true;
    examApi.reviewItem(attemptId, cur, lang).then(d => { if (live) setDetail(d); }, (e: Error) => { if (live) setError(e.message); });
    return () => { live = false; };
  }, [attemptId, cur, lang]);

  const status = (r: ReviewRow) => (r.skipped ? ['grey', tt('Жауапсыз', 'Без ответа')] : r.ok ? ['mint', tt('Дұрыс', 'Верно')] : ['rose', tt('Қате', 'Неверно')]) as [string, string];
  const filters: [Filter, string][] = [['', tt('Барлығы', 'Все')], ['wrong', tt('Қате', 'Неверные')], ['marked', tt('Белгіленген', 'Отмеченные')], ['skipped', tt('Жауапсыз', 'Без ответа')]];

  return (
    <div className="simp">
      <div className="sim-row" style={{ justifyContent: 'space-between' }}>
        <h1>{tt('Жауаптарды талдау', 'Разбор ответов')}</h1>
        <Link className="sim-btn ghost" href={`/sim/a/${attemptId}/result`}>{tt('Нәтижеге оралу', 'К результату')}</Link>
      </div>
      <div className="sim-chips" role="group" aria-label={tt('Сүзгі', 'Фильтр')}>
        {filters.map(([k, l]) => <button key={k} type="button" className="chip" aria-pressed={filter === k} onClick={() => setFilter(k)}>{l}</button>)}
      </div>
      {error ? <p className="sim-err" role="alert">{error}</p> : null}
      <div className={'sim-rv' + (mobileDetail ? ' open' : '')}>
        <ul className="sim-rv-list" aria-label={tt('Сұрақтар', 'Вопросы')}>
          {rows === null ? <li role="status">{tt('Жүктелуде…', 'Загрузка…')}</li> : null}
          {rows?.length === 0 ? <li className="sim-meta">{tt('Бұл сүзгіде сұрақ жоқ', 'Нет вопросов для этого фильтра')}</li> : null}
          {rows?.map(r => {
            const [tone, label] = status(r);
            return (
              <li key={r.item_id}>
                <button type="button" aria-current={cur === r.item_id} onClick={() => { setCur(r.item_id); setMobileDetail(true); }}>
                  <span className="n tn">{r.number}</span>
                  <span className="grow">{sec(r.section)}{r.domain ? ` · ${r.domain}` : ''}{r.marked ? ` · ${tt('белгіленген', 'отмечен')}` : ''}</span>
                  <span className={'sim-tag ' + tone}>{r.ok && !r.skipped ? <G n="check" s={12} /> : !r.skipped ? <G n="x" s={12} /> : null}{label}</span>
                </button>
              </li>
            );
          })}
        </ul>
        {detail ? <Detail d={detail} onBack={() => setMobileDetail(false)} /> : null}
      </div>
    </div>
  );
}

function Detail({ d, onBack }: { d: ReviewItemResp; onBack: () => void }) {
  const { tt } = useApp();
  const sec = useSectionName();
  const [en, setEn] = useState(false);
  const your = d.response?.value ?? null;
  const key = d.key;
  const keyList = Array.isArray(key) ? key : key ? [key] : [];
  const yourList = Array.isArray(your) ? your : your ? [your] : [];
  const options = d.item.data.options ?? [];
  const skipped = yourList.length === 0;
  const ok = d.response?.ok === true;
  const text = en ? d.explanation.en : d.explanation.text;
  const perOption = d.explanation.options ?? null;
  return (
    <article className="sim-rv-main" aria-labelledby="sim-rv-q">
      <button type="button" className="sim-btn ghost sim-rv-back" style={{ justifySelf: 'start', minHeight: 36, padding: 0 }} onClick={onBack}><G n="left" s={18} />{tt('Тізімге', 'К списку')}</button>
      <div className="sim-row">
        <span className="sim-tag tn" id="sim-rv-q">{tt(`${d.item.number}-сұрақ`, `Вопрос ${d.item.number}`)}</span>
        <span className="sim-tag grey">{sec(d.section)}</span>
        {d.response?.marked ? <span className="sim-tag peach"><G n="flag" s={12} />{tt('Белгіленген еді', 'Был отмечен')}</span> : null}
        <span className={'sim-tag ' + (skipped ? 'grey' : ok ? 'mint' : 'rose')}>{skipped ? tt('Жауапсыз', 'Без ответа') : ok ? tt('Дұрыс', 'Верно') : tt('Қате', 'Неверно')}</span>
        {d.response?.time_spent_ms ? <span className="sim-meta tn">{tt(`${Math.round(d.response.time_spent_ms / 1000)} сек`, `${Math.round(d.response.time_spent_ms / 1000)} с`)}</span> : null}
      </div>
      {d.stimulus?.body_html ? <div className="sim-meta" lang="en" dangerouslySetInnerHTML={{ __html: cleanHtml(d.stimulus.body_html) }} /> : null}
      {d.instructions ? <p className="sim-meta" lang="en">{d.instructions}</p> : null}
      <p lang="en" style={{ fontWeight: 500 }}><MathText text={d.item.stem} /></p>
      {options.length ? (
        <ul className="sim-list" lang="en">
          {options.map(o => {
            const isKey = keyList.includes(o.id), mine = yourList.includes(o.id);
            const cls = isKey ? 'ok' : mine ? 'bad' : '';
            return (
              <li key={o.id} className={'sim-opt ' + cls}>
                <span className="l">{o.id}</span><span><MathText text={o.text} /></span>
                {isKey ? <span className="note"><G n="check" s={14} /> {tt('Дұрыс жауап', 'Верный ответ')}{mine ? ` · ${tt('сенің жауабың', 'твой ответ')}` : ''}</span>
                  : mine ? <span className="note"><G n="x" s={14} /> {tt('Сенің жауабың', 'Твой ответ')}</span> : null}
              </li>
            );
          })}
        </ul>
      ) : (
        <div className="sim-list">
          <p className={'sim-opt ' + (skipped ? '' : ok ? 'ok' : 'bad')}>{tt('Сенің жауабың', 'Твой ответ')}: <b className="tn" lang="en">{show(your) || '—'}</b></p>
          <p className="sim-opt ok">{tt('Дұрыс жауап', 'Верный ответ')}: <b className="tn" lang="en">{show(key)}</b></p>
        </div>
      )}
      <section className="sim-expl" aria-labelledby="sim-ex-h">
        <div className="sim-row" style={{ justifyContent: 'space-between' }}>
          <h3 id="sim-ex-h">{tt('Түсіндірме', 'Объяснение')}</h3>
          {d.explanation.lang !== 'en' && d.explanation.en ? <button type="button" className="chip" aria-pressed={en} onClick={() => setEn(v => !v)}>EN</button> : null}
        </div>
        {text ? <p lang={en ? 'en' : undefined}><MathText text={text} /></p> : <p className="sim-meta">{tt('Түсіндірме дайындалуда', 'Объяснение готовится')}</p>}
        {perOption ? (
          <details>
            <summary>{tt('Әр нұсқаның түсіндірмесін ашу', 'Открыть объяснение каждого варианта')}</summary>
            <ul className="sim-list" style={{ marginTop: 8 }}>{Object.entries(perOption).map(([k, v]) => <li key={k}><b>{k}</b> — <MathText text={String(v)} /></li>)}</ul>
          </details>
        ) : null}
      </section>
    </article>
  );
}
