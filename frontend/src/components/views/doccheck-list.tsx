'use client';
/* «Құжаттарды дайындау»: the checklist block (an opportunity page, a programme page /prep/<key>) and the
   «Менің өтінімдерім» section with every started list. No programme data here (it stays in its own chunk,
   views/doccheck.tsx); the lists carry their own title and item count. Rules: features/doccheck/logic.ts. */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { ConfirmSheet, Icon, SectionHead } from '@/components/ui';
import { getDeviceSession, useDeviceSession, type DeviceSession } from '@/lib/account';
import { deviceDocChecksToImport, getState, useHydrated } from '@/lib/store';
import { almatyYmd } from '@/lib/calendar';
import {
  canStart, clearList, daysLeft, doneOf, MAX_LISTS, platonusShortcut, progressOf, setDeadline, startedLists, toggleItem, viewOfList, type DocCheck, type DocKind,
} from '@/features/doccheck/logic';
import { checklistChangeTime, checklistWasCleared, importDeviceChecklists, useChecklistSyncStatus } from '@/features/doccheck/sync';
import type { LText, Opportunity } from '@/lib/types';

export interface CheckItem { key: string; name: LText; note?: LText; kind?: DocKind; url?: string; checked?: string }

const dateOf = (ymd: string) => new Date(ymd + 'T00:00:00');

export function ChecklistSyncNotice() {
  const { tt } = useApp();
  const { issue, running, retry } = useChecklistSyncStatus();
  const details = {
    too_many: tt('Керек емес тізімді «Менің өтінімдерім» бетінде тазалаңыз.', 'Очистите ненужный список на странице «Мои отклики».'),
    stale: tt('Ескі өзгерісті жіберу үшін тізімді қайта өзгертіңіз немесе тазалаңыз.', 'Чтобы отправить устаревшее изменение, обновите или очистите список.'),
    invalid: tt('Тізімдегі белгілер мен мерзімді тексеріп, қайта көріңіз.', 'Проверьте отметки и срок в списке и попробуйте ещё раз.'),
    retry: '',
  };
  return (
    <div>
      <div role="status">
        {issue ? (
          <p className="small">
            {tt('Құжат тізімдері синхрондалмады. Өзгерістер әзірге осы құрылғыда.', 'Списки документов не синхронизированы. Изменения пока доступны на этом устройстве.')}
            {details[issue] ? ` ${details[issue]}` : ''}
          </p>
        ) : null}
      </div>
      {issue ? (
        <button className="btn secondary" type="button" disabled={running} onClick={retry}>
          {running ? tt('Синхрондалып жатыр…', 'Синхронизация…') : tt('Синхрондауды қайталау', 'Повторить синхронизацию')}
        </button>
      ) : null}
    </div>
  );
}

export function ImportDeviceChecklists() {
  const { S, tt, openSheet, content } = useApp();
  const session = useDeviceSession();
  const { canImport } = useChecklistSyncStatus();
  const [attempt, setAttempt] = useState<{ session: DeviceSession; phase: 'copying' | 'done' | 'failed' }>();
  if (!session.canSync || !canImport) return null;
  const phase = attempt?.session === session ? attempt.phase : null;
  const hasLists = deviceDocChecksToImport(S, checklistWasCleared, content.opportunities).length > 0;
  const copy = () => openSheet(<ConfirmSheet
    msg={tt('Осы құрылғыда аккаунтсыз сақталған тізімдерді аккаунтыңызға көшіру керек пе?', 'Скопировать списки, сохранённые на этом устройстве без привязки к аккаунту, в ваш аккаунт?')}
    yesLabel={tt('Тізімдерді көшіру', 'Скопировать списки')}
    yes={async () => {
      if (session !== getDeviceSession()) return;
      setAttempt({ session, phase: 'copying' });
      const copied = await importDeviceChecklists(session, deviceDocChecksToImport(getState(), checklistWasCleared, content.opportunities));
      if (session === getDeviceSession()) setAttempt({ session, phase: copied ? 'done' : 'failed' });
    }} />);
  return (
    <div>
      {hasLists || phase === 'copying' ? (
        <button className="btn secondary" type="button" onClick={copy} disabled={phase === 'copying'}>
          {tt('Құрылғыдағы тізімдерді көшіру', 'Скопировать списки с устройства')}
        </button>
      ) : null}
      <div role="status" className="small">
        {phase === 'copying' ? tt('Тізімдер көшіріліп жатыр…', 'Копируем списки…') : null}
        {phase === 'done' ? tt('Көшіру аяқталды.', 'Копирование завершено.') : null}
        {phase === 'failed' ? tt('Кейбір тізімдер көшірілмеді. Оларды аккаунтсыз режимде ашуға болады.', 'Некоторые списки не удалось скопировать. Их можно открыть без входа в аккаунт.') : null}
      </div>
    </div>
  );
}

