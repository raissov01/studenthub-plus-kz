'use client';
/* «Анықтама алу»: a KATU «справка по месту требования» through the student's Platonus account (backend
   internal/platonus/live/cert.go). The student types where it goes, picks the place from the CATO search and the
   languages, reviews a summary and confirms: nothing leaves before «Растау» (POST … confirm:true). KATU issues it
   itself in about two minutes: the list is polled every 10 s for at most 3 minutes, then «Дайын» + «PDF жүктеу».
   The same form is the card of the AI chat's action (components/views/ai.tsx). */
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { ErrorLine, errCode, errText } from '@/components/views/common';
import { ApiError, askSignIn } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { createCertificate, downloadCertificate, getCertificates, getRegions, POLL_MAX_MS, POLL_MS, type CertList } from '@/lib/platonus-data';
import { instituteName } from '@/lib/data/katu';
import { PlatonusConnectSheet } from '@/components/views/platonus-signin';
import { certAcceptedId, certDraftReady, certErrorText, CERT_LANGS, emptyCertDraft, langCode, type CertApplication, type CertDraft, type PltService, type CertLang, type CertState } from '@/lib/platonus-view';

const newKey = () => (typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(36).slice(2)}`);
const LANG_NAME: Record<CertLang, [string, string]> = { kz: ['Қазақша', 'Казахский'], ru: ['Орысша', 'Русский'], en: ['Ағылшынша', 'Английский'] };

export function CertDisclaimer() {
  const { tt } = useApp();
  return <p className="tiny muted">{tt('SIVA ресми емес; өтінім сіздің Platonus аккаунтыңыздан ҚАТУ-ға жіберіледі.', 'SIVA неофициальна; заявка уходит в КАТУ из вашего аккаунта Platonus.')}</p>;
}

/** Poll the student's certificates every 20 seconds for up to three minutes while an application is pending. */
export function useCertList(enabled: boolean, followID?: number, trackingRef?: string) {
  const { lang } = useApp();
  const [list, setList] = useState<CertList | null>(null);
  const [err, setErr] = useState<ApiError | null>(null);
  const [timedOut, setTimedOut] = useState(false);
  const since = useRef<number | null>(null);
  const load = useCallback(async () => {
    try { setList(await getCertificates(lang, undefined, followID)); setErr(null); } catch (e) { setErr(e instanceof ApiError ? e : null); }
  }, [lang, followID]);
  useEffect(() => {
    if (!enabled) return;
    let off = false;
    getCertificates(lang, undefined, followID).then(l => { if (!off) { setList(l); setErr(null); } }, e => { if (!off) setErr(e instanceof ApiError ? e : null); });
    return () => { off = true; };
  }, [enabled, lang, followID]);
  const followed = list?.trackingRef === trackingRef ? list?.items.find(a => a.id === followID) : undefined;
  const pending = enabled && (followID != null
    ? followed?.state !== 'ready' && followed?.state !== 'failed'
    : !!list?.items.some(a => a.certificate && (a.state === 'pending' || a.state === 'unknown')));
  useEffect(() => {
    if (!pending || timedOut) { if (!pending) since.current = null; return; }
    since.current ??= Date.now();
    const t = setInterval(() => {
      if (Date.now() - (since.current ?? 0) >= POLL_MAX_MS) { clearInterval(t); setTimedOut(true); return; }
      void load();
    }, POLL_MS);
    return () => clearInterval(t);
  }, [pending, timedOut, load]);
  /** after a new submission: poll again for 3 more minutes */
  const restart = useCallback(() => { since.current = null; setTimedOut(false); void load(); }, [load]);
  return { list, err, load, restart, pending, timedOut };
}

const STATE_LABEL: Record<CertApplication['state'], [string, string]> = {
  pending: ['Дайындалуда', 'Готовится'], ready: ['Дайын', 'Готово'], failed: ['Қабылданбады', 'Отклонена'], unknown: ['Күйі белгісіз', 'Статус неизвестен'],
};
const STATE_TONE: Record<CertApplication['state'], string> = { pending: 'b-sky', ready: 'b-ok', failed: 'b-bad', unknown: 'b-line' };

/** one application: status, languages and the PDF buttons when it is ready */
export function CertRow({ a }: { a: CertApplication }) {
  const { tt, lang, toast } = useApp();
  const [busy, setBusy] = useState('');
  const langs = a.languages.map(langCode).filter((x): x is CertLang => !!x);
  const get = async (code: string) => {
    setBusy(code);
    try { await downloadCertificate(a.id, code, lang); } catch (e) { toast(errText(e, tt('Жүктелмеді', 'Не загрузилось'))); } finally { setBusy(''); }
  };
  return (
    <li className="plt-cert" data-state={a.state}>
      <div className="card-row">
        <div style={{ flex: 1, minWidth: 0 }}>
          <b className="row-title">{a.certificate ? `${tt('Анықтама', 'Справка')} #${a.id}` : `${a.service || tt('Өтінім', 'Заявка')} #${a.id}`}</b>
          <p className="tiny muted">{a.created}{langs.length ? ' · ' + langs.map(l => tt(...LANG_NAME[l])).join(', ') : ''}{a.status ? ` · ${a.status}` : ''}</p>
        </div>
        <span className={`badge ${STATE_TONE[a.state]}`}>{tt(...STATE_LABEL[a.state])}</span>
      </div>
      {a.state === 'unknown' ? <p className="tiny muted" role="status">{tt('Өтініш жасалды, бірақ жіберу расталмады. Күйі жаңарады.', 'Заявка создана, но отправка не подтвердилась. Статус обновится.')}</p> : null}
      {a.state === 'pending' && a.certificate ? <p className="tiny muted" role="status">{tt('ҚАТУ әдетте 2 минутта береді. Бет өздігінен жаңарады.', 'КАТУ обычно выдаёт за 2 минуты. Страница обновится сама.')}</p> : null}
      {!a.certificate && a.state !== 'failed' ? <p className="tiny muted" role="status">{a.state === 'ready' ? tt('Дайын: ЦОО-дан алыңыз.', 'Готово: заберите в ЦОО.') : tt('Дайын болғанда ЦОО-дан алыңыз.', 'Когда будет готово, заберите в ЦОО.')}{a.plannedDate ? ' ' + tt(`Жоспар: ${a.plannedDate}`, `План: ${a.plannedDate}`) : ''}</p> : null}
      {a.state === 'ready' && a.downloadable ? (
        <div className="btn-row">
          {(langs.length ? langs : ['kz' as CertLang]).map(code => (
            <button key={code} className="btn secondary" type="button" disabled={busy !== ''} onClick={() => get(code)}>
              <Icon n="file" s={18} /> {tt('PDF жүктеу', 'Скачать PDF')}{langs.length > 1 ? ` (${code})` : ''}
            </button>
          ))}
        </div>
      ) : null}
    </li>
  );
}

