'use client';
/* Settings → «Хабарламалар» → «WhatsApp»: link the account to the SIVA WhatsApp bot with a one-time code (10 minutes),
   unlink it, and the opt-in switch for lesson reminders. Shown only while the whatsapp feature switch is on and the
   student is signed in. Endpoints: the contract at the top of backend/internal/wabot/http.go
   (GET/PUT/DELETE /api/me/whatsapp, POST /api/me/whatsapp/code); the pure parts are in lib/wa.ts. */
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { ConfirmSheet } from '@/components/ui';
import { ErrorLine, errText, hasAccount, Loading, useFeature, useLoad } from '@/components/views/common';
import { api, useAccount } from '@/lib/account';
import { envBotNumber, formatCountdown, parseCode, parseStatus, secondsLeft, spellCode, waLink, type WaCode, type WaStatus } from '@/lib/wa';

export function WhatsAppSettings() {
  const acc = useAccount();
  // the account features of the bot have their own switch (FEATURE_WHATSAPP_PRIVATE): groups can run without them
  const on = useFeature('whatsapp');
  const priv = useFeature('whatsapp_private');
  if (!on || !priv || !hasAccount(acc)) return null;
  return <WhatsAppSettings_ />;
}

function WhatsAppSettings_() {
  const { tt, lang, toast, openSheet } = useApp();
  const load = useLoad<unknown>('/api/me/whatsapp');
  const [fresh, setFresh] = useState<WaStatus | null>(null);
  const [code, setCode] = useState<WaCode | null>(null);
  const [left, setLeft] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const status = fresh ?? (load.data ? parseStatus(load.data) : null);

  useEffect(() => {
    if (status?.enabled && window.location.hash === '#wa-settings') {
      document.getElementById('wa-settings')?.scrollIntoView({ block: 'center' });
    }
  }, [status?.enabled]);

  // the countdown ticks while a code is shown; at zero the code is dropped
  useEffect(() => {
    if (!code) return;
    const tick = () => { const s = secondsLeft(code.expiresAt); setLeft(s); if (s === 0) setCode(null); };
    tick();
    const t = setInterval(tick, 1000);
    return () => clearInterval(t);
  }, [code]);

  // while a code is open, look for the moment the student sends it to the bot
  useEffect(() => {
    if (!code) return;
    let live = true;
    const t = setInterval(async () => {
      try {
        const s = parseStatus(await api('/api/me/whatsapp', { lang, cache: 'no-store' }));
        if (live && s.linked) { setFresh(s); setCode(null); toast(tt('WhatsApp қосылды', 'WhatsApp подключён')); }
      } catch { /* the next tick tries again */ }
    }, 4000);
    return () => { live = false; clearInterval(t); };
  }, [code, lang, toast, tt]);

  const issue = async () => {
    setBusy(true); setError('');
    try {
      const c = parseCode(await api('/api/me/whatsapp/code', { method: 'POST', body: {}, lang }));
      if (!c) throw new Error('bad reply');
      setCode(c);
    } catch (e) { setError(errText(e, tt('Код алынбады. Кейінірек қайталаңыз.', 'Не удалось получить код. Попробуйте позже.'))); }
    finally { setBusy(false); }
  };

  const unlink = async () => {
    setBusy(true); setError('');
    try {
      await api('/api/me/whatsapp', { method: 'DELETE', lang });
      setFresh(st => (st ?? status) && { ...(st ?? status)!, linked: false, maskedPhone: '', linkedAt: '', reminders: false });
      setCode(null);
      toast(tt('WhatsApp ажыратылды', 'WhatsApp отключён'));
    } catch (e) { setError(errText(e, tt('Болмады. Кейінірек қайталаңыз.', 'Не получилось. Попробуйте позже.'))); }
    finally { setBusy(false); }
  };

  const setReminders = async (enabled: boolean) => {
    if (!status) return;
    const before = status;
    setFresh({ ...status, reminders: enabled });
    setBusy(true); setError('');
    try {
      setFresh(parseStatus(await api('/api/me/whatsapp', { method: 'PUT', body: { remindLessons: enabled }, lang })));
    } catch (e) {
      setFresh(before);
      setError(errText(e, tt('Сақталмады', 'Не сохранилось')));
    } finally { setBusy(false); }
  };

  if (!status) return load.err ? <ErrorLine err={load.err} /> : <Loading />;
  if (!status.enabled) return null; // the bot is not configured on the server

  const link = code ? waLink(code.botNumber || status.botNumber || envBotNumber(), code.code) : '';
  return (
    <>
      <div className="card" id="wa-settings">
        <h3 className="row-title">{tt('WhatsApp қосу', 'Подключить WhatsApp')}</h3>
        {status.linked ? (
          <>
            <p className="small">{tt('WhatsApp байланысқан', 'WhatsApp подключён')}{status.maskedPhone ? <>: <span dir="ltr">{status.maskedPhone}</span></> : status.linkedAt ? <>{' · '}{new Date(status.linkedAt).toLocaleDateString(lang === 'en' ? 'en-GB' : lang)}</> : null}</p>
            <button type="button" className="btn danger" disabled={busy}
              onClick={() => openSheet(<ConfirmSheet msg={tt('WhatsApp-ты ажыратуға бола ма? Бот сізге жазбайды.', 'Отключить WhatsApp? Бот перестанет вам писать.')} yesLabel={tt('Ажырату', 'Отключить')} yes={unlink} />)}>
              {tt('Ажырату', 'Отключить')}
            </button>
          </>
        ) : code ? (
          <>
            <p className="small">{tt('WhatsApp-та SIVA нөміріне осы кодты жіберіңіз', 'Отправьте этот код на номер SIVA в WhatsApp')}</p>
            <div className="qr" role="group" aria-label={tt('Бір реттік код', 'Одноразовый код')}>
              <span className="code" id="waCode" style={{ fontSize: 'var(--fs-xl)' }} aria-label={spellCode(code.code)}>{code.code}</span>
            </div>
            <p className="small muted" aria-live="off">{tt('Код жарамды:', 'Код действует:')} <b>{formatCountdown(left)}</b></p>
            <ol className="small">
              <li>{tt('WhatsApp-ты ашыңыз', 'Откройте WhatsApp')}</li>
              <li>{tt('SIVA нөміріне осы кодты жіберіңіз', 'Отправьте код на номер SIVA')}</li>
              <li>{tt('Бот байланыстырғанын растайды', 'Бот подтвердит, что аккаунт связан')}</li>
            </ol>
            {link ? <a className="btn" id="waOpen" href={link} target="_blank" rel="noopener noreferrer">{tt('WhatsApp-ты ашу', 'Открыть WhatsApp')}</a> : null}
            <button type="button" className="btn ghost" disabled={busy} onClick={issue}>{tt('Жаңа код', 'Новый код')}</button>
          </>
        ) : (
          <>
            <p className="small muted">{tt('SIVA ботымен WhatsApp-та сөйлесіңіз: кесте, дедлайндар, бағалар.', 'Общайтесь с ботом SIVA в WhatsApp: расписание, дедлайны, оценки.')}</p>
            <button type="button" className="btn" id="waStart" disabled={busy} onClick={issue}>{tt('WhatsApp қосу', 'Подключить WhatsApp')}</button>
          </>
        )}
        <ErrorLine err={error} />
      </div>
      <div className="group">
        <label className="row toggle-row">
          <span className="row-main"><span className="row-title">{tt('WhatsApp-қа еске салғыштар', 'Напоминания в WhatsApp')}</span>
            <span className="row-sub">{status.linked ? tt('Сабақ туралы еске салу WhatsApp-қа келеді. Әдепкіде өшірулі.', 'Напоминания о парах приходят в WhatsApp. По умолчанию выключено.') : tt('Алдымен WhatsApp-ты қосыңыз.', 'Сначала подключите WhatsApp.')}</span></span>
          <input type="checkbox" id="waReminders" checked={status.reminders} disabled={busy || !status.linked} onChange={e => setReminders(e.target.checked)} />
        </label>
      </div>
    </>
  );
}
