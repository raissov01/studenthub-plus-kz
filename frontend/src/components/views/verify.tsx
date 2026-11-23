'use client';
/* Verified student status (profile section), the live student card QR, the public check page /v and the console
   queue. FEATURE_VERIFY; see lib/verify.ts. Nothing is blocked for unverified students: the status is a badge. */
import { useCallback, useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { ErrorLine, ErrorState, Feature, Loading, SavedNote, errCode, errKind, errText, hasAccount, useFeature } from '@/components/views/common';
import { onRetry } from '@/lib/netstate';
import type { FailKind } from '@/lib/offline';
import { Icon, Qr, Row, UniversitySelect } from '@/components/ui';
import { api, apiBlob, apiUpload, googleStartUrl, refreshMe, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { SEIFULLIN } from '@/lib/universities';
import { facultyLabel } from '@/lib/data/katu';
import {
  cancelVerification, cardLive, cardUrlFor, checkCard, confirmVerifyCode, domainAllowed, getCardToken, getVerification,
  requestVerification, secondsLeft, sendVerifyCode, tokenFromSearch, validCode,
  type CardCheck, type CardToken, type VerifyResp,
} from '@/lib/verify';

/** «Расталған студент» badge next to a name (marketplace, roommates, lost & found, applications) */
export function VerifiedBadge({ on }: { on?: boolean }) {
  const { tt } = useApp();
  const feature = useFeature('verify');
  if (!on || !feature) return null;
  return <span className="badge b-ok verified-badge"><Icon n="shield" s={12} /> {tt('Расталған студент', 'Подтверждённый студент')}</span>;
}

const dateOf = (iso: string | null | undefined) => (iso ? new Date(iso) : null);

/* ---------- profile section ---------- */
export function VerifySection() {
  const on = useFeature('verify');
  const acc = useAccount();
  if (!on || !hasAccount(acc)) return null;
  return <VerifySection_ />;
}

type Step = 'menu' | 'email' | 'code' | 'request';

function VerifySection_() {
  const { tt, lang, fDateY, toast } = useApp();
  const acc = useAccount();
  const cfg = useConfig();
  const [data, setData] = useState<VerifyResp | null>(null);
  const [err, setErr] = useState('');
  const [step, setStep] = useState<Step>('menu');
  const [busy, setBusy] = useState(false);
  const [university, setUniversity] = useState(acc.user?.university || SEIFULLIN);
  const [email, setEmail] = useState('');
  const [code, setCode] = useState('');
  const [note, setNote] = useState('');
  const [fieldErr, setFieldErr] = useState('');
  const load = useCallback(() => {
    getVerification(lang).then(setData, e => setErr(errText(e, tt('Жүктелмеді', 'Не загрузилось'))));
  }, [lang, tt]);
  useEffect(() => { load(); }, [load]);
  if (err) return <section className="section" id="verify"><h2>{tt('Студент мәртебесі', 'Статус студента')}</h2><ErrorLine err={err} /></section>;
  if (!data) return <section className="section" id="verify"><h2>{tt('Студент мәртебесі', 'Статус студента')}</h2><Loading /></section>;
  const v = data.verification;
  const domains = v.domains[university] || [];
  const until = dateOf(v.verifiedUntil);
  const run = async (fn: () => Promise<void>) => {
    setBusy(true); setFieldErr('');
    try { await fn(); } catch (e) { setFieldErr(errText(e, tt('Қате шықты', 'Произошла ошибка'))); } finally { setBusy(false); }
  };
  const done = (r: VerifyResp, msg: string) => { setData(r); setStep('menu'); setCode(''); toast(msg); void refreshMe(); };

  const status = (() => {
    switch (v.status) {
      case 'verified': return (
        <div className={`card verify-state ${v.expiringSoon ? 'warn' : 'ok'}`} role="status">
          <span className="badge b-ok"><Icon n="shield" s={12} /> {tt('Расталған', 'Подтверждён')}</span>
          <p><b>{v.university}</b>{until ? <> · {tt(`${fDateY(until)} дейін`, `до ${fDateY(until)}`)}</> : null}</p>
          {v.expiringSoon ? <p className="small">{tt('Мерзімі жақында бітеді — төменде қайта растаңыз.', 'Срок скоро истекает — подтвердите заново ниже.')}</p> : null}
        </div>);
      case 'pending': return (
        <div className="card verify-state" role="status">
          <span className="badge b-line"><Icon n="clock" s={12} /> {tt('Қаралуда', 'На рассмотрении')}</span>
          <p className="small">{tt('Университет қызметкері не әкімші әдетте 2 жұмыс күні ішінде қарайды.', 'Сотрудник университета или администратор обычно рассматривает в течение 2 рабочих дней.')}</p>
          <button className="btn ghost" type="button" disabled={busy} onClick={() => run(async () => { await cancelVerification(lang); load(); })}>{tt('Өтінішті қайтарып алу', 'Отозвать заявку')}</button>
        </div>);
      case 'expired': return (
        <div className="card verify-state warn" role="status">
          <span className="badge b-line">{tt('Мерзімі өтті', 'Срок истёк')}</span>
          <p className="small">{tt('Жаңа оқу жылына қайта растаңыз.', 'Подтвердите заново на новый учебный год.')}</p>
        </div>);
      case 'rejected': return (
        <div className="card verify-state warn" role="status">
          <span className="badge b-line">{tt('Қабылданбады', 'Отклонено')}</span>
          {v.reason ? <p className="small">{tt('Себебі: ', 'Причина: ')}{v.reason}</p> : null}
          <p className="small">{tt('Басқа тәсілмен не қайта жіберіңіз.', 'Попробуйте другой способ или отправьте заново.')}</p>
        </div>);
      default: return <p className="small muted">{tt('Растау міндетті емес. Расталған студенттің жанында белгі көрінеді, студент картасын серіктестер тексере алады.', 'Подтверждение необязательно. У подтверждённого студента видна отметка, а студенческую карту могут проверить партнёры.')}</p>;
    }
  })();

  const canStart = v.status !== 'pending' && (v.status !== 'verified' || v.expiringSoon);
  return (
    <section className="section" id="verify">
      <h2>{tt('Студент мәртебесі', 'Статус студента')}</h2>
      {status}
      {canStart && step === 'menu' ? (
        <div className="group" id="verifyMethods">
          {cfg.googleLogin ? (
            <Row href={googleStartUrl(lang, !acc.user?.googleLinked)} icon="globe" tone="ok"
              title={tt('Университет Google аккаунтымен кіру', 'Войти через Google-аккаунт университета')}
              sub={tt('Ұсынылады · бірден расталады (мысалы, …@kazatu.edu.kz)', 'Рекомендуем · подтверждение сразу (например, …@kazatu.edu.kz)')} />
          ) : null}
          {data.mailEnabled ? <Row onClick={() => setStep('email')} icon="mail" title={tt('Университет поштасына код', 'Код на университетскую почту')} sub={tt('6 таңбалы код хатпен келеді', 'Придёт письмо с 6-значным кодом')} /> : null}
          <Row onClick={() => setStep('request')} icon="users" title={tt('Деканат не әкімші растауы', 'Подтверждение деканатом или администратором')} sub={tt('Университет поштасы жоқ болса', 'Если нет университетской почты')} />
        </div>
      ) : null}

      {step === 'email' ? (
        <form className="card form" id="verifyEmail" onSubmit={e => {
          e.preventDefault();
          if (!domains.length) { setFieldErr(tt('Бұл университеттің поштасы әзірге тексерілмейді. Деканат растауын таңдаңыз.', 'Почту этого университета пока не проверяем. Выберите подтверждение деканатом.')); return; }
          if (!domainAllowed(email, domains)) { setFieldErr(tt(`Адрес мына доменде болуы керек: ${domains.join(', ')}`, `Адрес должен быть в домене: ${domains.join(', ')}`)); return; }
          void run(async () => { await sendVerifyCode(university, email, lang); setStep('code'); });
        }}>
          <div className="field"><label htmlFor="vUni">{tt('Университет', 'Университет')}</label><UniversitySelect id="vUni" value={university} onChange={setUniversity} required /></div>
          <div className="field">
            <label htmlFor="vEmail">{tt('Университет поштасы', 'Университетская почта')}</label>
            <input className="input" id="vEmail" type="email" inputMode="email" autoComplete="email" autoCapitalize="off" maxLength={254} required
              value={email} onChange={e => setEmail(e.target.value)} aria-describedby="vEmailHint" aria-invalid={!!fieldErr} />
            <p className="small muted" id="vEmailHint">{domains.length ? domains.map(d => '@' + d).join(', ') : tt('Бұл университет үшін домен әлі қосылмаған', 'Для этого университета домен ещё не добавлен')}</p>
          </div>
          {fieldErr ? <p className="small urgent" role="alert">{fieldErr}</p> : null}
          <div className="btn-row">
            <button className="btn" type="submit" disabled={busy}>{tt('Код жіберу', 'Отправить код')}</button>
            <button className="btn ghost" type="button" onClick={() => { setStep('menu'); setFieldErr(''); }}>{tt('Артқа', 'Назад')}</button>
          </div>
        </form>
      ) : null}

      {step === 'code' ? (
        <form className="card form" id="verifyCode" onSubmit={e => {
          e.preventDefault();
          if (!validCode(code)) { setFieldErr(tt('6 цифр енгізіңіз', 'Введите 6 цифр')); return; }
          void run(async () => done(await confirmVerifyCode(code.trim(), lang), tt('Студент мәртебесі расталды', 'Статус студента подтверждён')));
        }}>
          <div className="field">
            <label htmlFor="vCode">{tt('Хаттағы код', 'Код из письма')}</label>
            <input className="input" id="vCode" inputMode="numeric" autoComplete="one-time-code" maxLength={6} required value={code} onChange={e => setCode(e.target.value)} aria-invalid={!!fieldErr} />
          </div>
          {fieldErr ? <p className="small urgent" role="alert">{fieldErr}</p> : null}
          <div className="btn-row">
            <button className="btn" type="submit" disabled={busy}>{tt('Растау', 'Подтвердить')}</button>
            <button className="btn ghost" type="button" onClick={() => { setStep('email'); setFieldErr(''); }}>{tt('Басқа адрес', 'Другой адрес')}</button>
          </div>
        </form>
      ) : null}

      {step === 'request' ? (
        <form className="card form" id="verifyRequest" onSubmit={e => {
          e.preventDefault();
          void run(async () => {
            const r = await requestVerification(university, note.trim(), lang);
            const file = (document.getElementById('vPhoto') as HTMLInputElement | null)?.files?.[0];
            if (file) {
              const form = new FormData();
              form.append('photo', file);
              await apiUpload('/api/me/verification/request/photo', form, lang).catch(err2 => { toast(errText(err2, tt('Фото жүктелмеді', 'Фото не загрузилось'))); });
            }
            done(r, tt('Өтініш жіберілді', 'Заявка отправлена'));
          });
        }}>
          <div className="field"><label htmlFor="vUni2">{tt('Университет', 'Университет')}</label><UniversitySelect id="vUni2" value={university} onChange={setUniversity} required /></div>
          <div className="field">
            <label htmlFor="vNote">{tt('Топ, курс не түсініктеме', 'Группа, курс или комментарий')}</label>
            <input className="input" id="vNote" maxLength={300} value={note} onChange={e => setNote(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="vPhoto">{tt('Студент билетінің суреті (міндетті емес)', 'Фото студенческого билета (необязательно)')}</label>
            <input className="input" id="vPhoto" type="file" accept="image/jpeg,image/png,image/webp" aria-describedby="vPhotoHint" />
            <p className="small muted" id="vPhotoHint">{tt('Аты-жөніңіз бен университет көрінсін. Суретті тек тексеретін қызметкер көреді, шешімнен кейін бірден өшіріледі.', 'Должны быть видны ФИО и университет. Фото видит только проверяющий сотрудник, после решения оно сразу удаляется.')}</p>
          </div>
          {fieldErr ? <p className="small urgent" role="alert">{fieldErr}</p> : null}
          <div className="btn-row">
            <button className="btn" type="submit" disabled={busy}>{tt('Өтініш жіберу', 'Отправить заявку')}</button>
            <button className="btn ghost" type="button" onClick={() => { setStep('menu'); setFieldErr(''); }}>{tt('Артқа', 'Назад')}</button>
          </div>
        </form>
      ) : null}
    </section>
  );
}

/* ---------- live card ---------- */
/** the rotating QR of the student card: refreshed every 30 s; offline, the last token shows only until its window
    ends, then an honest «offline» note instead of a QR the cashier could not check. */
export function LiveCardQr({ discount }: { discount?: string }) {
  const { tt, lang } = useApp();
  const [tok, setTok] = useState<CardToken | null>(null);
  /** > 0: the token is this account's saved copy (offline / server down), fetched at that time */
  const [savedAt, setSavedAt] = useState(0);
  const [fail, setFail] = useState<FailKind | ''>('');
  const [now, setNow] = useState(() => Date.now());
  const [err, setErr] = useState('');
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const fetchTok = useCallback(() => {
    getCardToken(lang).then(t => { setTok(t.data); setSavedAt(t.savedAt); setFail(t.savedAt ? 'offline' : ''); setErr(''); }, e => {
      if (errCode(e) === 'consent_required') setErr(errText(e));
      else setFail(errKind(e) || 'network');
    });
  }, [lang]);
  useEffect(() => {
    fetchTok();
    const tick = setInterval(() => setNow(Date.now()), 1000);
    return () => { clearInterval(tick); if (timer.current) clearTimeout(timer.current); };
  }, [fetchTok]);
  useEffect(() => onRetry(fetchTok), [fetchTok]);
  const live = cardLive(tok, now);
  useEffect(() => {
    if (!tok) return;
    if (timer.current) clearTimeout(timer.current);
    const left = Date.parse(tok.validUntil) - Date.now();
    // a saved token that already ran out: try the network again now and then, not every half second
    timer.current = setTimeout(fetchTok, savedAt && left <= 0 ? 15_000 : Math.max(500, left + 300));
  }, [tok, savedAt, fetchTok]);
  if (err) return <ErrorLine err={err} />;
  if (!tok) return fail ? <ErrorState kind={fail} retry={fetchTok} /> : <Loading />;
  const offline = typeof navigator !== 'undefined' && navigator.onLine === false;
  return (
    <div className="live-card" id="liveCard">
      <SavedNote at={savedAt} />
      {live ? <Qr text={cardUrlFor(tok, discount)} /> : (
        <div className="card verify-state warn" role="status">
          <p>{offline || !savedAt
            ? tt('Интернет жоқ — кассир картаны тексере алмайды. Желіге қосылғанда QR қайта шығады.', 'Нет интернета — кассир не сможет проверить карту. QR появится снова, когда будет сеть.')
            : tt('Сервер уақытша қолжетімсіз — кассир картаны қазір тексере алмайды. Сервер қайтқанда QR қайта шығады.', 'Сервер временно недоступен — кассир сейчас не сможет проверить карту. QR появится снова, когда сервер вернётся.')}</p>
        </div>
      )}
      <p className="small muted" style={{ textAlign: 'center' }} aria-live="polite">
        {tok.verified ? <><Icon n="shield" s={12} /> {tt('Расталған студент', 'Подтверждённый студент')} · </> : <>{tt('Расталмаған', 'Не подтверждён')} · </>}
        {live ? tt(`QR ${secondsLeft(tok, now)} с кейін жаңарады`, `QR обновится через ${secondsLeft(tok, now)} с`) : tt('QR ескірді', 'QR устарел')}
      </p>
    </div>
  );
}

/** true when the deal / student card sheets should show the live card instead of the device-only code */
export function useLiveCard(): boolean {
  const on = useFeature('verify');
  const acc = useAccount();
  return on && hasAccount(acc);
}

/* ---------- public check page /v ---------- */
export function CardCheckScreen() {
  return <Feature name="verify"><CardCheck_ /></Feature>;
}

function CardCheck_() {
  const { tt, lang, fDateY } = useApp();
  const [res, setRes] = useState<CardCheck | 'bad' | null>(null);
  const [err, setErr] = useState('');
  const sent = useRef(false);
  useEffect(() => {
    if (sent.current) return;
    sent.current = true;
    const parsed = tokenFromSearch(window.location.search);
    if (!parsed) { setTimeout(() => setRes('bad'), 0); return; }
    checkCard(parsed.token, lang, parsed.discount).then(setRes, e => setErr(errText(e, tt('Тексеру мүмкін болмады', 'Проверить не удалось'))));
  }, [lang, tt]);
  if (err) return <div className="card verify-check bad" role="alert"><h2>{tt('Тексеру мүмкін болмады', 'Проверить не удалось')}</h2><p>{err}</p></div>;
  if (!res) return <Loading />;
  if (res === 'bad' || res.result === 'invalid') {
    return <div className="card verify-check bad" id="cardCheck" role="status"><h2><Icon n="x" s={20} /> {tt('Жарамсыз QR', 'Недействительный QR')}</h2><p>{tt('Бұл SIVA студент картасы емес не QR бүлінген.', 'Это не студенческая карта SIVA или QR повреждён.')}</p></div>;
  }
  if (res.result === 'expired') {
    return <div className="card verify-check warn" id="cardCheck" role="status"><h2><Icon n="clock" s={20} /> {tt('QR-дың мерзімі өткен', 'Срок QR истёк')}</h2><p>{tt('QR әр 30 секунд сайын ауысады. Студенттен картаны қайта ашуын сұраңыз — скриншот жарамайды.', 'QR меняется каждые 30 секунд. Попросите студента открыть карту заново — скриншот не подходит.')}</p></div>;
  }
  const until = dateOf(res.verifiedUntil);
  return (
    <div className={`card verify-check ${res.verified ? 'ok' : 'warn'}`} id="cardCheck" role="status">
      <h2>{res.verified ? <><Icon n="check" s={20} /> {tt('Расталған студент', 'Подтверждённый студент')}</> : tt('Студент расталмаған', 'Студент не подтверждён')}</h2>
      <dl className="kv">
        <dt>{tt('Аты', 'Имя')}</dt><dd>{res.name || '—'}</dd>
        <dt>{tt('Университет', 'Университет')}</dt><dd>{res.university || '—'}</dd>
        {until ? <><dt>{tt('Мерзімі', 'Действует')}</dt><dd>{tt(`${fDateY(until)} дейін`, `до ${fDateY(until)}`)}</dd></> : null}
      </dl>
      <p className="tiny muted">{tt('Сурет, толық тегі мен жеке деректер көрсетілмейді.', 'Фото, полная фамилия и личные данные не показываются.')}</p>
    </div>
  );
}

/* ---------- console queue ---------- */
interface QueueItem { id: number; status: string; university: string; name: string; faculty: string | null; course: number | null; note: string | null; hasPhoto: boolean; photoUrl: string | null; reason: string | null; createdAt: string }

export function VerifyQueue() {
  return <Feature name="verify"><VerifyQueue_ /></Feature>;
}

function VerifyQueue_() {
  const { tt, lang, toast, fDateY } = useApp();
  const [items, setItems] = useState<QueueItem[] | null>(null);
  const [err, setErr] = useState('');
  const [photo, setPhoto] = useState<Record<number, string>>({});
  const [reason, setReason] = useState<Record<number, string>>({});
  const load = useCallback(() => {
    api<{ items: QueueItem[] }>('/api/console/verifications?status=pending', { lang }).then(r => setItems(r.items), e => setErr(errText(e, tt('Жүктелмеді', 'Не загрузилось'))));
  }, [lang, tt]);
  useEffect(() => { load(); }, [load]);
  useEffect(() => () => { Object.values(photo).forEach(u => URL.revokeObjectURL(u)); }, [photo]);
  const show = async (it: QueueItem) => {
    if (!it.photoUrl) return;
    try {
      const url = URL.createObjectURL(await apiBlob(it.photoUrl, lang));
      setPhoto(p => ({ ...p, [it.id]: url }));
    } catch { toast(tt('Фото ашылмады', 'Фото не открылось')); }
  };
  const decide = async (it: QueueItem, approve: boolean) => {
    const why = (reason[it.id] || '').trim();
    if (!approve && !why) { toast(tt('Бас тарту себебін жазыңыз', 'Укажите причину отказа')); return; }
    try {
      await api(`/api/console/verifications/${it.id}`, { method: 'POST', body: { approve, reason: why }, lang });
      toast(approve ? tt('Расталды', 'Подтверждено') : tt('Қабылданбады', 'Отклонено'));
      load();
    } catch (e) { toast(errText(e, tt('Қате шықты', 'Произошла ошибка'))); }
  };
  if (err) return <ErrorLine err={err} />;
  if (!items) return <Loading />;
  return (
    <section className="section" id="verifyQueue">
      <h2>{tt('Студент мәртебесін растау', 'Подтверждение статуса студента')}</h2>
      {!items.length ? <div className="group"><div className="empty">{tt('Қаралатын өтініш жоқ', 'Нет заявок на рассмотрение')}</div></div> : null}
      {items.map(it => (
        <div className="card verify-item" key={it.id}>
          <p><b>{it.name || tt('Аты көрсетілмеген', 'Имя не указано')}</b> · {it.university}</p>
          <p className="small muted">{[facultyLabel(it.faculty, lang), it.course ? tt(`${it.course}-курс`, `${it.course} курс`) : '', fDateY(new Date(it.createdAt))].filter(Boolean).join(' · ')}</p>
          {it.note ? <p className="small">{it.note}</p> : null}
          {it.hasPhoto ? (photo[it.id]
            // eslint-disable-next-line @next/next/no-img-element -- a private blob: URL fetched with the session
            ? <img className="verify-photo" src={photo[it.id]} alt={tt('Студент билетінің суреті', 'Фото студенческого билета')} />
            : <button className="btn ghost" type="button" onClick={() => show(it)}>{tt('Суретті ашу', 'Открыть фото')}</button>) : null}
          <div className="field">
            <label htmlFor={`vReason${it.id}`}>{tt('Бас тарту себебі', 'Причина отказа')}</label>
            <input className="input" id={`vReason${it.id}`} maxLength={300} value={reason[it.id] || ''} onChange={e => setReason(r => ({ ...r, [it.id]: e.target.value }))} />
          </div>
          <div className="btn-row">
            <button className="btn" type="button" onClick={() => decide(it, true)}>{tt('Растау', 'Подтвердить')}</button>
            <button className="btn danger" type="button" onClick={() => decide(it, false)}>{tt('Бас тарту', 'Отклонить')}</button>
          </div>
        </div>
      ))}
    </section>
  );
}
