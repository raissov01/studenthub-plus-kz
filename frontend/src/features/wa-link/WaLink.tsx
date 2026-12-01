'use client';
/* The page behind the bot's one-time Platonus link: asks the student to confirm, spends the token (POST
   /api/auth/whatsapp/link; the server opens the browser session) and moves on to the Platonus tab of «Бағалар».
   The password is typed there, never in WhatsApp. */
import { useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { ApiError, waConsumeLink } from '@/lib/account';
import { linkTokenFromHash, RETURN_KEY, safeRedirect } from '@/lib/wa-signup';

type Phase = 'ready' | 'busy' | 'done' | 'bad' | 'missing';

export function WaLink() {
  const { tt, S } = useApp();
  const token = useRef('');
  const [phase, setPhase] = useState<Phase>('busy');
  const [err, setErr] = useState('');
  const [next, setNext] = useState('');

  useEffect(() => {
    token.current = linkTokenFromHash(window.location.hash);
    // the token stays in memory only: drop it from the address bar and the history entry
    try { window.history.replaceState(null, '', window.location.pathname); } catch { /* ignore */ }
    setPhase(token.current ? 'ready' : 'missing');
  }, []);

  useEffect(() => {
    if (phase !== 'done' || !next) return;
    const t = window.setTimeout(() => window.location.assign(next), 2500);
    return () => window.clearTimeout(t);
  }, [phase, next]);

  const go = async () => {
    if (phase !== 'ready' || !token.current) return;
    const t = token.current;
    token.current = '';
    setPhase('busy'); setErr('');
    try {
      const to = safeRedirect(await waConsumeLink(t, S.lang));
      try { window.sessionStorage.setItem(RETURN_KEY, '1'); } catch { /* ignore */ }
      setNext(to);
      setPhase('done');
    } catch (e) {
      setErr(e instanceof ApiError || e instanceof Error ? e.message : '');
      setPhase('bad');
    }
  };

  return (
    <div className="section" id="waLink" style={{ maxWidth: 520, margin: '0 auto', padding: '24px 16px' }}>
      <Logo />
      <h1 style={{ fontSize: 'var(--fs-h2, 1.4rem)' }}>{tt('SIVA — Platonus қосу', 'SIVA — подключение Platonus')}</h1>
      {phase === 'ready' || phase === 'busy' ? (
        <div className="card">
          <p>{tt('Сіз WhatsApp-тағы SIVA ботынан келдіңіз. Жалғастырсаңыз, осы браузерде WhatsApp нөміріңізге байланған SIVA аккаунтына кіресіз, содан кейін Platonus-ты қосасыз.',
            'Вы пришли из бота SIVA в WhatsApp. Если продолжите, в этом браузере вы войдёте в аккаунт SIVA, привязанный к вашему номеру WhatsApp, и сможете подключить Platonus.')}</p>
          <p className="note">{tt('Сілтемені басқа адам жіберген болса, жалғастырмаңыз. Platonus құпиясөзін WhatsApp-қа жазбаңыз: оны тек келесі бетте енгізесіз.',
            'Если ссылку прислал кто-то другой, не продолжайте. Пароль Platonus не пишите в WhatsApp: его вводят только на следующей странице.')}</p>
          <button className="btn" type="button" id="waLinkGo" disabled={phase === 'busy'} onClick={() => void go()}>
            {phase === 'busy' ? tt('Күте тұрыңыз…', 'Подождите…') : tt('Жалғастыру', 'Продолжить')}
          </button>
        </div>
      ) : null}
      {phase === 'done' ? (
        <div className="card" role="status" id="waLinkDone">
          <p><b>{tt('Platonus қосу бетіне өтіп жатырсыз.', 'Переходим на страницу подключения Platonus.')}</b></p>
          <p>{tt('Platonus-ты қосқаннан кейін WhatsApp-қа оралыңыз: бот сізді күтеді.', 'После подключения Platonus вернитесь в WhatsApp: бот ждёт вас там.')}</p>
          <a className="btn" href={next} id="waLinkNext">{tt('Platonus қосуға өту', 'Перейти к Platonus')}</a>
        </div>
      ) : null}
      {phase === 'bad' || phase === 'missing' ? (
        <div className="card" role="alert" id="waLinkBad">
          <p><b>{tt('Сілтеме жарамсыз', 'Ссылка недействительна')}</b></p>
          <p>{err || tt('Сілтеме бір рет қана ашылады және 10 минут жарамды. WhatsApp-та SIVA ботына «Platonus қосу» деп жазып, жаңасын алыңыз.',
            'Ссылка открывается один раз и действует 10 минут. Напишите боту SIVA в WhatsApp «подключить Platonus», чтобы получить новую.')}</p>
        </div>
      ) : null}
    </div>
  );
}