/** the form: where it goes (typed by the student), the place (CATO search), the languages; `direct` (the chat card)
    confirms from the form itself, otherwise there is a summary step first */
export function CertForm(props: {
  initial?: Partial<CertDraft>; direct?: boolean; institute?: string; profileInstitute?: string; onSubmitted: (r: { app: CertApplication | null; id: number; state: CertState; trackingRef?: string }) => void; onCancel?: () => void;
  /** another ЦОО service: the form follows its schema (region block, reason); tier 2 asks a second confirmation */
  service?: PltService;
}) {
  const { initial, direct = false, onSubmitted, onCancel, service } = props;
  const other = !!service && service.family !== 'region';
  const wantsRegion = !other || !!service?.fields?.includes('region');
  const wantsReason = other && !!service?.fields?.includes('reason');
  const important = other && (service?.tier ?? 1) >= 2;
  const { tt, lang, go, openSheet } = useApp();
  const cfg = useConfig();
  const uid = useId();
  const [d, setD] = useState<CertDraft>({ ...emptyCertDraft(), ...initial, ...(other ? { serviceId: service!.id, noRegion: !wantsRegion } : {}) });
  const [sure, setSure] = useState(false);
  // Platonus refuses a submit without «ознакомлен с текстом заявления»: the student ticks it here
  const [agree, setAgree] = useState(false);
  const [q, setQ] = useState(initial?.regionName || initial?.regionQuery || '');
  const [found, setFound] = useState<{ id: number; name: string; nameRu?: string; nameKz?: string }[] | null>(null);
  const [searching, setSearching] = useState(false);
  // the search itself failed (network, 5xx, session): not «nothing found»; «Қайталау» searches the same word again
  const [searchErr, setSearchErr] = useState('');
  const [searchTry, setSearchTry] = useState(0);
  const [step, setStep] = useState<'edit' | 'review' | 'important'>('edit');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [expired, setExpired] = useState(false);
  const [noInst, setNoInst] = useState(false);
  const lastQ = useRef('');
  // one key per «Растау» click; kept when the same request is retried, renewed when the student changes the draft
  const key = useRef('');
  const inst = props.institute ?? initial?.institute ?? '';

  // debounced region search: 2+ letters, 350 ms after the last key
  useEffect(() => {
    const term = q.trim();
    if (d.regionId > 0 || term.length < 2 || term === lastQ.current) return;
    const ac = new AbortController();
    const t = setTimeout(() => {
      lastQ.current = term;
      setSearching(true); setSearchErr('');
      getRegions(term, lang, ac.signal).then(r => { if (!ac.signal.aborted) { setFound(r.items); setSearching(false); } },
        e => {
          if (ac.signal.aborted) return;
          // the word stays unsearched: «Қайталау» (or any edit) runs it again
          lastQ.current = '';
          setFound(null); setSearching(false);
          if (errCode(e) === 'platonus_expired') setExpired(true);
          if (e instanceof ApiError && e.kind === 'session') askSignIn();
          setSearchErr(e instanceof ApiError ? e.message : errText(e, lang === 'ru' ? 'Поиск не удался' : lang === 'en' ? 'Search failed' : 'Іздеу болмады'));
        });
    }, 350);
    return () => { clearTimeout(t); ac.abort(); };
  }, [q, d.regionId, lang, searchTry]);

  const edit = () => { key.current = ''; };
  const toggle = (code: CertLang) => { edit(); setD(x => ({ ...x, languages: x.languages.includes(code) ? x.languages.filter(l => l !== code) : [...x.languages, code] })); };
  const ready = certDraftReady(d);
  const agreeBox = (
    <label className="check"><input type="checkbox" id="certAgree" checked={agree} onChange={e => setAgree(e.target.checked)} />
      <span>{tt('Өтініш мәтінімен таныстым және толық келісемін', 'Ознакомлен(а) с текстом заявления и полностью согласен(на) с ним')}</span></label>
  );
  const confirm = async (extra: Partial<CertDraft> = {}) => {
    if (busy || !ready || !agree) return;
    // tier 2: a second sheet with a tick before anything is sent
    if (important && !extra.confirmImportant) { setStep('important'); return; }
    setBusy(true); setErr(''); setExpired(false);
    try {
      key.current ||= newKey();
      const r = await createCertificate({ ...d, ...extra, agree: true }, key.current, lang);
      const id = certAcceptedId(r);
      // «sent» only when the server named the application; anything else keeps the form (the key stays for a retry)
      if (id == null) { setErr(tt('Сервер өтінімді қабылдағанын растамады. Қайталап көріңіз.', 'Сервер не подтвердил приём заявки. Попробуйте ещё раз.')); return; }
      key.current = '';
      onSubmitted({ app: r.application ?? null, id, state: r.state, trackingRef: r.trackingRef });
    } catch (e) {
      if (errCode(e) === 'platonus_expired') setExpired(true);
      if (errCode(e) === 'institute_required') setNoInst(true);
      setErr(e instanceof ApiError ? certErrorText(e.message, e.detail) : errText(e, tt('Болмады', 'Не получилось')));
    } finally { setBusy(false); }
  };
  const regionLabel = d.regionName || q;

  if (step === 'important') {
    return (
      <div className="card plt-cert-form" id="certImportant" role="alertdialog" aria-labelledby={`${uid}-imp`}>
        <h3 id={`${uid}-imp`}>{tt('Маңызды өтініш', 'Важное заявление')}</h3>
        <p className="small">{tt('Бұл өтініш оқу жоспарыңызды/деректеріңізді өзгертеді. Сенімдісіз бе?', 'Это заявление меняет ваш учебный план/данные. Вы уверены?')}</p>
        {service ? <p className="small"><b>{lang === 'en' ? service.name.en : lang === 'ru' ? service.name.ru : service.name.kk}</b></p> : null}
        <label className="check"><input type="checkbox" id="certSure" checked={sure} onChange={e => setSure(e.target.checked)} /><span>{tt('Иә, түсіндім: бұл өтінішті өзім беремін', 'Да, понимаю: подаю это заявление сам(а)')}</span></label>
        <ErrorLine err={err} />
        <div className="btn-row">
          <button className="btn ghost" type="button" disabled={busy} onClick={() => { setSure(false); setStep('review'); }}>{tt('Артқа', 'Назад')}</button>
          <button className="btn" type="button" id="certConfirmImportant" disabled={!sure || !agree || busy} onClick={() => void confirm({ confirmImportant: true })}>{busy ? tt('Жіберіліп жатыр…', 'Отправляем…') : tt('Жіберу', 'Отправить')}</button>
        </div>
      </div>
    );
  }
  if (step === 'review') {
    return (
      <div className="card plt-cert-form" id="certReview">
        <h3>{tt('Тексеріңіз', 'Проверьте')}</h3>
        <dl className="plt-sum">
          {service && other ? <div><dt>{tt('Өтінім', 'Заявка')}</dt><dd id="certServiceShown">{lang === 'en' ? service.name.en : lang === 'ru' ? service.name.ru : service.name.kk}</dd></div> : null}
          {wantsRegion ? <div><dt>{tt('Анықтама қайда беріледі', 'Куда предоставляется')}</dt><dd className="plt-org" id="certOrgShown">{d.orgName}</dd></div> : null}
          {inst && !other ? <div><dt>{tt('Анықтаманы береді', 'Справку выдаёт')}</dt><dd>{instituteName(inst, lang)}</dd>
            {props.profileInstitute && props.profileInstitute !== inst ? <dd className="tiny muted" style={{ fontWeight: 400 }}>{tt('Platonus деректері бойынша; профильде басқа институт көрсетілген.', 'По данным Platonus; в профиле указан другой институт.')}</dd> : null}</div> : null}
          {wantsRegion ? <div><dt>{tt('Аймақ', 'Регион')}</dt><dd>{regionLabel}</dd></div> : null}
          {wantsReason && d.reason?.trim() ? <div><dt>{tt('Себебі', 'Причина')}</dt><dd>{d.reason}</dd></div> : null}
          <div><dt>{tt('Тілдері', 'Языки')}</dt><dd>{d.languages.map(l => tt(...LANG_NAME[l])).join(', ')}</dd></div>
        </dl>
        <p className="small">{tt('«Растау» басқанда өтінім Platonus-қа жіберіледі. Тәулігіне ең көбі 3 анықтама.', 'После «Подтвердить» заявка уйдёт в Platonus. Не больше 3 справок в сутки.')}</p>
        <CertDisclaimer />
        {agreeBox}
        <ErrorLine err={err} />
        {expired ? <div role="alert"><p className="small urgent">{tt('Platonus сессиясы аяқталды — қайта кіру', 'Сессия Platonus истекла — войдите снова')}</p>
          <button className="btn secondary" type="button" id="certRelogin" onClick={() => openSheet(<PlatonusConnectSheet relogin />)}>{tt('Қайта кіру', 'Войти снова')}</button></div> : null}
        {noInst ? <button className="link-btn" type="button" onClick={() => go('edit')}>{tt('Профильде институтты көрсету', 'Указать институт в профиле')}</button> : null}
        <div className="btn-row">
          <button className="btn ghost" type="button" disabled={busy} onClick={() => setStep('edit')}>{tt('Өзгерту', 'Изменить')}</button>
          <button className="btn" type="button" id="certConfirm" disabled={busy || !agree} onClick={() => void confirm()}>{busy ? tt('Жіберіліп жатыр…', 'Отправляем…') : tt('Растау', 'Подтвердить')}</button>
        </div>
      </div>
    );
  }
  return (
    <form className="card plt-cert-form" id="certForm" onSubmit={e => { e.preventDefault(); if (!ready) return; if (direct) void confirm(); else setStep('review'); }}>
      {service && other ? <p className="small"><b>{lang === 'en' ? service.name.en : lang === 'ru' ? service.name.ru : service.name.kk}</b>{service.verified ? null : <span className="badge b-line" style={{ marginInlineStart: 6 }}>{tt('бета', 'бета')}</span>}</p> : null}
      {direct ? (
        <div className="plt-sum" aria-live="polite">
          <div><span className="eyebrow">{tt('Дәл осылай жіберіледі', 'Именно это будет отправлено')}</span>
            <p className="plt-org" id="certOrgShown">{d.orgName || tt('— жазылмаған —', '— не указано —')}</p></div>
          {inst ? <div><span className="eyebrow">{tt('Анықтаманы береді', 'Справку выдаёт')}</span><p className="plt-org">{instituteName(inst, lang)}</p></div> : null}
        </div>
      ) : null}
      {wantsRegion ? <>
      <div className="field"><label htmlFor={`${uid}-org`}>{tt('Анықтама қайда беріледі?', 'Куда предоставляется справка?')}</label>
        <input className="input" id={`${uid}-org`} value={d.orgName} maxLength={200} required autoComplete="off" placeholder={tt('Мысалы: «Банк ЦентрКредит»', 'Например: «Банк ЦентрКредит»')}
          onChange={e => { edit(); setD(x => ({ ...x, orgName: e.target.value })); }} /></div>
      <div className="field"><label htmlFor={`${uid}-reg`}>{tt('Аймақ (қала, ауыл)', 'Регион (город, село)')}</label>
        <input className="input" id={`${uid}-reg`} value={q} maxLength={60} autoComplete="off"
          placeholder={tt('Кемінде 2 әріп', 'Минимум 2 буквы')}
          onChange={e => { edit(); setQ(e.target.value); setSearchErr(''); setD(x => ({ ...x, regionId: 0, regionName: '', regionNameRu: undefined, regionNameKz: undefined })); }} />
        {d.regionId > 0 ? <p className="tiny" role="status"><span className="badge b-ok">{tt('Таңдалды', 'Выбрано')}</span> {d.regionName}</p> : null}
        {d.regionId === 0 && searching ? <p className="tiny muted" role="status">{tt('Іздеу…', 'Ищем…')}</p> : null}
        {d.regionId === 0 && q.trim().length >= 2 && searchErr && !searching ? (
          <div role="alert" id="certRegionErr"><p className="tiny urgent">{searchErr}</p>
            <button className="link-btn" type="button" id="certRegionRetry" onClick={() => { lastQ.current = ''; setSearchErr(''); setSearchTry(n => n + 1); }}>{tt('Қайталау', 'Повторить')}</button></div>
        ) : null}
        {d.regionId === 0 && q.trim().length >= 2 && found && !searchErr ? (
          found.length ? (
            <ul className="plt-regions" aria-label={tt('Аймақ нәтижелері', 'Результаты поиска региона')}>
              {found.map(r => (
                <li key={r.id}>
                  <button type="button" className="row" onClick={() => { edit(); setD(x => ({ ...x, regionId: r.id, regionName: r.name, regionNameRu: r.nameRu, regionNameKz: r.nameKz })); setQ(r.name); }}>{r.name}</button>
                </li>
              ))}
            </ul>
          ) : !searching ? <p className="tiny muted" role="status">{tt('Ештеңе табылмады.', 'Ничего не найдено.')}</p> : null
        ) : null}
      </div>
      </> : null}
      {wantsReason ? (
        <div className="field"><label htmlFor={`${uid}-why`}>{tt('Себебі (міндетті емес)', 'Причина (необязательно)')}</label>
          <textarea className="input" id={`${uid}-why`} rows={2} maxLength={500} value={d.reason ?? ''} onChange={e => { edit(); setD(x => ({ ...x, reason: e.target.value })); }} /></div>
      ) : null}
      <fieldset className="field plt-langs">
        <legend>{tt('Құжат тілі', 'Язык документа')}</legend>
        <div className="chips wrap">{CERT_LANGS.map(l => (
          <label key={l.code} className="chip" style={{ cursor: 'pointer' }}>
            <input type="checkbox" checked={d.languages.includes(l.code)} onChange={() => toggle(l.code)} /> {tt(...LANG_NAME[l.code])}
          </label>
        ))}</div>
      </fieldset>
      <CertDisclaimer />
      {direct ? agreeBox : null}
      <ErrorLine err={err} />
      {expired ? <div role="alert"><p className="small urgent">{tt('Platonus сессиясы аяқталды — қайта кіру', 'Сессия Platonus истекла — войдите снова')}</p>
          <button className="btn secondary" type="button" id="certRelogin" onClick={() => openSheet(<PlatonusConnectSheet relogin />)}>{tt('Қайта кіру', 'Войти снова')}</button></div> : null}
        {noInst ? <button className="link-btn" type="button" onClick={() => go('edit')}>{tt('Профильде институтты көрсету', 'Указать институт в профиле')}</button> : null}
      <div className="btn-row">
        {onCancel ? <button className="btn ghost" type="button" disabled={busy} onClick={onCancel}>{tt('Бас тарту', 'Отмена')}</button> : null}
        <button className="btn" type="submit" id={direct ? 'certConfirm' : 'certNext'} disabled={!ready || busy || (direct && !agree)}>
          {direct ? (busy ? tt('Жіберіліп жатыр…', 'Отправляем…') : tt('Растау', 'Подтвердить')) : tt('Жалғастыру', 'Продолжить')}
        </button>
      </div>
      {!ready ? <p className="tiny muted">{wantsRegion ? tt('Қайда беріледі, аймақты тізімнен таңдаңыз және кемінде бір тілді белгілеңіз.', 'Укажите, куда, выберите регион из списка и хотя бы один язык.') : tt('Кемінде бір тілді белгілеңіз.', 'Отметьте хотя бы один язык.')}</p> : null}
      {cfg.features.docreq ? <button className="link-btn" type="button" onClick={() => go('docs')}>{tt('Басқа құжаттар: «Құжаттарым»', 'Другие документы: «Мои документы»')}</button> : null}
    </form>
  );
}

