'use client';
/* Shell screens: home, notifications, saved, the search result row, and the two hubs reached from home tiles. */
import { StageBlock } from '@/components/views/journey';
import { useEffect } from 'react';
import { trackDaily } from '@/features/analytics/track';
import { useApp } from '@/components/app';
import { Chip, Empty, Heart, Icon, Row, SectionHead } from '@/components/ui';
import { ServicesCommunity } from '@/components/views/entries';
import { hasAccount, useFeature } from '@/components/views/common';
import { InboxSection } from '@/components/views/inbox';
import { PointsChip } from '@/components/views/points';
import { CafeShortcut } from '@/components/views/cafe';
import { CampusShortcut } from '@/components/views/campus-feed';
import { PinButton, saveFile } from '@/components/views/calendar';
import { useAccount } from '@/lib/account';
import { CourseSheet, DealSheet } from '@/components/views/sheets';
import { classWhere } from '@/lib/campus';
import { classesForDate, nextOf, ymdOf, type DayClass } from '@/lib/groups';
import { useMyGroups } from '@/lib/groupstore';
import { kindLabel } from '@/components/views/group';
import { hue, notifs, OPP_KINDS, plainOrg, searchItems, type Notif, type SearchItem } from '@/lib/domain';
import { pathOf } from '@/lib/routes';
import { buildScheduleIcs } from '@/lib/ics';
import type { ClassItem } from '@/lib/types';
import { HomeReviewDue } from '@/components/views/review';
import { HomeDesk } from '@/components/views/home-desk';
import { AddTimetablePrompt, HomeActions, HomeBanner, TodayDeadlines, TodayGrades, TodayPins, TodayRecent } from '@/components/views/today';
import { useDesktop } from '@/lib/desktop';

const Mark = ({ id, label }: { id: string; label: string }) => (
  <span className={`mk mk-${hue(id)}`} aria-hidden="true">{plainOrg(label).charAt(0).toUpperCase()}</span>
);
const agoTxt = (h: number, tt: (a: string, b: string) => string) =>
  (h < 24 ? tt(`${h} сағ бұрын`, `${h} ч назад`) : tt(`${Math.round(h / 24)} күн бұрын`, `${Math.round(h / 24)} дн. назад`));

/* ---------- home = «Бүгін» (owner's Kaspi-style layout) ----------
   Top to bottom: one banner card (connect Platonus, else the most urgent reminded deadline), the 2×4 grid of pinned
   services, 2×2 quick actions, the «Бүгін» block (next class · reminded deadlines · new grades: lib/today.ts — never
   the whole catalogue), «Соңғы ашылғандар»; the contextual cards (points, journey stage, review due, café, campus)
   after that. Search, the bell and the profile avatar are in the header. Blocks with nothing to say are left out. */
function NextClassCard({ c }: { c: ClassItem | null }) {
  const { tt, I, go, setUi } = useApp();
  if (!c) {
    return (
      <div className="card next-class">
        <span className="row-title">{tt('Бүгін басқа сабақ жоқ', 'Сегодня больше нет пар')}</span>
        <span className="row-sub">{tt('Аптаның кестесі күнтізбеде.', 'Расписание недели — в календаре.')}</span>
        <button className="link-btn" type="button" onClick={() => go('calendar')}>{tt('Күнтізбені ашу', 'Открыть календарь')}</button>
      </div>
    );
  }
  const now = new Date(), [h, m] = c.t.split(':').map(Number), start = new Date(now);
  start.setHours(h, m, 0, 0);
  const left = Math.round((start.getTime() - now.getTime()) / 60000);
  const when = left >= 60 ? tt(`${Math.floor(left / 60)} сағ ${left % 60} мин кейін`, `через ${Math.floor(left / 60)} ч ${left % 60} мин`) : tt(`${left} минуттан кейін`, `через ${left} мин`);
  const where = classWhere(c, I);
  return (
    <div className="card next-class" id="nextClass">
      <span className="nc-top"><span className="tiny muted">{left > 0 ? tt('Келесі сабақ', 'Следующая пара') + ', ' + when : tt('Қазір жүріп жатыр', 'Идёт сейчас')}</span><b className="num">{c.t}</b></span>
      <span className="row-title">{c.name}</span>
      {c.kind || where ? <span className="row-sub">{[c.kind, where].filter(Boolean).join(', ')}</span> : null}
      {c.room ? (
        <button className="btn" type="button" onClick={() => { setUi({ mapQ: c.room, mapSel: null, geoAuto: true }); go('map:campus'); }}>
          <Icon n="pin" s={18} /> {tt('Картадан жолды көру', 'Показать путь на карте')}
        </button>
      ) : null}
    </div>
  );
}

