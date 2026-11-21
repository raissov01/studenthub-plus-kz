'use client';
/* S22 «Нәтиже»: the overall score and each section, every number labelled «болжам». Until the scale tables of a later
   slice exist the server sends raw/max only; a scaled score with its range band shows as soon as it is there. Domain
   bars under 70 % use the warn colour and say so in text. Then S24 «Жауаптарды талдау». */
import Link from 'next/link';
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { ApiError, examApi, type ResultResp, type Score } from '@/lib/exam-api';
import { Disclaimer, examName, NeedAccount, useSectionName } from './common';

export function SimResult({ attemptId }: { attemptId: number }) {
  return <NeedAccount><Result attemptId={attemptId} /></NeedAccount>;
}

function Result({ attemptId }: { attemptId: number }) {
  const { tt, lang } = useApp();
  const sec = useSectionName();
  const [r, setR] = useState<ResultResp | null>(null);
  const [error, setError] = useState('');
  const [inProgress, setInProgress] = useState(false);
  useEffect(() => {
    let live = true;
    examApi.result(attemptId, lang).then(x => { if (live) setR(x); }, (e: unknown) => {
      if (!live) return;
      if (e instanceof ApiError && e.code === 'not_finished') setInProgress(true);
      else setError((e as Error).message);
    });
    return () => { live = false; };
  }, [attemptId, lang]);

  if (inProgress)
    return (
      <div className="simp">
        <p>{tt('Сынақ әлі аяқталмаған.', 'Тест ещё не завершён.')}</p>
        <Link className="sim-btn" href={`/sim/a/${attemptId}`}>{tt('Жалғастыру', 'Продолжить')}</Link>
      </div>
    );
  if (error) return <div className="simp"><p className="sim-err" role="alert">{error}</p></div>;
  if (!r) return <div className="simp"><p role="status">{tt('Жүктелуде…', 'Загрузка…')}</p></div>;

  const sat = r.exam === 'sat';
  const ov = r.overall;
  const totalRaw = r.scores.reduce((n, s) => n + (s.raw ?? 0), 0), totalMax = r.scores.reduce((n, s) => n + (s.raw_max ?? 0), 0);
  const fmt = (n: number) => new Intl.NumberFormat(lang === 'en' ? 'en-GB' : 'ru-RU', { maximumFractionDigits: 1 }).format(n);
  const date = new Date(r.attempt.finished_at ?? r.attempt.started_at);
  const minutes = r.attempt.finished_at ? Math.round((Date.parse(r.attempt.finished_at) - Date.parse(r.attempt.started_at)) / 60000) : null;
  const domains = r.scores.flatMap(s => (s.domains ?? []).map(d => ({ ...d, section: s.section })));
  return (
    <div className="simp">
      <p className="sim-row">
        <span className="sim-tag">{examName(r.exam)} · {r.attempt.form_title}</span>
        <span className="sim-meta tn">{date.toLocaleDateString(lang === 'en' ? 'en-GB' : lang === 'ru' ? 'ru-RU' : 'kk-KZ')}{minutes !== null ? ` · ${tt(`${minutes} мин`, `${minutes} мин`)}` : ''}</span>
      </p>
      <section className="sim-hero" aria-labelledby="sim-total-h">
        <h2 id="sim-total-h" className="sim-meta" style={{ fontFamily: 'inherit', fontWeight: 500 }}>{tt('Жалпы балл · болжам', 'Общий балл · прогноз')}</h2>
        {ov?.scaled != null ? (
          <>
            <p className="sim-score"><b>{fmt(ov.scaled)}</b><span>/ {sat ? 1600 : 9}</span></p>
            <Range s={ov} min={sat ? 400 : 0} max={sat ? 1600 : 9} />
          </>
        ) : (
          <p className="sim-score"><b>{fmt(totalRaw)}</b><span>/ {fmt(totalMax)} {tt('дұрыс', 'верно')}</span></p>
        )}
        <p className="sim-meta">
          {ov?.scaled != null
            ? tt('SIVA кестелері бойынша болжам, ресми балл емес. Нақты нәтиже аралықтан тыс болуы мүмкін.', 'Прогноз по таблицам SIVA, не официальный балл. Реальный результат может выйти за диапазон.')
            : tt('Шкалаға аудару кестесі әлі жоқ, сондықтан дұрыс жауап саны көрсетілді. Бұл — ресми балл емес, болжам.', 'Таблицы перевода в шкалу пока нет, поэтому показано число верных ответов. Это не официальный балл, а прогноз.')}
        </p>
      </section>
      <div className="sim-secgrid">
        {r.scores.map(s => (
          <section key={s.section + s.source} className="sim-hero" aria-label={sec(s.section)}>
            <h3 className="sim-meta" style={{ fontFamily: 'inherit', fontWeight: 500 }}>{sec(s.section)} · {tt('болжам', 'прогноз')}</h3>
            {s.scaled != null ? (
              <>
                <p className="sim-score"><b style={{ fontSize: 40 }}>{fmt(s.scaled)}</b><span>/ {sat ? 800 : 9}</span></p>
                {s.scaled_low != null && s.scaled_high != null ? <p style={{ color: 'var(--primary)', fontWeight: 600 }} className="tn">{tt(`аралық ${fmt(s.scaled_low)}–${fmt(s.scaled_high)}`, `диапазон ${fmt(s.scaled_low)}–${fmt(s.scaled_high)}`)}</p> : null}
              </>
            ) : null}
            <p className={s.scaled != null ? 'sim-meta tn' : 'sim-score'}>
              {s.scaled != null ? tt(`${fmt(s.raw ?? 0)} / ${fmt(s.raw_max ?? 0)} дұрыс`, `${fmt(s.raw ?? 0)} / ${fmt(s.raw_max ?? 0)} верно`) : <><b style={{ fontSize: 40 }}>{fmt(s.raw ?? 0)}</b><span>/ {fmt(s.raw_max ?? 0)} {tt('дұрыс', 'верно')}</span></>}
            </p>
            {s.status === 'pending' ? <span className="sim-tag peach">{tt('Бағалануда', 'Оценивается')}</span> : null}
          </section>
        ))}
      </div>
      {domains.length ? (
        <section className="sim-dom" aria-labelledby="sim-dom-h">
          <h2 id="sim-dom-h">{tt('Тақырыптар бойынша', 'По темам')}</h2>
          <ul>
            {domains.map(d => {
              const pct = d.total ? d.correct / d.total : 0;
              const low = pct < 0.7;
              return (
                <li key={d.section + d.domain} className={'sim-bar' + (low ? ' low' : '')}>
                  <div><span>{d.domain || sec(d.section)}</span><b className="tn">{d.correct} / {d.total}{low ? <span className="sr"> — {tt('70%-дан төмен', 'ниже 70%')}</span> : null}</b></div>
                  <span className="track" aria-hidden="true"><i style={{ width: `${Math.round(pct * 100)}%` }} /></span>
                </li>
              );
            })}
          </ul>
          <p className="sim-meta">{tt('Қызыл жолақ — 70%-дан төмен тақырып. Осы тақырыптар бойынша жаттығу жинағы ұсынылады.', 'Красная полоса — тема ниже 70%. По этим темам стоит потренироваться.')}</p>
        </section>
      ) : null}
      {r.attempt.late_sync_accepted ? (
        <p className="sim-meta tn">{tt(`${r.attempt.late_sync_accepted} жауап уақыт біткен соң жеткізілді (офлайн кезде уақытында берілген) және есептелді.`, `${r.attempt.late_sync_accepted} ответов доставлено после окончания времени (даны вовремя без интернета) и засчитано.`)}</p>
      ) : null}
      <div className="sim-row">
        <Link className="sim-btn" href={`/sim/a/${attemptId}/review`}>{tt('Жауаптарды талдау', 'Разбор ответов')}</Link>
        <Link className="sim-btn secondary" href={`/sim/${r.attempt.form_id}`}>{tt('Қайта тапсыру', 'Пройти снова')}</Link>
      </div>
      <Disclaimer />
    </div>
  );
}

function Range({ s, min, max }: { s: Score; min: number; max: number }) {
  const { tt } = useApp();
  if (s.scaled == null) return null;
  const at = (v: number) => `${((Math.min(max, Math.max(min, v)) - min) / (max - min)) * 100}%`;
  const lo = s.scaled_low ?? s.scaled, hi = s.scaled_high ?? s.scaled;
  return (
    <div>
      <div className="sim-range" role="img" aria-label={tt(`Ықтимал аралық: ${lo}–${hi}`, `Вероятный диапазон: ${lo}–${hi}`)}>
        <i style={{ left: at(lo), width: `calc(${at(hi)} - ${at(lo)})` }} />
        <em style={{ left: at(s.scaled) }} />
      </div>
      <p className="sim-row sim-meta tn" style={{ justifyContent: 'space-between', marginTop: 6 }}>
        <span>{min}</span><b style={{ color: 'var(--primary)' }}>{tt(`Ықтимал аралық: ${lo}–${hi}`, `Вероятный диапазон: ${lo}–${hi}`)}</b><span>{max}</span>
      </p>
    </div>
  );
}
