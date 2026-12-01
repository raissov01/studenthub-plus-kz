'use client';
/* «Platonus арқылы кіру» (docs/PLATONUS.md): the sign-in button and form for the sign-in sheet, the password prompt
   that follows the consent screen of a new account, the connect sheet and the «Бағаларың SIVA-да өзі көрінсін» nudge
   for signed-in students who have not connected Platonus. SIVA is an unofficial bridge: the server verifies the password
   with the university and stores encrypted credentials when the student connects their data. In the browser it is
   cleared as soon as the request leaves, and is never written to the app state, storage or a log. */
import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useApp } from '@/components/app';
import { Icon, Row } from '@/components/ui';
import { hasAccount } from '@/components/views/common';
import { connectPlatonus, getPlatonusStatus, platonusSignIn, useAccount, type PlatonusStatus } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { useNetState } from '@/lib/netstate';
import { dismiss, nudgeMode, NUDGE_KEY, platonusErrorText, readDismissal, universityName, universityOffered } from '@/lib/platonus-ui';
import { useOnline } from '@/lib/pwa';

/** what the consent screen needs to ask for the password once more: the choice and the login, never the password */
export interface PlatonusPending { university: string; login: string }

/** the unofficial-bridge notice, the same words as Settings → Аккаунт → Platonus */
function Disclaimer({ connect = true }: { connect?: boolean }) {
  const { tt } = useApp();
  if (!connect) return <p className="note">{tt('SIVA — ресми емес қосымша. Бұл жолы құпиясөз тек кіру үшін қолданылады. Бұрын қосылған деректерді Баптаулардан ажырата аласыз.', 'SIVA — неофициальное приложение. Введённый пароль используется только для этого входа. Если данные уже подключены, отключить их можно в настройках.')}</p>;
  return <p className="note">{tt('SIVA — ресми емес қосымша. Пароль шифрланып сақталады — SIVA Platonus сессиясын өзі жаңартып отырады.', 'SIVA — неофициальное приложение. Пароль хранится в зашифрованном виде — SIVA сам обновляет сессию Platonus.')}</p>;
}

/* ---------- status shared by the nudge and the sheets ---------- */
const subs = new Set<() => void>();
/** a Platonus link changed (connected here): every nudge on screen asks again */
export const refreshPlatonusNudge = () => subs.forEach(f => f());

const storage = () => { try { return typeof window === 'undefined' ? null : window.localStorage; } catch { return null; } };
/* the snooze state is read through useSyncExternalStore: the static shell renders without it, the browser then reads it */
const dsubs = new Set<() => void>();
const subscribeDismiss = (f: () => void) => { dsubs.add(f); return () => { dsubs.delete(f); }; };
const dismissRaw = () => { try { return storage()?.getItem(NUDGE_KEY) ?? ''; } catch { return ''; } };
const noSub = () => () => {};
const minute = () => Math.floor(Date.now() / 60_000) * 60_000;

/** a plain monogram, not the Platonus logo */
export function PlatonusMark() {
  return <span className="plt-mark" aria-hidden="true">P</span>;
}

/* ---------- sign-in sheet pieces ---------- */
/** «Platonus арқылы кіру»: same weight as the Google button; shown while the server offers it (also in the Mini App: it is a plain form) */
export function PlatonusSignInButton({ onClick }: { onClick: () => void }) {
  const { tt } = useApp();
  return (
    <button className="btn-plt" type="button" id="platonusSignIn" onClick={onClick}>
      <PlatonusMark /> <span>{tt('Platonus арқылы кіру', 'Войти через Platonus')}</span>
    </button>
  );
}

function UniField({ id, unis, value, onChange }: { id: string; unis: ReturnType<typeof useConfig>['platonusUniversities']; value: string; onChange: (v: string) => void }) {
  const { tt, S } = useApp();
  if (unis.length <= 1) return <p className="note" id={`${id}One`}>{universityName(unis[0], S.lang)}</p>;
  return (
    <div className="field"><label htmlFor={id}>{tt('Университет', 'Университет')}</label>
      <select className="input" id={id} value={value} onChange={e => onChange(e.target.value)}>
        {unis.map(u => <option key={u.id} value={u.id}>{universityName(u, S.lang)}</option>)}
      </select></div>
  );
}

/** one line: what Platonus is and that SIVA is unofficial */
export const PLATONUS_WHAT = (tt: (kk: string, ru: string) => string) => tt('Platonus — университеттің оқу жүйесі, SIVA сол жерден кесте мен бағаңды алады; SIVA ресми емес.', 'Platonus — учебная система университета, SIVA берёт оттуда расписание и оценки; SIVA неофициальная.');

