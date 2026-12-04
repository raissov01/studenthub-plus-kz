'use client';
/* «Коворкинг» (FEATURE_COWORKING): the list of spaces with «my bookings» (/coworking), the space page with the 2D seat plan
   and the booking sheet (/coworking?id=<slug>, the id rides in the query so the one saved page opens every space),
   and the page a seat's QR sticker opens without an account (/coworking/seat?t=<token>). API and types:
   lib/coworking-api.ts; the time and slot rules: lib/coworking.ts (everything on the Asia/Almaty clock, by the server's `now`).
   SIVA is unofficial: nothing here promises a seat on the university's behalf. */
import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useSearchParams } from 'next/navigation';
import { useApp } from '@/components/app';
import { ConfirmSheet, Chip, Empty, Icon, SectionHead, Seg, ViewLink } from '@/components/ui';
import { ConsentSheet } from '@/components/views/account';
import { ErrorLine, ErrorState, errCode, errText, Feature, hasAccount, Loading, NotFound, SignInCard, useLoad, useNeedAccount, useQueryParam } from '@/components/views/common';
import { useAccount } from '@/lib/account';
import { useOnline } from '@/lib/pwa';
import type { Lang } from '@/lib/types';
import {
  cancelBooking, checkIn, createBooking, minePath, seatPath, spacePath, spacesPath,
  type Booking, type BookingStatus, type MyBookingsReply, type SpaceList, type SeatAvail, type SeatLanding, type SpaceDay, type SpaceDetail,
} from '@/lib/coworking-api';
import {
  almatyDate, almatyParts, bookingDays, effectiveDate, bookingSpaceName, daySchedule, hm, hoursLabel, minutesLeft, planMinWidth, rangeLabel, selectableHours, seatStates,
  slotIso, slotStartMs, spaceName, splitMine, type SeatState,
} from '@/lib/coworking';

const POLL_MS = 15_000;
const HOUR = 3600_000;
type Tt = (kk: string, ru: string) => string;

export function CoworkingScreen({ prm }: { prm: string }) {
  return <Feature name="coworking"><CoworkingRoute prm={prm} /></Feature>;
}

function CoworkingRoute({ prm }: { prm: string }) {
  const slug = useQueryParam('id');
  if (prm === 'seat') return <SeatPage />;
  if (prm) return <NotFound />;
  return slug ? <SpacePage slug={slug} /> : <SpacesPage />;
}

/** refetch while the tab is visible: every `ms`, at once when it comes back to the front, never while hidden */
function useVisiblePoll(fn: () => void, ms = POLL_MS) {
  const ref = useRef(fn);
  useEffect(() => { ref.current = fn; });
  useEffect(() => {
    let timer: ReturnType<typeof setInterval> | undefined;
    const start = () => { if (timer === undefined && document.visibilityState === 'visible') timer = setInterval(() => ref.current(), ms); };
    const stop = () => { if (timer !== undefined) { clearInterval(timer); timer = undefined; } };
    const onVis = () => { if (document.visibilityState === 'visible') { ref.current(); start(); } else stop(); };
    start();
    document.addEventListener('visibilitychange', onVis);
    return () => { stop(); document.removeEventListener('visibilitychange', onVis); };
  }, [ms]);
}

const noSub = () => () => {};
/** ?t=<token> of the QR page: undefined on the static render (not known yet), null when the address has none */
function useQueryToken(): string | null | undefined {
  const fromRouter = useSearchParams().get('t');
  const fromBar = useSyncExternalStore<string | null | undefined>(noSub, () => new URLSearchParams(window.location.search).get('t'), () => undefined);
  return fromRouter ?? fromBar;
}

