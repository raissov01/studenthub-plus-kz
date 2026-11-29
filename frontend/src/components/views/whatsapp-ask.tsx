'use client';
/* «WhatsApp-та сұра»: click-to-chat with SIVA (wa.me, the message starts with «Сива, ») and a QR of the same link for
   posters and sharing. Shown only when FEATURE_WHATSAPP is on and the bot's number is known, looked up in this order: public
   /api/config botNumber (top level), NEXT_PUBLIC_WA_BOT_NUMBER, botNumber of GET /api/me/whatsapp for a signed-in student. */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { Qr } from '@/components/ui';
import { hasAccount, useFeature, useLoad } from '@/components/views/common';
import { useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { askLink, envBotNumber, parseStatus, resolveBotNumber } from '@/lib/wa';

export function WhatsAppAsk() {
  const on = useFeature('whatsapp');
  const acc = useAccount();
  const cfg = useConfig();
  if (!on) return null;
  const pub = resolveBotNumber(cfg.botNumber, envBotNumber());
  if (pub) return <AskCard number={pub} />;
  return hasAccount(acc) ? <AskFromApi /> : null;
}

function AskFromApi() {
  const load = useLoad<unknown>('/api/me/whatsapp');
  const num = load.data ? parseStatus(load.data).botNumber : '';
  return askLink(num) ? <AskCard number={num} /> : null;
}

function AskCard({ number }: { number: string }) {
  const { tt } = useApp();
  const [qr, setQr] = useState(false);
  const link = askLink(number);
  if (!link) return null;
  const caption = tt('Сканерле → Сивамен WhatsApp-та сөйлес', 'Сканируй → поговори с Сивой в WhatsApp');
  return (
    <section className="section">
      <div className="card">
        <p className="row-title">{tt('SIVA-дан WhatsApp-та сұра', 'Спроси SIVA в WhatsApp')}</p>
        <p className="row-sub">{tt('Сұрағыңызды жазыңыз, Сива жауап береді.', 'Напишите вопрос, и Сива ответит.')}</p>
        <div className="chips wrap">
          <a className="btn" href={link} target="_blank" rel="noopener noreferrer">{tt('WhatsApp-та сұра', 'Спросить в WhatsApp')}</a>
          <button className="btn ghost" type="button" aria-expanded={qr} onClick={() => setQr(v => !v)}>{qr ? tt('QR жасыру', 'Скрыть QR') : 'QR'}</button>
        </div>
        {qr ? (
          <div role="img" aria-label={tt('WhatsApp-та Сивамен сөйлесуге арналған QR-код', 'QR-код для чата с Сивой в WhatsApp')} style={{ marginTop: 12 }}>
            <Qr text={link} />
            <p className="small" style={{ textAlign: 'center', marginTop: 8 }}>{caption}</p>
          </div>
        ) : null}
      </div>
    </section>
  );
}
