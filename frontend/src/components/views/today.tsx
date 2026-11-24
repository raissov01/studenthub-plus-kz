'use client';
/* The blocks of «Бүгін» (the home tab, views/home.tsx), owner's Kaspi-style layout: one banner card (connect Platonus,
   else the most urgent reminded deadline), the 2×4 grid of pinned services, 2×2 quick actions, the reminded deadlines
   and the current Platonus grades of the «Бүгін» block (lib/today.ts), a compact «add your timetable» prompt and the
   «Соңғы ашылғандар» row. Every block hides itself when it has nothing to say. */
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { calItems, relLabel, todayYmd, UpcomingDeadlines } from '@/components/views/calendar';
import { SignInSheet } from '@/components/views/account';
import { PlatonusConnectSheet, PlatonusNudge } from '@/components/views/platonus-signin';
import { hasAccount } from '@/components/views/common';
import { usePins, useRecent } from '@/components/pins';
import { useNavCtx } from '@/components/views/hub';
import { Tile, TileGrid, usePinToggle } from '@/components/views/tiles';
import { useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { useMyGroups } from '@/lib/groupstore';
import { usePlatonusData } from '@/lib/platonus-data';
import { resolveIds } from '@/lib/pins';
import { remindedDeadlines } from '@/lib/today';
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
  // signed in and not connected: the Platonus nudge (it handles «later» and an expired session itself)
  if (pl === 'none' && hasAccount(acc)) return <PlatonusNudge surface="home" />;
  if (pl === 'none') {
    return (
      <section className="card home-banner" id="homeBanner">
        <span className="hb-ico" aria-hidden="true"><Icon n="chart" s={22} /></span>
        <span className="hb-txt">
          <b>{tt('Бағаларың SIVA-да өзі көрінсін', 'Пусть оценки сами появляются в SIVA')}</b>
          <span className="row-sub">{tt('Platonus-ты бір рет қос: бағалар, GPA, емтихандар', 'Подключи Platonus один раз: оценки, GPA, экзамены')}</span>
        </span>
        <button type="button" className="btn" onClick={() => openSheet(<SignInSheet />)}>{tt('Қосу', 'Подключить')}</button>
      </section>
    );
  }
  if (!next) return null;
  return (
    <button type="button" className="card home-banner hb-deadline" id="homeBanner" onClick={() => go(next.go || 'calendar')}>
      <span className="hb-ico" aria-hidden="true"><Icon n="clock" s={22} /></span>
      <span className="hb-txt">
        <span className="tiny muted">{tt('Ең жақын мерзім', 'Ближайший срок')}</span>
        <b>{next.title}</b>
      </span>
      <span className="tag tag-warn">{relLabel(next.date, I)}</span>
    </button>
  );
}

/** the pinned services as the 2×4 home grid (the owner's defaults until the student pins their own in «Барлығы») */
export function TodayPins() {
  const { tt, go } = useApp();
  const ctx = useNavCtx();
  const { pins } = usePins();
  const onPin = usePinToggle();
  const list = resolveIds(pins, ctx);
  if (!list.length) return null;
  return (
    <section className="section home-quick" id="homePins" aria-labelledby="homePinsH">
      <SectionHead title={<span id="homePinsH" className="sr-only">{tt('Бекітілгендер', 'Закреплённые')}</span>}
        more={<button type="button" className="link-btn" onClick={() => go('all')}>{tt('Барлық қызметтер', 'Все сервисы')}</button>} />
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

/** «Мерзімі жақын» inside the «Бүгін» block */
export function TodayDeadlines() {
  return <UpcomingDeadlines items={useReminded()} />;
}

/** the latest marks of the term from Platonus (only with a Platonus link) */
export function TodayGrades() {
  const { tt, lang, go } = useApp();
  const { data } = usePlatonusData(lang);
  if (!data || data.status !== 'active') return null;
  const gpa = data.data.transcript?.data.gpa ?? data.data.card?.data.academicGpa;
  const subjects = (data.data.gradebook?.data.subjects ?? []).map(s => ({ name: s.name, mark: [s.finalLetter, s.r2, s.rk2, s.r1, s.rk1].find(v => v && v.trim()) ?? '' }))
    .filter(s => s.mark).slice(0, 3);
  if (gpa == null && !subjects.length) return null;
  return (
    <section className="section" id="todayGrades">
      <SectionHead title={tt('Бағалар', 'Оценки')} more={<button className="link-btn" type="button" onClick={() => go('grades?t=platonus')}>{tt('Барлығы', 'Все')}</button>} />
      <div className="card today-grades">
        {gpa != null ? <span className="grd-gpa"><span className="tiny muted">GPA</span><b className="num">{gpa.toFixed(2)}</b></span> : null}
        {subjects.length ? (
          <ul className="grd-list">
            {subjects.map(s => <li key={s.name}><span className="grd-name">{s.name}</span><b className="num">{s.mark}</b></li>)}
          </ul>
        ) : null}
      </div>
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
      <div className="svc-row" role="group" aria-label={tt('Соңғы ашылғандар', 'Недавние')}>{list.map(x => <Tile key={x.id} x={x} onPin={onPin} />)}</div>
    </section>
  );
}

/** no timetable: one compact row inside «Бүгін» (KATU has no timetable in Platonus) */
export function AddTimetablePrompt() {
  const { tt, go } = useApp();
  return (
    <div className="card today-tt" id="addTimetable">
      <span className="ico" aria-hidden="true"><Icon n="timetable" /></span>
      <span className="row-main"><span className="row-title">{tt('Кестеңізді қосыңыз', 'Добавьте своё расписание')}</span>
        <span className="row-sub">{tt('Мұнда бүгінгі сабақтар шығады', 'Здесь появятся пары на сегодня')}</span></span>
      <button className="btn ghost" type="button" onClick={() => go('timetable')}>{tt('Кестені қосу', 'Добавить расписание')}</button>
    </div>
  );
}
