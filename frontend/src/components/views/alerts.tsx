'use client';
/* Saved searches with new-match alerts and the «Сізге сәйкес» order (FEATURE_ALERTS, lib/alerts.ts, lib/foryou.ts).
   - SaveSearchBar: under the search box of «Іздеу», «Жұмыс» and «Тағылымдама»; saves what is being looked at.
   - ForYouBar: the «Сізге сәйкес» order (only with a profile at least half filled) and «Көрілгенді жасыру».
   - AlertsScreen (/alerts, /alerts?id=N): the saved searches with their alert switch, and one search's results
     (the digest links here). */
import { useCallback, useEffect, useSyncExternalStore } from 'react';
import { useApp } from '@/components/app';
import { Chip, Empty, Icon } from '@/components/ui';
import { ErrorLine, Feature, Loading, SignInCard, errCode, errText, hasAccount, useFeature, useNeedAccount, useQueryParam } from '@/components/views/common';
import { JobRow, OppCard } from '@/components/views/opps';
import { useAccount } from '@/lib/account';
import { createSaved, deleteSaved, describe, listSaved, MAX_SAVED, patchSaved, sameSearch, savedResults, searchFromUi, type Matchable, type SavedSearch } from '@/lib/alerts';
import { profileFill } from '@/lib/domain';
import { isoLocal } from '@/lib/format';
import { forYouAvailable, rankForYou, type ForYou, type ForYouInput } from '@/lib/foryou';
import type { Lang } from '@/lib/types';

/* ---------- the student's saved searches, shared by every screen of the session ---------- */
interface SavedState { items: SavedSearch[] | null; err: string; user: number | null }
let saved: SavedState = { items: null, err: '', user: null };
const SERVER: SavedState = saved;
const listeners = new Set<() => void>();
const sub = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
const setSaved = (next: Partial<SavedState>) => { saved = { ...saved, ...next }; listeners.forEach(l => l()); };
let loading = false;

async function loadSaved(user: number, lang: Lang) {
  if (loading) return;
  loading = true;
  try { const r = await listSaved(lang); setSaved({ items: r.items, err: '', user }); }
  catch (e) { setSaved({ items: saved.user === user ? saved.items : null, err: errText(e), user }); }
  finally { loading = false; }
}

/** the saved searches of the signed-in student (null while loading or signed out / switched off) */
export function useSavedSearches(): { items: SavedSearch[] | null; err: string; reload: () => void } {
  const { lang } = useApp();
  const acc = useAccount();
  const on = useFeature('alerts');
  const st = useSyncExternalStore(sub, () => saved, () => SERVER);
  const uid = on && hasAccount(acc) ? acc.user!.id : null;
  useEffect(() => {
    if (uid != null && (st.user !== uid || (st.items == null && !st.err))) void loadSaved(uid, lang);
  }, [uid, st.user, st.items, st.err, lang]);
  const reload = useCallback(() => { if (uid != null) { setSaved({ user: null }); void loadSaved(uid, lang); } }, [uid, lang]);
  return { items: uid != null && st.user === uid ? st.items : null, err: uid != null ? st.err : '', reload };
}

/* ---------- «Іздеуді сақтау» ---------- */
/** under the search box: save the current search, or say it is saved; the link to the list */
export function SaveSearchBar({ cat }: { cat: 'all' | 'jobs' | 'intern' }) {
  const on = useFeature('alerts');
  return on ? <SaveSearchBar_ cat={cat} /> : null;
}

function SaveSearchBar_({ cat }: { cat: 'all' | 'jobs' | 'intern' }) {
  const { ui, tt, lang, toast, go } = useApp();
  const need = useNeedAccount();
  const { items, reload } = useSavedSearches();
  const s = searchFromUi(cat, ui);
  const already = items?.some(x => sameSearch(x, s));
  const save = async () => {
    if (!need()) return;
    const name = s.name || (cat === 'jobs' ? tt('Вакансиялар', 'Вакансии') : cat === 'intern' ? tt('Мүмкіндіктер', 'Возможности') : tt('Барлығы', 'Всё'));
    try {
      await createSaved({ ...s, name }, lang);
      toast(tt('Іздеу сақталды. Жаңа сәйкестік шықса, күніне бір рет хабарлаймыз.', 'Поиск сохранён. О новых совпадениях сообщим не чаще раза в день.'));
      reload();
    } catch (e) {
      const c = errCode(e);
      toast(c === 'limit_reached' ? tt(`Ең көбі ${MAX_SAVED} іздеу сақтауға болады. Біреуін өшіріңіз.`, `Можно сохранить не больше ${MAX_SAVED} поисков. Удалите один из них.`)
        : errText(e, tt('Сақталмады', 'Не сохранилось')));
      if (c === 'duplicate') reload();
    }
  };
  return (
    <div className="save-search">
      {already
        ? <span className="tiny muted" id="searchSaved"><Icon n="check" s={14} /> {tt('Бұл іздеу сақталған', 'Этот поиск сохранён')}</span>
        : <button className="link-btn" type="button" id="saveSearch" onClick={save}><Icon n="bell" s={15} /> {tt('Іздеуді сақтау және хабарлау', 'Сохранить поиск и уведомлять')}</button>}
      <button className="link-btn" type="button" onClick={() => go('alerts')}>{tt('Сақталған іздеулер', 'Сохранённые поиски')}{items?.length ? ` · ${items.length}` : ''}</button>
    </div>
  );
}