function LoginField({ id, value, onChange, inputRef }: { id: string; value: string; onChange: (v: string) => void; inputRef?: React.Ref<HTMLInputElement> }) {
  const { tt } = useApp();
  return (
    <div className="field"><label htmlFor={id}>{tt('Университет email, мысалы 25B12345@kazatu.edu.kz', 'Email университета, например 25B12345@kazatu.edu.kz')}</label>
      <input className="input" id={id} ref={inputRef} value={value} onChange={e => onChange(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} inputMode="email" placeholder="25B12345@kazatu.edu.kz" maxLength={120} required /></div>
  );
}

function PassField({ id, value, onChange }: { id: string; value: string; onChange: (v: string) => void }) {
  const { tt } = useApp();
  return (
    <div className="field"><label htmlFor={id}>{tt('Platonus құпиясөзі', 'Пароль Platonus')}</label>
      <input className="input" id={id} type="password" value={value} onChange={e => onChange(e.target.value)} autoComplete="off" maxLength={256} required /></div>
  );
}

/** the sign-in form. onDone gets the new state; `pending` is set when the student ticked «connect my data» but the
    account is new, so the session could not be kept yet (the consent screen comes first, then the password again) */
export function PlatonusSignInForm({ onBack, onDone }: { onBack: () => void; onDone: (needsConsent: boolean, note?: string, pending?: PlatonusPending) => void }) {
  const { tt, S } = useApp();
  const cfg = useConfig();
  const unis = cfg.platonusUniversities;
  const [uni, setUni] = useState('');
  const [login, setLogin] = useState('');
  const [pass, setPass] = useState('');
  const [keep, setKeep] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const loginRef = useRef<HTMLInputElement>(null);
  useEffect(() => { loginRef.current?.focus(); }, []);
  const chosen = uni && unis.some(u => u.id === uni) ? uni : unis[0]?.id ?? '';
  const canKeep = cfg.platonusConnect;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !chosen || !login.trim() || !pass) return;
    setBusy(true); setErr('');
    const body = { university: chosen, login: login.trim(), password: pass, keep: keep && canKeep };
    setPass(''); // the password lives in this closure for the one request only
    try {
      const r = await platonusSignIn(body, S.lang);
      refreshPlatonusNudge();
      if (r.needsConsent) onDone(true, undefined, body.keep ? { university: chosen, login: body.login } : undefined);
      else if (!body.keep || r.imported === 'active') onDone(false, body.keep ? tt('Кірдіңіз, Platonus қосылды', 'Вы вошли, Platonus подключён') : undefined);
      else onDone(false, tt('Кірдіңіз, бірақ Platonus сессиясы сақталмады. Баптаулардан қосып көріңіз.', 'Вы вошли, но сессия Platonus не сохранилась. Попробуйте подключить в настройках.'));
    } catch (x) { setErr(platonusErrorText(x, tt)); } finally { setBusy(false); }
  };

  return (
    <form onSubmit={submit} autoComplete="off" id="platonusSignInForm">
      <h2>{tt('Platonus арқылы кіру', 'Вход через Platonus')}</h2>
      <p className="small muted">{tt('Университет аккаунтыңызбен кіріңіз: бірінші кіру аккаунт ашады.', 'Войдите аккаунтом университета: первый вход создаёт аккаунт.')}</p>
      <p className="small muted" id="plSiWhat">{PLATONUS_WHAT(tt)}</p>
      <UniField id="plSiUni" unis={unis} value={chosen} onChange={setUni} />
      <LoginField id="plSiLogin" value={login} onChange={setLogin} inputRef={loginRef} />
      <PassField id="plSiPass" value={pass} onChange={setPass} />
      {canKeep ? (
        <label className="check"><input type="checkbox" id="plSiKeep" checked={keep} onChange={e => setKeep(e.target.checked)} />
          <span>{tt('Platonus деректерін SIVA-ға қосу (баға, транскрипт, анықтама)', 'Подключить данные Platonus к SIVA (оценки, транскрипт, справка)')}</span></label>
      ) : null}
      <Disclaimer connect={canKeep && keep} />
      {err ? <p className="small urgent" role="alert">{err}</p> : null}
      <div className="btn-row">
        <button className="btn ghost" type="button" disabled={busy} onClick={onBack}>{tt('Артқа', 'Назад')}</button>
        <button className="btn" type="submit" disabled={busy || !login.trim() || !pass}>{busy ? tt('Тексеріліп жатыр…', 'Проверяем…') : tt('Кіру', 'Войти')}</button>
      </div>
    </form>
  );
}

/** after the consent screen of a new Platonus account: the session could not be kept at sign-in, so the password is
    asked once more (the login comes from memory, the password is not kept anywhere in between) */
