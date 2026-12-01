'use client';
/* The page behind the bot's one-time Platonus link. The token alone signs nobody in: the page shows whose account the
   link opens (nothing is spent), «continue» makes the bot send a confirmation code to that account's own WhatsApp chat,
   and the token is spent only together with that code (POST /api/auth/whatsapp/link). A link sent to someone else by an
   attacker therefore leads nowhere: the code goes to the attacker's chat, not to the person who opened the page.
   A browser already signed in as another account is switched only after an explicit confirmation. The Platonus
   password is typed on the next page, never in WhatsApp. */
import { useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { ApiError, loadMe, useAccount, waConsumeLink, waPeekLink, waSendLinkCode, type WaLinkInfo } from '@/lib/account';
import { cleanCode, linkTokenFromHash, RESEND_SECONDS, RETURN_KEY, safeRedirect } from '@/lib/wa-signup';

type Phase = 'loading' | 'ready' | 'code' | 'done' | 'bad' | 'missing';

export function WaLink() {
  const { tt, S } = useApp();
  const acc = useAccount();
  const token = useRef('');
  const [phase, setPhase] = useState<Phase>('loading');
  const [info, setInfo] = useState<WaLinkInfo | null>(null);
  const [code, setCode] = useState('');
  const [replace, setReplace] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [wait, setWait] = useState(0);
  const [next, setNext] = useState('');
  const lang = S.lang;
  const langRef = useRef(lang); // the device language settles after hydration: it must not repeat the peek
  useEffect(() => { langRef.current = lang; }, [lang]);

  // this page has no app shell, which is what loads the account: without it a session of another account would go unseen
  useEffect(() => { void loadMe(); }, []);

  useEffect(() => {
    // StrictMode runs this effect twice in development and the second run no longer sees the fragment: keep the token
    const t = linkTokenFromHash(window.location.hash);
    if (t) token.current = t;
    // the token stays in memory only: drop it from the address bar and the history entry
    try { window.history.replaceState(null, '', window.location.pathname); } catch { /* ignore */ }
    if (!token.current) { setPhase('missing'); return; }
    let live = true;
    waPeekLink(token.current, langRef.current).then(i => { if (live) { setInfo(i); setPhase(p => (p === 'loading' ? 'ready' : p)); } })
      .catch(e => { if (live) { setErr(e instanceof ApiError || e instanceof Error ? e.message : ''); setPhase('bad'); } });
    return () => { live = false; };
  }, []);

  useEffect(() => {
    if (wait <= 0) return;
    const t = window.setTimeout(() => setWait(w => w - 1), 1000);
    return () => window.clearTimeout(t);
  }, [wait]);

  const fail = (e: unknown) => {
    if (e instanceof ApiError && e.code === 'invalid_link') { setPhase('bad'); setErr(e.message); return; }
    setErr(e instanceof ApiError || e instanceof Error ? e.message : tt('Болмады', 'Не получилось'));
  };

  // another account is open in this browser: switching needs the student's explicit tick
  const conflict = !!(acc.user && info && info.userId && acc.user.id !== info.userId);

  const sendCode = async () => {
    if (busy || !token.current) return;
    setBusy(true); setErr('');
    try { await waSendLinkCode(token.current, lang); setPhase('code'); setCode(''); setWait(RESEND_SECONDS); } catch (e) { fail(e); } finally { setBusy(false); }
  };

  const confirm = async (e: React.FormEvent) => {
    e.preventDefault();
    const c = cleanCode(code);
    if (busy || !c || !token.current) return;
    setBusy(true); setErr('');
    try {
      const to = safeRedirect(await waConsumeLink(token.current, c, replace, lang));
      token.current = '';
      try { window.sessionStorage.setItem(RETURN_KEY, '1'); } catch { /* ignore */ }
      setNext(to);
      setPhase('done');
    } catch (x) { fail(x); setCode(''); } finally { setBusy(false); }
  };

  const who = info ? (info.name || tt('SIVA аккаунты', 'аккаунт SIVA')) + (info.tail ? ` (WhatsApp ••••${info.tail})` : '') : '';

  return (
    <div className="section" id="waLink" style={{ maxWidth: 520, margin: '0 auto', padding: '24px 16px' }}>
      <Logo />
      <h1 style={{ fontSize: 'var(--fs-h2, 1.4rem)' }}>{tt('SIVA — Platonus қосу', 'SIVA — подключение Platonus')}</h1>
      {phase === 'loading' ? <p className="small muted" role="status">{tt('Күте тұрыңыз…', 'Подождите…')}</p> : null}
      {phase === 'ready' ? (
        <div className="card" id="waLinkReady">
          <p>{tt('Сілтеме мына аккаунтқа апарады:', 'Ссылка ведёт в этот аккаунт:')}</p>
          <p><b id="waLinkWho">{who}</b></p>
          <p className="note">{tt('Бұл сіздің аккаунтыңыз болса, жалғастырыңыз: бот WhatsApp-қа растау коды жібереді. Сілтемені басқа адам жіберсе, жалғастырмаңыз: оның аккаунтына Platonus қосып алмаңыз.',
            'Если это ваш аккаунт, продолжайте: бот пришлёт код подтверждения в WhatsApp. Если ссылку прислал другой человек, не продолжайте: вы подключите Platonus к его аккаунту.')}</p>
          {conflict ? (
            <label className="check"><input type="checkbox" id="waLinkReplace" checked={replace} onChange={e => setReplace(e.target.checked)} />
              <span>{tt(`Бұл браузерде басқа аккаунт ашық (${acc.user?.name ?? ''}). Одан шығып, жоғарыдағы аккаунтқа кіруді растаймын.`, `В этом браузере открыт другой аккаунт (${acc.user?.name ?? ''}). Подтверждаю: выйти из него и войти в аккаунт выше.`)}</span></label>
          ) : null}
          {err ? <p className="small urgent" role="alert">{err}</p> : null}
          <button className="btn" type="button" id="waLinkGo" disabled={busy || (conflict && !replace)} onClick={() => void sendCode()}>
            {busy ? tt('Күте тұрыңыз…', 'Подождите…') : tt('Жалғастыру: код жіберу', 'Продолжить: отправить код')}
          </button>
        </div>
      ) : null}
      {phase === 'code' ? (
        <form className="card" id="waLinkCodeForm" onSubmit={confirm} autoComplete="off">
          <p>{tt('WhatsApp-қа 8 санды код жіберілді. Оны осында енгізіңіз.', 'В WhatsApp отправлен 8-значный код. Введите его здесь.')}</p>
          <div className="field"><label htmlFor="waLinkCode">{tt('WhatsApp-тағы код', 'Код из WhatsApp')}</label>
            <input className="input" id="waLinkCode" value={code} onChange={e => setCode(e.target.value.replace(/[^\d\s-]/g, '').slice(0, 11))} inputMode="numeric"
              autoComplete="one-time-code" pattern="[0-9 -]*" maxLength={11} placeholder="12345678" autoFocus required /></div>
          {err ? <p className="small urgent" role="alert">{err}</p> : null}
          <div className="btn-row">
            <button className="btn" type="submit" id="waLinkConfirm" disabled={busy || !cleanCode(code)}>{busy ? tt('Тексеріліп жатыр…', 'Проверяем…') : tt('Растау', 'Подтвердить')}</button>
          </div>
          <button className="link-btn" type="button" id="waLinkResend" disabled={busy || wait > 0} onClick={() => void sendCode()}>
            {wait > 0 ? tt(`Қайта жіберу: ${wait} с`, `Отправить снова: ${wait} с`) : tt('Кодты қайта жіберу', 'Отправить код снова')}
          </button>
        </form>
      ) : null}
      {phase === 'done' ? (
        <div className="card" role="status" id="waLinkDone">
          <p><b>{tt('Platonus қосу бетіне өтіп жатырсыз.', 'Переходим на страницу подключения Platonus.')}</b></p>
          <p>{tt('Platonus-ты қосқаннан кейін WhatsApp-қа оралыңыз: бот сізді күтеді.', 'После подключения Platonus вернитесь в WhatsApp: бот ждёт вас там.')}</p>
          <a className="btn" href={next} id="waLinkNext">{tt('Platonus қосуға өту', 'Перейти к подключению Platonus')}</a>
        </div>
      ) : null}
      {phase === 'bad' || phase === 'missing' ? (
        <div className="card" role="alert" id="waLinkBad">
          <p><b>{tt('Сілтеме жарамсыз', 'Ссылка недействительна')}</b></p>
          <p>{err || tt('Сілтеме 10 минут жарамды және 5 қате кодтан кейін жабылады. WhatsApp-та SIVA ботына «Platonus қосу» деп жазып, жаңасын алыңыз.',
            'Ссылка действует 10 минут и закрывается после 5 неверных кодов. Напишите боту SIVA в WhatsApp «подключить Platonus», чтобы получить новую.')}</p>
        </div>
      ) : null}
    </div>
  );
}
