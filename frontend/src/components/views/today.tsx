'use client';
/* The blocks of «Бүгін» (the home tab, views/home.tsx), owner-approved Figma (node 2:2): one solid banner card (connect
   Platonus, else the most urgent reminded deadline), the 2×4 grid of pinned services, 2×2 quick actions, the «Бүгін»
   block as ONE bordered list (next class if there is a timetable, reminded deadlines: lib/today.ts, new Platonus
   grades; one compact hint row when there is nothing), then «Соңғы ашылғандар» as horizontal cards. */
import { useEffect } from 'react';
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { calItems, relLabel, todayYmd, UpcomingDeadlines } from '@/components/views/calendar';
import { SignInSheet } from '@/components/views/account';
import { PlatonusConnectSheet, PlatonusNudge } from '@/components/views/platonus-signin';
import { hasAccount } from '@/components/views/common';
import { kindLabel } from '@/components/views/group';
import { OfficialSource, officialStamp } from '@/components/views/official-tt';
import { usePins, useRecent } from '@/components/pins';
import { useNavCtx } from '@/components/views/hub';
import { Tile, TileGrid, usePinToggle } from '@/components/views/tiles';
import { useAccount } from '@/lib/account';
import { classWhere } from '@/lib/campus';
import { useConfig } from '@/lib/config';
import { classesForDate, nextOf, ymdOf, type DayClass } from '@/lib/groups';
import { useMyGroups } from '@/lib/groupstore';
import { usePlatonusData } from '@/lib/platonus-data';
import { resolveIds } from '@/lib/pins';
import { freshMarks, readSeenMarks, remindedDeadlines, writeSeenMarks, type MarkRow } from '@/lib/today';
import type { IconName } from '@/lib/icons';

/** the reminded deadlines (own tasks and exams, and only the catalogue items the student asked to be reminded of) */
function useReminded() {
  const { S, I, content } = useApp();
  const groups = useMyGroups();
  return remindedDeadlines(calItems(S, I, content, groups), { today: todayYmd() });
}

/** the Platonus link: 'off' (the server does not offer it), 'none' (offered, not connected; signed out too), 'active',
    'loading' (asked, not answered yet: no banner flicker) */
function usePlatonusState(): 'off' | 'none' | 'active' | 'loading' {
  const { lang } = useApp();
  const cfg = useConfig();
  const acc = useAccount();
  const { data, loading } = usePlatonusData(lang);
  if (!cfg.platonusConnect) return 'off';
  if (!hasAccount(acc)) return acc.loaded ? 'none' : 'loading';
  if (loading) return 'loading';
  return data?.status === 'active' ? 'active' : 'none';
}

/** ONE banner card at the top: connect Platonus while it is not connected, else the most urgent reminded deadline */
export function HomeBanner() {
  const { tt, I, go, openSheet } = useApp();
  const acc = useAccount();
  const pl = usePlatonusState();
  const next = useReminded()[0];
  if (pl === 'loading') return null;
  // signed in and not connected: the Platonus nudge, drawn as this banner (it handles «later» and an expired session)
  if (pl === 'none' && hasAccount(acc)) return <PlatonusNudge surface="home" />;
  if (pl === 'none') {
    return (
      <section className="home-banner" id="homeBanner" aria-labelledby="homeBannerH">
        <div className="hb-txt">
          <h2 id="homeBannerH" className="hb-title">{tt('Бағаларың SIVA-да өзі көрінсін', 'Пусть оценки сами появляются в SIVA')}</h2>
          <p className="hb-sub">{tt('Platonus-ты қос: транскрипт, GPA, журнал, анықтама', 'Подключи Platonus: транскрипт, GPA, журнал, справка')}</p>
          <div className="hb-btns"><button type="button" className="hb-pill" onClick={() => openSheet(<SignInSheet />)}>{tt('Қосу', 'Подключить')}</button></div>
        </div>
        <span className="hb-ico" aria-hidden="true"><Icon n="link" s={26} /></span>
      </section>
    );
  }
  if (!next) return null;
  return (
    <section className="home-banner hb-deadline" id="homeBanner" aria-labelledby="homeBannerH">
      <div className="hb-txt">
        <h2 id="homeBannerH" className="hb-title">{next.title}</h2>
        <p className="hb-sub">{tt('Ең жақын мерзім', 'Ближайший срок')} · {relLabel(next.date, I)}</p>
        <div className="hb-btns"><button type="button" className="hb-pill" onClick={() => go(next.go || 'calendar')}>{tt('Ашу', 'Открыть')}</button></div>
      </div>
      <span className="hb-ico" aria-hidden="true"><Icon n="clock" s={26} /></span>
    </section>
  );
}