/** the progress line: «3/8 дайын», a meter and the days left */
export function ProgressLine({ done, total, left }: { done: number; total: number; left: number | null }) {
  const { tt, I } = useApp();
  const pct = total ? Math.round((done / total) * 100) : 0;
  return (
    <div className="doc-progress">
      <span className="meter" role="progressbar" aria-label={tt('Құжаттар дайындығы', 'Готовность документов')} aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}><i style={{ width: `${pct}%` }}></i></span>
      <span className="small num" data-progress={`${done}/${total}`}>{tt(`${done}/${total} дайын`, `${done}/${total} готово`)}</span>
      {left != null ? <span className={`small ${left >= 0 && left <= 14 ? 'urgent' : 'muted'}`}><Icon n="clock" s={14} /> {I.daysLeftTxt(left)}</span> : null}
    </div>
  );
}

/** the checklist: tick per item, overall progress, days left until the deadline (the official one, or the student's
    own date when the programme has none). `legacy`: the old index marks of an opportunity page */
export function DocChecklist({ listKey, title, items, deadline, ownDeadline, legacy, rawDocs }: {
  listKey: string; title: { kk: string; ru: string }; items: CheckItem[]; deadline?: string | null; ownDeadline?: boolean;
  legacy?: Record<string, boolean>; rawDocs?: LText[];
}) {
  const { S, tt, L, I, update, go, toast } = useApp();
  const session = useDeviceSession();
  const check = S.docChecks.find(c => c.key === listKey);
  const done = doneOf(check, items, legacy, rawDocs);
  const p = progressOf(items, done);
  // the programme pages are prerendered: nothing that depends on today is drawn before the page runs in the browser
  const hydrated = useHydrated();
  const [today] = useState(() => almatyYmd(Date.now()));
  const own = ownDeadline ? check?.deadline || '' : '';
  const left = hydrated ? daysLeft(deadline || own || null, today) : null;
  const base = { title, total: items.length };
  /** a new list over the cap: say so instead of dropping an old one */
  const room = () => {
    if (session !== getDeviceSession()) return false;
    if (canStart(S.docChecks, listKey)) return true;
    toast(tt(`Ең көбі ${MAX_LISTS} тізім. «Менің өтінімдерім» бетінде керек емесін тазалаңыз.`, `Не больше ${MAX_LISTS} списков. Очистите ненужные на странице «Мои отклики».`));
    return false;
  };
  return (
    <section className="section" id="docPrep" aria-labelledby="docPrepH">
      <SectionHead title={<span id="docPrepH">{tt('Құжаттарды дайындау', 'Подготовка документов')}</span>} />
      <ProgressLine done={p.done} total={p.total} left={left} />
      <ChecklistSyncNotice />
      {ownDeadline && !deadline ? (
        <div className="field doc-own-date">
          <label htmlFor="docOwnDate">{tt('Өз мерзімің (міндетті емес)', 'Свой срок (необязательно)')}</label>
          <input className="input" id="docOwnDate" type="date" value={own} min={hydrated ? today : undefined}
            onChange={e => { const v = e.target.value; if (!room()) return; update(s => { s.docChecks = setDeadline(s.docChecks, listKey, base, v, checklistChangeTime(listKey), done); }); }} />
          <span className="tiny muted">{tt('Ресми мерзім жарияланбаған: өтінім беретін күніңді өзің қой.', 'Официальный срок не объявлен: поставьте свою дату подачи.')}</span>
        </div>
      ) : null}
      <div className="group" id="docItems">
        {items.map(it => {
          const plt = platonusShortcut(it.kind, it.name);
          return (
            <div key={it.key} className="row check doc-item" data-key={it.key}>
              <input type="checkbox" id={`doc-${it.key}`} checked={done.has(it.key)}
                onChange={e => { const on = e.target.checked; if (!room()) return; update(s => { s.docChecks = toggleItem(s.docChecks, listKey, base, it.key, on, checklistChangeTime(listKey), done); }); }} />
              <span className="row-main">
                <label className="row-title" htmlFor={`doc-${it.key}`}>{L(it.name)}</label>
                {it.note ? <span className="row-sub">{L(it.note)}</span> : null}
                {it.url ? (
                  <a className="tiny doc-src" href={it.url} target="_blank" rel="noopener noreferrer">
                    <Icon n="ext" s={12} /> {tt('Ресми дереккөз', 'Официальный источник')}{it.checked ? ` · ${tt('тексерілді', 'проверено')} ${I.fDateY(dateOf(it.checked))}` : ''}
                  </a>
                ) : null}
                {plt ? (
                  <button className="link-btn doc-plt" type="button" onClick={() => go('certificates')}>
                    <Icon n="doc" s={14} /> {plt === 'transcript' ? tt('SIVA арқылы транскрипт сұрау', 'Заказать транскрипт через SIVA') : tt('SIVA арқылы анықтама сұрау', 'Заказать справку через SIVA')}
                  </button>
                ) : null}
              </span>
            </div>
          );
        })}
      </div>
      {items.some(i => platonusShortcut(i.kind, i.name)) ? (
        <p className="tiny muted">{tt('SIVA тек өтінім бетін ашады: Platonus-қа өтінімді өзің тексеріп жібересің.', 'SIVA только открывает страницу заявки: заявку в Platonus вы проверяете и отправляете сами.')}</p>
      ) : null}
    </section>
  );
}

