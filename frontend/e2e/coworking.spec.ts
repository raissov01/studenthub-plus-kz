import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label, openFromHub } from './fixtures';
import { signedIn } from './admin-helpers';
import { config } from './content';
import { almatyParts, bookingDays, slotIso } from '../src/lib/coworking';
import type { Lang } from '../src/lib/types';

/* Coworking seat booking (FEATURE_COWORKING) against a small in-memory mock of /api/coworking. The Go side of the same
   rules (slots, one booking a day, check-in window) is the backend's own tests; this checks the screens. */

const pad = (n: number) => String(n).padStart(2, '0');
const iso = (ms: number) => { const p = almatyParts(ms); return `${p.y}-${pad(p.mo)}-${pad(p.d)}T${pad(p.h)}:${pad(p.mi)}:00+05:00`; };
const NAMES = { space_name_kk: 'Үлгі коворкинг', space_name_ru: 'Образец коворкинг', space_name_en: 'Sample coworking' };
const SEATS = [
  { id: 1, label: 'A1', capacity: 1, x: 1, y: 1, w: 3, h: 3, has_socket: true },
  { id: 2, label: 'A2', capacity: 2, x: 6, y: 1, w: 6, h: 3, has_socket: false },
  { id: 3, label: 'A3', capacity: 1, x: 14, y: 1, w: 3, h: 3, has_socket: true },
];
const SPACE = {
  id: 7, slug: 'sample', name_kk: 'Үлгі коворкинг', name_ru: 'Образец коворкинг', name_en: 'Sample coworking', location: '1-корпус, 2-қабат',
  open_hour: 0, close_hour: 24, seats_total: 3, seats_free_now: 3,
};

interface MockBooking {
  id: number; seat_id: number; seat_label: string; space_slug: string; space_name_kk: string; space_name_ru: string; space_name_en: string;
  starts_at: string; ends_at: string; party_size: number; status: 'booked' | 'checked_in' | 'cancelled' | 'no_show'; checkin_deadline: string | null; checked_in_at: string | null;
}