/** the pinned services as the 2×4 home grid (the owner's defaults until the student pins their own in «Барлығы») */
export function TodayPins() {
  const { tt } = useApp();
  const ctx = useNavCtx();
  const { pins } = usePins();
  const onPin = usePinToggle();
  const list = resolveIds(pins, ctx);
  if (!list.length) return null;
  // no «Барлық қызметтер» row: the «Барлығы» tab is the way to all of them
  return (
    <section className="section home-quick" id="homePins" aria-labelledby="homePinsH">
      <h2 id="homePinsH" className="sr-only">{tt('Бекітілгендер', 'Закреплённые')}</h2>
      <TileGrid label={tt('Бекітілгендер', 'Закреплённые')}>{list.map(x => <Tile key={x.id} x={x} onPin={onPin} />)}</TileGrid>
    </section>
  );
}

/** the 2×2 quick actions: ask the AI, the GPA simulator, request a certificate, Platonus */
export function HomeActions() {
  const { tt, go, openSheet } = useApp();
  const acc = useAccount();
  const pl = usePlatonusState();
  const acts: [string, IconName, string, () => void][] = [
    ['ai', 'spark', tt('ЖИ-ден сұра', 'Спроси ИИ'), () => go('ai')],
    ['gpa', 'calc', tt('GPA симулятор', 'Симулятор GPA'), () => go('gpa')],
    ['certificates', 'doc', tt('Справка алу', 'Получить справку'), () => go('certificates')],
    // Platonus: its tab of «Бағалар» (signed out: sign in first; without the server's Platonus link: the grades page)
    ['platonus', 'chart', 'Platonus', () => (pl === 'off' ? go('grades') : !hasAccount(acc) ? openSheet(<SignInSheet />)
      : pl === 'none' ? openSheet(<PlatonusConnectSheet />) : go('grades?t=platonus'))],
  ];
  return (
    <section className="section" id="homeActions" aria-label={tt('Жылдам әрекеттер', 'Быстрые действия')}>
      <div className="home-acts">
        {acts.map(([id, icon, l, run]) => (
          <button key={id} type="button" className="home-act" data-act={id} onClick={run}>
            <span className="ha-ico" aria-hidden="true"><Icon n={icon} s={20} /></span><span className="ha-label">{l}</span>
          </button>
        ))}
      </div>
    </section>
  );
}

/** one row of the «Бүгін» list: an icon square, a title, a line, a chevron */
function TodayRow({ id, icon, title, sub, onClick, cls = '' }: { id?: string; icon: IconName; title: string; sub: string; onClick?: () => void; cls?: string }) {
  const inner = (
    <>
      <span className="ti-ico" aria-hidden="true"><Icon n={icon} s={20} /></span>
      <span className="row-main"><span className="row-title">{title}</span><span className="row-sub">{sub}</span></span>
      {onClick ? <span className="chev"><Icon n="chev" s={18} /></span> : null}
    </>
  );
  return onClick
    ? <button type="button" className={`today-row ti-main ${cls}`.trim()} id={id} onClick={onClick}>{inner}</button>
    : <div className={`today-row ${cls}`.trim()} id={id} role="status">{inner}</div>;
}

/** the «Бүгін» block: one bordered list — the next class (with a timetable), the class changes of the day, the reminded
    deadlines, the latest Platonus marks; nothing to show: one compact hint row. The «add your timetable» step lives in
    Оқу → Кесте, not here. */
