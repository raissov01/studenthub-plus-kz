/* Verified student status and the live student card (FEATURE_VERIFY, backend internal/verify, docs/VERIFY.md).
   Paths, in the order the profile offers them: the university Google account (Workspace hd / domain), a code sent
   to the university email, a request the university staff / an admin confirms. A badge only: nothing in the app is
   blocked for unverified students. */
import { api, apiRead, type Lang } from '@/lib/account';

export type VerifyStatus = 'none' | 'pending' | 'verified' | 'expired' | 'rejected';
export interface Verification {
  status: VerifyStatus;
  method: 'email' | 'google_workspace' | 'manual' | null;
  university: string | null;
  email?: string;
  verifiedAt: string | null;
  verifiedUntil: string | null;
  expiringSoon: boolean;
  reason: string | null;
  hasPhoto: boolean;
  requestedAt?: string;
  /** universities whose mail proves a student: name -> domains (subdomains included) */
  domains: Record<string, string[]>;
}
export interface VerifyResp { verification: Verification; mailEnabled?: boolean; googleLogin?: boolean }

export const getVerification = (lang: Lang) => api<VerifyResp>('/api/me/verification', { lang });
export const sendVerifyCode = (university: string, email: string, lang: Lang) =>
  api<{ sent: true; email: string; expiresInSec: number }>('/api/me/verification/email', { method: 'POST', body: { university, email }, lang });
export const confirmVerifyCode = (code: string, lang: Lang) =>
  api<VerifyResp>('/api/me/verification/email/confirm', { method: 'POST', body: { code }, lang });
export const requestVerification = (university: string, note: string, lang: Lang) =>
  api<VerifyResp>('/api/me/verification/request', { method: 'POST', body: { university, note }, lang });
export const cancelVerification = (lang: Lang) => api('/api/me/verification/request', { method: 'DELETE', lang });

/** the email's domain is the university's (the server decides; this only spares a round trip) */
export function domainAllowed(email: string, domains: string[]): boolean {
  const at = email.trim().lastIndexOf('@');
  if (at <= 0) return false;
  const host = email.trim().slice(at + 1).toLowerCase().replace(/\.$/, '');
  return domains.some(d => host === d || host.endsWith('.' + d));
}

/** only six digits */
export const validCode = (s: string) => /^\d{6}$/.test(s.trim());

/* ---------- card ---------- */
export interface CardToken { token: string; url: string; validUntil: string; secondsLeft: number; windowSec: number; verified: boolean; verifiedUntil: string | null }
/** the live token, or offline / with the server down the one this account saved last (savedAt > 0): it is shown only
    while its own window lasts (cardLive), after that the card says honestly that it cannot be checked */
export const getCardToken = (lang: Lang) => apiRead<CardToken>('/api/card/token', { lang });

export interface CardCheck { result: 'valid' | 'expired' | 'invalid'; verified: boolean; name?: string; university?: string; verifiedUntil?: string; checkedAt: string }
export const checkCard = (token: string, lang: Lang, discount?: string) =>
  api<CardCheck>('/api/card/check', { method: 'POST', body: discount ? { token, purpose: 'discount', ref: discount } : { token }, lang });

/** a token is shown only while its own window lasts; offline after that the card says so honestly */
export function cardLive(t: Pick<CardToken, 'validUntil'> | null, now: number): boolean {
  if (!t) return false;
  const end = Date.parse(t.validUntil);
  return Number.isFinite(end) && now < end;
}

/** seconds until the QR changes (0 when expired) */
export function secondsLeft(t: Pick<CardToken, 'validUntil'> | null, now: number): number {
  if (!t) return 0;
  return Math.max(0, Math.ceil((Date.parse(t.validUntil) - now) / 1000));
}

/** the check page URL with the discount the cashier is redeeming */
export function cardUrlFor(t: Pick<CardToken, 'url'>, discount?: string): string {
  return discount ? `${t.url}&d=${encodeURIComponent(discount)}` : t.url;
}

/** the token from a scanned /v?t=… page; null when the shape is wrong (no request is sent) */
export function tokenFromSearch(search: string): { token: string; discount?: string } | null {
  const q = new URLSearchParams(search);
  const t = q.get('t') || '';
  if (!/^sc[A-Za-z0-9_-]{32}$/.test(t)) return null;
  const d = q.get('d') || '';
  return /^[A-Za-z0-9_-]{1,64}$/.test(d) ? { token: t, discount: d } : { token: t };
}
