/* Coworking seat booking (FEATURE_COWORKING): the pure time and slot logic, free of React so unit tests can import it.
   Everything is read on the Asia/Almaty wall clock (UTC+5, no daylight saving) whatever the device zone, and the
   only «now» is the server's (`now` in every answer). */
import type { Booking, BusyInterval, SeatAvail, SpaceNames } from '@/lib/coworking-api';

const MIN = 60_000;
const HOUR_MS = 3600_000;
const OFFSET_MS = 5 * 3600_000;
export const BOOKING_DAYS = 7;
/** the student confirms within this many minutes (after the start, or after booking an hour that is already running) */
export const CHECKIN_GRACE_MIN = 15;
/** a seat button must be at least this big (CSS px) on a phone */
export const MIN_TOUCH_PX = 44;

const pad = (n: number) => String(n).padStart(2, '0');

export interface WallParts { y: number; mo: number; d: number; h: number; mi: number }
/** the Almaty calendar fields of an instant */
export function almatyParts(ms: number): WallParts {
  const d = new Date(ms + OFFSET_MS);
  return { y: d.getUTCFullYear(), mo: d.getUTCMonth() + 1, d: d.getUTCDate(), h: d.getUTCHours(), mi: d.getUTCMinutes() };
}
/** 'YYYY-MM-DD' of an instant on the Almaty calendar */
export function almatyDate(ms: number): string {
  const p = almatyParts(ms);
  return `${p.y}-${pad(p.mo)}-${pad(p.d)}`;
}
/** a calendar day plus n days ('2026-12-31' + 1 = '2027-01-01') */
export function addDays(date: string, n: number): string {
  const [y, m, d] = date.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10);
}
/** today and the next six days, by the server's clock */
export function bookingDays(nowIso: string): string[] {
  const today = almatyDate(Date.parse(nowIso));
  return Array.from({ length: BOOKING_DAYS }, (_, i) => addDays(today, i));
}
/** the instant a whole-hour slot starts (hour 0–24 of an Almaty day) */
export function slotStartMs(date: string, hour: number): number {
  const [y, m, d] = date.split('-').map(Number);
  return Date.UTC(y, m - 1, d, hour) - OFFSET_MS;
}
/** RFC 3339 with the Almaty offset, the shape the API takes for `starts_at` */
export function slotIso(date: string, hour: number): string {
  const p = almatyParts(slotStartMs(date, hour));
  return `${p.y}-${pad(p.mo)}-${pad(p.d)}T${pad(p.h)}:00:00+05:00`;
}
/** 'HH:MM' on the Almaty clock of an RFC 3339 time or an instant */
export function hm(at: string | number): string {
  const p = almatyParts(typeof at === 'number' ? at : Date.parse(at));
  return `${pad(p.h)}:${pad(p.mi)}`;
}
export const hourLabel = (h: number) => `${pad(h)}:00`;
export const rangeLabel = (a: string, b: string) => `${hm(a)}–${hm(b)}`;
export const hoursLabel = (open: number, close: number) => `${hourLabel(open)}–${hourLabel(close)}`;

/** start hours the student may pick on `date` for a booking of `hours` hours: inside the open hours, inside the 7-day window,
    and not over yet: the running hour stays bookable until it ends (its check-in deadline then counts from the booking) */
export function selectableHours(space: { open_hour: number; close_hour: number }, date: string, nowIso: string, hours: number): number[] {
  if (!bookingDays(nowIso).includes(date)) return [];
  const now = Date.parse(nowIso);
  const out: number[] = [];
  for (let h = space.open_hour; h + hours <= space.close_hour; h++) {
    if (slotStartMs(date, h) + HOUR_MS > now) out.push(h);
  }
  return out;
}

export type SeatState = 'free' | 'booked' | 'occupied' | 'mine';
const overlaps = (b: BusyInterval, from: number, to: number) => Date.parse(b.starts_at) < to && from < Date.parse(b.ends_at);

/** the state of one seat for the interval [from, to): mine wins, then occupied (checked in), then booked, else free */
export function seatState(busy: BusyInterval[], from: number, to: number): SeatState {
  const hit = busy.filter(b => overlaps(b, from, to));
  if (!hit.length) return 'free';
  if (hit.some(b => b.mine)) return 'mine';
  if (hit.some(b => b.state === 'checked_in')) return 'occupied';
  return 'booked';
}