function mock(lang: Lang) {
  const STUDENT = { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'IT' };
  const s = {
    user: STUDENT as typeof STUDENT | null,
    bookings: [] as MockBooking[],
    nextId: 1,
    /** the next POST /bookings answers this error */
    fail: '' as '' | 'seat_taken' | 'daily_limit' | 'no_show_limit',
    /** the date query of every space request (null = none sent) */
    spaceDates: [] as (string | null)[],
    /** someone else took A1 for the day the student looks at */
    otherOnA1: '',
    /** the next check-in answers too_early once */
    tooEarly: true,
    checkedIn: false,
    calls: [] as string[],
  };
  const tomorrow = () => bookingDays(new Date().toISOString())[1];
  const busyFor = (seatId: number, date: string) => {
    const out: { starts_at: string; ends_at: string; state: 'booked' | 'checked_in'; mine: boolean }[] = [];
    if (seatId === 3 && date === tomorrow()) out.push({ starts_at: slotIso(date, 10), ends_at: slotIso(date, 12), state: 'booked', mine: false });
    if (seatId === 1 && s.otherOnA1 === date) out.push({ starts_at: slotIso(date, 11), ends_at: slotIso(date, 13), state: 'booked', mine: false });
    for (const b of s.bookings) {
      if (b.seat_id === seatId && b.status === 'booked' && b.starts_at.startsWith(date)) out.push({ starts_at: b.starts_at, ends_at: b.ends_at, state: 'booked', mine: true });
    }
    return out;
  };
  const err = (route: Route, status: number, code: string) => route.fulfill({ status, json: { error: { code, message: code } } });
  const handle = async (route: Route) => {
    const req = route.request();
    const url = new URL(req.url());
    const p = url.pathname, m = req.method();
    const body = req.postData() ? req.postDataJSON() : null;
    s.calls.push(`${m} ${p}`);
    if (p === '/api/config') return route.fulfill({ json: { ...config, features: { ...config.features, coworking: true } } });
    if (p === '/api/me') return route.fulfill({ json: { user: s.user, needsConsent: false, inboxUnread: 0 } });
    if (m === 'GET' && p === '/api/coworking/spaces') return route.fulfill({ json: { spaces: [SPACE], now: iso(Date.now()) } });
    if (m === 'GET' && p === '/api/coworking/spaces/sample') {
      s.spaceDates.push(url.searchParams.get('date'));
      // no date = the server's own today
      const date = url.searchParams.get('date') ?? bookingDays(new Date().toISOString())[0];
      return route.fulfill({ json: {
        space: { ...SPACE, layout_w: 20, layout_h: 12 }, date, now: iso(Date.now()),
        seats: SEATS.map(x => ({ ...x, busy: busyFor(x.id, date) })),
      } });
    }
    if (m === 'GET' && p === '/api/coworking/bookings/mine') return route.fulfill({ json: { bookings: [...s.bookings].reverse(), now: iso(Date.now()) } });
    if (m === 'POST' && p === '/api/coworking/bookings') {
      if (s.fail === 'seat_taken') { s.fail = ''; s.otherOnA1 = (body.starts_at as string).slice(0, 10); return err(route, 409, 'seat_taken'); }
      if (s.fail === 'daily_limit') { s.fail = ''; return err(route, 409, 'daily_limit'); }
      if (s.fail === 'no_show_limit') { s.fail = ''; return err(route, 409, 'no_show_limit'); }
      const seat = SEATS.find(x => x.id === body.seat_id)!;
      const start = Date.parse(body.starts_at as string);
      const b: MockBooking = {
        id: s.nextId++, seat_id: seat.id, seat_label: seat.label, space_slug: 'sample', ...NAMES, starts_at: body.starts_at, ends_at: iso(start + body.hours * 3600_000),
        party_size: body.party_size, status: 'booked', checkin_deadline: iso(start + 15 * 60_000), checked_in_at: null,
      };
      s.bookings.push(b);
      return route.fulfill({ status: 201, json: { booking: b } });
    }
    const del = /^\/api\/coworking\/bookings\/(\d+)$/.exec(p);
    if (m === 'DELETE' && del) {
      const b = s.bookings.find(x => x.id === Number(del[1]))!;
      b.status = 'cancelled';
      return route.fulfill({ json: { booking: b } });
    }
    // the QR landing page of seat A1
    if (m === 'GET' && p === '/api/coworking/seat/tok-a1') {
      const today = bookingDays(new Date().toISOString())[0];
      const mine = !!s.user;
      const my = mine ? { id: 55, seat_id: 1, seat_label: 'A1', space_slug: 'sample', ...NAMES, starts_at: slotIso(today, 14), ends_at: slotIso(today, 16), party_size: 1,
        status: s.checkedIn ? 'checked_in' : 'booked', checkin_deadline: slotIso(today, 14).replace('T14:00', 'T14:15'), checked_in_at: null } : null;
      return route.fulfill({ json: {
        seat: { id: 1, label: 'A1', capacity: 1, has_socket: true },
        space: { slug: 'sample', name_kk: SPACE.name_kk, name_ru: SPACE.name_ru, name_en: SPACE.name_en, location: SPACE.location, open_hour: 9, close_hour: 21 },
        now: iso(Date.now()), state: s.checkedIn ? 'occupied' : 'free', free_until: s.checkedIn ? null : slotIso(today, 16), busy_until: s.checkedIn ? slotIso(today, 16) : null,
        busy: [{ starts_at: slotIso(today, 16), ends_at: slotIso(today, 18), state: 'booked', mine: false }],
        my_booking: my, can_check_in: mine && !s.checkedIn,
      } });
    }
    if (m === 'POST' && p === '/api/coworking/seat/tok-a1/check-in') {
      if (s.tooEarly) { s.tooEarly = false; return err(route, 409, 'too_early'); }
      s.checkedIn = true;
      return route.fulfill({ json: { booking: { id: 55, seat_id: 1, seat_label: 'A1', space_slug: 'sample', ...NAMES, starts_at: iso(Date.now()), ends_at: iso(Date.now() + 3600_000), party_size: 1, status: 'checked_in', checkin_deadline: null, checked_in_at: iso(Date.now()) } } });
    }
    return route.fallback();
  };
  return { s, handle, STUDENT, tomorrow };
}

