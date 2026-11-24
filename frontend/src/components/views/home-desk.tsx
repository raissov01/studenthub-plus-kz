'use client';
/* Home on a laptop (lib/desktop.ts): two more dashboard cards beside the phone home's blocks — this week at a glance
   (classes, deadlines and own events per day, from the calendar's own data) and quick actions. The grid is CSS
   (app/desktop.css, main[data-screen="home"]). */
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { calItems, classItems, todayYmd, type CalItem } from '@/components/views/calendar';
import { useDesktop } from '@/lib/desktop';
import { useSectionData } from '@/components/NavDrawer';
import { useLiveShops } from '@/components/views/shops';
import { sectionCount, type SectionId } from '@/lib/sections';
import { addDays, byDay, weekdayMon, WEEK_SHORT } from '@/lib/calendar';
import type { IconName } from '@/lib/icons';
import { useMyGroups } from '@/lib/groupstore';

const MAX = 3;

function WeekPreview() {
  const { S, I, tt, go, setUi, content, lang } = useApp();
  const today = todayYmd();
  const from = addDays(today, -weekdayMon(today));
  const to = addDays(from, 6);
  const groups = useMyGroups();
  const items: CalItem[] = [...classItems(S.timetable, from, to, groups, I), ...calItems(S, I, content, groups).filter(it => it.date >= from && it.date <= to && !it.done)];
  const days = byDay(items);
  const open = (d: string) => { setUi({ calSel: d, calMonth: '', calView: 'month' }); go('calendar'); };
  const head = <SectionHead title={tt('Осы апта', 'Эта неделя')} more={<button className="link-btn" type="button" onClick={() => go('calendar')}>{tt('Күнтізбе', 'Календарь')}</button>} />;
  // an empty week is one line with the next step, not seven empty boxes
  if (!items.length) {
    return (
      <section className="section home-week" id="homeWeek">
        {head}
        <div className="card hw-empty">
          <span className="hq-ico"><Icon n="calendar" s={20} /></span>
          <span className="hw-empty-txt">{tt('Осы аптада сабақ та, мерзім де жоқ. Мүмкіндікте «Дедлайнды еске сал» бассаң, осында шығады.', 'На этой неделе нет ни пар, ни сроков. Нажмите «Напомнить о дедлайне» у возможности, и срок появится здесь.')}</span>
          <button className="btn ghost" type="button" onClick={() => go(S.timetable.length ? 'calendar' : 'timetable')}>
            {S.timetable.length ? tt('Күнтізбені ашу', 'Открыть календарь') : tt('Кестені қосу', 'Добавить расписание')}
          </button>
        </div>
      </section>
    );
  }
  return (
    <section className="section home-week" id="homeWeek">
      {head}
      {/* a day shows up to three items (time + a two-line name); the rest is «+N». Seven columns from 1360px, a strip that
          scrolls sideways below that (app/desktop.css) so a name never shrinks to a few letters */}
      <div className="hw-grid" role="list">
        {Array.from({ length: 7 }, (_, i) => {
          const d = addDays(from, i);
          const list = days.get(d) ?? [];
          const all = list.map(it => (it.time ? `${it.time} ${it.title}` : it.title)).join('; ');
          return (
            <div key={d} role="listitem" className="hw-cell">
              <button type="button" className="hw-day" aria-current={d === today ? 'date' : undefined} onClick={() => open(d)}
                title={all || undefined}
                aria-label={`${I.fDate(new Date(d + 'T12:00:00'))}: ${list.length ? all : tt('бос', 'свободно')}`}>
                <span className="hw-head"><span className="hw-wd">{WEEK_SHORT[lang][i]}</span><b className="hw-num num">{+d.slice(8)}</b></span>
                {list.slice(0, MAX).map(it => (
                  <span key={it.key} className={`hw-it cal-k-${it.kind}`} title={it.time ? `${it.time} ${it.title}` : it.title}>
                    {it.time ? <span className="hw-time num">{it.time}</span> : null}
                    <span className="hw-name">{it.title}</span>
                  </span>
                ))}
                {list.length > MAX ? <span className="hw-more num">+{list.length - MAX}</span> : null}
              </button>
            </div>
          );
        })}
      </div>
    </section>
  );
}

/** the shortcuts: a 3-column launcher on a phone, a card grid on the laptop dashboard. Built from the modules that have
    something in them: no «Жұмыс» tile while there are no jobs, no café/print tile while only sample shops exist; the
    free places go to the next module with content (events, courses), so a tile never leads to an empty screen. */
export function QuickActions() {
  const { tt, go } = useApp();
  const desktop = useDesktop();
  const data = useSectionData();
  const cafes = useLiveShops('cafe');
  const prints = useLiveShops('print');
  const has = (id: SectionId) => data.loading || (sectionCount(id, data) ?? 1) > 0;
  const all: [string, IconName, string, boolean][] = [
    ['timetable', 'timetable', tt('Сабақ кестесі', 'Расписание'), true],
    ['ai', 'spark', tt('ЖИ көмекші', 'AI-помощник'), true],
    ['opps:jobs', 'briefcase', tt('Жұмыс', 'Работа'), has('jobs')],
    ['opps:intern', 'globe', tt('Тағылымдама', 'Стажировки'), has('intern')],
    ['opps:events', 'ticket', tt('Іс-шаралар', 'Мероприятия'), has('events') && !data.loading],
    ['cafe', 'cup', tt('Кофехана', 'Кофейня'), !!cafes?.length],
    ['print', 'file', tt('Полиграфия', 'Полиграфия'), !!prints?.length],
    ['map', 'map', tt('Кампус картасы', 'Карта кампуса'), true],
    ['saved', 'bookmark', tt('Сақталғандар', 'Сохранённое'), true],
    ['opps:courses', 'book', tt('Курстар', 'Курсы'), true],
  ];
  const acts = all.filter(a => a[3]).slice(0, desktop ? 8 : 9);
  return (
    <section className="section home-quick" id="homeQuick">
      <SectionHead title={tt('Жылдам әрекеттер', 'Быстрые действия')} />
      <div className="hq-grid">
        {acts.map(([to, icon, label]) => (
          <button key={to} type="button" className="hq-act" onClick={() => go(to)}>
            <span className="hq-ico"><Icon n={icon} s={20} /></span><span className="hq-label">{label}</span>
          </button>
        ))}
      </div>
    </section>
  );
}

export function HomeDesk() {
  return <><WeekPreview /><QuickActions /></>;
}