export interface DayRange { from: string; to: string; state: 'booked' | 'checked_in'; mine: boolean }
export interface DaySchedule { ranges: DayRange[]; /** 'HH:MM' the seat is free from after the last range, null when free all day or busy to closing */ freeFrom: string | null }

/** a seat's day as merged ranges («busy 14:00–16:00, free from 16:00»); never says who booked */
export function daySchedule(busy: BusyInterval[], date: string, closeHour: number): DaySchedule {
  const sorted = [...busy].sort((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at));
  const merged: { from: number; to: number; state: 'booked' | 'checked_in'; mine: boolean }[] = [];
  for (const b of sorted) {
    const from = Date.parse(b.starts_at), to = Date.parse(b.ends_at);
    const last = merged[merged.length - 1];
    if (last && from <= last.to) {
      last.to = Math.max(last.to, to);
      last.mine = last.mine || b.mine;
      if (b.state === 'checked_in') last.state = 'checked_in';
    } else merged.push({ from, to, state: b.state, mine: b.mine });
  }
  const ranges = merged.map(m => ({ from: hm(m.from), to: hm(m.to), state: m.state, mine: m.mine }));
  const end = merged.length ? merged[merged.length - 1].to : 0;
  return { ranges, freeFrom: merged.length && end < slotStartMs(date, closeHour) ? hm(end) : null };
}

/** the seat states of the whole plan for one interval */
export const seatStates = (seats: SeatAvail[], from: number, to: number): Record<number, SeatState> =>
  Object.fromEntries(seats.map(s => [s.id, seatState(s.busy, from, to)]));

/** the plan's inner width in CSS px at which the smallest seat is MIN_TOUCH_PX wide/tall (the plan scrolls when this is wider than the screen) */
export function planMinWidth(layoutW: number, seats: Pick<SeatAvail, 'w' | 'h'>[]): number {
  const dims = seats.map(s => Math.min(s.w, s.h)).filter(v => v > 0);
  if (!dims.length || layoutW <= 0) return 0;
  return Math.ceil((layoutW * MIN_TOUCH_PX) / Math.min(...dims));
}

/* ---------- bookings ---------- */
export const isActiveStatus = (b: Pick<Booking, 'status'>) => b.status === 'booked' || b.status === 'checked_in';

/** my bookings: the ones still to come or running (soonest first), then the last few past ones (newest first) */
export function splitMine(list: Booking[], nowMs: number, pastMax = 5): { active: Booking[]; past: Booking[] } {
  const live = (b: Booking) => isActiveStatus(b) && Date.parse(b.ends_at) > nowMs;
  const active = list.filter(live).sort((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at));
  const past = list.filter(b => !live(b)).sort((a, b) => Date.parse(b.starts_at) - Date.parse(a.starts_at)).slice(0, pastMax);
  return { active, past };
}

/** the date the space view asks for: the student's pick, unless the server's clock has moved past it (the page stayed open
    over midnight); null = no pick, the server answers with its own today */
export function effectiveDate(picked: string | null, nowIso: string | null): string | null {
  if (!picked) return null;
  return nowIso && picked < almatyDate(Date.parse(nowIso)) ? null : picked;
}

/** whole minutes from `nowMs` to a deadline, never below 0 */
export const minutesLeft = (deadlineIso: string, nowMs: number) => Math.max(0, Math.ceil((Date.parse(deadlineIso) - nowMs) / MIN));

/* ---------- names and links ---------- */
type Lang = 'kk' | 'ru' | 'en';
export function spaceName(s: SpaceNames, lang: Lang): string {
  if (lang === 'en') return s.name_en || s.name_ru || s.name_kk;
  if (lang === 'ru') return s.name_ru || s.name_kk;
  return s.name_kk || s.name_ru;
}
export function bookingSpaceName(b: Booking, lang: Lang): string {
  return spaceName({ name_kk: b.space_name_kk, name_ru: b.space_name_ru, name_en: b.space_name_en }, lang);
}
/** the absolute address a seat sticker encodes (the QR landing page, no login needed) */
export const seatUrl = (origin: string, token: string) => `${origin.replace(/\/+$/, '')}/coworking/seat?t=${encodeURIComponent(token)}`;