export function TodayBlock() {
  const { S, tt, I, go, setUi, lang } = useApp();
  const now = new Date();
  // the group timetable (FEATURE_GROUPS: parity and the starosta's one-day changes applied) merged with the own one
  const groups = useMyGroups();
  const today: DayClass[] = classesForDate(S.timetable, groups, ymdOf(now), k => kindLabel(k, tt));
  const hasTT = S.timetable.length > 0 || (groups?.entries.length ?? 0) > 0;
  const items = useReminded();
  const { data } = usePlatonusData(lang);
  const uid = useAccount().user?.id ?? 0;
  const all: MarkRow[] = data?.status === 'active'
    ? (data.data.gradebook?.data.subjects ?? []).map(s => ({ name: s.name, mark: [s.finalLetter, s.r2, s.rk2, s.r1, s.rk1].find(v => v && v.trim()) ?? '' })).filter(s => s.mark)
    : [];
  const ls = typeof window === 'undefined' ? null : (() => { try { return window.localStorage; } catch { return null; } })();
  const seen = uid ? readSeenMarks(ls, uid) : null;
  // «new» = differs from what the student has already seen; the first look only records the baseline
  const marks = freshMarks(all, seen).slice(0, 2);
  useEffect(() => { if (uid && all.length && !seen) writeSeenMarks(ls, uid, all); });
  const seeMarks = () => { if (uid) writeSeenMarks(ls, uid, all); go('grades?t=platonus'); };
  const next = hasTT ? nextOf(today, now.getHours() * 60 + now.getMinutes()) : null;
  let classRow = null;
  if (hasTT && next) {
    const [h, m] = next.t.split(':').map(Number), start = new Date(now);
    start.setHours(h, m, 0, 0);
    const left = Math.round((start.getTime() - now.getTime()) / 60000);
    const when = left >= 60 ? tt(`${Math.floor(left / 60)} сағ ${left % 60} мин кейін`, `через ${Math.floor(left / 60)} ч ${left % 60} мин`) : tt(`${left} минуттан кейін`, `через ${left} мин`);
    const where = classWhere(next, I);
    classRow = (
      <TodayRow id="nextClass" icon="timetable" title={`${next.t} · ${next.name}`}
        sub={[left > 0 ? tt('Келесі сабақ', 'Следующая пара') + ', ' + when : tt('Қазір жүріп жатыр', 'Идёт сейчас'), where,
          next.official && groups?.official ? officialStamp(groups.official, tt) : ''].filter(Boolean).join(' · ')}
        onClick={() => { if (next.room) { setUi({ mapQ: next.room, mapSel: null, geoAuto: true }); go('map:campus'); } else go('timetable'); }} />
    );
  } else if (hasTT) {
    classRow = <TodayRow id="nextClass" icon="timetable" title={tt('Бүгін басқа сабақ жоқ', 'Сегодня больше нет пар')} sub={tt('Аптаның кестесі күнтізбеде', 'Расписание недели — в календаре')} onClick={() => go('calendar')} />;
  }
  // the next class is from the official KATU timetable: say so, with the date of the university's file and the source
  const official = next?.official && groups?.official ? groups.official : null;
  const changes = today.filter(c => c.changed);
  const empty = !classRow && !changes.length && !items.length && !marks.length;
  return (
    <section className="section" id="homeToday" aria-labelledby="homeTodayH">
      <SectionHead title={<span id="homeTodayH">{tt('Бүгін', 'Сегодня')}</span>}
        more={<button className="link-btn" type="button" onClick={() => go('calendar')}>{tt('Күнтізбе', 'Календарь')}</button>} />
      <div className="today-list">
        {classRow}
        {changes.map(c => (
          <TodayRow key={'chg' + c.key} cls="tt-change" icon="bell"
            title={c.cancelled ? tt(`Бүгін ${c.t} «${c.name}» болмайды`, `Сегодня пара «${c.name}» в ${c.t} отменена`) : tt(`Бүгін «${c.name}» өзгерді`, `Сегодня «${c.name}» изменена`)}
            sub={(c.cancelled ? '' : tt(`${c.t}, аудитория ${c.room || '—'}`, `${c.t}, аудитория ${c.room || '—'}`)) + (c.note ? (c.cancelled ? '' : ' — ') + c.note : '')} />
        ))}
        {items.length ? <UpcomingDeadlines items={items} bare /> : null}
        {marks.map(s => <TodayRow key={'mk' + s.name} cls="today-mark" icon="chart" title={s.name} sub={tt(`Жаңа баға: ${s.mark}`, `Новая оценка: ${s.mark}`)} onClick={seeMarks} />)}
        {empty ? <TodayRow id="todayEmpty" icon="timetable" title={tt('Бүгінгі сабақтар белгісіз', 'Пары на сегодня неизвестны')} sub={tt('Кестені қос, Platonus-ты қос немесе дедлайнды еске сал', 'Добавь расписание, подключи Platonus или включи напоминание о дедлайне')} onClick={() => go('timetable')} /> : null}
      </div>
      {official ? <p className="tiny muted today-source" id="todaySource"><OfficialSource o={official} /></p> : null}
    </section>
  );
}

/** «Соңғы ашылғандар»: a row that scrolls sideways */
export function TodayRecent() {
  const { tt } = useApp();
  const ctx = useNavCtx();
  const list = resolveIds(useRecent(), ctx);
  const onPin = usePinToggle();
  if (!list.length) return null;
  return (
    <section className="section" id="homeRecent" aria-labelledby="homeRecentH">
      <SectionHead title={<span id="homeRecentH">{tt('Соңғы ашылғандар', 'Недавние')}</span>} />
      <div className="svc-row svc-cards" role="group" aria-label={tt('Соңғы ашылғандар', 'Недавние')}>{list.map(x => <Tile key={x.id} x={x} onPin={onPin} />)}</div>
    </section>
  );
}