export function PlatonusReenterSheet({ pending }: { pending: PlatonusPending }) {
  const { tt, S, toast, closeSheet } = useApp();
  const [pass, setPass] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !pass) return;
    setBusy(true); setErr('');
    const body = { ...pending, password: pass };
    setPass('');
    try {
      const kept = await connectPlatonus(body, S.lang);
      refreshPlatonusNudge();
      if (kept === 'active') { closeSheet(); toast(tt('Platonus қосылды', 'Platonus подключён')); }
      else setErr(tt('Platonus расталды, бірақ сессияны сақтау болмады. Қайталап көріңіз.', 'Platonus подтверждён, но сохранить сессию не вышло. Попробуйте ещё раз.'));
    } catch (x) { setErr(platonusErrorText(x, tt)); } finally { setBusy(false); }
  };
  return (
    <form onSubmit={submit} autoComplete="off" id="platonusReenter">
      <h2>{tt('Platonus деректерін қосу', 'Подключение данных Platonus')}</h2>
      <p className="small">{tt('Platonus деректерін қосу үшін құпиясөзді тағы бір рет енгізіңіз.', 'Чтобы подключить данные Platonus, введите пароль ещё раз.')}</p>
      <p className="note">{pending.login}</p>
      <PassField id="plRePass" value={pass} onChange={setPass} />
      <Disclaimer />
      {err ? <p className="small urgent" role="alert">{err}</p> : null}
      <div className="btn-row">
        <button className="btn ghost" type="button" disabled={busy} onClick={closeSheet}>{tt('Кейін', 'Позже')}</button>
        <button className="btn" type="submit" disabled={busy || !pass}>{busy ? tt('Тексеріліп жатыр…', 'Проверяем…') : tt('Қосу', 'Подключить')}</button>
      </div>
    </form>
  );
}

/** the connect form for a signed-in student (the nudge's button): the same call as Settings → Аккаунт → Platonus */
export function PlatonusConnectSheet({ relogin = false }: { relogin?: boolean }) {
  const { tt, S, toast, closeSheet } = useApp();
  const cfg = useConfig();
  const unis = cfg.platonusUniversities;
  const [uni, setUni] = useState('');
  const [login, setLogin] = useState('');
  const [pass, setPass] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const loginRef = useRef<HTMLInputElement>(null);
  useEffect(() => { loginRef.current?.focus(); }, []);
  const chosen = uni && unis.some(u => u.id === uni) ? uni : unis[0]?.id ?? '';
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !chosen || !login.trim() || !pass) return;
    setBusy(true); setErr('');
    const body = { university: chosen, login: login.trim(), password: pass };
    setPass('');
    try {
      const kept = await connectPlatonus(body, S.lang);
      refreshPlatonusNudge();
      if (kept === 'active') { closeSheet(); toast(tt('Platonus қосылды', 'Platonus подключён')); }
      else setErr(kept === 'skipped'
        ? tt('Platonus расталды, бірақ сессия сақталмады: алдымен деректер келісімін беріңіз.', 'Platonus подтверждён, но сессия не сохранена: сначала дайте согласие на данные.')
        : tt('Platonus расталды, бірақ сессияны сақтау болмады. Қайталап көріңіз.', 'Platonus подтверждён, но сохранить сессию не вышло. Попробуйте ещё раз.'));
    } catch (x) { setErr(platonusErrorText(x, tt)); } finally { setBusy(false); }
  };
  return (
    <form onSubmit={submit} autoComplete="off" id="platonusConnectForm">
      <h2>{relogin ? tt('Platonus-қа қайта кіру', 'Повторный вход в Platonus') : tt('Platonus-ты қосу', 'Подключить Platonus')}</h2>
      <UniField id="plCnUni" unis={unis} value={chosen} onChange={setUni} />
      <LoginField id="plCnLogin" value={login} onChange={setLogin} inputRef={loginRef} />
      <PassField id="plCnPass" value={pass} onChange={setPass} />
      <Disclaimer />
      {err ? <p className="small urgent" role="alert">{err}</p> : null}
      <div className="btn-row">
        <button className="btn ghost" type="button" disabled={busy} onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={busy || !login.trim() || !pass}>{busy ? tt('Тексеріліп жатыр…', 'Проверяем…') : tt('Қосу', 'Подключить')}</button>
      </div>
    </form>
  );
}

/* ---------- the nudge ---------- */
/** Platonus is not connected (or its session ran out) for a signed-in student whose university is offered: a card at the
    top of the home screen and of Бағалар. Not modal; hidden while a connection banner or the session bar is up, so it
    never stacks with them. «Кейін» snoozes it for 7 days (this device); after 3 the home screen stops, Бағалар keeps a row. */
