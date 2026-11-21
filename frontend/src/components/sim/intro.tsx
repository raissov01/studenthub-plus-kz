'use client';
/* S03 «Нұсқаулық»: the form's sections and times, the rules (kk/ru with the English original), the
   «Ережелермен таныстым» checkbox that unlocks Start, and my earlier attempts. The sound and microphone checks
   (S04) belong to the IELTS Listening / Speaking slices and are shown as later steps. */
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useId, useState } from 'react';
import { useApp } from '@/components/app';
import { examApi, openAttemptOf, type FormOverview } from '@/lib/exam-api';
import { newSessionId, rememberSession } from '@/lib/sim/session';
import { Disclaimer, examName, NeedAccount, SUPPORTED_SECTIONS, useSectionName } from './common';

export function SimIntro({ formId }: { formId: number }) {
  return <NeedAccount><Intro formId={formId} /></NeedAccount>;
}

function Intro({ formId }: { formId: number }) {
  const { tt, lang } = useApp();
  const router = useRouter();
  const sec = useSectionName();
  const [data, setData] = useState<FormOverview | null>(null);
  const [error, setError] = useState('');
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [showEn, setShowEn] = useState(false);
  const cb = useId();
  useEffect(() => {
    let live = true;
    examApi.form(formId, lang).then(r => { if (live) setData(r); }, (e: Error) => { if (live) setError(e.message); });
    return () => { live = false; };
  }, [formId, lang]);

  const start = async () => {
    if (!agreed || busy) return;
    setBusy(true);
    setError('');
    const session = newSessionId();
    try {
      const r = await examApi.createAttempt(formId, session, lang);
      rememberSession(r.attempt_id, session);
      router.push(`/sim/a/${r.attempt_id}`);
    } catch (e) {
      const open = openAttemptOf(e);
      if (open) { router.push(`/sim/a/${open}`); return; }
      setError((e as Error).message);
      setBusy(false);
    }
  };

  if (error && !data) return <div className="simp"><p className="sim-err" role="alert">{error}</p></div>;
  if (!data) return <div className="simp"><p role="status">{tt('Жүктелуде…', 'Загрузка…')}</p></div>;
  const ielts = data.form.exam === 'ielts_academic';
  const rules = lang === 'ru' ? data.rules.ru : lang === 'en' ? data.rules.en : data.rules.kk;
  const open = data.attempts.find(a => a.status === 'in_progress');
  const done = data.attempts.filter(a => a.status !== 'in_progress');
  return (
    <div className="simp">
      <div>
        <span className="sim-tag">{examName(data.form.exam)}</span>
        <h1 style={{ marginTop: 8 }}>{data.form.title}</h1>
      </div>
      {ielts ? (
        <ol className="sim-steps" aria-label={tt('Дайындық қадамдары', 'Шаги подготовки')}>
          <li aria-current="step"><b>1</b>{tt('Ережелер', 'Правила')}</li>
          <li><b>2</b>{tt('Дыбыс · кейін', 'Звук · позже')}</li>
          <li><b>3</b>{tt('Микрофон · кейін', 'Микрофон · позже')}</li>
        </ol>
      ) : null}
      <ul className="sim-list" aria-label={tt('Бөлімдер', 'Разделы')}>
        {data.sections.map(s => (
          <li key={s.id} className="sim-card">
            <b>{sec(s.kind)}</b>
            <span className="sim-meta tn">
              {SUPPORTED_SECTIONS.includes(s.kind)
                ? tt(`${s.minutes} мин · ${s.questions} сұрақ`, `${s.minutes} мин · ${s.questions} вопросов`)
                : tt('Бұл бөлім жақында қосылады', 'Этот раздел появится скоро')}
              {s.break_after_sec > 0 ? ` · ${tt(`кейін ${Math.round(s.break_after_sec / 60)} мин үзіліс`, `затем перерыв ${Math.round(s.break_after_sec / 60)} мин`)}` : ''}
            </span>
          </li>
        ))}
      </ul>
      <section className="sim-rules" aria-labelledby="sim-rules-h">
        <h2 id="sim-rules-h">{tt('Ережелер', 'Правила')}</h2>
        <p>{rules}</p>
        {lang !== 'en' ? (
          <>
            <button type="button" className="sim-btn ghost" style={{ justifySelf: 'start', minHeight: 36, padding: 0 }} aria-expanded={showEn} onClick={() => setShowEn(v => !v)}>
              {tt('Ағылшынша нұсқасы', 'Английский оригинал')}
            </button>
            {showEn ? <p lang="en" className="muted">{data.rules.en}</p> : null}
          </>
        ) : null}
        <label className="sim-check" htmlFor={cb}>
          <input id={cb} type="checkbox" checked={agreed} onChange={e => setAgreed(e.target.checked)} />
          {tt('Ережелермен таныстым', 'Я ознакомился с правилами')}
        </label>
      </section>
      {error ? <p className="sim-err" role="alert">{error}</p> : null}
      <div className="sim-row">
        {open ? (
          <Link className="sim-btn" href={`/sim/a/${open.id}`}>{tt('Жалғастыру', 'Продолжить')}</Link>
        ) : (
          <button type="button" className="sim-btn" disabled={!agreed || busy} aria-disabled={!agreed || busy} onClick={start}>
            {busy ? tt('Ашылып жатыр…', 'Открывается…') : tt('Тестті бастау', 'Начать тест')}
          </button>
        )}
        <Link className="sim-btn secondary" href="/sim">{tt('Тізімге оралу', 'К списку')}</Link>
      </div>
      <p className="sim-meta">{tt('Таймер бөлім ашылғанда басталады және тоқтамайды.', 'Таймер запускается при открытии раздела и не останавливается.')}</p>
      {done.length ? (
        <section className="simp" style={{ paddingBottom: 0 }} aria-labelledby="sim-hist-h">
          <h2 id="sim-hist-h">{tt('Алдыңғы әрекеттер', 'Прошлые попытки')}</h2>
          <ul className="sim-list">
            {done.map(a => (
              <li key={a.id}>
                <Link href={`/sim/a/${a.id}/result`}>
                  {new Date(a.started_at).toLocaleDateString(lang === 'en' ? 'en-GB' : lang === 'ru' ? 'ru-RU' : 'kk-KZ')}
                  {a.score !== null ? ` · ${a.score}` : ''} · {tt('Нәтиже', 'Результат')}
                </Link>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      <Disclaimer />
    </div>
  );
}