async function setup(page: Page, lang: Lang) {
  const m = mock(lang);
  await page.route('**/api/**', m.handle);
  return m;
}

const plan = (page: Page, lang: Lang) => page.getByRole('group', { name: label(lang, 'Орындар жоспары', 'План мест') });
const seat = (page: Page, lang: Lang, name: string) => plan(page, lang).getByRole('button', { name: new RegExp(`^${name},`) });

test('coworking: list → space → book a seat → my bookings → cancel; busy seat schedule; daily limit', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang);
  await onboard(page, lang);

  // the entry sits in «Кампус» (behind the coworking switch)
  await page.goto('/');
  await openFromHub(page, 'campus-life', t('Коворкинг', 'Коворкинг'));
  await expect(page).toHaveURL(/\/coworking$/);
  const space = page.locator('#cwSpaces .cw-space');
  await expect(space).toHaveCount(1);
  await expect(space).toContainText(t('Үлгі коворкинг', 'Образец коворкинг'));
  await expect(space).toContainText(t('Қазір бос: 3 / 3', 'Сейчас свободно: 3 из 3'));
  await expect(space).toContainText('00:00–24:00');
  await fits(page);
  await space.click();
  await expect(page).toHaveURL(/\/coworking\?id=sample$/);

  // the first request carries no date: the server's today comes back in `date`
  await expect(page.locator('.cw-days .cw-day').first()).toBeVisible();
  expect(m.s.spaceDates[0]).toBeNull();
  // tomorrow, 11:00, two hours
  await page.locator('.cw-days .cw-day').nth(1).click();
  await page.locator('.cw-hours').getByRole('button', { name: '11:00', exact: true }).click();
  await page.getByRole('button', { name: t('2 сағат', '2 часа'), exact: true }).click();
  await expect(page.locator('#cwChosen')).toContainText('11:00–13:00');
  await expect(seat(page, lang, 'A1')).toHaveAccessibleName(new RegExp(t('Бос', 'Свободно')));
  await expect(seat(page, lang, 'A3')).toHaveAccessibleName(new RegExp(t('Брондалған', 'Забронировано')));
  await fits(page);
  // the touch target of a seat on the plan is at least 44px
  const box = await seat(page, lang, 'A1').boundingBox();
  expect(Math.min(box!.width, box!.height)).toBeGreaterThanOrEqual(43.5);

  // a busy seat shows its day, never a name
  await seat(page, lang, 'A3').click();
  const dlg = page.getByRole('dialog');
  await expect(dlg.locator('#cwSched')).toContainText('10:00–12:00');
  await expect(dlg.locator('#cwSched')).toContainText(t('12:00-ден бастап бос', 'Свободно с 12:00'));
  await expect(dlg).not.toContainText('Аружан');
  await dlg.getByRole('button', { name: t('Жабу', 'Закрыть'), exact: true }).click();
  await expect(dlg).not.toBeVisible();

  // book A1
  await seat(page, lang, 'A1').click();
  await expect(dlg).toContainText(t('A1 орнын брондау', 'Бронь места A1'));
  await expect(dlg).toContainText('11:00–13:00');
  m.s.calls.length = 0;
  await dlg.locator('#cwConfirm').click();
  await expect(dlg).not.toBeVisible();
  // the toast names the real check-in deadline from the response
  await expect(page.locator('.toast')).toContainText('11:15');
  expect(m.s.bookings).toHaveLength(1);
  expect(m.s.bookings[0]).toMatchObject({ seat_id: 1, starts_at: `${m.tomorrow()}T11:00:00+05:00`, party_size: 1 });
  await expect(seat(page, lang, 'A1')).toHaveAccessibleName(new RegExp(t('Сіздікі', 'Ваше')));
  // the same seat in the list fallback
  await expect(page.locator('#cwSeatList .cw-row[data-state="mine"]')).toHaveCount(1);

  // the day already has a booking of mine: the table is refused with its own message
  await seat(page, lang, 'A2').click();
  await dlg.getByRole('button', { name: t('2 адам', '2 человека'), exact: true }).click();
  m.s.fail = 'daily_limit';
  await dlg.locator('#cwConfirm').click();
  await expect(dlg.getByRole('alert')).toContainText(t('белсенді брондауыңыз бар немесе күніне брондау шегіне', 'уже есть активная бронь или исчерпан лимит'));
  // a missed booking that day has its own message
  m.s.fail = 'no_show_limit';
  await dlg.locator('#cwConfirm').click();
  await expect(dlg.getByRole('alert')).toContainText(t('брондауға келмегендіктен', 'не пришли на бронь'));
  await dlg.getByRole('button', { name: t('Бас тарту', 'Отмена'), exact: true }).click();

  // my bookings, then cancel
  await page.goto('/coworking');
  const card = page.locator('#cwMine .cw-booking');
  await expect(card).toHaveCount(1);
  await expect(card).toContainText('A1');
  await expect(card).toContainText(t('Брондалған', 'Забронировано'));
  await expect(card).toContainText('11:00–13:00');
  await expect(card).toContainText('11:15');
  await fits(page);
  await card.getByRole('button', { name: t('Брондаудан бас тарту', 'Отменить бронь') }).click();
  await page.getByRole('dialog').getByRole('button', { name: t('Иә, бас тарту', 'Да, отменить') }).click();
  await expect(page.locator('#cwMine .cw-booking')).toHaveCount(0);
  await expect(page.locator('#cwMine')).toContainText(t('Бас тартылған', 'Отменено'));
  expect(m.s.bookings[0].status).toBe('cancelled');
});

