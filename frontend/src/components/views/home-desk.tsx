'use client';
/* Home on a laptop (lib/desktop.ts): one more dashboard card beside the phone home's blocks — this week at a glance
   (classes, own deadlines and events, and the catalogue items the student asked to be reminded of: calItems). The quick
   actions it used to have are the pinned services of «Бүгін» now (views/today.tsx). The grid is CSS
   (app/desktop.css, main[data-screen="home"]). */
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { calItems, classItems, todayYmd, type CalItem } from '@/components/views/calendar';
import { addDays, byDay, weekdayMon, WEEK_SHORT } from '@/lib/calendar';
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
          <span className="hw-empty-txt">{tt('Осы аптада сабақ та, мерзім де жоқ. Мүмкіндікте «Мерзімді еске сал» бассаңыз, осында шығады.', 'На этой неделе нет ни пар, ни сроков. Нажмите «Напомнить о дедлайне» у возможности, и срок появится здесь.')}</span>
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

export function HomeDesk() {
  return <WeekPreview />;
}