/** «Анықтама алу» on the Platonus screen: the button, the form and the list with statuses */
export function CertificateSection({ service, start, onServiceDone }: { service?: PltService | null; start?: boolean; onServiceDone?: () => void } = {}) {
  const { tt, toast } = useApp();
  const c = useCertList(true);
  const [open, setOpen] = useState(!!service || !!start);
  const close = () => { setOpen(false); onServiceDone?.(); };
  const formRef = useRef<HTMLDivElement>(null);
  useEffect(() => { if (service || start) formRef.current?.scrollIntoView?.({ behavior: 'smooth', block: 'start' }); }, [service, start]);
  // every allowlisted application (the server filters: certificates, transcripts, copies, applications …)
  const items = c.list?.items ?? [];
  return (
    <section className="section" id="pltCerts" aria-labelledby="pltCertsH">
      <div className="section-head"><h2 id="pltCertsH">{tt('Анықтамалар', 'Справки')}</h2></div>
      {open ? (
        <div ref={formRef}><CertForm service={service ?? undefined} onCancel={close} institute={c.list?.institute} profileInstitute={c.list?.profileInstitute} onSubmitted={({ state }) => {
          close(); c.restart();
          toast(state === 'ready' ? tt('Анықтама дайын', 'Справка готова') : state === 'unknown' ? tt('Күйі әзірге белгісіз: төмендегі тізімді қараңыз', 'Статус пока неизвестен: смотрите список ниже') : tt('Өтінім жіберілді', 'Заявка отправлена'));
        }} /></div>
      ) : (
        <div className="card">
          <p className="small">{tt('Platonus арқылы «по месту требования» анықтамасын алыңыз: ҚАТУ оны бірнеше минутта береді.', 'Получите справку «по месту требования» через Platonus: КАТУ выдаёт её за несколько минут.')}</p>
          <CertDisclaimer />
          <button className="btn" type="button" id="certStart" onClick={() => setOpen(true)}><Icon n="plus" s={18} /> {tt('Анықтама алу', 'Получить справку')}</button>
        </div>
      )}
      {c.err && !c.list ? <ErrorLine err={c.err.message} /> : null}
      {c.list?.expired ? <p className="tiny muted">{tt('Сессия аяқталды: сақталған тізім көрсетілген.', 'Сессия истекла: показан сохранённый список.')}</p> : null}
      {items.length ? <ul className="plt-certs" aria-label={tt('Өтінімдер', 'Заявки')}>{items.map(a => <CertRow key={a.id} a={a} />)}</ul> : c.list ? <p className="muted small">{tt('Әзірге өтінім жоқ.', 'Заявок пока нет.')}</p> : null}
      {c.timedOut ? <p className="tiny muted">{tt('Автоматты жаңарту тоқтады. Тізімді жаңарту үшін бетті қайта ашыңыз.', 'Автообновление остановлено. Откройте страницу снова, чтобы обновить список.')} <button className="link-btn" type="button" onClick={c.restart}>{tt('Тексеру', 'Проверить')}</button></p> : null}
    </section>
  );
}

