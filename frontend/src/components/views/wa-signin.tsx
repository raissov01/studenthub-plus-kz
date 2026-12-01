'use client';
/* «WhatsApp арқылы кіру» (docs/WA_SIGNUP.md): the button and the two-step form of the sign-in sheet. The number gets a
   8-digit code from the SIVA bot; the screen says the same thing whether or not the number has an account, so it never
   reveals one. A new student does not register here: they write «тіркелу» to the bot in WhatsApp. */
import { useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { ApiError, waRequestCode, waVerifyCode } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { botChatLink, cleanCode, phoneOk, RESEND_SECONDS } from '@/lib/wa-signup';

/** the server offers it: the bot, its private chat and the sign-up feature are all on */
export function useWaSignIn(): boolean {
  const cfg = useConfig();
  return cfg.features.whatsapp === true && cfg.features.whatsapp_private === true && cfg.features.wa_signup === true;
}

/** a plain monogram, not the WhatsApp logo */
function WaMark() {
  return <span className="plt-mark" aria-hidden="true">W</span>;
}

export function WaSignInButton({ onClick }: { onClick: () => void }) {
  const { tt } = useApp();
  return (
    <button className="btn-plt" type="button" id="waSignIn" onClick={onClick}>
      <WaMark /> <span>{tt('WhatsApp арқылы кіру', 'Войти через WhatsApp')}</span>
    </button>
  );
}

export function WaSignInForm({ onBack, onDone }: { onBack: () => void; onDone: (needsConsent: boolean, note?: string) => void }) {
  const { tt, S } = useApp();
  const cfg = useConfig();
  const [step, setStep] = useState<'phone' | 'code'>('phone');
  const [phone, setPhone] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [wait, setWait] = useState(0);
  const phoneRef = useRef<HTMLInputElement>(null);
  const codeRef = useRef<HTMLInputElement>(null);
  useEffect(() => { (step === 'phone' ? phoneRef : codeRef).current?.focus(); }, [step]);
  useEffect(() => {
    if (wait <= 0) return;
    const t = window.setTimeout(() => setWait(w => w - 1), 1000);
    return () => window.clearTimeout(t);
  }, [wait]);
  const bot = botChatLink(cfg.botNumber);

  const fail = (e: unknown) => setErr(e instanceof ApiError || e instanceof Error ? e.message : tt('Болмады', 'Не получилось'));

  const send = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (busy || !phoneOk(phone)) return;
    setBusy(true); setErr('');
    try {
      await waRequestCode(phone.trim(), S.lang);
      setStep('code'); setCode(''); setWait(RESEND_SECONDS);
    } catch (x) { fail(x); } finally { setBusy(false); }
  };

  const verify = async (e: React.FormEvent) => {
    e.preventDefault();
    const c = cleanCode(code);
    if (busy || !c) return;
    setBusy(true); setErr('');
    try {
      const st = await waVerifyCode(phone.trim(), c, S.lang);
      onDone(st.needsConsent, tt('Кірдіңіз', 'Вы вошли'));
    } catch (x) { fail(x); setCode(''); } finally { setBusy(false); }
  };

  if (step === 'code') {
    return (
      <form onSubmit={verify} autoComplete="off" id="waCodeForm">
        <h2>{tt('WhatsApp арқылы кіру', 'Вход через WhatsApp')}</h2>
        <p className="small" id="waCodeNote">{tt(
          'Егер бұл нөмірге SIVA аккаунты байланған болса, WhatsApp-қа 8 санды код келеді (5 минут жарамды). Кодты осында енгізіңіз.',
          'Если к этому номеру привязан аккаунт SIVA, в WhatsApp придёт 8-значный код (действует 5 минут). Введите его здесь.')}</p>
        <div className="field"><label htmlFor="waCode">{tt('WhatsApp-тағы код', 'Код из WhatsApp')}</label>
          <input className="input" id="waCode" ref={codeRef} value={code} onChange={e => setCode(e.target.value.replace(/[^\d\s-]/g, '').slice(0, 11))}
            inputMode="numeric" autoComplete="one-time-code" pattern="[0-9 -]*" maxLength={11} placeholder="12345678" required /></div>
        {err ? <p className="small urgent" role="alert">{err}</p> : null}
        <div className="btn-row">
          <button className="btn ghost" type="button" disabled={busy} onClick={() => { setStep('phone'); setErr(''); setCode(''); }}>{tt('Нөмірді өзгерту', 'Сменить номер')}</button>
          <button className="btn" type="submit" disabled={busy || !cleanCode(code)}>{busy ? tt('Тексеріліп жатыр…', 'Проверяем…') : tt('Кіру', 'Войти')}</button>
        </div>
        <button className="link-btn" type="button" id="waResend" disabled={busy || wait > 0} onClick={() => void send()}>
          {wait > 0 ? tt(`Қайта жіберу: ${wait} с`, `Отправить снова: ${wait} с`) : tt('Кодты қайта жіберу', 'Отправить код снова')}
        </button>
        <p className="tiny muted">{tt('Код келмесе: нөмірге SIVA аккаунты байланбаған болуы мүмкін.', 'Если код не пришёл, к номеру, возможно, не привязан аккаунт.')}</p>
      </form>
    );
  }
  return (
    <form onSubmit={send} autoComplete="off" id="waPhoneForm">
      <h2>{tt('WhatsApp арқылы кіру', 'Вход через WhatsApp')}</h2>
      <p className="small muted">{tt('WhatsApp нөміріңізді енгізіңіз: SIVA боты бір реттік код жібереді. Құпиясөз керек емес.', 'Введите номер WhatsApp: бот SIVA пришлёт одноразовый код. Пароль не нужен.')}</p>
      <div className="field"><label htmlFor="waPhone">{tt('WhatsApp нөмірі', 'Номер WhatsApp')}</label>
        <input className="input" id="waPhone" ref={phoneRef} value={phone} onChange={e => setPhone(e.target.value.slice(0, 24))}
          type="tel" inputMode="tel" autoComplete="tel" placeholder="+7 701 123 45 67" required /></div>
      {err ? <p className="small urgent" role="alert">{err}</p> : null}
      <div className="btn-row">
        <button className="btn ghost" type="button" disabled={busy} onClick={onBack}>{tt('Артқа', 'Назад')}</button>
        <button className="btn" type="submit" disabled={busy || !phoneOk(phone)}>{busy ? tt('Жіберіліп жатыр…', 'Отправляем…') : tt('Код алу', 'Получить код')}</button>
      </div>
      <p className="tiny muted">{tt('Әлі аккаунтыңыз жоқ па? ', 'Ещё нет аккаунта? ')}{bot
        ? <a href={bot} target="_blank" rel="noreferrer noopener">{tt('Ботқа «тіркелу» деп жазыңыз', 'Напишите боту «регистрация»')}</a>
        : tt('SIVA ботына WhatsApp-та «тіркелу» деп жазыңыз.', 'Напишите боту SIVA в WhatsApp «регистрация».')}</p>
    </form>
  );
}
