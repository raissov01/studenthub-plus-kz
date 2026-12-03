'use client';
/* «Барлығы» (/all) = «Барлық қызметтер», Alipay «Service Center» style: a search field that filters the one module list
   (lib/nav.ts searchModules), then «Бекітілгендер» (pinned on this device, at most 8, edited in place), «Соңғы
   ашылғандар», and every category as a 4-column tile grid. Modules switched off are not listed; nothing else of the
   app is left out: a module that lives inside another page is reached through that page and found by search. */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { usePins, useRecent } from '@/components/pins';
import { useNavCtx } from '@/components/views/hub';
import { Tile, TileGrid, usePinToggle } from '@/components/views/tiles';
import { allSections, searchModules, type HubId } from '@/lib/nav';
import { PIN_MAX, resolveIds } from '@/lib/pins';

/** the categories that keep a list page of their own (with the descriptions and the counts) */
const CAT_PAGE: Partial<Record<HubId, string>> = { opportunities: 'opportunities', 'campus-life': 'campus-life' };

export function AllServices() {
  const app = useApp();
  const { tt, go, setUi } = app;
  const ctx = useNavCtx(true);
  const [q, setQ] = useState('');
  const [editing, setEditing] = useState(false);
  const { pins, toggle } = usePins();
  const recent = useRecent();
  const onPin = usePinToggle();
  const pinned = resolveIds(pins, ctx);
  const recentMods = resolveIds(recent, ctx).slice(0, 8);
  const hits = q.trim() ? searchModules(q, ctx) : [];
  const editTile = (x: Parameters<typeof onPin>[0]) => {
    if (!toggle(x.id)) app.toast(tt(`Ең көбі ${PIN_MAX} бекітуге болады`, `Можно закрепить не больше ${PIN_MAX}`));
  };
  const sections = allSections(ctx);
  return (
    <div className="hub all" id="allServices">
      <form className="search" role="search" onSubmit={e => {
        e.preventDefault();
        // the full search: content (jobs, grants, events) as well as the sections
        setUi({ sq: q.trim(), sk: 'all', sqFocus: true });
        go('search');
      }}>
        <Icon n="search" s={18} />
        <input className="input" id="aq" type="search" enterKeyHint="search" autoComplete="off" value={q} onChange={e => setQ(e.target.value)}
          placeholder={tt('Қызметті іздеу', 'Поиск сервиса')} aria-label={tt('Қызметті іздеу', 'Поиск сервиса')} aria-controls="allResults" />
      </form>

      {q.trim() ? (
        <section className="section" id="allResults" aria-live="polite">
          <SectionHead title={tt('Табылды', 'Найдено')} />
          {hits.length ? <TileGrid label={tt('Табылды', 'Найдено')}>{hits.map(x => <Tile key={x.id} x={x} onPin={onPin} />)}</TileGrid>
            : <p className="muted small">{tt('Мұндай бөлім жоқ.', 'Такого раздела нет.')}</p>}
          <button type="button" className="link-btn" onClick={() => { setUi({ sq: q.trim(), sk: 'all', sqFocus: true }); go('search'); }}>
            {tt('Жұмыс, грант, іс-шара ішінен іздеу', 'Искать среди вакансий, грантов, событий')}
          </button>
        </section>
      ) : (
        <>
          <section className="section" id="allPinned" aria-labelledby="allPinnedH">
            <SectionHead title={<span id="allPinnedH">{tt('Бекітілгендер', 'Закреплённые')}</span>} more={
              <button type="button" className="link-btn" aria-pressed={editing} onClick={() => setEditing(e => !e)}>
                {editing ? tt('Дайын', 'Готово') : tt('Өзгерту', 'Изменить')}
              </button>} />
            {editing ? <p className="tiny muted" id="allEditHint">{tt(`Бекіту не босату үшін басыңыз (ең көбі ${PIN_MAX}).`, `Нажмите, чтобы закрепить или открепить (не больше ${PIN_MAX}).`)}</p> : null}
            {pinned.length ? <TileGrid label={tt('Бекітілгендер', 'Закреплённые')}>{pinned.map(x => <Tile key={x.id} x={x} editing={editing} pinned onPin={editing ? editTile : onPin} />)}</TileGrid>
              : <p className="muted small">{tt('Жиі ашатын бөлімді ұзақ басып бекітіңіз.', 'Удерживайте раздел, чтобы закрепить его.')}</p>}
          </section>

          {recentMods.length && !editing ? (
            <section className="section" id="allRecent" aria-labelledby="allRecentH">
              <SectionHead title={<span id="allRecentH">{tt('Соңғы ашылғандар', 'Недавние')}</span>} />
              <TileGrid label={tt('Соңғы ашылғандар', 'Недавние')}>{recentMods.map(x => <Tile key={x.id} x={x} onPin={onPin} />)}</TileGrid>
            </section>
          ) : null}

          {sections.map(({ hub, items }) => {
            const page = CAT_PAGE[hub.id];
            return (
              <section key={hub.id} className="section hub-sec" id={`all-cat-${hub.id}`} aria-labelledby={`all-h-${hub.id}`}>
                <SectionHead title={<span id={`all-h-${hub.id}`}>{tt(...hub.label)}</span>} more={page && !editing ? (
                  <button type="button" className="link-btn all-cat-open" onClick={() => go(page)} aria-label={tt(`${tt(...hub.label)}: тізіммен ашу`, `${tt(...hub.label)}: открыть списком`)}>
                    {tt('Тізім', 'Списком')}
                  </button>) : null} />
                <TileGrid label={tt(...hub.label)}>
                  {items.map(x => <Tile key={x.id} x={x} editing={editing} pinned={pins.includes(x.id)} mark={pins.includes(x.id)} onPin={editing ? editTile : onPin} />)}
                </TileGrid>
              </section>
            );
          })}
        </>
      )}
    </div>
  );
}
