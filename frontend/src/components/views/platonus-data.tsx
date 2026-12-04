'use client';
/* «Platonus» tab of «Бағалар» (Оқу): what the student's university account holds, from the cached snapshots of
   GET /api/me/platonus/data (a daily and a per-semester sync on the server; «Жаңарту» asks for one now). GPA tiles,
   transcript, exams, current gradebook, individual plan and academic calendar, plus the certificate flow.
   No class timetable here: KATU does not keep it in Platonus. Loaded in the browser only (static shell). */
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Empty, Icon } from '@/components/ui';
import { PlatonusConnectSheet } from '@/components/views/platonus-signin';
import { CertificateSection } from '@/components/views/platonus-cert';
import { GradebookTerms } from '@/components/views/gradebook';
import { SubjectName, SubjectNamesProvider } from '@/components/views/subject-name';
import { ServicesCatalog } from '@/components/views/platonus-services';
import type { PltService } from '@/lib/platonus-view';
import { ErrorLine, ErrorState, Loading, SignInCard, almatyWall, errKind, errText, hasAccount } from '@/components/views/common';
import { ApiError, refreshMe, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { getPlatonusData, syncPlatonus, usePlatonusData } from '@/lib/platonus-data';
import { termText } from '@/components/views/grades-help';
import { gpaTiles, newestFetch, shapeTranscript, upcomingEvents, type CalendarEvent, type Exam, type PlatonusData, type ShapedTerm } from '@/lib/platonus-view';

const pad = (n: number) => String(n).padStart(2, '0');
/** an API instant as Almaty wall time, «23.11.2026 14:05» */
export const stamp = (iso: string) => { const d = almatyWall(iso); return `${pad(d.getDate())}.${pad(d.getMonth() + 1)}.${d.getFullYear()} ${pad(d.getHours())}:${pad(d.getMinutes())}`; };
const day = (ymd: string) => `${ymd.slice(8, 10)}.${ymd.slice(5, 7)}.${ymd.slice(0, 4)}`;
const num = (x: number) => (Number.isInteger(x) ? String(x) : x.toFixed(2));
const todayAlmaty = () => { const d = almatyWall(new Date().toISOString()); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; };

/** the age of one section's own snapshot: a kind that failed to refresh keeps its old date here */
function Sec({ id, title, hint, at, children }: { id: string; title: string; hint?: string; at?: string; children: ReactNode }) {
  const { tt } = useApp();
  return (
    <section className="section" id={id} aria-labelledby={`${id}H`}>
      <div className="section-head"><h2 id={`${id}H`}>{title}</h2>{at ? <span className="tiny muted num" id={`${id}At`}>{tt('Жаңартылған', 'Обновлено')}: {stamp(at)}</span> : null}</div>
      {hint ? <p className="small muted plt-hint">{hint}</p> : null}
      {children}
    </section>
  );
}

export function PlatonusScreen() {
  const { tt, lang, go } = useApp();
  const cfg = useConfig();
  const acc = useAccount();
  const { data, loading, error, reload } = usePlatonusData(lang);
  // what Platonus told the server (course, institute) lands in the device profile where it is empty, so «sync with
  // account» later cannot overwrite it with blanks; the account is re-read once the data is here
  const linked = data?.status === 'active' || data?.status === 'expired';
  useEffect(() => { if (linked) void refreshMe(); }, [linked]);
  if (!cfg.platonusConnect) return <Empty icon="search">{tt('Platonus байланысы қосылмаған.', 'Подключение Platonus не включено.')}</Empty>;
  if (!acc.loaded) return <Loading />;
  if (!hasAccount(acc)) return <SignInCard text={tt('Platonus деректерін көру үшін аккаунтқа кіріңіз.', 'Войдите, чтобы увидеть данные Platonus.')} />;
  if (loading) return <Loading />;
  if (error && !data) return error.status === 404
    ? <Empty icon="search">{tt('Platonus байланысы қосылмаған.', 'Подключение Platonus не включено.')}</Empty>
    : <ErrorState kind={errKind(error)} err={error.message} retry={reload} />;
  if (!data) return null;
  if (data.status === 'none') {
    return (
      <section className="section" id="pltOff">
        <div className="card">
          <b>{tt('Platonus қосылмаған', 'Platonus не подключён')}</b>
          <p className="small">{tt('Platonus-ты қосыңыз: бағалар, транскрипт, емтихандар және анықтама осында шығады.', 'Подключите Platonus: оценки, транскрипт, экзамены и справка появятся здесь.')}</p>
          <button className="btn" type="button" id="pltConnect" onClick={() => go('settings')}>{tt('Platonus-ты қосу', 'Подключить Platonus')}</button>
        </div>
      </section>
    );
  }
  return <Connected data={data} reload={reload} />;
}

function Connected({ data, reload }: { data: PlatonusData; reload: () => void }) {
  const { tt, lang, go, toast } = useApp();
  const expired = data.status === 'expired';
  const [syncing, setSyncing] = useState(false);
  const [err, setErr] = useState('');
  const started = useRef(0);
  const running = data.sync.running;
  const hasData = Object.keys(data.data).length > 0;
  const first = !hasData && !expired;

  // while a refresh (or the first import) runs, look at the data every 3 s, at most a minute
  useEffect(() => {
    if (!syncing && !(running && !expired)) return;
    if (!started.current) started.current = Date.now();
    const t = setInterval(() => {
      if (Date.now() - started.current > 60_000) { clearInterval(t); started.current = 0; setSyncing(false); return; }
      void getPlatonusData(lang).then(d => { if (!d.sync.running && Date.now() - started.current >= 2500) { started.current = 0; setSyncing(false); } reload(); }, () => {});
    }, 3000);
    return () => clearInterval(t);
  }, [syncing, running, expired, lang, reload]);

  const refresh = async () => {
    setErr(''); setSyncing(true); started.current = Date.now();
    try { await syncPlatonus(lang); toast(tt('Жаңартылуда…', 'Обновляем…')); }
    catch (e) {
      setSyncing(false); started.current = 0;
      if (e instanceof ApiError && e.code === 'platonus_expired') reload();
      setErr(e instanceof ApiError && e.status === 429
        ? tt('Жаңартуды 10 минутта бір рет қана жасауға болады. ', 'Обновлять можно раз в 10 минут. ') + (e.message || '')
        : errText(e, tt('Болмады', 'Не получилось')));
    }
  };

  const card = data.data.card?.data;
  const tr = shapeTranscript(data.data.transcript?.data);
  const exams = data.data.exams?.data.exams ?? [];
  const gradebook = data.data.gradebook?.data;
  const iup = (data.data.iup?.data.periods ?? []).filter(p => p.subjects.length > 0);
  const events = upcomingEvents(data.data.calendar?.data.events, todayAlmaty());
  const last = newestFetch(data);

  return (
    <SubjectNamesProvider names={data.data.names?.data}>
      <section className="section plt-bar" id="pltBar">
        {expired ? (
          <div className="card" id="pltExpired" role="alert">
            <div className="card-row">
              <div style={{ flex: 1, minWidth: 0 }}>
                <b>{tt('Platonus сессиясы аяқталды', 'Сессия Platonus истекла')}</b>
                <p className="small">{tt('Төменде соңғы сақталған деректер. Жаңарту үшін Platonus-қа қайта кіріңіз.', 'Ниже последние сохранённые данные. Чтобы обновить, войдите в Platonus снова.')}</p>
              </div>
              <span className="badge b-sun">{tt('аяқталды', 'истекла')}</span>
            </div>
            <button className="btn" type="button" id="pltRelogin" onClick={() => go('settings')}>{tt('Қайта кіру', 'Войти снова')}</button>
          </div>
        ) : null}
        <div className="card-row plt-updated">
          <p className="small" style={{ flex: 1, minWidth: 0 }} id="pltLast" role="status">
            {last ? <>{tt('Соңғы жаңарту', 'Последнее обновление')}: <span className="num">{stamp(last)}</span></> : tt('Деректер әлі жүктелмеген', 'Данные ещё не загружены')}
          </p>
          {expired ? null : (
            <button className="btn secondary" type="button" id="pltSync" disabled={syncing} onClick={refresh}>
              <Icon n="sync" s={18} /> {syncing ? tt('Жаңартылуда…', 'Обновляем…') : tt('Жаңарту', 'Обновить')}
            </button>
          )}
        </div>
        <ErrorLine err={err} />
        {first ? <p className="muted small" role="status">{tt('Platonus-тан деректер алынып жатыр, бір минутқа дейін созылады.', 'Данные загружаются из Platonus, это до минуты.')}</p> : null}
      </section>

      {card || tr ? (
        <Sec id="pltGpa" title="GPA" at={data.data.transcript?.fetchedAt} hint={`${termText('gpa', tt).text} ${tt('Негізгісі — академиялық GPA: ол оқу бағаларыңыздан есептеледі.', 'Главный — академический GPA: он считается по вашим учебным оценкам.')}`}>
          <div className="plt-tiles">
            {gpaTiles(card).map(t => (
              <div key={t.key} className="plt-tile" data-tile={t.key}>
                <span className="eyebrow">{t.key === 'academic' ? tt('Академиялық', 'Академический') : t.key === 'integral' ? tt('Интегралдық', 'Интегральный') : t.key === 'scientific' ? tt('Ғылыми', 'Научный') : tt('Әлеуметтік', 'Социальный')}</span>
                <b className="plt-num num">{t.v ? t.v.toFixed(2) : '—'}</b>
              </div>
            ))}
            {tr ? <div className="plt-tile" data-tile="transcript"><span className="eyebrow">{tt('Транскрипт GPA', 'GPA по транскрипту')}</span><b className="plt-num num">{tr.gpa ? tr.gpa.toFixed(2) : '—'}</b></div> : null}
          </div>
          {tr ? (
            <p className="small plt-facts" id="pltFacts">
              <span>{tt('Жиналған кредит', 'Набрано кредитов')}: <b className="num">{num(tr.creditsEarned)}</b> / {num(tr.creditsTotal)}</span>{' · '}
              <span>ECTS: <b className="num">{num(tr.ectsEarned)}</b> / {num(tr.ectsTotal)}</span>{' · '}
              <span>{tt('Курс', 'Курс')}: <b className="num">{tr.currentCourse || '—'}</b></span>
            </p>
          ) : null}
        </Sec>
      ) : null}

      {tr && tr.terms.length ? (
        <Sec id="pltTranscript" at={data.data.transcript?.fetchedAt} title={tt('Транскрипт', 'Транскрипт')} hint={termText('transcript', tt).text}>
          <div className="plt-terms">{tr.terms.map((t, i) => <Term key={`${t.course}-${t.sequence}-${i}`} t={t} open={t.state === 'current'} />)}</div>
        </Sec>
      ) : null}

      <Sec id="pltExams" at={data.data.exams?.fetchedAt} title={tt('Емтихан кестесі', 'Расписание экзаменов')}>
        {exams.length ? <ul className="plt-list">{exams.map((e, i) => <ExamRow key={i} e={e} />)}</ul>
          : <p className="muted small" id="pltExamsEmpty">{tt('Емтихандар әлі қойылмаған', 'Экзамены ещё не назначены')}</p>}
      </Sec>

      {gradebook && gradebook.subjects.length ? (
        <Sec id="pltBook" at={data.data.gradebook?.fetchedAt} title={tt('Журнал', 'Журнал')}>
          <GradebookTerms book={gradebook} events={data.data.calendar?.data.events} />
        </Sec>
      ) : null}

      {iup.length ? (
        <Sec id="pltIup" at={data.data.iup?.fetchedAt} title={tt('Жеке оқу жоспары (ЖОЖ)', 'Индивидуальный учебный план')}>
          <div className="plt-terms">{iup.map((p, i) => (
            <details key={i} className="plt-term">
              <summary><b>{tt(`${p.course}-курс · ${p.period}-кезең`, `${p.course} курс · период ${p.period}`)}</b>{p.additional ? ` · ${tt('қосымша', 'дополнительный')}` : ''} <span className="tiny muted num">{num(p.totalCredits)} {tt('кредит', 'кр.')}</span></summary>
              <ul className="plt-list">{p.subjects.map((s, j) => (
                <li key={j} className="plt-sub"><span className="plt-sub-n"><SubjectName raw={s.name} code={s.code} />{s.elective ? <span className="tiny muted"> · {tt('таңдау', 'по выбору')}</span> : null}</span>
                  <span className="tiny muted num">{num(s.credits)} {tt('кр.', 'кр.')}{s.control ? ` · ${s.control}` : ''}{s.mark ? ` · ${s.mark}` : ''}</span></li>
              ))}</ul>
            </details>
          ))}</div>
        </Sec>
      ) : null}

      <Sec id="pltCal" at={data.data.calendar?.fetchedAt} title={tt('Академиялық күнтізбе', 'Академический календарь')}>
        {events.length ? <ul className="plt-list">{events.map((e, i) => <EventRow key={i} e={e} />)}</ul>
          : <p className="muted small" id="pltCalEmpty">{tt('Алдағы оқиғалар жоқ.', 'Предстоящих событий нет.')}</p>}
      </Sec>

      {expired ? null : <CertificateSection />}
    </SubjectNamesProvider>
  );
}

function Term({ t, open }: { t: ShapedTerm; open: boolean }) {
  const { tt } = useApp();
  return (
    <details className="plt-term" open={open} data-state={t.state}>
      <summary>
        <b>{t.name}</b>
        {t.state === 'current' ? <span className="badge b-sun" style={{ marginInlineStart: 8 }}>{tt('ағымдағы семестр', 'текущий семестр')}</span> : null}
        {t.state === 'ahead' ? <span className="badge b-line" style={{ marginInlineStart: 8 }}>{tt('алда', 'впереди')}</span> : null}
        <span className="tiny muted num"> {tt(`${t.course}-курс`, `${t.course} курс`)} · {num(t.credits)} {tt('кр.', 'кр.')}{t.state === 'done' && t.gpa ? ` · GPA ${t.gpa.toFixed(2)}` : ''}</span>
      </summary>
      <ul className="plt-list">{t.subjects.map((s, i) => (
        <li key={i} className="plt-sub">
          <span className="plt-sub-n"><SubjectName raw={s.name} code={s.code} />{s.retake ? <span className="tiny muted"> · {tt('қайта', 'пересдача')}</span> : null}</span>
          <span className="tiny muted num">{num(s.credits)} {tt('кр.', 'кр.')}</span>
          <span className="plt-mark num">{s.percentage != null ? `${num(s.percentage)}% · ${s.letter}` : '—'}</span>
        </li>
      ))}</ul>
    </details>
  );
}

function ExamRow({ e }: { e: Exam }) {
  const { tt } = useApp();
  const when = e.startsAt ? stamp(e.startsAt) : e.when;
  const where = [e.building, e.room].filter(Boolean).join(', ');
  return (
    <li className="plt-item">
      <b className="row-title"><SubjectName raw={e.subject} code={e.code} /></b>
      <p className="tiny muted">{[when, e.type, e.online ? tt('онлайн', 'онлайн') : where, e.examiner].filter(Boolean).join(' · ')}</p>
    </li>
  );
}

function EventRow({ e }: { e: CalendarEvent }) {
  const { tt } = useApp();
  const today = todayAlmaty();
  const now = !!e.start && e.start <= today;
  const range = e.start === e.end || !e.end ? day(e.start as string) : `${day(e.start as string)} – ${day(e.end)}`;
  return (
    <li className="plt-item">
      <div className="card-row"><b className="row-title" style={{ flex: 1, minWidth: 0 }}>{e.name}</b>{now ? <span className="badge b-sun">{tt('жүріп жатыр', 'идёт сейчас')}</span> : null}</div>
      <p className="tiny muted num">{range}{e.semester ? ` · ${e.semester}` : ''}</p>
    </li>
  );
}

/** «Анықтама»: the certificate list and form on their own screen (the same section as on the Platonus tab) */
export function CertificatesScreen() {
  const { tt, lang, openSheet } = useApp();
  const cfg = useConfig();
  const acc = useAccount();
  const { data, loading, error, reload } = usePlatonusData(lang);
  if (!cfg.platonusConnect) return <Empty icon="search">{tt('Platonus байланысы қосылмаған.', 'Подключение Platonus не включено.')}</Empty>;
  if (!acc.loaded) return <Loading />;
  if (!hasAccount(acc)) return (
    <SignInCard wall={{
      title: tt('Анықтама алу үшін аккаунт керек', 'Чтобы получить справку, нужен аккаунт'),
      perks: [
        tt('«По месту требования» анықтамасы Platonus арқылы алынады, ҚАТУ оны бірнеше минутта береді.', 'Справка «по месту требования» заказывается через Platonus, КАТУ выдаёт её за несколько минут.'),
        tt('Platonus: университеттің оқу порталы. Алдымен SIVA аккаунтына кіресің, содан кейін өз Platonus-ыңды қосасың.', 'Platonus: учебный портал университета. Сначала вы входите в аккаунт SIVA, затем подключаете свой Platonus.'),
        tt('Қолжетімді құжат түрлерінің тізімі кіргеннен кейін осы бетте ашылады.', 'Список доступных видов документов откроется на этой странице после входа.'),
      ],
      label: tt('Кіру немесе аккаунт ашу', 'Войти или создать аккаунт'),
    }} />
  );
  if (loading) return <Loading />;
  if (error && !data) return <ErrorState kind={errKind(error)} err={error.message} retry={reload} />;
  if (!data || data.status !== 'active') {
    const expired = data?.status === 'expired';
    return (
      <section className="section" id="certsOff">
        <div className="card" role={expired ? 'alert' : undefined}>
          <b>{expired ? tt('Platonus сессиясы аяқталды', 'Сессия Platonus истекла') : tt('Platonus қосылмаған', 'Platonus не подключён')}</b>
          <p className="small">{tt('Анықтама Platonus аккаунтыңыз арқылы алынады.', 'Справка заказывается через ваш аккаунт Platonus.')}</p>
          <button className="btn" type="button" id="certsConnect" onClick={() => openSheet(<PlatonusConnectSheet relogin={expired} />)}>{expired ? tt('Қайта кіру', 'Войти снова') : tt('Platonus-ты қосу', 'Подключить Platonus')}</button>
        </div>
      </section>
    );
  }
  return <CertificatesBody />;
}

/** the catalog and the form: picking an online service opens the form for it (the region certificate keeps «Анықтама алу») */
function CertificatesBody() {
  const [pick, setPick] = useState<{ s: PltService | null; n: number } | null>(null);
  return (
    <>
      <ServicesCatalog onPick={s => setPick(p => ({ s: s.family === 'region' ? null : s, n: (p?.n ?? 0) + 1 }))} />
      <CertificateSection key={pick?.n ?? 0} service={pick?.s} start={!!pick} onServiceDone={() => setPick(null)} />
    </>
  );
}

/** «Жаңарту» in the header of «Бағалар» while Platonus is connected: asks the server to refresh now (POST
    /api/me/platonus/sync, once per manualEvery seconds; a 429 says so), then looks at the data every 3 s, at most a
    minute, and reloads the screen's copy when the refresh is done. */
/** «Жаңарту»: refresh Platonus now. `compact`: a 44 px icon button (its word stays for screen readers), for the term row */
export function PlatonusSyncButton({ onUpdated, compact = false }: { onUpdated: () => void; compact?: boolean }) {
  const { tt, lang, toast } = useApp();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const started = useRef(0);
  useEffect(() => {
    if (!busy) return;
    const t = setInterval(() => {
      if (Date.now() - started.current > 60_000) { clearInterval(t); setBusy(false); onUpdated(); return; }
      void getPlatonusData(lang).then(d => { if (!d.sync.running && Date.now() - started.current >= 2500) { setBusy(false); onUpdated(); } }, () => {});
    }, 3000);
    return () => clearInterval(t);
  }, [busy, lang, onUpdated]);
  const run = async () => {
    setErr(''); setBusy(true); started.current = Date.now();
    try { await syncPlatonus(lang); toast(tt('Жаңартылуда…', 'Обновляем…')); }
    catch (e) {
      setBusy(false);
      if (e instanceof ApiError && e.code === 'platonus_expired') onUpdated();
      setErr(e instanceof ApiError && e.status === 429
        ? tt('Жаңартуды 10 минутта бір рет қана жасауға болады. ', 'Обновлять можно раз в 10 минут. ') + (e.message || '')
        : errText(e, tt('Болмады', 'Не получилось')));
    }
  };
  return (
    <>
      <button className={`btn ghost plt-sync${compact ? ' plt-sync-icon' : ''}`} type="button" id="gradesSync" onClick={() => void run()} disabled={busy} aria-busy={busy}>
        <Icon n="sync" s={18} /> {compact ? <span className="sr-only">{busy ? tt('Жаңартылуда…', 'Обновляем…') : tt('Жаңарту', 'Обновить')}</span>
          : busy ? tt('Жаңартылуда…', 'Обновляем…') : tt('Жаңарту', 'Обновить')}
      </button>
      {err ? <p className="small plt-sync-err" role="alert" id="gradesSyncErr">{err}</p> : null}
    </>
  );
}