test('coworking: seat_taken tells the student, refreshes the plan and does not offer the seat again', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang);
  await onboard(page, lang);
  await page.goto('/coworking?id=sample');
  await page.locator('.cw-days .cw-day').nth(1).click();
  await page.locator('.cw-hours').getByRole('button', { name: '11:00', exact: true }).click();
  await expect(seat(page, lang, 'A1')).toHaveAccessibleName(new RegExp(t('Бос', 'Свободно')));
  await seat(page, lang, 'A1').click();
  const dlg = page.getByRole('dialog');
  m.s.fail = 'seat_taken';
  await dlg.locator('#cwConfirm').click();
  await expect(dlg.getByRole('alert')).toContainText(t('басқа студент жаңа ғана брондады', 'только что забронировал другой студент'));
  await expect(dlg.locator('#cwConfirm')).toBeDisabled();
  expect(m.s.bookings).toHaveLength(0);
  await dlg.locator('.btn.ghost').click();
  // the plan was refreshed: A1 is booked by someone else now
  await expect(seat(page, lang, 'A1')).toHaveAccessibleName(new RegExp(t('Брондалған', 'Забронировано')));
});

test('coworking: the QR page works without an account; the owner of the booking checks in', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang);
  m.s.user = null;
  await page.goto('/coworking/seat?t=tok-a1');
  await expect(page.locator('#cwSeatTitle')).toContainText('A1');
  await expect(page.locator('#cwState')).toContainText(t('Бос · 16:00-ге дейін', 'Свободно до 16:00'));
  await expect(page.locator('#cwToday')).toContainText('16:00–18:00');
  await expect(page.locator('#cwHere')).toHaveCount(0);
  await expect(page.getByRole('button', { name: t('Telegram арқылы кір', 'Войти через Telegram') })).toBeVisible();
  await fits(page);

  // the student who booked it
  m.s.user = m.STUDENT;
  await page.reload();
  await expect(page.locator('#cwMineHere')).toContainText('14:00–16:00');
  await page.locator('#cwHere').click();
  await expect(page.locator('p[role=alert]')).toContainText(t('10 минут бұрын ашылады', 'за 10 минут до начала'));
  await page.locator('#cwHere').click();
  await expect(page.locator('.cw-done')).toContainText(t('Келгеніңіз расталды', 'Приход подтверждён'));
  await expect(page.locator('#cwState')).toContainText(t('Орын алынған · 16:00-ге дейін', 'Занято до 16:00'));
  expect(m.s.checkedIn).toBe(true);
  await fits(page);
});