/** F5 «Кестені күнтізбеге қосу»: the student's own timetable as an .ics file, made on the device (lib/ics.ts) */
export function ScheduleIcsButton() {
  const { S, tt, I, lang, toast } = useApp();
  if (!S.timetable.length) return null;
  const save = () => {
    const text = buildScheduleIcs(S.timetable.map(c => ({
      key: `${c.id}|${c.wd}|${c.t}|${c.room}`, start: c.t, end: c.end, days: [c.wd],
      summary: c.kind ? `${c.name} (${c.kind})` : c.name, location: classWhere(c, I),
      description: tt('SIVA: менің сабақ кестем.', 'SIVA: моё расписание.'),
    })), { now: new Date(), calName: tt('Сабақ кестесі — SIVA', 'Расписание — SIVA'), lang });
    saveFile(text, 'siva-schedule.ics');
    toast(tt('Файл жүктелді — оны күнтізбемен ашыңыз', 'Файл скачан — откройте его календарём'));
  };
  return (
    <button className="btn ghost block" type="button" id="scheduleIcs" onClick={save}>
      <Icon n="calendar" s={18} /> {tt('Кестені күнтізбеге қосу', 'Добавить расписание в календарь')}
    </button>
  );
}

export function Home() {
  const { S, tt, go, setUi } = useApp();
  const now = new Date();
  // the group timetable (FEATURE_GROUPS: parity and the starosta's one-day changes applied) merged with the own one
  const groups = useMyGroups();
  const today: DayClass[] = classesForDate(S.timetable, groups, ymdOf(now), k => kindLabel(k, tt));
  const hasTT = S.timetable.length > 0 || (groups?.entries.length ?? 0) > 0;
  const campusOn = useFeature('campus');
  const desktop = useDesktop();
  // north star: the student looked at today's classes (once a day per device)
  const hasTimetable = S.timetable.length > 0;
  useEffect(() => { if (hasTimetable) trackDaily('timetable_view'); }, [hasTimetable]);
  return (
    <>
      <HomeBanner />
      <TodayPins />
      <HomeActions />

      <section className="section" id="homeToday" aria-labelledby="homeTodayH">
        <SectionHead title={<span id="homeTodayH">{tt('Бүгін', 'Сегодня')}</span>} />
        {hasTT ? (
          <div className="home-classes" id="homeClasses">
            <NextClassCard c={nextOf(today, now.getHours() * 60 + now.getMinutes())} />
            {today.filter(c => c.changed).map(c => (
              <p key={'chg' + c.key} className="card tt-change" role="status">
                <Icon n="bell" s={16} /> {c.cancelled ? tt(`Бүгін ${c.t} «${c.name}» болмайды`, `Сегодня пара «${c.name}» в ${c.t} отменена`)
                  : tt(`Бүгін «${c.name}» өзгерді: ${c.t}, аудитория ${c.room || '—'}`, `Сегодня «${c.name}» изменена: ${c.t}, аудитория ${c.room || '—'}`)}{c.note ? ` — ${c.note}` : ''}
              </p>
            ))}
            {today.length ? (
              <details className="day-more">
                <summary className="link-btn">{tt(`Бүгінгі барлық сабақ (${today.length})`, `Все пары сегодня (${today.length})`)}</summary>
                <div className="group">
                  {today.map(c => (
                    <button key={c.key} className={c.cancelled ? 'row tt-cancelled' : 'row'} type="button" onClick={() => { if (c.room) { setUi({ mapQ: c.room, mapSel: null }); go('map:campus'); } }}>
                      <span className="up-when"><b className="num">{c.t}</b><span className="num">{c.end}</span></span>
                      <span className="row-main"><span className="row-title">{c.name}</span><span className="row-sub">{[c.kind, c.room ? tt('аудитория', 'аудитория') + ' ' + c.room : ''].filter(Boolean).join(', ')}</span></span>
                      {c.room ? <span className="chev"><Icon n="pin" s={18} /></span> : null}
                    </button>
                  ))}
                </div>
                <ScheduleIcsButton />
              </details>
            ) : null}
          </div>
        ) : <AddTimetablePrompt />}
        <TodayDeadlines />
        <TodayGrades />
      </section>

      <TodayRecent />
      <StageBlock />
      <PointsChip />
      <HomeReviewDue />
      <CafeShortcut />
      <CampusShortcut on={campusOn} />
      {desktop ? <HomeDesk /> : null}
    </>
  );
}