/** the card under an AI chat answer that carries a certificate draft: the fields stay editable and nothing is sent
    before «Растау»; afterwards it follows the application (pending → «Дайын» + PDF) */
export function CertChatCard({ draft, appId, trackingRef, onSubmitted }: {
  draft: Partial<CertDraft>; appId?: number; trackingRef?: string;
  onSubmitted: (id: number, state: CertState, trackingRef?: string) => void;
}) {
  const { tt } = useApp();
  const tracking = appId != null;
  const c = useCertList(tracking && !!trackingRef, appId, trackingRef);
  const app = trackingRef && c.list?.trackingRef === trackingRef ? c.list.items.find(a => a.id === appId) : undefined;
  if (tracking) {
    const status = !trackingRef ? tt('Анықтама өтінімі', 'Заявка на справку')
      : !app || app.state === 'unknown' || app.statusId === 1
        ? tt('Өтінімнің күйі тексерілуде', 'Статус заявки проверяется')
      : app.state === 'failed'
        ? tt('Өтінім қабылданбады', 'Заявка отклонена')
        : tt('Анықтама өтінімі жіберілді', 'Заявка на справку отправлена');
    return (
      <div className="card plt-chat-card" id="certChatDone">
        <b role="status">{status}</b>
        {app ? <ul className="plt-certs"><CertRow a={app} /></ul> : <p className="tiny muted">{tt('Күйді «Анықтама» бөлімінен көре аласыз.', 'Статус можно проверить в разделе «Справка».')}</p>}
        {c.timedOut ? <button className="link-btn" type="button" onClick={c.restart}>{tt('Күйді тексеру', 'Проверить статус')}</button> : null}
      </div>
    );
  }
  return (
    <div className="plt-chat-card" id="certChatCard">
      <p className="small"><b>{tt('Анықтама өтінімінің жобасы', 'Черновик заявки на справку')}</b>: {tt('тексеріп, қажет болса түзетіңіз. «Растау» басқанша ештеңе жіберілмейді.', 'проверьте и при необходимости поправьте. Пока вы не нажмёте «Подтвердить», ничего не отправляется.')}</p>
      <CertForm initial={draft} direct onSubmitted={({ id, state, trackingRef }) => onSubmitted(id, state, trackingRef)} />
    </div>
  );
}