/* ---------- «Сізге сәйкес» ---------- */
/** the order switch and «Көрілгенді жасыру»; below 50 % profile fill the order is not offered, only why */
export function ForYouBar() {
  const on = useFeature('alerts');
  return on ? <ForYouBar_ /> : null;
}

function ForYouBar_() {
  const { S, I, ui, tt, setUi, go } = useApp();
  const fill = profileFill(S, I);
  const can = forYouAvailable(fill);
  return (
    <div className="foryou-bar">
      <div className="chips wrap">
        {can ? <Chip pressed={ui.forYou} onClick={() => setUi({ forYou: !ui.forYou })}><Icon n="target" s={15} /> {tt('Сізге сәйкес', 'Подходит вам')}</Chip> : null}
        <Chip pressed={ui.hideSeen} onClick={() => setUi({ hideSeen: !ui.hideSeen })}>{tt('Көрілгенді жасыру', 'Скрыть просмотренное')}</Chip>
      </div>
      {can ? null : (
        <p className="tiny muted" id="forYouHint">
          {tt(`«Сізге сәйкес» реті профиль кемінде 50% толғанда ашылады (қазір ${fill}%). `, `Порядок «Подходит вам» откроется, когда профиль заполнен хотя бы на 50% (сейчас ${fill}%). `)}
          <button className="link-btn" type="button" onClick={() => go('edit')}>{tt('Профильді толтыру', 'Заполнить профиль')}</button>
        </p>
      )}
    </div>
  );
}

/** today as YYYY-MM-DD on this device (Almaty for the students) */
export const today = () => isoLocal(new Date());

/** the ranking input from this device (profile, saved items, saved searches); null while the profile is under half filled */
export function useRankInput(): ForYouInput | null {
  const { S, I, content } = useApp();
  const { items } = useSavedSearches();
  if (!forYouAvailable(profileFill(S, I))) return null;
  const savedItems: Matchable[] = [
    ...content.opportunities.filter(o => S.saved[o.id]).map(item => ({ kind: 'opportunities', item }) as Matchable),
    ...content.jobs.filter(j => S.fav[j.id] || S.applied[j.id]).map(item => ({ kind: 'jobs', item }) as Matchable),
  ];
  return { profile: S.profile, saved: { ...S.saved, ...S.fav }, savedItems, searches: items ?? [], today: today() };
}

/** order a section's items by «Сізге сәйкес» when it is on (and allowed); otherwise keep the list's own order */
export function useForYou<T extends Matchable>(list: T[]): (T & Partial<ForYou>)[] {
  const { ui } = useApp();
  const on = useFeature('alerts');
  const x = useRankInput();
  if (!on || !ui.forYou || !x) return list;
  return rankForYou(list, x);
}

/* ---------- /alerts ---------- */
export function AlertsScreen() {
  return <Feature name="alerts"><AlertsScreen_ /></Feature>;
}

function AlertsScreen_() {
  const { tt } = useApp();
  const acc = useAccount();
  const id = Number(useQueryParam('id') || 0);
  if (!acc.loaded) return <Loading />;
  if (!hasAccount(acc)) return <SignInCard text={tt('Іздеуді сақтап, жаңа сәйкестік туралы хабар алу үшін аккаунтқа кіріңіз.', 'Войдите, чтобы сохранять поиски и получать уведомления о новых совпадениях.')} />;
  return id > 0 ? <SavedResults id={id} /> : <SavedList />;
}