/* ---------- search ---------- */
export function SearchRow({ it }: { it: SearchItem }) {
  const { go, openSheet } = useApp();
  const inner = (
    <>
      <Mark id={it.id} label={it.org} />
      <span className="row-main">
        <span className="row-title">{it.org}</span>
        <span className="sr-role">{it.title}</span>
        <span className="row-sub">{it.meta}</span>
        {it.detail ? <span className={`row-sub card-detail${it.truncateDetail ? " card-detail-truncate" : ""}`} title={it.detail}>{it.detail}</span> : null}
        {it.badge ? <span className={`tag tag-${it.badge[1]} tag-inline`}>{it.badge[0]}</span> : null}
      </span>
    </>
  );
  return (
    <div className="sr">
      {/* a page is a real link (open in a new tab, copy the address); a course or discount opens its sheet */}
      {it.go ? (
        <a className="sr-main" href={pathOf(it.go)} onClick={e => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
          e.preventDefault(); go(it.go!);
        }}>{inner}</a>
      ) : (
        <button className="sr-main" type="button" onClick={() => openSheet(it.act === 'course' ? <CourseSheet id={it.id} /> : <DealSheet id={it.id} />)}>{inner}</button>
      )}
      <span className="sr-end">
        {it.badge ? <span className={`tag tag-${it.badge[1]}`}>{it.badge[0]}</span> : null}
        {it.noFav ? null : <Heart id={it.id} opp={OPP_KINDS.includes(it.k)} />}
        {it.go ? <PinButton item={it.go} /> : null}
      </span>
    </div>
  );
}

/* ---------- notifications ---------- */
function NotifRow({ n }: { n: Notif }) {
  const { S, tt, go, update, openSheet } = useApp();
  const read = !!S.read[n.id];
  const open = () => {
    update(s => { s.read[n.id] = Date.now(); });
    if (n.go) go(n.go); else if (n.data) openSheet(<DealSheet id={n.data} />);
  };
  return (
    <button className={`nrow ${read ? '' : 'unread'}`} type="button" onClick={open}>
      <span className={`nico nico-${n.tone}`}><Icon n={n.icon} s={22} /></span>
      <span className="row-main"><span className="row-title">{n.title}</span><span className="row-sub">{n.text}</span><span className="tiny muted">{agoTxt(n.h, tt)}</span></span>
      <span className="ndot" aria-label={read ? '' : tt('Оқылмаған', 'Непрочитано')}></span>
    </button>
  );
}

/** signed in: the server inbox first, then the device's own notices under their own heading; signed out: only those */
export function Notifications() {
  const signedIn = hasAccount(useAccount());
  const desktop = useDesktop();
  if (!signedIn) return <LocalNotices />;
  // a laptop: the account's messages and this device's notices side by side
  if (desktop) return <div className="desk-cols"><InboxSection /><LocalNotices heading /></div>;
  return (
    <>
      <InboxSection />
      <LocalNotices heading />
    </>
  );
}

