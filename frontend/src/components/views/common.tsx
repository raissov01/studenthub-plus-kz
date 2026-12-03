'use client';
/* Shared pieces of the account-backed features (events, ambassador, mentors, market, moderation): the neutral
   not-found screen, feature/role gates, the sign-in prompt, a small fetch hook and Almaty date helpers. */
import { useCallback, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from 'react';
import { useSearchParams } from 'next/navigation';
import { useApp } from '@/components/app';
import { ConfigRetryBanner } from '@/components/Pwa';
import { Empty, Icon } from '@/components/ui';
import { ConsentSheet, SignInSheet } from '@/components/views/account';
import { api, apiRead, ApiError, canScope, failText, useAccount, useDeviceSession, type AccountState } from '@/lib/account';
import { onRetry } from '@/lib/netstate';
import { readCacheable, updatedLabel, type FailKind } from '@/lib/offline';
import { featureOn, useConfig, useConfigState, type FeatureName } from '@/lib/config';
import { useOnline } from '@/lib/pwa';

/** the same screen as an unknown page: a switched-off feature or a foreign role must not be distinguishable */
export function NotFound() {
  const { tt, go } = useApp();
  return <Empty icon="search" action={<button className="btn secondary" type="button" onClick={() => go('home')}>{tt('Басты бетке', 'На главную')}</button>}><span role="heading" aria-level={1}>{tt('Мұндай бет жоқ.', 'Такой страницы нет.')}</span></Empty>;
}

/** English UI, Russian or Kazakh content: the feed and the campus data are written by their sources in those languages (an English
    original is shown when the item has one, lib/i18n lt()); the note says so once on the screens full of such text */
export function ContentLangNote() {
  const { lang, tt } = useApp();
  if (lang !== 'en') return null;
  return <p className="tiny muted content-lang-note">{tt('Мазмұнның көбі орысша не қазақша, түпнұсқасы ағылшынша болса, сол көрсетіледі.', 'Содержимое в основном на русском или казахском; английский оригинал показан, если он есть.')}</p>;
}

/** a link to an opportunity that is past its deadline or was removed (app/opportunity/[id]): said plainly, with the sections to look in */
export function OppGone() {
  const { tt, go } = useApp();
  return (
    <Empty icon="calendar" action={
      <>
        <button className="btn" type="button" onClick={() => go('opps:grants')}>{tt('Гранттар мен стипендиялар', 'Гранты и стипендии')}</button>
        <button className="btn secondary" type="button" onClick={() => go('opps:intern')}>{tt('Тағылымдама', 'Стажировки')}</button>
        <button className="btn secondary" type="button" onClick={() => go('opportunities')}>{tt('Барлық мүмкіндіктер', 'Все возможности')}</button>
      </>
    }>
      <span role="heading" aria-level={1}>{tt('Мерзімі өтті', 'Срок истёк')}</span>
      <br />{tt('Бұл мүмкіндіктің өтінім мерзімі аяқталды немесе ол жойылды. Ұқсасын төменнен іздеңіз.', 'Срок подачи по этой возможности истёк, либо её удалили. Поищите похожие ниже.')}
    </Empty>
  );
}

export function Loading() {
  const { tt } = useApp();
  return <p className="muted small" role="status">{tt('Жүктеліп жатыр…', 'Загрузка…')}</p>;
}

export const errText = (e: unknown, fb = '') => (e instanceof ApiError || e instanceof Error ? e.message : fb);
export const errCode = (e: unknown) => (e instanceof ApiError ? e.code : '');
export const errKind = (e: unknown): FailKind | '' => (e instanceof ApiError ? e.kind : '');

/** A screen that could not load and has nothing saved: what happened in words (offline / server down / timeout /
    session ended) and a way forward — «Қайталау», or «Қайта кіру» for an ended session. Never a blank page. */
export function ErrorState({ kind, err, retry }: { kind: FailKind | ''; err?: string; retry?: () => void }) {
  const { tt, lang, openSheet } = useApp();
  const title = kind === 'offline' ? tt('Интернет жоқ', 'Нет интернета')
    : kind === 'server' ? tt('Сервер уақытша істемей тұр', 'Сервер временно не работает')
      : kind === 'timeout' ? tt('Сервер баяу жауап беріп жатыр', 'Сервер отвечает медленно')
        : kind === 'network' ? tt('Серверге жету мүмкін болмады', 'Не удалось связаться с сервером')
          : kind === 'session' ? tt('Кіру мерзімі бітті', 'Сессия истекла')
            : tt('Жүктелмеді', 'Не загрузилось');
  const text = kind && kind !== 'client' ? failText(kind, lang) : err || failText('client', lang);
  return (
    <div className="card net-state" role="alert" data-kind={kind || 'client'}>
      <b>{title}</b>
      <p className="small">{text}</p>
      {kind === 'session'
        ? <button className="btn" type="button" onClick={() => openSheet(<SignInSheet />)}><Icon n="send" s={18} /> {tt('Қайта кіру', 'Войти снова')}</button>
        : retry ? <button className="btn ghost" type="button" onClick={retry}>{tt('Қайталау', 'Повторить')}</button> : null}
    </div>
  );
}

/** «Сақталған көшірме · соңғы жаңарту 08:42» above data that came from the device copy, not the server */
export function SavedNote({ at }: { at: number }) {
  const { tt } = useApp();
  const now = useSyncExternalStore(noSub, () => Math.floor(Date.now() / 60_000) * 60_000, () => 0);
  if (!at) return null;
  return <p className="saved-note tiny muted" role="status">{tt('Сақталған көшірме', 'Сохранённая копия')} · {tt('соңғы жаңарту', 'последнее обновление')} <span className="num">{updatedLabel(at, now || at)}</span></p>;
}

export function ErrorLine({ err }: { err: string }) {
  return err ? <p className="small urgent" role="alert">{err}</p> : null;
}

/** Opens an enabled feature from current or saved config. Only a current answer can confirm it is off. */
export function Feature({ name, children }: { name: FeatureName; children: ReactNode }) {
  const { config, source } = useConfigState();
  if (source === 'unknown') return <Loading />;
  if (source !== 'unavailable' && featureOn(config, name)) return <>{children}</>;
  if (source === 'server') return <NotFound />;
  // The app frame shows an unavailable config. For a cached off switch, only this feature is blocked.
  return source === 'cache' ? <ConfigRetryBanner showCached /> : null;
}

/** true when the switch is on (false while /api/config is loading, so entry points never flash) */
export function useFeature(name: FeatureName): boolean {
  const cfg = useConfig();
  return featureOn(cfg, name);
}

/** admin-only screens: everyone else sees the neutral not-found screen */
export function AdminOnly({ children }: { children: ReactNode }) {
  const acc = useAccount();
  if (!acc.loaded) return <Loading />;
  if (acc.user?.role !== 'admin') return <NotFound />;
  return <>{children}</>;
}

const noSub = () => () => {};
/** one ?name= query parameter of the current page (the router's, or the address bar's on the first static render) */
export function useQueryParam(name: string): string | null {
  const fromRouter = useSearchParams().get(name);
  const fromBar = useSyncExternalStore(noSub, () => new URLSearchParams(window.location.search).get(name), () => null);
  return fromRouter ?? fromBar;
}

/** moderation screens: admins and moderators (admin_grants); everyone else sees the neutral not-found screen.
    The server checks the same right on every request. */
export function ModeratorOnly({ children }: { children: ReactNode }) {
  const acc = useAccount();
  if (!acc.loaded) return <Loading />;
  if (!canScope(acc.user, 'moderator')) return <NotFound />;
  return <>{children}</>;
}

/** Opens the «Telegram арқылы кір» / consent sheet when the action needs an account. Returns true when ready. */
export function useNeedAccount(): () => boolean {
  const acc = useAccount();
  const { openSheet } = useApp();
  return useCallback(() => {
    if (!acc.user) { openSheet(<SignInSheet />); return false; }
    if (acc.needsConsent) { openSheet(<ConsentSheet />); return false; }
    return true;
  }, [acc.user, acc.needsConsent, openSheet]);
}

export const hasAccount = (acc: AccountState) => !!acc.user && !acc.needsConsent;

/** inline «sign in to continue» card for screens that need an account. A screen that is only reachable with an account
    (certificates, quiz maker) passes `wall`: what the student gets, an example, and a plain button, so the page is not an
    empty door (it shows the value before the sign-in). */
export interface WallInfo { title: string; perks: string[]; example?: string; label?: string }
export function SignInCard({ text, wall }: { text?: string; wall?: WallInfo }) {
  const { tt } = useApp();
  const need = useNeedAccount();
  const acc = useAccount();
  const online = useOnline();
  const consent = !!acc.user && acc.needsConsent;
  return (
    <div className={`card${wall ? ' wall' : ''}`}>
      {wall ? <h2 className="wall-title">{wall.title}</h2> : null}
      {text ? <p className="small">{text}</p> : null}
      {wall ? (
        <>
          <ul className="wall-perks small">{wall.perks.map(x => <li key={x}>{x}</li>)}</ul>
          {wall.example ? <p className="wall-ex small">{wall.example}</p> : null}
        </>
      ) : null}
      {online ? null : <p className="tiny muted">{tt('Кіру үшін интернет керек.', 'Для входа нужен интернет.')}</p>}
      <button className="btn block" type="button" onClick={need} disabled={!online}>
        <Icon n="send" s={18} /> {consent ? tt('Келісім беру', 'Дать согласие') : wall?.label ?? tt('Telegram арқылы кір', 'Войти через Telegram')}
      </button>
      {wall && !consent ? <p className="tiny muted">{tt('Кіру тегін: Google, Telegram немесе email арқылы.', 'Вход бесплатный: через Google, Telegram или email.')}</p> : null}
    </div>
  );
}

/** GET a JSON endpoint; `path` null = do not load. `reload()` refetches (so does the banner's «Қайталау»).
    An essential screen's endpoint (lib/offline.ts readCacheable) falls back to this account's saved copy when the
    network or the server fails: `savedAt` is then that copy's time (0 for a live answer). `kind` says why it failed. */
export function useLoad<T>(path: string | null): { data: T | null; err: string; code: string; kind: FailKind | ''; savedAt: number; loading: boolean; reload: () => void } {
  const { lang } = useApp();
  const session = useDeviceSession();
  const resource = useMemo(() => path ? { path, lang, session } : null, [path, lang, session]);
  const [revision, setRevision] = useState(0);
  const [res, setRes] = useState<{ resource: NonNullable<typeof resource>; revision: number; data: T | null; err: string; code: string; kind: FailKind | ''; savedAt: number } | null>(null);
  useEffect(() => {
    if (!resource) return;
    const { path, lang } = resource;
    let live = true;
    const load = readCacheable(path) ? apiRead<T>(path, { lang }) : api<T>(path, { lang }).then(data => ({ data, savedAt: 0 }));
    load.then(
      d => { if (live) setRes({ resource, revision, data: d.data, err: '', code: '', kind: '', savedAt: d.savedAt }); },
      e => { if (live) setRes(r => ({
        resource, revision,
        data: r?.resource === resource ? r.data : null,
        savedAt: r?.resource === resource ? r.savedAt : 0,
        err: errText(e), code: errCode(e), kind: errKind(e),
      })); },
    );
    return () => { live = false; };
  }, [resource, revision]);
  const reload = useCallback(() => setRevision(x => x + 1), []);
  useEffect(() => (path ? onRetry(reload) : undefined), [path, reload]);
  // A background refresh can keep this resource's rows while its next request runs.
  const current = res?.resource === resource ? res : null;
  const loading = !!resource && current?.revision !== revision;
  return { data: current?.data ?? null, err: loading ? '' : current?.err ?? '', code: loading ? '' : current?.code ?? '', kind: loading ? '' : current?.kind ?? '', savedAt: current?.savedAt ?? 0, loading, reload };
}

/* ---------- dates: the API speaks UTC, people read Almaty time (UTC+5) ---------- */
const ALMATY_MS = 5 * 3600_000;
const pad = (n: number) => String(n).padStart(2, '0');
/** a Date whose local fields are the Almaty wall clock (for I.fDate and friends) */
export function almatyWall(iso: string): Date {
  const a = new Date(new Date(iso).getTime() + ALMATY_MS);
  return new Date(a.getUTCFullYear(), a.getUTCMonth(), a.getUTCDate(), a.getUTCHours(), a.getUTCMinutes());
}
export const hhmm = (iso: string) => { const d = almatyWall(iso); return `${pad(d.getHours())}:${pad(d.getMinutes())}`; };
/** '<input type=datetime-local>' value (Almaty) <-> RFC 3339 UTC */
export function toLocalInput(iso: string): string {
  const d = almatyWall(iso);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
export function fromLocalInput(v: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(v);
  if (!m) return '';
  return new Date(Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5]) - ALMATY_MS).toISOString().replace('.000Z', 'Z');
}
/** 'YYYY-MM-DD' of an RFC 3339 date-or-timestamp, read as a calendar day */
export const ymd = (s: string | null | undefined) => (s ? s.slice(0, 10) : '');

