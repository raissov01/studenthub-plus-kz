'use client';
/* S01 «Емтихан таңдау»: published forms of live exams, a card per form with its state (new / in progress /
   completed / locked), exam filter chips, the parts that arrive later shown as «жақында», and the disclaimer. */
import Link from 'next/link';
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { Chip } from '@/components/ui';
import { examApi, type CatalogExam, type CatalogForm } from '@/lib/exam-api';
import { Disclaimer, examName, G, SUPPORTED_SECTIONS, useSectionName } from './common';

type Filter = 'all' | 'sat' | 'ielts_academic';

export function SimCatalog() {
  const { tt, lang } = useApp();
  const [exams, setExams] = useState<CatalogExam[] | null>(null);
  const [error, setError] = useState('');
  const [filter, setFilter] = useState<Filter>('all');
  useEffect(() => {
    let live = true;
    examApi.catalog(lang).then(r => { if (live) setExams(r.exams); }, (e: Error) => { if (live) setError(e.message); });
    return () => { live = false; };
  }, [lang]);
  const shown = (exams ?? []).filter(e => filter === 'all' || e.code === filter);
  return (
    <div className="simp">
      <div>
        <h1>{tt('Емтихан симуляторлары', 'Симуляторы экзаменов')}</h1>
        <p className="muted">{tt('Уақыты бар толық сынақтар: нақты емтихандағыдай тәртіп, жауаптар өздігінен сақталады.', 'Полные пробные тесты со временем: порядок как на экзамене, ответы сохраняются сами.')}</p>
      </div>
      <div className="sim-chips" role="group" aria-label={tt('Емтихан', 'Экзамен')}>
        <Chip pressed={filter === 'all'} onClick={() => setFilter('all')}>{tt('Барлығы', 'Все')}</Chip>
        <Chip pressed={filter === 'sat'} onClick={() => setFilter('sat')}>SAT</Chip>
        <Chip pressed={filter === 'ielts_academic'} onClick={() => setFilter('ielts_academic')}>IELTS Academic</Chip>
      </div>
      {error ? <p className="sim-err" role="alert">{error}</p> : null}
      {!exams && !error ? (
        <div className="sim-cards" aria-busy="true">
          <div className="sim-card" role="status">{tt('Жүктелуде…', 'Загрузка…')}</div>
        </div>
      ) : null}
      {exams && shown.every(e => e.forms.length === 0) ? <p className="sim-card off">{tt('Әзірге тест жоқ', 'Пока нет тестов')}</p> : null}
      {shown.map(e => (
        <section key={e.code} className="simp" aria-labelledby={`sim-ex-${e.code}`} style={{ paddingBottom: 0 }}>
          <h2 id={`sim-ex-${e.code}`}>{examName(e.code)}</h2>
          <div className="sim-cards">{e.forms.map(f => <FormCard key={f.id} exam={e.code} f={f} />)}</div>
        </section>
      ))}
      {filter !== 'sat' ? <SoonCard /> : null}
      <Disclaimer />
    </div>
  );
}

function FormCard({ exam, f }: { exam: string; f: CatalogForm }) {
  const { tt } = useApp();
  const sec = useSectionName();
  const minutes = f.sections.reduce((n, s) => n + s.minutes, 0);
  const questions = f.sections.reduce((n, s) => n + s.questions, 0);
  const locked = f.access === 'premium';
  return (
    <article className={'sim-card' + (locked ? ' off' : '')}>
      <span className={'sim-tag' + (f.best !== null ? ' mint' : '')}>
        {f.best !== null ? <><G n="check" s={14} />{tt('Тапсырылды', 'Пройден')}</> : examName(exam)}
      </span>
      <h3>{f.title}</h3>
      <p className="sim-meta tn">{tt(`${minutes} мин · ${questions} сұрақ`, `${minutes} мин · ${questions} вопросов`)}</p>
      <ul className="sim-secs" aria-label={tt('Бөлімдер', 'Разделы')}>
        {f.sections.map(s => {
          const soon = !SUPPORTED_SECTIONS.includes(s.kind);
          return <li key={s.id} className={soon ? 'soon' : ''}>{sec(s.kind)}{soon ? ` · ${tt('жақында', 'скоро')}` : ` · ${s.minutes} ${tt('мин', 'мин')}`}</li>;
        })}
      </ul>
      {f.open_attempt ? (
        <>
          <p className="sim-state">{tt('Жалғасуда: уақыт сервер бойынша жүріп жатыр', 'Идёт: время считается на сервере')}</p>
          <Link className="sim-btn" href={`/sim/a/${f.open_attempt}`}>{tt('Жалғастыру', 'Продолжить')}</Link>
        </>
      ) : locked ? (
        <span className="sim-btn ghost" aria-disabled="true"><G n="lock" s={18} />{tt('Premium-да ашылады', 'Откроется в Premium')}</span>
      ) : f.best !== null ? (
        <>
          <p className="sim-meta tn">{tt(`Соңғы болжам: ${f.best}`, `Последний прогноз: ${f.best}`)}</p>
          <Link className="sim-btn secondary" href={`/sim/${f.id}`}>{tt('Нәтижені ашу', 'Открыть результат')}</Link>
        </>
      ) : (
        <Link className="sim-btn secondary" href={`/sim/${f.id}`}>{tt('Бастау', 'Начать')}</Link>
      )}
    </article>
  );
}

function SoonCard() {
  const { tt } = useApp();
  const sec = useSectionName();
  return (
    <article className="sim-card off" aria-disabled="true">
      <span className="sim-tag grey">{tt('Жақында', 'Скоро')}</span>
      <h3>IELTS Academic · {tt('басқа бөлімдер', 'другие разделы')}</h3>
      <ul className="sim-secs">
        {(['listening', 'writing', 'speaking'] as const).map(k => <li key={k} className="soon">{sec(k)} · {tt('жақында', 'скоро')}</li>)}
      </ul>
      <p className="sim-meta">{tt('Тыңдалым, Жазылым және Айтылым келесі жаңартуларда қосылады.', 'Аудирование, Письмо и Говорение появятся в следующих обновлениях.')}</p>
    </article>
  );
}
