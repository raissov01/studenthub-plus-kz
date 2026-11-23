'use client';
/* «Справка алу»: a KATU «справка по месту требования» through the student's Platonus account (backend
   internal/platonus/live/cert.go). The student types where it goes, picks the place from the CATO search and the
   languages, reviews a summary and confirms: nothing leaves before «Растау» (POST … confirm:true). KATU issues it
   itself in about two minutes: the list is polled every 10 s for at most 3 minutes, then «Дайын» + «PDF жүктеу».
   The same form is the card of the AI chat's action (components/views/ai.tsx). */
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { ErrorLine, errCode, errText } from '@/components/views/common';
import { ApiError } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { createCertificate, downloadCertificate, getCertificates, getRegions, POLL_MAX_MS, POLL_MS, type CertList } from '@/lib/platonus-data';
import { certDraftReady, CERT_LANGS, emptyCertDraft, langCode, type CertApplication, type CertDraft, type CertLang } from '@/lib/platonus-view';

const LANG_NAME: Record<CertLang, [string, string]> = { kz: ['Қазақша', 'Казахский'], ru: ['Орысша', 'Русский'], en: ['Ағылшынша', 'Английский'] };

export function CertDisclaimer() {
  const { tt } = useApp();
  return <p className="tiny muted">{tt('SIVA ресми емес; өтінім сіздің Platonus аккаунтыңыздан ҚАТУ-ға жіберіледі.', 'SIVA неофициальна; заявка уходит в КАТУ из вашего аккаунта Platonus.')}</p>;
}