/** «N күн бұрын» */
export function agoDays(n: number, tt: (kk: string, ru: string) => string): string {
  if (n <= 0) return tt('бүгін', 'сегодня');
  if (n === 1) return tt('кеше', 'вчера');
  return tt(`${n} күн бұрын`, `${n} ${n % 10 === 1 && n % 100 !== 11 ? 'день' : n % 10 >= 2 && n % 10 <= 4 && (n % 100 < 10 || n % 100 >= 20) ? 'дня' : 'дней'} назад`);
}

/** a reason textarea + confirm button inside a sheet (admin decisions, rejections) */
export function ReasonSheet({ title, label, min = 3, max = 500, required = true, action, danger, onSubmit, extra }: {
  title: string; label: string; min?: number; max?: number; required?: boolean; action: string; danger?: boolean;
  onSubmit: (reason: string) => Promise<void>; extra?: ReactNode;
}) {
  const { tt, closeSheet } = useApp();
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const r = reason.trim();
  const ok = (!required && r.length === 0) || (r.length >= min && r.length <= max);
  return (
    <form className="form" onSubmit={async e => {
      e.preventDefault();
      if (!ok || busy) return;
      setBusy(true); setErr('');
      try { await onSubmit(r); } catch (e2) { setErr(errText(e2, tt('Болмады', 'Не получилось'))); } finally { setBusy(false); }
    }}>
      <h2>{title}</h2>
      {extra}
      <div className="field">
        <label htmlFor="rsReason">{label}</label>
        <textarea className="input" id="rsReason" maxLength={max} value={reason} onChange={e => setReason(e.target.value)} />
        <span className="tiny muted num">{r.length} / {max}</span>
      </div>
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className={`btn${danger ? ' danger' : ''}`} type="submit" disabled={!ok || busy}>{action}</button>
      </div>
    </form>
  );
}