export function PlatonusNudge({ surface }: { surface: 'home' | 'grades' }) {
  const { tt, S, openSheet } = useApp();
  const cfg = useConfig();
  const acc = useAccount();
  const online = useOnline();
  const net = useNetState();
  const unis = cfg.platonusUniversities;
  const u = acc.user;
  const eligible = cfg.platonusConnect && hasAccount(acc) && !!u && (u.role === 'student' || u.role === 'ambassador')
    && universityOffered(u.university, unis) && !acc.sessionExpired && online && !net.problem;
  const [st, setSt] = useState<PlatonusStatus | null>(null);
  const [tick, setTick] = useState(0);
  const raw = useSyncExternalStore(subscribeDismiss, dismissRaw, () => '');
  const now = useSyncExternalStore(noSub, minute, () => 0);
  const lang = S.lang;
  const uid = u?.id ?? 0;
  useEffect(() => { const f = () => setTick(t => t + 1); subs.add(f); return () => { subs.delete(f); }; }, []);
  useEffect(() => {
    if (!eligible) return;
    const ac = new AbortController();
    getPlatonusStatus(lang, ac.signal).then(setSt).catch(() => { if (!ac.signal.aborted) setSt(null); });
    return () => ac.abort();
  }, [eligible, lang, uid, tick]);

  const link = eligible ? st : null;
  if (!now || !link || (link.status !== 'none' && link.status !== 'expired')) return null;
  const d = readDismissal({ getItem: () => raw || null, setItem: () => {} });
  const mode = nudgeMode(d, now, surface);
  if (mode === 'hidden') return null;
  const expired = link.status === 'expired';
  const open = () => openSheet(<PlatonusConnectSheet relogin={expired} />);
  if (mode === 'entry') {
    return (
      <div className="group" id="pltNudgeEntry">
        <Row onClick={open} icon="grades" title={expired ? tt('Platonus-қа қайта кіру', 'Войти в Platonus снова') : tt('Platonus-ты қосу', 'Подключить Platonus')} sub={tt('Транскрипт, GPA, емтихандар, журнал және анықтама', 'Транскрипт, GPA, экзамены, журнал и справка')} />
      </div>
    );
  }
  const later = () => { dismiss(storage(), Date.now()); dsubs.forEach(f => f()); };
  // «Бүгін»: the solid banner card (owner's Figma): title, one line, a white «Қосу» pill, the link square on the right
  if (surface === 'home') {
    return (
      <section className="home-banner" id="pltNudge" aria-labelledby="pltNudgeH" data-status={link.status}>
        <div className="hb-txt">
          <h2 id="pltNudgeH" className="hb-title">{expired ? tt('Platonus сессиясы аяқталды', 'Сессия Platonus истекла') : tt('Бағаларың SIVA-да өзі көрінсін', 'Пусть оценки сами появляются в SIVA')}</h2>
          <p className="hb-sub">{expired ? tt('Қайта кіріңіз: SIVA сессияны қазір өзі жаңарта алмады.', 'Войдите снова: SIVA не смог сейчас сам обновить сессию.')
            : tt('Platonus-ты қос: транскрипт, GPA, журнал, анықтама', 'Подключи Platonus: транскрипт, GPA, журнал, справка')}</p>
          <div className="hb-btns">
            <button className="hb-pill" type="button" id="pltNudgeGo" onClick={open}>{expired ? tt('Қайта кіру', 'Войти снова') : tt('Қосу', 'Подключить')}</button>
            <button className="hb-later" type="button" id="pltNudgeLater" onClick={later}>{tt('Кейін', 'Позже')}</button>
          </div>
        </div>
        <span className="hb-ico" aria-hidden="true"><Icon n="link" s={26} /></span>
      </section>
    );
  }
  return (
    <section className="card plt-nudge" id="pltNudge" aria-labelledby="pltNudgeH" data-status={link.status}>
      <div className="plt-nudge-head">
        <PlatonusMark />
        <div className="plt-nudge-text">
          <h2 id="pltNudgeH" className="plt-nudge-title">{expired ? tt('Platonus сессиясы аяқталды', 'Сессия Platonus истекла') : tt('Бағаларың SIVA-да өзі көрінсін', 'Пусть оценки сами появляются в SIVA')}</h2>
          <p className="small">{expired
            ? tt('Қайта кіріңіз: SIVA сессияны қазір өзі жаңарта алмады.', 'Войдите снова: SIVA не смог сейчас сам обновить сессию.')
            : tt('Platonus-ты қос: транскрипт, GPA, емтихандар, журнал және анықтама бір батырмамен', 'Подключи Platonus: транскрипт, GPA, экзамены, журнал и справка в одно касание')}</p>
        </div>
      </div>
      <div className="btn-row">
        <button className="btn ghost" type="button" id="pltNudgeLater" onClick={later}>{tt('Кейін', 'Позже')}</button>
        <button className="btn" type="button" id="pltNudgeGo" onClick={open}>{expired ? tt('Қайта кіру', 'Войти снова') : tt('Platonus-ты қосу', 'Подключить Platonus')}</button>
      </div>
    </section>
  );
}