/** the certificates the student has, polled while one is pending (every 10 s, at most 3 minutes) */
export function useCertList(enabled: boolean) {
  const { lang } = useApp();
  const [list, setList] = useState<CertList | null>(null);
  const [err, setErr] = useState<ApiError | null>(null);
  const [timedOut, setTimedOut] = useState(false);
  const since = useRef<number | null>(null);
  const load = useCallback(async () => {
    try { setList(await getCertificates(lang)); setErr(null); } catch (e) { setErr(e instanceof ApiError ? e : null); }
  }, [lang]);
  useEffect(() => { if (enabled) void load(); }, [enabled, load]);
  const pending = !!list?.items.some(a => a.certificate && a.state === 'pending');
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
  pending: ['Дайындалуда', 'Готовится'], ready: ['Дайын', 'Готово'], failed: ['Қабылданбады', 'Отклонена'],
};
const STATE_TONE: Record<CertApplication['state'], string> = { pending: 'b-sky', ready: 'b-ok', failed: 'b-bad' };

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
          <b className="row-title">{tt('Анықтама', 'Справка')} #{a.id}</b>
          <p className="tiny muted">{a.created}{langs.length ? ' · ' + langs.map(l => tt(...LANG_NAME[l])).join(', ') : ''}</p>
        </div>
        <span className={`badge ${STATE_TONE[a.state]}`}>{tt(...STATE_LABEL[a.state])}</span>
      </div>
      {a.state === 'pending' ? <p className="tiny muted" role="status">{tt('ҚАТУ әдетте 2 минутта береді. Бет өздігінен жаңарады.', 'КАТУ обычно выдаёт за 2 минуты. Страница обновится сама.')}</p> : null}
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
export function CertForm({ initial, direct = false, onSubmitted, onCancel }: {
  initial?: Partial<CertDraft>; direct?: boolean; onSubmitted: (a: CertApplication, state: CertApplication['state']) => void; onCancel?: () => void;
}) {
  const { tt, lang, go } = useApp();
  const cfg = useConfig();
  const uid = useId();
  const [d, setD] = useState<CertDraft>({ ...emptyCertDraft(), ...initial });
  const [q, setQ] = useState(initial?.regionName || initial?.regionQuery || '');
  const [found, setFound] = useState<{ id: number; name: string }[] | null>(null);
  const [searching, setSearching] = useState(false);
  const [step, setStep] = useState<'edit' | 'review'>('edit');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [expired, setExpired] = useState(false);
  const lastQ = useRef('');

  // debounced region search: 2+ letters, 350 ms after the last key
  useEffect(() => {
    const term = q.trim();
    if (d.regionId > 0 || term.length < 2 || term === lastQ.current) { if (term.length < 2) setFound(null); return; }
    const ac = new AbortController();
    const t = setTimeout(() => {
      lastQ.current = term;
      setSearching(true);
      getRegions(term, lang, ac.signal).then(r => { if (!ac.signal.aborted) { setFound(r.items); setSearching(false); } },
        e => { if (!ac.signal.aborted) { setFound([]); setSearching(false); if (errCode(e) === 'platonus_expired') setExpired(true); } });
    }, 350);
    return () => { clearTimeout(t); ac.abort(); };
  }, [q, d.regionId, lang]);

  const toggle = (code: CertLang) => setD(x => ({ ...x, languages: x.languages.includes(code) ? x.languages.filter(l => l !== code) : [...x.languages, code] }));
  const ready = certDraftReady(d);
  const confirm = async () => {
    if (busy || !ready) return;
    setBusy(true); setErr(''); setExpired(false);
    try {
      const r = await createCertificate(d, lang);
      onSubmitted(r.application, r.state);
    } catch (e) {
      if (errCode(e) === 'platonus_expired') setExpired(true);
      setErr(errText(e, tt('Болмады', 'Не получилось')));
    } finally { setBusy(false); }
  };
  const regionLabel = d.regionName || q;

  if (step === 'review') {
    return (
      <div className="card plt-cert-form" id="certReview">
        <h3>{tt('Тексеріңіз', 'Проверьте')}</h3>
        <dl className="plt-sum">
          <div><dt>{tt('Анықтама қайда беріледі', 'Куда предоставляется')}</dt><dd>{d.orgName}</dd></div>
          <div><dt>{tt('Аймақ', 'Регион')}</dt><dd>{regionLabel}</dd></div>
          <div><dt>{tt('Тілдері', 'Языки')}</dt><dd>{d.languages.map(l => tt(...LANG_NAME[l])).join(', ')}</dd></div>
        </dl>
        <p className="small">{tt('«Растау» басқанда өтінім Platonus-қа жіберіледі. Тәулігіне ең көбі 3 анықтама.', 'После «Подтвердить» заявка уйдёт в Platonus. Не больше 3 справок в сутки.')}</p>
        <CertDisclaimer />
        <ErrorLine err={err} />
        {expired ? <button className="link-btn" type="button" onClick={() => go('settings')}>{tt('Қайта кіру', 'Войти снова')}</button> : null}
        <div className="btn-row">
          <button className="btn ghost" type="button" disabled={busy} onClick={() => setStep('edit')}>{tt('Өзгерту', 'Изменить')}</button>
          <button className="btn" type="button" id="certConfirm" disabled={busy} onClick={confirm}>{busy ? tt('Жіберіліп жатыр…', 'Отправляем…') : tt('Растау', 'Подтвердить')}</button>
        </div>
      </div>
    );
  }
  return (
    <form className="card plt-cert-form" id="certForm" onSubmit={e => { e.preventDefault(); if (!ready) return; if (direct) void confirm(); else setStep('review'); }}>
      <div className="field"><label htmlFor={`${uid}-org`}>{tt('Анықтама қайда беріледі?', 'Куда предоставляется справка?')}</label>
        <input className="input" id={`${uid}-org`} value={d.orgName} maxLength={200} required autoComplete="off" placeholder={tt('Мысалы: «Банк ЦентрКредит»', 'Например: «Банк ЦентрКредит»')}
          onChange={e => setD(x => ({ ...x, orgName: e.target.value }))} /></div>
      <div className="field"><label htmlFor={`${uid}-reg`}>{tt('Аймақ (қала, ауыл)', 'Регион (город, село)')}</label>
        <input className="input" id={`${uid}-reg`} value={q} maxLength={60} autoComplete="off"
          placeholder={tt('Кемінде 2 әріп', 'Минимум 2 буквы')}
          onChange={e => { setQ(e.target.value); setD(x => ({ ...x, regionId: 0, regionName: '' })); }} />
        {d.regionId > 0 ? <p className="tiny" role="status"><span className="badge b-ok">{tt('Таңдалды', 'Выбрано')}</span> {d.regionName}</p> : null}
        {d.regionId === 0 && searching ? <p className="tiny muted" role="status">{tt('Іздеу…', 'Ищем…')}</p> : null}
        {d.regionId === 0 && found ? (
          found.length ? (
            <ul className="plt-regions" aria-label={tt('Аймақ нәтижелері', 'Результаты поиска региона')}>
              {found.map(r => (
                <li key={r.id}>
                  <button type="button" className="row" onClick={() => { setD(x => ({ ...x, regionId: r.id, regionName: r.name })); setQ(r.name); }}>{r.name}</button>
                </li>
              ))}
            </ul>
          ) : !searching ? <p className="tiny muted" role="status">{tt('Ештеңе табылмады.', 'Ничего не найдено.')}</p> : null
        ) : null}
      </div>
      <fieldset className="field plt-langs">
        <legend>{tt('Құжат тілі', 'Язык документа')}</legend>
        <div className="chips wrap">{CERT_LANGS.map(l => (
          <label key={l.code} className="chip" style={{ cursor: 'pointer' }}>
            <input type="checkbox" checked={d.languages.includes(l.code)} onChange={() => toggle(l.code)} /> {tt(...LANG_NAME[l.code])}
          </label>
        ))}</div>
      </fieldset>
      <CertDisclaimer />
      <ErrorLine err={err} />
      {expired ? <button className="link-btn" type="button" onClick={() => go('settings')}>{tt('Қайта кіру', 'Войти снова')}</button> : null}
      <div className="btn-row">
        {onCancel ? <button className="btn ghost" type="button" disabled={busy} onClick={onCancel}>{tt('Бас тарту', 'Отмена')}</button> : null}
        <button className="btn" type="submit" id={direct ? 'certConfirm' : 'certNext'} disabled={!ready || busy}>
          {direct ? (busy ? tt('Жіберіліп жатыр…', 'Отправляем…') : tt('Растау', 'Подтвердить')) : tt('Жалғастыру', 'Продолжить')}
        </button>
      </div>
      {!ready ? <p className="tiny muted">{tt('Қайда беріледі, аймақты тізімнен таңдаңыз және кемінде бір тілді белгілеңіз.', 'Укажите, куда, выберите регион из списка и хотя бы один язык.')}</p> : null}
      {cfg.features.docreq ? <button className="link-btn" type="button" onClick={() => go('docs')}>{tt('Басқа құжаттар: «Құжаттарым»', 'Другие документы: «Мои документы»')}</button> : null}
    </form>
  );
}