function SavedList() {
  const { tt, lang, toast, go } = useApp();
  const { items, err, reload } = useSavedSearches();
  if (err && !items) return <ErrorLine err={err} />;
  if (!items) return <Loading />;
  const flip = async (s: SavedSearch, alerts: boolean) => {
    try { await patchSaved(s.id, { alerts }, lang); reload(); }
    catch (e) { toast(errText(e, tt('Сақталмады', 'Не сохранилось'))); }
  };
  const remove = async (s: SavedSearch) => {
    try { await deleteSaved(s.id, lang); toast(tt('Іздеу өшірілді', 'Поиск удалён')); reload(); }
    catch (e) { toast(errText(e, tt('Өшірілмеді', 'Не удалилось'))); }
  };
  return (
    <>
      <p className="small muted">{tt('Жаңа сәйкестік шыққанда күніне бір рет хабарлаймыз (хабарлама баптауындағы «Апталық топтама» санаты, тыныш сағаттар ескеріледі).',
        'О новых совпадениях сообщаем не чаще раза в день (категория «Подборка» в настройках уведомлений, тихие часы учитываются).')}</p>
      {items.length ? (
        <div className="group" id="savedSearches">
          {items.map(s => (
            <div className="row saved-search" key={s.id}>
              <button className="row-main link-row" type="button" onClick={() => go('alerts:' + s.id)}>
                <span className="row-title">{s.name}</span>
                <span className="row-sub">{[s.query ? `«${s.query}»` : '', ...describe(s, tt)].filter(Boolean).join(' · ') || tt('Барлық жарияланым', 'Все публикации')}</span>
              </button>
              <label className="saved-alert">
                <input type="checkbox" checked={s.alerts} onChange={e => { void flip(s, e.target.checked); }} aria-label={tt(`Хабарлау: ${s.name}`, `Уведомлять: ${s.name}`)} />
                <Icon n="bell" s={16} />
              </label>
              <button className="icon-btn" type="button" onClick={() => remove(s)} aria-label={tt(`Өшіру: ${s.name}`, `Удалить: ${s.name}`)}><Icon n="trash" s={18} /></button>
            </div>
          ))}
        </div>
      ) : (
        <Empty icon="bell" action={<button className="btn secondary" type="button" onClick={() => go('search')}>{tt('Іздеуге өту', 'Перейти к поиску')}</button>}>
          {tt('Сақталған іздеу жоқ. Іздеу не сүзгі қойып, «Іздеуді сақтау» түймесін басыңыз.', 'Сохранённых поисков нет. Задайте поиск или фильтр и нажмите «Сохранить поиск».')}
        </Empty>
      )}
      <p className="tiny muted num">{items.length}/{MAX_SAVED}</p>
    </>
  );
}

function SavedResults({ id }: { id: number }) {
  const { tt, content, go } = useApp();
  const { items, err } = useSavedSearches();
  if (err && !items) return <ErrorLine err={err} />;
  if (!items) return <Loading />;
  const s = items.find(x => x.id === id);
  if (!s) return <Empty icon="search" action={<button className="btn secondary" type="button" onClick={() => go('alerts')}>{tt('Сақталған іздеулер', 'Сохранённые поиски')}</button>}>{tt('Бұл іздеу өшірілген.', 'Этот поиск удалён.')}</Empty>;
  const list = savedResults(s, content, today());
  const jobs = list.flatMap(m => (m.kind === 'jobs' ? [m.item] : []));
  const opps = list.flatMap(m => (m.kind === 'opportunities' ? [m.item] : []));
  return (
    <>
      <div className="card" id="savedHead">
        <span className="row-title">{s.name}</span>
        <span className="row-sub">{[s.query ? `«${s.query}»` : '', ...describe(s, tt)].filter(Boolean).join(' · ') || tt('Барлық жарияланым', 'Все публикации')}</span>
      </div>
      <p className="tiny muted" role="status">{tt(`Табылды: ${list.length}`, `Найдено: ${list.length}`)}</p>
      {list.length ? (
        <>
          {jobs.length ? <div className="group">{jobs.map(j => <JobRow key={j.id} j={j} heart />)}</div> : null}
          {opps.length ? <div className="list">{opps.map(o => <OppCard key={o.id} o={o} />)}</div> : null}
        </>
      ) : <Empty icon="search">{tt('Әзірге сәйкес жарияланым жоқ. Жаңасы шыққанда хабарлаймыз.', 'Подходящих публикаций пока нет. Сообщим, когда появятся.')}</Empty>}
      <button className="btn ghost" type="button" onClick={() => go('alerts')}>{tt('Барлық сақталған іздеу', 'Все сохранённые поиски')}</button>
    </>
  );
}