test('coworking: a rotated or unknown QR says it is no longer valid', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await setup(page, lang);
  await page.route('**/api/coworking/seat/old-token', route => route.fulfill({ status: 404, json: { error: { code: 'seat_not_found', message: 'no' } } }));
  await page.goto('/coworking/seat?t=old-token');
  await expect(page.locator('#cwBadQr')).toContainText(t('Бұл QR енді жарамсыз', 'Этот QR больше не действует'));
});

test('coworking: switched off, the entry and the screens are gone', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.route('**/api/coworking/**', route => route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'no' } } }));
  await onboard(page, lang);
  await page.goto('/');
  await page.locator('nav.tabbar #tab-all').click();
  await page.locator('#all-cat-campus-life .all-cat-open').click();
  await expect(page.locator('.hub .hub-sec').first()).toBeVisible();
  await expect(page.locator('.hub')).not.toContainText(t('Коворкинг', 'Коворкинг'));
  await page.goto('/coworking');
  await expect(page.getByText(t('Мұндай бет жоқ.', 'Такой страницы нет.'))).toBeVisible();
});

test('coworking admin: spaces, seats with a plan preview, and the printable QR sheet', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await signedIn(page, lang, 'admin', [], { coworking: true });
  const seats = SEATS.map((x, i) => ({ ...x, active: true, qr_token: `tok-${i + 1}` }));
  await page.route('**/api/admin/coworking/spaces', route => route.fulfill({ json: { spaces: [{ ...SPACE, layout_w: 20, layout_h: 12, active: true, seats }] } }));
  await page.route('**/api/admin/coworking/bookings**', route => route.fulfill({ json: { bookings: [] } }));
  await page.goto('/admin/coworking');
  await expect(page.locator('#cwAdminSpace')).toContainText(t('Үлгі коворкинг', 'Образец коворкинг'));
  await expect(page.locator('#cwAdminSeats .cw-admin-seat')).toHaveCount(3);
  // the seat form has a live preview that follows the numbers
  await page.locator('#cwAddSeat').click();
  const dlg = page.getByRole('dialog');
  await expect(dlg.locator('.cw-prev')).toBeVisible();
  await dlg.locator('#cwSeatLabel').fill('B1');
  await dlg.locator('#cwSeatX').fill('18');
  await dlg.locator('#cwSeatW').fill('5');
  await expect(dlg).toContainText(t('Орын жоспар шегінде болуы керек', 'Место должно помещаться в план'));
  await expect(dlg.getByRole('button', { name: t('Сақтау', 'Сохранить') })).toBeDisabled();
  await dlg.getByRole('button', { name: t('Бас тарту', 'Отмена') }).click();

  // the sticker sheet: one card per seat, QR, label and both lines
  await page.getByRole('button', { name: t('QR парағы', 'QR-лист'), exact: true }).click();
  const cards = page.locator('#cwQrPreview .cw-pcard');
  await expect(cards).toHaveCount(3);
  await expect(cards.first().locator('.qr svg')).toBeVisible();
  await expect(cards.first()).toContainText('A1');
  await expect(cards.first()).toContainText('Орын бос па? Сканерле');
  await expect(cards.first()).toContainText('Свободно? Отсканируй');
  // only the portal copy prints
  await expect(page.locator('#cwPrintRoot .cw-pcard')).toHaveCount(3);
  await page.emulateMedia({ media: 'print' });
  await expect(page.locator('#cwPrintRoot')).toBeVisible();
  await expect(page.locator('#cwQrPreview')).toBeHidden();
});
