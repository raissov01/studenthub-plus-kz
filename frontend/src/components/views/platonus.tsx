'use client';
/* Settings → Аккаунт → «Platonus»: connect the student's university Platonus account (docs/PLATONUS.md). SIVA is an
   unofficial bridge: the password goes to the university's Platonus once, from our server, and is not kept; only the
   Platonus session is kept, encrypted. Shown only while the server offers it (cfg.platonusConnect); the status is
   loaded here in the browser, never in the static shell. */
import { useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { ApiError, connectPlatonus, disconnectPlatonus, getPlatonusStatus, type PlatonusStatus } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { botChatLink, RETURN_KEY } from '@/lib/wa-signup';

const errText = (e: unknown, fb: string) => (e instanceof ApiError || e instanceof Error ? e.message : fb);

export function PlatonusCard() {
  const { tt, S, toast } = useApp();
  const l = S.lang;
  const cfg = useConfig();
  const [st, setSt] = useState<PlatonusStatus | null>(null);
  const [failed, setFailed] = useState(false);
  const [form, setForm] = useState(false);
  const [uni, setUni] = useState('');
  const [login, setLogin] = useState('');
  const [pass, setPass] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const loginRef = useRef<HTMLInputElement>(null);
  const on = cfg.platonusConnect;
  const unis = cfg.platonusUniversities;
  const lang = S.lang;

  useEffect(() => {
    if (!on) return;
    const ac = new AbortController();
    getPlatonusStatus(lang, ac.signal).then(setSt).catch(e => { if (!ac.signal.aborted && !(e instanceof ApiError && e.status === 404)) setFailed(true); });
    return () => ac.abort();
  }, [on, lang]);
  useEffect(() => { if (form) loginRef.current?.focus(); }, [form]);

  if (!on || unis.length === 0 || failed || !st) return null;
  const chosen = uni && unis.some(u => u.id === uni) ? uni : unis[0].id;
  const uniName = (id?: string) => { const u = unis.find(x => x.id === id); return u ? (u.names[l] ?? u.names.kk ?? u.name) : ''; };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !login.trim() || !pass) return;
    setBusy(true); setErr('');
    const body = { university: chosen, login: login.trim(), password: pass };
    setPass(''); // the password lives in this closure for the one request only
    try {
      const kept = await connectPlatonus(body, lang);
      setSt(await getPlatonusStatus(lang));
      if (kept === 'active') { setForm(false); setLogin(''); toast(tt('Platonus қосылды', 'Platonus подключён')); }
      else setErr(kept === 'skipped'
        ? tt('Platonus расталды, бірақ сессия сақталмады: алдымен деректер келісімін беріңіз.', 'Platonus подтверждён, но сессия не сохранена: сначала дайте согласие на данные.')
        : tt('Platonus расталды, бірақ сессияны сақтау болмады. Қайталап көріңіз.', 'Platonus подтверждён, но сохранить сессию не вышло. Попробуйте ещё раз.'));
    } catch (x) { setErr(errText(x, tt('Болмады', 'Не получилось'))); } finally { setBusy(false); }
  };
  const disconnect = async () => {
    setBusy(true);
    try { setSt(await disconnectPlatonus(lang)); toast(tt('Platonus ажыратылды', 'Platonus отключён')); } catch (x) { toast(errText(x, tt('Болмады', 'Не получилось'))); } finally { setBusy(false); }
  };

  const fromWa = (() => { try { return window.sessionStorage.getItem(RETURN_KEY) === '1'; } catch { return false; } })();
  const waBack = botChatLink(cfg.botNumber);
  return (
    <section className="section" aria-labelledby="platonusH">
      <h2 id="platonusH">Platonus</h2>
      {fromWa ? (
        <div className="card" id="waReturn" role="note">
          <b>{st.status === 'active' ? tt('Platonus қосылды — WhatsApp-қа оралыңыз', 'Platonus подключён — вернитесь в WhatsApp') : tt('Platonus-ты қосып, WhatsApp-қа оралыңыз', 'Подключите Platonus и вернитесь в WhatsApp')}</b>
          <p className="note">{tt('Құпиясөзді тек осы бетте енгізіңіз, WhatsApp-қа жазбаңыз. Біткен соң ботқа «бағаларым» деп жазыңыз.', 'Пароль вводите только на этой странице, не пишите его в WhatsApp. Когда закончите, напишите боту «мои оценки».')}</p>
          {waBack ? <a className="btn ghost" href={waBack} target="_blank" rel="noreferrer noopener">{tt('WhatsApp-қа оралу', 'Вернуться в WhatsApp')}</a> : null}
        </div>
      ) : null}
      <div className="card">
        {st.status === 'active' ? (
          <>
            <div className="card-row">
              <div style={{ flex: 1, minWidth: 0 }}>
                <b>{tt('Platonus қосылған', 'Platonus подключён')}</b>
                <p className="note">{uniName(st.university)}{st.loginMask ? ` · ${st.loginMask}` : ''}</p>
              </div>
              <span className="badge b-ok">{tt('белсенді', 'активно')}</span>
            </div>
            <button className="btn ghost" type="button" disabled={busy} onClick={disconnect}>{tt('Ажырату', 'Отключить')}</button>
          </>
        ) : null}
        {st.status === 'expired' && !form ? (
          <>
            <div className="card-row">
              <div style={{ flex: 1, minWidth: 0 }}>
                <b>{st.reason === 'password_changed' ? tt('Platonus паролі өзгерген, қайта кіріңіз', 'Пароль Platonus изменён, войдите снова') : tt('Platonus сессиясы аяқталды', 'Сессия Platonus истекла')}</b>
                <p className="note">{tt('Қайта кіріңіз: SIVA сессияны қазір өзі жаңарта алмады.', 'Войдите снова: SIVA не смог сейчас сам обновить сессию.')}{st.loginMask ? ` ${st.loginMask}` : ''}</p>
              </div>
              <span className="badge b-sun">{tt('аяқталды', 'истекла')}</span>
            </div>
            <div className="btn-row">
              <button className="btn" type="button" onClick={() => setForm(true)}>{tt('Қайта кіру', 'Войти снова')}</button>
              <button className="btn ghost" type="button" disabled={busy} onClick={disconnect}>{tt('Ажырату', 'Отключить')}</button>
            </div>
          </>
        ) : null}
        {st.status === 'none' && !form ? (
          <>
            <b>{tt('Platonus-ты қосу', 'Подключить Platonus')}</b>
            <p className="note">{tt('Университет жүйесінің аккаунтымен студент екеніңізді растап, келешекте кесте мен бағаларды көрсетеміз.', 'Подтвердите, что вы студент, аккаунтом университетской системы; позже мы покажем расписание и оценки.')}</p>
          </>
        ) : null}
        {(form || st.status === 'none') ? (
          form ? (
            <form onSubmit={submit} autoComplete="off">
              {unis.length > 1 ? (
                <div className="field"><label htmlFor="plUni">{tt('Университет', 'Университет')}</label>
                  <select className="input" id="plUni" value={chosen} onChange={e => setUni(e.target.value)}>
                    {unis.map(u => <option key={u.id} value={u.id}>{u.names[l] ?? u.names.kk ?? u.name}</option>)}
                  </select></div>
              ) : <p className="note">{uniName(chosen)}</p>}
              <div className="field"><label htmlFor="plLogin">{tt('Platonus логині (университет email)', 'Логин Platonus (email университета)')}</label>
                <input className="input" id="plLogin" ref={loginRef} value={login} onChange={e => setLogin(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} inputMode="email" placeholder="25b…@kazatu.edu.kz" maxLength={120} required /></div>
              <div className="field"><label htmlFor="plPass">{tt('Platonus құпиясөзі', 'Пароль Platonus')}</label>
                <input className="input" id="plPass" type="password" value={pass} onChange={e => setPass(e.target.value)} autoComplete="off" maxLength={256} required /></div>
              <p className="note">{tt('SIVA — ресми емес қосымша. Пароль шифрланып сақталады — SIVA Platonus сессиясын өзі жаңартып отырады.', 'SIVA — неофициальное приложение. Пароль хранится в зашифрованном виде — SIVA сам обновляет сессию Platonus.')}</p>
              {err ? <p className="small urgent" role="alert">{err}</p> : null}
              <div className="btn-row">
                <button className="btn ghost" type="button" disabled={busy} onClick={() => { setForm(false); setPass(''); setErr(''); }}>{tt('Бас тарту', 'Отмена')}</button>
                <button className="btn" type="submit" disabled={busy || !login.trim() || !pass}>{busy ? tt('Тексеріліп жатыр…', 'Проверяем…') : tt('Қосу', 'Подключить')}</button>
              </div>
            </form>
          ) : (
            <>
              <p className="note">{tt('SIVA — ресми емес қосымша. Пароль шифрланып сақталады — SIVA Platonus сессиясын өзі жаңартып отырады.', 'SIVA — неофициальное приложение. Пароль хранится в зашифрованном виде — SIVA сам обновляет сессию Platonus.')}</p>
              <button className="btn" type="button" onClick={() => setForm(true)}>{tt('Platonus-ты қосу', 'Подключить Platonus')}</button>
            </>
          )
        ) : null}
      </div>
    </section>
  );
}