/** «Справка алу» on the Platonus screen: the button, the form and the list with statuses */
export function CertificateSection() {
  const { tt, toast } = useApp();
  const c = useCertList(true);
  const [open, setOpen] = useState(false);
  const items = (c.list?.items ?? []).filter(a => a.certificate);
  return (
    <section className="section" id="pltCerts" aria-labelledby="pltCertsH">
      <div className="section-head"><h2 id="pltCertsH">{tt('Анықтамалар', 'Справки')}</h2></div>
      {open ? (
        <CertForm onCancel={() => setOpen(false)} onSubmitted={(_a, state) => {
          setOpen(false); c.restart();
          toast(state === 'ready' ? tt('Анықтама дайын', 'Справка готова') : tt('Өтінім жіберілді', 'Заявка отправлена'));
        }} />
      ) : (
        <div className="card">
          <p className="small">{tt('Platonus арқылы «по месту требования» анықтамасын алыңыз: ҚАТУ оны бірнеше минутта береді.', 'Получите справку «по месту требования» через Platonus: КАТУ выдаёт её за несколько минут.')}</p>
          <CertDisclaimer />
          <button className="btn" type="button" id="certStart" onClick={() => setOpen(true)}><Icon n="plus" s={18} /> {tt('Справка алу', 'Получить справку')}</button>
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
export function CertChatCard({ draft, appId, onSubmitted }: { draft: Partial<CertDraft>; appId?: number; onSubmitted: (a: CertApplication) => void }) {
  const { tt } = useApp();
  const c = useCertList(appId != null);
  const app = appId != null ? c.list?.items.find(a => a.id === appId) : undefined;
  if (appId != null) {
    return (
      <div className="card plt-chat-card" id="certChatDone">
        <b>{tt('Анықтама өтінімі жіберілді', 'Заявка на справку отправлена')}</b>
        {app ? <ul className="plt-certs"><CertRow a={app} /></ul> : <p className="tiny muted" role="status">{tt('Күй тексерілуде…', 'Проверяем статус…')}</p>}
        {c.timedOut ? <button className="link-btn" type="button" onClick={c.restart}>{tt('Күйді тексеру', 'Проверить статус')}</button> : null}
      </div>
    );
  }
  return (
    <div className="plt-chat-card" id="certChatCard">
      <p className="small"><b>{tt('Анықтама өтінімінің жобасы', 'Черновик заявки на справку')}</b>: {tt('тексеріп, қажет болса түзетіңіз. «Растау» басқанша ештеңе жіберілмейді.', 'проверьте и при необходимости поправьте. Пока вы не нажмёте «Подтвердить», ничего не отправляется.')}</p>
      <CertForm initial={draft} direct onSubmitted={a => onSubmitted(a)} />
    </div>
  );
}
