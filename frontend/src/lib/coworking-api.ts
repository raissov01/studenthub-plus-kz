/* Coworking seat booking (FEATURE_COWORKING): every endpoint and every API type in one place, so a change of the
   contract is a change of this file. Times are RFC 3339 with the +05:00 offset (Asia/Almaty); the server's own `now`
   is the only clock the screens trust (see lib/coworking.ts). */
import { api } from '@/lib/account';
import type { Lang } from '@/lib/types';

export type BookingStatus = 'booked' | 'checked_in' | 'cancelled' | 'no_show';
export type SeatKind = 'free' | 'booked' | 'occupied' | 'closed';

export interface Booking {
  id: number; seat_id: number; seat_label: string; space_slug: string;
  space_name_kk: string; space_name_ru: string; space_name_en: string | null;
  starts_at: string; ends_at: string; party_size: number; status: BookingStatus;
  checkin_deadline: string | null; checked_in_at: string | null;
  /** admin list only (docs/api/coworking.md AdminBooking) */
  user?: { id: number; name: string | null; username: string | null };
  created_at?: string; cancelled_at?: string | null;
}

export interface SpaceNames { name_kk: string; name_ru: string; name_en: string | null }
export interface SpaceSummary extends SpaceNames {
  id: number; slug: string; location: string; open_hour: number; close_hour: number; seats_total: number; seats_free_now: number;
}
export interface SpaceDetail extends SpaceSummary { layout_w: number; layout_h: number }

export interface BusyInterval { starts_at: string; ends_at: string; state: 'booked' | 'checked_in'; mine: boolean }
export interface SeatAvail {
  id: number; label: string; capacity: 1 | 2; x: number; y: number; w: number; h: number; has_socket: boolean; busy: BusyInterval[];
}
export interface SpaceList { spaces: SpaceSummary[]; now: string }
export interface MyBookingsReply { bookings: Booking[]; now: string }
export interface SpaceDay { space: SpaceDetail; date: string; now: string; seats: SeatAvail[] }

export interface SeatLanding {
  seat: { id: number; label: string; capacity: 1 | 2; has_socket: boolean };
  space: SpaceNames & { slug: string; location: string; open_hour: number; close_hour: number };
  now: string; state: SeatKind; free_until: string | null; busy_until: string | null;
  busy: BusyInterval[]; my_booking: Booking | null; can_check_in: boolean;
}

export interface NewBooking { seat_id: number; starts_at: string; hours: 1 | 2; party_size: 1 | 2 }

/* ---------- admin ---------- */
export interface AdminSeat {
  id: number; label: string; capacity: 1 | 2; x: number; y: number; w: number; h: number; has_socket: boolean; active: boolean; qr_token: string;
}
export interface AdminSpace extends SpaceNames {
  id: number; slug: string; location: string; open_hour: number; close_hour: number; layout_w: number; layout_h: number; active: boolean;
  seats: AdminSeat[];
}
export interface SpaceInput extends SpaceNames {
  slug: string; location: string; open_hour: number; close_hour: number; layout_w: number; layout_h: number; active: boolean;
}
export interface SeatInput { label: string; capacity: 1 | 2; x: number; y: number; w: number; h: number; has_socket: boolean; active: boolean }

/** the machine codes the screens tell apart (everything else shows the server's own message) */
export type CoworkingCode = 'consent_required' | 'not_found' | 'seat_taken' | 'daily_limit' | 'no_show_limit' | 'invalid_time' | 'invalid_party' | 'seat_not_found' | 'not_cancellable' | 'no_booking' | 'too_early' | 'expired';

/** switching off, deleting or changing the hours cancels the active bookings it touches: how many */
export interface Cancelled { cancelled_bookings?: number }

const P = '/api/coworking';
const A = '/api/admin/coworking';
const enc = encodeURIComponent;

export const spacesPath = () => `${P}/spaces`;
/** no date = the server's today (its answer carries `date`) */
export const spacePath = (slug: string, date: string | null) => `${P}/spaces/${enc(slug)}${date ? `?date=${enc(date)}` : ''}`;
export const minePath = () => `${P}/bookings/mine`;
export const seatPath = (token: string) => `${P}/seat/${enc(token)}`;
export const adminSpacesPath = () => `${A}/spaces`;
/** GET answers { date, bookings: AdminBooking[] } */
export const adminBookingsPath = (spaceId: number, date: string) => `${A}/bookings?space_id=${spaceId}&date=${enc(date)}`;

export const createBooking = (body: NewBooking, lang: Lang) => api<{ booking: Booking }>(`${P}/bookings`, { method: 'POST', body, lang });
export const cancelBooking = (id: number, lang: Lang) => api<{ booking: Booking }>(`${P}/bookings/${id}`, { method: 'DELETE', lang });
export const checkIn = (token: string, lang: Lang) => api<{ booking: Booking }>(`${P}/seat/${enc(token)}/check-in`, { method: 'POST', lang });

export const adminCreateSpace = (b: SpaceInput, lang: Lang) => api<{ space: AdminSpace }>(`${A}/spaces`, { method: 'POST', body: b, lang });
export const adminUpdateSpace = (id: number, b: SpaceInput, lang: Lang) => api<Cancelled>(`${A}/spaces/${id}`, { method: 'PUT', body: b, lang });
export const adminDeleteSpace = (id: number, lang: Lang) => api<Cancelled & { ok: boolean; soft: boolean }>(`${A}/spaces/${id}`, { method: 'DELETE', lang });
export const adminCreateSeat = (spaceId: number, b: SeatInput, lang: Lang) => api<unknown>(`${A}/spaces/${spaceId}/seats`, { method: 'POST', body: b, lang });
export const adminUpdateSeat = (id: number, b: SeatInput, lang: Lang) => api<Cancelled>(`${A}/seats/${id}`, { method: 'PUT', body: b, lang });
export const adminDeleteSeat = (id: number, lang: Lang) => api<Cancelled & { ok: boolean; soft: boolean }>(`${A}/seats/${id}`, { method: 'DELETE', lang });
export const adminRotateQr = (id: number, lang: Lang) => api<{ qr_token: string; seat: AdminSeat; cancelled_bookings: number }>(`${A}/seats/${id}/rotate-qr`, { method: 'POST', lang });
export const adminCancelBooking = (id: number, lang: Lang) => api<unknown>(`${A}/bookings/${id}/cancel`, { method: 'POST', lang });