const localeOf = (lang: Lang) => (lang === 'kk' ? 'kk-KZ' : lang === 'ru' ? 'ru-RU' : 'en-GB');
/** a calendar day 'YYYY-MM-DD' as text, read as a plain date (no device zone involved) */
const dayText = (date: string, lang: Lang, o: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat(localeOf(lang), { ...o, timeZone: 'UTC' }).format(new Date(date + 'T00:00:00Z'));

const stateText = (s: SeatState, tt: Tt) =>
  s === 'free' ? tt('Бос', 'Свободно') : s === 'booked' ? tt('Брондалған', 'Забронировано') : s === 'occupied' ? tt('Орын алынған', 'Занято') : tt('Сіздікі', 'Ваше');
const capacityText = (c: number, tt: Tt) => (c === 2 ? tt('2 адамдық үстел', 'Стол на двоих') : tt('1 орындық', 'Одно место'));
const statusText = (s: BookingStatus, tt: Tt) =>
  s === 'booked' ? tt('Брондалған', 'Забронировано') : s === 'checked_in' ? tt('Сіз орындасыз', 'Вы на месте') : s === 'cancelled' ? tt('Бас тартылған', 'Отменено') : tt('Келмеді', 'Не пришли');
const SCOPE_NOTE: [string, string] = ['SIVA — университеттің ресми қосымшасы емес. Брондау тек осы қосымшада көрінеді.', 'SIVA — не официальное приложение университета. Бронь видна только в этом приложении.'];

/** the machine codes of the booking, check-in and cancel endpoints, in words */
function codeText(code: string, tt: Tt): string {
  switch (code) {
    case 'seat_taken': return tt('Бұл орынды басқа студент жаңа ғана брондады. Кестені жаңарттық — басқа орын немесе уақыт таңдаңыз.', 'Это место только что забронировал другой студент. Мы обновили схему — выберите другое место или время.');
    case 'daily_limit': return tt('Бұл күнге брондау мүмкін емес: белсенді брондауыңыз бар немесе күніне брондау шегіне (3) жеттіңіз. «Менің брондауларым» бөлімін қараңыз.', 'На этот день бронь невозможна: у вас уже есть активная бронь или исчерпан лимит броней в день (3). Посмотрите «Мои брони».');
    case 'no_show_limit': return tt('Бұл күні брондауға келмегендіктен, сол күнге жаңа брондау жасау мүмкін емес. Басқа күнді таңдаңыз.', 'Вы не пришли на бронь в этот день, поэтому новую бронь на этот день сделать нельзя. Выберите другой день.');
    case 'invalid_time': return tt('Бұл уақытқа брондау мүмкін емес: уақыт өтіп кеткен немесе коворкинг жабық.', 'На это время бронь невозможна: оно прошло или коворкинг закрыт.');
    case 'invalid_party': return tt('Адам санын тексеріңіз: бұл орынға көп адам сыймайды.', 'Проверьте число людей: на это место столько не помещается.');
    case 'consent_required': return tt('Брондау үшін аккаунтқа келісім беріңіз.', 'Для брони нужно дать согласие в аккаунте.');
    case 'not_found': return tt('Брондау табылмады. Тізімді жаңартып көріңіз.', 'Бронь не найдена. Обновите список.');
    case 'seat_not_found': return tt('Орын табылмады. Бетті жаңартып көріңіз.', 'Место не найдено. Обновите страницу.');
    case 'not_cancellable': return tt('Бұл брондаудан енді бас тарту мүмкін емес.', 'Эту бронь уже нельзя отменить.');
    case 'no_booking': return tt('Бұл орынға сіздің брондауыңыз жоқ.', 'У вас нет брони на это место.');
    case 'too_early': return tt('Әлі ерте: растау брондау басталуынан 10 минут бұрын ашылады. Сол кезде қайта басыңыз.', 'Пока рано: подтверждение открывается за 10 минут до начала брони. Нажмите снова тогда.');
    case 'expired': return tt('Мерзімі өтті: брондау босатылды. Қажет болса, жаңасын жасаңыз.', 'Срок вышел: бронь освобождена. Создайте новую, если нужно.');
    default: return '';
  }
}

/* ---------- list of spaces and my bookings ---------- */
function SpacesPage() {
  const { tt, lang, go } = useApp();
  const q = useLoad<SpaceList>(spacesPath());
  useVisiblePoll(q.reload);
  if (q.err && !q.data) return <ErrorState kind={q.kind} err={q.err} retry={q.reload} />;
  if (!q.data) return <Loading />;
  const spaces = q.data.spaces;
  // the server's clock decides whether a space is open (it answers 0 free while closed)
  const hourNow = almatyParts(Date.parse(q.data.now)).h;
  return (
    <div className="cw">
      <MyBookings onChanged={q.reload} />
      <section className="section" aria-label={tt('Коворкингтер', 'Коворкинги')}>
        <SectionHead title={tt('Коворкингтер', 'Коворкинги')} />
        {spaces.length ? (
          <div className="list" id="cwSpaces">
            {spaces.map(s => (
              <button key={s.id} className="card cw-space" type="button" onClick={() => go('coworking:' + s.slug)}>
                <span className="row-title">{spaceName(s, lang)}</span>
                {s.location ? <span className="row-sub"><Icon n="pin" s={14} /> {s.location}</span> : null}
                <span className="row-sub"><Icon n="clock" s={14} /> {tt('Ашық', 'Открыто')}: <span className="num">{hoursLabel(s.open_hour, s.close_hour)}</span></span>
                <span className="small cw-free">{(hourNow < s.open_hour || hourNow >= s.close_hour) ? tt('Қазір жабық', 'Сейчас закрыто') : tt(`Қазір бос: ${s.seats_free_now} / ${s.seats_total}`, `Сейчас свободно: ${s.seats_free_now} из ${s.seats_total}`)}</span>
              </button>
            ))}
          </div>
        ) : <Empty icon="users">{tt('Коворкингтер әлі қосылмаған.', 'Коворкинги пока не добавлены.')}</Empty>}
      </section>
      <p className="tiny muted">{tt(...SCOPE_NOTE)}</p>
    </div>
  );
}

function MyBookings({ onChanged }: { onChanged: () => void }) {
  const { tt, lang, toast, openSheet } = useApp();
  const acc = useAccount();
  const signed = hasAccount(acc);
  const q = useLoad<MyBookingsReply>(signed ? minePath() : null);
  useVisiblePoll(q.reload);
  if (!signed) return null;
  if (q.err && !q.data) return <ErrorState kind={q.kind} err={q.err} retry={q.reload} />;
  if (!q.data) return null;
  // running or to come = its end is ahead of the server's clock
  const { active, past } = splitMine(q.data.bookings, Date.parse(q.data.now));
  if (!active.length && !past.length) return null;
  const cancel = async (b: Booking) => {
    try {
      await cancelBooking(b.id, lang);
      toast(tt('Брондаудан бас тартылды', 'Бронь отменена'));
    } catch (e) { toast(codeText(errCode(e), tt) || errText(e)); }
    q.reload(); onChanged();
  };
  return (
    <section className="section" id="cwMine" aria-label={tt('Менің брондауларым', 'Мои брони')}>
      <SectionHead title={tt('Менің брондауларым', 'Мои брони')} />
      {active.length ? (
        <div className="list">
          {active.map(b => (
            <div className="card cw-booking" key={b.id} data-status={b.status}>
              <div className="cw-booking-top">
                <b className="row-title">{tt(`${b.seat_label} орны`, `Место ${b.seat_label}`)}</b>
                <span className={`badge ${b.status === 'checked_in' ? 'b-ok' : 'b-line'}`}>{statusText(b.status, tt)}</span>
              </div>
              <span className="small">{bookingSpaceName(b, lang)}</span>
              <span className="small num">{dayText(almatyDate(Date.parse(b.starts_at)), lang, { day: 'numeric', month: 'long' })}, {rangeLabel(b.starts_at, b.ends_at)}
                {b.party_size === 2 ? ` · ${tt('2 адам', '2 человека')}` : ''}</span>
              {b.status === 'booked' && b.checkin_deadline ? (
                <span className="small cw-deadline">{tt(`Келгеніңізді растау мерзімі: ${hm(b.checkin_deadline)}. Одан кейін брондау босатылады`, `Подтвердите приход до ${hm(b.checkin_deadline)}, иначе бронь освободится`)}</span>
              ) : null}
              <button className="btn ghost" type="button" onClick={() => openSheet(
                <ConfirmSheet msg={tt('Брондаудан бас тартасыз ба?', 'Отменить бронь?')} yesLabel={tt('Иә, бас тарту', 'Да, отменить')} yes={() => { void cancel(b); }} />,
              )}>{tt('Брондаудан бас тарту', 'Отменить бронь')}</button>
            </div>
          ))}
        </div>
      ) : <p className="small muted">{tt('Белсенді брондау жоқ.', 'Активных броней нет.')}</p>}
      {past.length ? (
        <>
          <h3 className="cw-sub">{tt('Бұрынғы брондаулар', 'Прошлые брони')}</h3>
          <div className="group">
            {past.map(b => (
              <div className="row" key={b.id}>
                <span className="row-main">
                  <span className="row-title">{bookingSpaceName(b, lang)}, {b.seat_label}</span>
                  <span className="row-sub num">{dayText(almatyDate(Date.parse(b.starts_at)), lang, { day: 'numeric', month: 'long' })}, {rangeLabel(b.starts_at, b.ends_at)} · {statusText(b.status, tt)}</span>
                </span>
              </div>
            ))}
          </div>
        </>
      ) : null}
    </section>
  );
}

/* ---------- space page ---------- */
function SpacePage({ slug }: { slug: string }) {
  const { tt, lang, openSheet, toast, go } = useApp();
  // no pick yet = the first request carries no date and the server answers with its own today
  const [picked, setPicked] = useState<string | null>(null);
  const [seenNow, setSeenNow] = useState<string | null>(null);
  const [pref, setPref] = useState<number | null>(null);
  const [hours, setHours] = useState<1 | 2>(1);
  // a page left open past midnight: the pick fell into the past, back to the server's today
  const asked = effectiveDate(picked, seenNow);
  const q = useLoad<SpaceDay>(spacePath(slug, asked));
  useVisiblePoll(q.reload);
  if (q.data && q.data.now !== seenNow) setSeenNow(q.data.now);
  if (q.code === 'not_found' || q.code === 'http_404') return <NotFound />;
  if (q.err && !q.data) return <ErrorState kind={q.kind} err={q.err} retry={q.reload} />;
  const d = q.data;
  const now = d?.now ?? seenNow;
  const days = now ? bookingDays(now) : [];
  const date = d?.date ?? asked ?? days[0] ?? '';
  const avail = d && now ? selectableHours(d.space, date, now, hours) : [];
  const hour = pref !== null && avail.includes(pref) ? pref : avail[0] ?? null;
  const from = hour === null ? 0 : slotStartMs(date, hour);
  const to = from + hours * HOUR;
  const states = d && hour !== null ? seatStates(d.seats, from, to) : {};
  const seatOf = (id: number) => d?.seats.find(s => s.id === id);

  const pick = (s: SeatAvail) => {
    if (!d) return;
    const st = states[s.id];
    if (st === 'free' && hour !== null) openSheet(<BookSheet seat={s} space={d.space} date={date} hour={hour} hours={hours} onChanged={q.reload}
      onBooked={b => toast(b.checkin_deadline ? tt(`Орын брондалды. Растау мерзімі: ${hm(b.checkin_deadline)}`, `Место забронировано. Подтвердите приход до ${hm(b.checkin_deadline)}`) : tt('Орын брондалды', 'Место забронировано'), { label: tt('Брондауларым', 'Мои брони'), run: () => go('coworking') })} />);
    else openSheet(<DaySheet seat={s} space={d.space} date={date} state={st} />);
  };

  return (
    <div className="cw">
      <div className="detail-head">
        <h1>{d ? spaceName(d.space, lang) : <Loading />}</h1>
        {d ? <p className="small muted">{[d.space.location, `${tt('Ашық', 'Открыто')}: ${hoursLabel(d.space.open_hour, d.space.close_hour)}`].filter(Boolean).join(' · ')}</p> : null}
      </div>

      <section className="section" aria-label={tt('Күн мен уақыт', 'День и время')}>
        <div className="chips cw-days" role="group" aria-label={tt('Күнді таңдау', 'Выбор дня')}>
          {days.map(x => (
            <button key={x} type="button" className="chip cw-day" aria-pressed={x === date} onClick={() => setPicked(x)}
              aria-label={dayText(x, lang, { weekday: 'long', day: 'numeric', month: 'long' })}>
              <span className="tiny">{dayText(x, lang, { weekday: 'short' })}</span><b className="num">{dayText(x, lang, { day: 'numeric' })}</b>
            </button>
          ))}
        </div>
        <Seg filter label={tt('Ұзақтығы', 'Длительность')} cur={String(hours)} onPick={k => setHours(k === '2' ? 2 : 1)}
          items={[['1', tt('1 сағат', '1 час')], ['2', tt('2 сағат', '2 часа')]]} />
        {d && !avail.length ? <p className="small muted" role="status">{tt('Бұл күнге таңдауға болатын уақыт жоқ: коворкинг жабық немесе уақыт өтіп кетті.', 'На этот день нет доступного времени: коворкинг закрыт или время прошло.')}</p> : null}
        {avail.length ? (
          <div className="chips wrap cw-hours" role="group" aria-label={tt('Басталу уақыты', 'Время начала')}>
            {avail.map(h => <Chip key={h} pressed={h === hour} onClick={() => setPref(h)}><span className="num">{`${String(h).padStart(2, '0')}:00`}</span></Chip>)}
          </div>
        ) : null}
        {hour !== null ? (
          <p className="small" id="cwChosen" role="status">{tt('Таңдалған уақыт', 'Выбранное время')}: <b className="num">{dayText(date, lang, { day: 'numeric', month: 'long' })}, {hm(from)}–{hm(to)}</b></p>
        ) : null}
      </section>

      {!d ? <Loading /> : (
        <>
          {q.err ? <p className="tiny muted" role="status">{tt('Жаңарту мүмкін болмады — соңғы белгілі жағдай көрсетілген.', 'Не удалось обновить: показано последнее известное состояние.')}</p> : null}
          <Legend />
          <SeatPlan space={d.space} seats={d.seats} states={states} onPick={pick} />
          <section className="section" aria-label={tt('Орындар тізімі', 'Список мест')}>
            <SectionHead title={tt('Орындар тізімі', 'Список мест')} />
            {d.seats.length ? (
              <div className="group cw-list" id="cwSeatList" role="group" aria-label={tt('Орындар тізімі', 'Список мест')}>
                {d.seats.map(s => {
                  const st = states[s.id];
                  return (
                    <button key={s.id} className="row cw-row" type="button" data-state={st ?? 'none'} onClick={() => { const x = seatOf(s.id); if (x) pick(x); }}>
                      <span className="row-main">
                        <span className="row-title">{s.label}</span>
                        <span className="row-sub">{capacityText(s.capacity, tt)}{s.has_socket ? ` · ${tt('розетка бар', 'есть розетка')}` : ''}</span>
                      </span>
                      {st ? <span className="row-end"><span className={`badge cw-badge cw-${st}`}><StateMark state={st} /> {stateText(st, tt)}</span></span> : null}
                    </button>
                  );
                })}
              </div>
            ) : <Empty icon="users">{tt('Бұл коворкингте орын әлі жоқ.', 'В этом коворкинге пока нет мест.')}</Empty>}
          </section>
          <p className="tiny muted">{tt(...SCOPE_NOTE)}</p>
        </>
      )}
    </div>
  );
}

/** the pattern or mark that tells a state apart without colour: outline / hatch / solid / check */
function StateMark({ state }: { state: SeatState }) {
  return (
    <svg className="cw-mark" viewBox="0 0 16 16" width="14" height="14" aria-hidden="true" focusable="false" data-state={state}>
      <rect x="1.5" y="1.5" width="13" height="13" rx="2" className={`cw-r cw-${state}`} />
      {state === 'booked' ? <path d="M1.5 6.5L6.5 1.5M1.5 11.5L11.5 1.5M4.5 14.5L14.5 4.5M9.5 14.5L14.5 9.5" className="cw-hatch-line" strokeWidth="1.5" /> : null}
      {state === 'mine' ? <polyline points="4.5,8.5 7,11 11.5,5" className="cw-tick" fill="none" /> : null}
    </svg>
  );
}

function Legend() {
  const { tt } = useApp();
  const items: SeatState[] = ['free', 'booked', 'occupied', 'mine'];
  return (
    <ul className="cw-legend tiny" aria-label={tt('Шартты белгілер', 'Обозначения')}>
      {items.map(s => <li key={s}><StateMark state={s} /> {stateText(s, tt)}</li>)}
    </ul>
  );
}

/** the plan: an SVG drawn from layout_w × layout_h and each seat's x, y, w, h, real buttons laid over it. It never gets narrower
    than the width at which the smallest seat is 44 px, and scrolls sideways on a phone; the list below holds the same seats */
function SeatPlan({ space, seats, states, onPick }: { space: SpaceDetail; seats: SeatAvail[]; states: Record<number, SeatState>; onPick: (s: SeatAvail) => void }) {
  const { tt } = useApp();
  const W = space.layout_w, H = space.layout_h;
  if (!(W > 0 && H > 0) || !seats.length) return null;
  const md = Math.min(...seats.map(s => Math.min(s.w, s.h)).filter(v => v > 0), Infinity);
  const u = Number.isFinite(md) ? md / 6 : W / 40;
  const pct = (v: number, of: number) => `${(v / of) * 100}%`;
  return (
    <div className="cw-plan-scroll" id="cwPlan" role="group" aria-label={tt('Орындар жоспары', 'План мест')}>
      <div className="cw-plan" style={{ minWidth: planMinWidth(W, seats), aspectRatio: `${W} / ${H}` }}>
        <svg className="cw-svg" viewBox={`0 0 ${W} ${H}`} aria-hidden="true" focusable="false">
          <defs>
            <pattern id="cw-hatch" patternUnits="userSpaceOnUse" width={u} height={u} patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2={u} className="cw-hatch-line" strokeWidth={u * 0.3} />
            </pattern>
          </defs>
          <rect x="0" y="0" width={W} height={H} className="cw-room" />
          {seats.map(s => {
            const st = states[s.id] ?? 'none';
            const fs = Math.min(s.h * 0.42, (s.w * 0.86) / (Math.max(s.label.length, 2) * 0.62));
            return (
              <g key={s.id} data-state={st}>
                <rect x={s.x} y={s.y} width={s.w} height={s.h} rx={u} className={`cw-r cw-${st}`} fill={st === 'booked' ? 'url(#cw-hatch)' : undefined} />
                <text x={s.x + s.w / 2} y={s.y + s.h * (s.capacity === 2 ? 0.42 : 0.5)} fontSize={fs} textAnchor="middle" dominantBaseline="central" className={`cw-t cw-t-${st}`}>{s.label}</text>
                {s.capacity === 2 ? <>
                  <circle cx={s.x + s.w * 0.36} cy={s.y + s.h * 0.8} r={Math.min(s.w, s.h) * 0.07} className={`cw-dot cw-t-${st}`} />
                  <circle cx={s.x + s.w * 0.64} cy={s.y + s.h * 0.8} r={Math.min(s.w, s.h) * 0.07} className={`cw-dot cw-t-${st}`} />
                </> : null}
                {st === 'mine' ? <polyline points={`${s.x + s.w * 0.72},${s.y + s.h * 0.2} ${s.x + s.w * 0.8},${s.y + s.h * 0.3} ${s.x + s.w * 0.92},${s.y + s.h * 0.14}`} className="cw-tick" fill="none" /> : null}
              </g>
            );
          })}
        </svg>
        {seats.map(s => {
          const st = states[s.id];
          const name = [s.label, capacityText(s.capacity, tt), s.has_socket ? tt('розетка бар', 'есть розетка') : '', st ? stateText(st, tt) : ''].filter(Boolean).join(', ');
          return (
            <button key={s.id} type="button" className="cw-seat" data-seat={s.id} data-state={st ?? 'none'} aria-label={name}
              style={{ left: pct(s.x, W), top: pct(s.y, H), width: pct(s.w, W), height: pct(s.h, H) }} onClick={() => onPick(s)} />
          );
        })}
      </div>
    </div>
  );
}

/* ---------- sheets ---------- */
function BookSheet({ seat, space, date, hour, hours, onChanged, onBooked }: {
  seat: SeatAvail; space: SpaceDetail; date: string; hour: number; hours: 1 | 2; onChanged: () => void; onBooked: (b: Booking) => void;
}) {
  const { tt, lang, closeSheet, openSheet } = useApp();
  const need = useNeedAccount();
  const online = useOnline();
  const [party, setParty] = useState<1 | 2>(1);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [taken, setTaken] = useState(false);
  const from = slotStartMs(date, hour), to = from + hours * HOUR;
  const confirm = async () => {
    if (!need()) return;
    setBusy(true); setErr('');
    try {
      const r = await createBooking({ seat_id: seat.id, starts_at: slotIso(date, hour), hours, party_size: seat.capacity === 2 ? party : 1 }, lang);
      closeSheet(); onBooked(r.booking); onChanged();
    } catch (e) {
      const code = errCode(e);
      if (code === 'consent_required') { openSheet(<ConsentSheet />); return; }
      setErr(codeText(code, tt) || errText(e));
      // the plan is stale after a clash: refresh it at once, and do not offer the same seat again
      if (code === 'seat_taken' || code === 'invalid_time' || code === 'seat_not_found') { setTaken(true); onChanged(); }
    } finally { setBusy(false); }
  };
  return (
    <div className="form cw-sheet-body">
      <h2>{tt(`${seat.label} орнын брондау`, `Бронь места ${seat.label}`)}</h2>
      <p className="small muted">{spaceName(space, lang)}</p>
      <dl className="cw-facts">
        <div><dt>{tt('Орын', 'Место')}</dt><dd>{seat.label} · {capacityText(seat.capacity, tt)}</dd></div>
        <div><dt>{tt('Розетка', 'Розетка')}</dt><dd>{seat.has_socket ? tt('Бар', 'Есть') : tt('Жоқ', 'Нет')}</dd></div>
        <div><dt>{tt('Уақыты', 'Время')}</dt><dd className="num">{dayText(date, lang, { day: 'numeric', month: 'long' })}, {hm(from)}–{hm(to)}</dd></div>
      </dl>
      {seat.capacity === 2 ? (
        <fieldset className="cafe-opt">
          <legend className="small">{tt('Қанша адам отырады', 'Сколько вас будет')}</legend>
          <div className="cafe-choices">
            <Chip pressed={party === 1} onClick={() => setParty(1)}>{tt('1 адам', '1 человек')}</Chip>
            <Chip pressed={party === 2} onClick={() => setParty(2)}>{tt('2 адам', '2 человека')}</Chip>
          </div>
          <span className="tiny muted">{tt('Бір студент бүкіл үстелді брондайды.', 'Один студент бронирует весь стол.')}</span>
        </fieldset>
      ) : null}
      <p className="small">{tt(`Келгеніңізді растау үшін орындағы QR-ды сканерлеңіз: брондау басталғаннан кейін 15 минут ішінде (жүріп жатқан сағатты алсаңыз — брондағаннан кейін 15 минут ішінде). Әйтпесе брондау босатылады.`, `Чтобы подтвердить приход, отсканируйте QR на месте: в течение 15 минут после начала брони (если берёте уже идущий час — в течение 15 минут после бронирования). Иначе бронь освободится.`)}</p>
      <ErrorLine err={err} />
      {online ? null : <p className="tiny muted">{tt('Брондау үшін интернет керек.', 'Для брони нужен интернет.')}</p>}
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{taken ? tt('Жабу', 'Закрыть') : tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="button" id="cwConfirm" disabled={busy || taken || !online} onClick={confirm}>{tt('Брондау', 'Забронировать')}</button>
      </div>
    </div>
  );
}

/** a busy seat: its day («busy 14:00–16:00, free from 16:00»), never who booked it */
function DaySheet({ seat, space, date, state }: { seat: SeatAvail; space: SpaceDetail; date: string; state: SeatState | undefined }) {
  const { tt, lang, closeSheet } = useApp();
  const sch = daySchedule(seat.busy, date, space.close_hour);
  return (
    <div className="form cw-sheet-body">
      <h2>{tt(`${seat.label} орнының кестесі`, `Расписание места ${seat.label}`)}</h2>
      <p className="small muted">{spaceName(space, lang)} · {dayText(date, lang, { day: 'numeric', month: 'long' })}</p>
      <p className="small">{capacityText(seat.capacity, tt)}{seat.has_socket ? ` · ${tt('розетка бар', 'есть розетка')}` : ''}{state ? ` · ${stateText(state, tt)}` : ''}</p>
      {sch.ranges.length ? (
        <ul className="cw-sched" id="cwSched">
          {sch.ranges.map(r => (
            <li key={r.from}>
              {tt(`Бос емес: ${r.from}–${r.to}`, `Занято: ${r.from}–${r.to}`)}{r.mine ? ` · ${tt('сіздікі', 'ваша бронь')}` : ''}
            </li>
          ))}
          {sch.freeFrom ? <li>{tt(`${sch.freeFrom}-ден бастап бос`, `Свободно с ${sch.freeFrom}`)}</li> : null}
        </ul>
      ) : <p className="small">{tt('Бұл күні бос.', 'В этот день свободно.')}</p>}
      <p className="tiny muted">{tt('Кімнің брондағаны көрсетілмейді.', 'Кто забронировал, не показывается.')}</p>
      <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Жабу', 'Закрыть')}</button>
    </div>
  );
}

/* ---------- the QR landing page ---------- */
function SeatPage() {
  const token = useQueryToken();
  if (token === undefined) return <Loading />;
  if (!token) return <NotFound />;
  return <SeatLandingView token={token} />;
}

function SeatLandingView({ token }: { token: string }) {
  const { tt, lang, toast, go } = useApp();
  const acc = useAccount();
  const signed = hasAccount(acc);
  const online = useOnline();
  const q = useLoad<SeatLanding>(seatPath(token));
  useVisiblePoll(q.reload);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [done, setDone] = useState<Booking | null>(null);
  if (q.code === 'seat_not_found' || q.code === 'not_found' || q.code === 'http_404') {
    return <Empty icon="qr" action={<button className="btn secondary" type="button" onClick={() => go('coworking')}>{tt('Коворкингтер', 'Коворкинги')}</button>}>
      <span id="cwBadQr">{tt('Бұл QR енді жарамсыз: стикер ауыстырылған немесе орын жабылған. Коворкингтер тізімінен орынды табыңыз.', 'Этот QR больше не действует: наклейку заменили или место закрыто. Найдите место в списке коворкингов.')}</span>
    </Empty>;
  }
  if (q.err && !q.data) return <ErrorState kind={q.kind} err={q.err} retry={q.reload} />;
  if (!q.data) return <Loading />;
  const d = q.data;
  const nowMs = Date.parse(d.now);
  const today = almatyDate(nowMs);
  const sch = daySchedule(d.busy, today, d.space.close_hour);
  // the interval the state is about: the one running now, else the next one
  const cur = d.busy.filter(b => Date.parse(b.ends_at) > nowMs).sort((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at))[0];
  const until = d.busy_until ? hm(d.busy_until) : '';
  const freeUntil = d.free_until ? hm(d.free_until) : '';
  const from = cur ? hm(cur.starts_at) : '';
  const big = d.state === 'free' ? (freeUntil ? tt(`Бос · ${freeUntil}-ге дейін`, `Свободно до ${freeUntil}`) : tt('Бос', 'Свободно'))
    : d.state === 'booked' ? (from ? tt(`Брондалған · ${from}-ден бастап`, `Забронировано с ${from}`) : tt('Брондалған', 'Забронировано'))
      : d.state === 'occupied' ? (until ? tt(`Орын алынған · ${until}-ге дейін`, `Занято до ${until}`) : tt('Орын алынған', 'Занято'))
        : tt('Жабық', 'Закрыто');
  const icon = d.state === 'free' ? 'check' : d.state === 'booked' ? 'clock' : d.state === 'occupied' ? 'user' : 'x';
  const doCheckIn = async () => {
    setBusy(true); setErr('');
    try {
      const r = await checkIn(token, lang);
      setDone(r.booking);
      toast(tt('Келгеніңіз расталды', 'Приход подтверждён'));
    } catch (e) {
      setErr(codeText(errCode(e), tt) || errText(e));
    } finally { setBusy(false); q.reload(); }
  };
  const mine = d.my_booking;
  return (
    <div className="cw cw-landing">
      <p className="small muted">{[spaceName(d.space, lang), d.space.location].filter(Boolean).join(' · ')}</p>
      <h2 className="cw-seat-title" id="cwSeatTitle">{tt(`${d.seat.label} орны`, `Место ${d.seat.label}`)}</h2>
      <p className="small">{capacityText(d.seat.capacity, tt)}{d.seat.has_socket ? ` · ${tt('розетка бар', 'есть розетка')}` : ''}</p>
      <div className="card cw-state" id="cwState" data-state={d.state} role="status">
        <Icon n={icon} s={32} />
        <span className="cw-state-text">{big}</span>
        <span className="small muted">{tt('Ашық', 'Открыто')}: <span className="num">{hoursLabel(d.space.open_hour, d.space.close_hour)}</span></span>
      </div>

      {done ? (
        <div className="card cw-done" role="status"><b>{tt('Келгеніңіз расталды', 'Приход подтверждён')}</b>
          <span className="small num">{tt(`${rangeLabel(done.starts_at, done.ends_at)} аралығында орын сізде`, `Место за вами: ${rangeLabel(done.starts_at, done.ends_at)}`)}</span></div>
      ) : null}

      {mine && !done ? (
        <div className="card cw-mine" id="cwMineHere">
          <b>{tt('Сіздің брондауыңыз', 'Ваша бронь')}</b>
          <span className="small num">{rangeLabel(mine.starts_at, mine.ends_at)} · {statusText(mine.status, tt)}</span>
          {mine.status === 'booked' && mine.checkin_deadline ? (
            <span className="small">{tt(`Келгеніңізді растау мерзімі: ${hm(mine.checkin_deadline)} (${minutesLeft(mine.checkin_deadline, nowMs)} мин қалды)`, `Подтвердите приход до ${hm(mine.checkin_deadline)} (осталось ${minutesLeft(mine.checkin_deadline, nowMs)} мин)`)}</span>
          ) : null}
        </div>
      ) : null}

      {d.can_check_in && !done ? (
        <button className="btn block cw-here" type="button" id="cwHere" disabled={busy || !online} onClick={doCheckIn}>
          <Icon n="check" s={20} /> {tt('Мен осындамын', 'Я здесь')}
        </button>
      ) : null}
      <ErrorLine err={err} />

      {signed && d.state === 'free' ? (
        <ViewLink to={'coworking:' + d.space.slug} className="btn secondary block" ><Icon n="calendar" s={18} /> {tt('Осы орынды брондау', 'Забронировать это место')}</ViewLink>
      ) : null}
      {!signed ? <SignInCard text={tt('Орын брондау немесе келгеніңізді растау үшін аккаунтқа кіріңіз. Орынның күйін көру үшін кіру қажет емес.', 'Чтобы забронировать место или подтвердить приход, войдите в аккаунт. Чтобы увидеть состояние места, вход не нужен.')} /> : null}

      <section className="section" aria-label={tt('Бүгінгі кесте', 'Расписание на сегодня')}>
        <SectionHead title={tt('Бүгінгі кесте', 'Расписание на сегодня')} />
        {sch.ranges.length ? (
          <ul className="cw-sched" id="cwToday">
            {sch.ranges.map(r => <li key={r.from}>{tt(`Бос емес: ${r.from}–${r.to}`, `Занято: ${r.from}–${r.to}`)}{r.mine ? ` · ${tt('сіздікі', 'ваша бронь')}` : ''}</li>)}
            {sch.freeFrom ? <li>{tt(`${sch.freeFrom}-ден бастап бос`, `Свободно с ${sch.freeFrom}`)}</li> : null}
          </ul>
        ) : <p className="small">{d.state === 'closed' ? tt('Бүгін коворкинг жабық.', 'Сегодня коворкинг закрыт.') : tt('Бүгін күні бойы бос.', 'Сегодня свободно весь день.')}</p>}
        <p className="tiny muted">{tt('Кімнің брондағаны көрсетілмейді.', 'Кто забронировал, не показывается.')}</p>
      </section>
      <p className="tiny muted">{tt(...SCOPE_NOTE)}</p>
    </div>
  );
}