/** «Құжаттарды дайындау»: only for programmes with a vetted document list (features/doccheck/meta.ts) */
export function PrepButton({ k, label }: { k: string | null; label?: string }) {
  const { tt, go, S } = useApp();
  if (!k) return null;
  const c = S.docChecks.find(x => x.key === 'prog-' + k);
  return (
    <button className="btn secondary jr-prep" type="button" data-prep={k} onClick={() => go('prep:' + k)}>
      <Icon n="check" s={16} /> {label ?? tt('Құжаттарды дайындау', 'Подготовка документов')}{c && c.total ? <span className="num"> · {Math.min(c.done.length, c.total)}/{c.total}</span> : null}
    </button>
  );
}

/** the opportunity page's block: the opportunity's own `docs`, its deadline */
export function OppDocChecklist({ o, items }: { o: Opportunity; items: CheckItem[] }) {
  const { S } = useApp();
  return <DocChecklist listKey={'opp-' + o.id} title={{ kk: o.title.kk, ru: o.title.ru || o.title.kk }} items={items} deadline={o.deadline} legacy={S.oppDocs[o.id]} rawDocs={o.docs} />;
}

/** «Менің өтінімдерім»: the lists being prepared */
export function ChecklistsSection() {
  const { S, tt, L, go, content, update, openSheet, toast } = useApp();
  const session = useDeviceSession();
  const clear = (key: string) => openSheet(<ConfirmSheet msg={tt('Бұл тізімдегі белгілерді өшіру керек пе?', 'Удалить отметки этого списка?')} yesLabel={tt('Иә, тазалау', 'Да, очистить')}
    yes={() => {
      if (session !== getDeviceSession()) return;
      // signed in: an empty copy that reaches the server and the other devices (logic.ts clearList); else just gone
      update(s => {
        s.docChecks = session.canSync ? clearList(s.docChecks, key, checklistChangeTime(key)) : s.docChecks.filter(c => c.key !== key);
        if (key.startsWith('opp-')) delete s.oppDocs[key.slice(4)];
      });
      toast(tt('Тізім тазаланды', 'Список очищен'));
    }} />);
  const hydrated = useHydrated();
  const [today] = useState(() => almatyYmd(Date.now()));
  // a feed opportunity's own deadline counts; a programme uses the student's date
  const oppDeadline = (c: DocCheck) => (c.key.startsWith('opp-') ? content.opportunities.find(o => o.id === c.key.slice(4))?.deadline ?? null : c.deadline || null);
  const rows = startedLists(S.docChecks, today, oppDeadline);
  if (!hydrated || !rows.length) return null;
  return (
    <section className="section" id="docLists" aria-labelledby="docListsH">
      <SectionHead title={<span id="docListsH">{tt('Құжаттар дайындалып жатыр', 'Готовлю документы')}</span>} more={<span className="tiny muted num">{rows.length}</span>} />
      <div className="list">{rows.map(r => (
        <article key={r.key} className="card doc-list-row" data-key={r.key}>
          <button className="link-btn" type="button" style={{ textAlign: 'left', padding: 0, minHeight: 0, overflowWrap: 'anywhere' }} onClick={() => go(viewOfList(r.key))}>{L(r.title)}</button>
          <ProgressLine done={Math.min(r.done.length, r.total)} total={r.total} left={r.left} />
          <button className="btn ghost doc-clear" type="button" onClick={() => clear(r.key)}><Icon n="trash" s={16} /> {tt('Тізімді тазалау', 'Очистить список')}</button>
        </article>
      ))}</div>
    </section>
  );
}