function LocalNotices({ heading = false }: { heading?: boolean }) {
  const { S, ui, I, tt, setUi, update, content } = useApp();
  const kinds: [string, string][] = [['all', tt('Барлығы', 'Все')], ['jobs', tt('Жұмыс', 'Работа')], ['events', tt('Іс-шаралар', 'События')], ['deals', tt('Жеңілдіктер', 'Скидки')]];
  const all = notifs(S, I, content);
  const list = all.filter(n => ui.nk === 'all' || n.k === ui.nk);
  const unread = all.filter(n => !S.read[n.id]).length;
  const body = (
    <>
      <div className="chips">{kinds.map(([v, l]) => <Chip key={v} pressed={ui.nk === v} onClick={() => setUi({ nk: v })}>{l}</Chip>)}</div>
      {list.length
        ? <div className="group">{list.map(n => <NotifRow key={n.id} n={n} />)}</div>
        : <Empty icon="bell">{all.length ? tt('Бұл санатта хабарлама жоқ.', 'В этой категории уведомлений нет.')
          : tt('Әзірге хабарлама жоқ. Сізге сәйкес вакансия, жақын мерзім немесе жаңа жеңілдік пайда болғанда осында шығады.', 'Уведомлений пока нет. Здесь появятся подходящие вакансии, близкие сроки и новые скидки.')}</Empty>}
      {unread ? (
        <button className="link-btn" type="button" style={{ alignSelf: 'flex-start' }}
          onClick={() => update(s => { all.forEach(n => { s.read[n.id] = s.read[n.id] || Date.now(); }); })}>
          {tt('Барлығын оқылды деп белгілеу', 'Отметить все прочитанными')}
        </button>
      ) : null}
    </>
  );
  if (!heading) return body;
  return (
    <section className="section" id="device-notices">
      <SectionHead title={tt('Осы құрылғыдағы ескертулер', 'Подсказки на этом устройстве')} />
      {body}
    </section>
  );
}

/* ---------- hubs reached from home tiles ---------- */
export function Services() {
  const { tt } = useApp();
  return (
    <div className="group">
      <Row go="map" icon="map" title={tt('Кампус картасы', 'Карта кампуса')} sub={tt('15 нысан: корпустар, жатақханалар, аудитория іздеу', '15 зданий: корпуса, общежития, поиск аудитории')} />
      <Row go="map:near" icon="pin" title={tt('Жақын маңда', 'Рядом с кампусом')} sub={tt('Аялдама, асхана, дәріхана, басып шығару, банкомат', 'Остановки, столовые, аптеки, печать, банкоматы')} />
      <Row go="docs" icon="file" title={tt('Анықтамалар мен құжаттар', 'Справки и документы')} sub={tt('Оқу орнынан анықтама, транскрипт, 073/у', 'Справка с места учёбы, транскрипт, 073/у')} />
      <Row go="gpa" icon="calc" title={tt('GPA және шәкіртақы', 'GPA и стипендия')} sub={tt('Калькулятор, мақсатты GPA', 'Калькулятор, целевой GPA')} />
      <Row go="pay" icon="tenge" title={tt('Оқу ақысы', 'Оплата обучения')} sub={tt('Қайдан тексеру, төлем мерзімін еске салу', 'Где проверить, напоминание о сроке оплаты')} />
      <Row go="opps:events" icon="ticket" title={tt('Іс-шаралар', 'Мероприятия')} sub={tt('Форумдар, жәрмеңкелер, клубтар', 'Форумы, ярмарки, клубы')} />
      <Row go="admission" icon="cap" title={tt('Түсу', 'Поступление')} sub={tt('Бакалавриат, магистратура, докторантура', 'Бакалавриат, магистратура, докторантура')} />
      <ServicesCommunity />
    </div>
  );
}

export function Materials() {
  const { tt } = useApp();
  return (
    <div className="group">
      <Row go="cards" icon="cards" title={tt('Карточкалар мен тесттер', 'Карточки и тесты')} sub={tt('Дәріс мәтінінен жиын құру', 'Набор из текста лекции')} />
      <Row go="exam" icon="calendar" title={tt('Емтиханға дайындық', 'Подготовка к экзамену')} sub={tt('Күн бойынша жоспар', 'План по дням')} />
      <Row go="opps:courses" icon="book" title={tt('Курстар мен сертификаттар', 'Курсы и сертификаты')} sub={tt('Мамандығыңызға арналған тегін курстар', 'Бесплатные курсы по специальности')} />
      <Row go="interview" icon="mic" title={tt('Сұхбатқа дайындық', 'Подготовка к собеседованию')} />
    </div>
  );
}

export function Saved() {
  const { S, I, tt, go, content } = useApp();
  const items = searchItems(S, I, content).filter(it => it.fav);
  return items.length
    ? <div className="group">{items.map(it => <SearchRow key={it.k + it.id} it={it} />)}</div>
    : (
      <Empty icon="bookmark" action={<button className="btn secondary" type="button" onClick={() => go('search')}>{tt('Іздеуге өту', 'Перейти к поиску')}</button>}>
        {tt('Әзірге ештеңе сақталмаған. Іздеудегі жүрекшені басыңыз.', 'Пока ничего не сохранено. Нажмите на сердечко в поиске.')}
      </Empty>
    );
}
