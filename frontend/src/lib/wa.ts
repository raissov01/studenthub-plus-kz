/* WhatsApp bot link (Settings → «Хабарламалар» → «WhatsApp»): pure helpers for the one-time code, its countdown, the
   wa.me link and the API replies. The endpoints (contract at the top of backend/internal/wabot/http.go): GET/PUT/DELETE
   /api/me/whatsapp, POST /api/me/whatsapp/code. The bot's number is never hardcoded: it comes from the API replies
   (botNumber) or NEXT_PUBLIC_WA_BOT_NUMBER. Run: npx tsx --test src/lib/wa.test.ts */

export interface WaStatus { enabled: boolean; linked: boolean; linkedAt: string; maskedPhone: string; reminders: boolean; botNumber: string }
export interface WaCode { code: string; expiresAt: number; botNumber: string }

const rec = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' ? (v as Record<string, unknown>) : {});
const pick = (o: Record<string, unknown>, ...keys: string[]): unknown => { for (const k of keys) if (o[k] !== undefined) return o[k]; return undefined; };

/** GET /api/me/whatsapp; tolerant to snake_case, anything unexpected reads as «not linked». The server does not send
    the phone number; maskedPhone stays '' unless it ever does. */
export function parseStatus(v: unknown): WaStatus {
  const o = rec(v);
  const phone = pick(o, 'maskedPhone', 'masked_phone');
  const num = pick(o, 'botNumber', 'bot_number');
  const rem = pick(o, 'remindLessons', 'reminders');
  return {
    enabled: o.enabled !== false, linked: o.linked === true, linkedAt: typeof o.linkedAt === 'string' ? o.linkedAt : '',
    maskedPhone: typeof phone === 'string' ? phone : '', reminders: rem === true, botNumber: typeof num === 'string' ? num : '',
  };
}

/** POST /api/me/whatsapp/code → {code, expiresAt, ttlSeconds, botNumber}; null when there is no usable code */
export function parseCode(v: unknown, now = Date.now()): WaCode | null {
  const o = rec(v);
  const code = typeof o.code === 'string' ? o.code.trim() : '';
  if (!code) return null;
  const raw = pick(o, 'expires_at', 'expiresAt');
  let at = typeof raw === 'string' ? Date.parse(raw) : typeof raw === 'number' ? (raw < 1e12 ? raw * 1000 : raw) : NaN;
  if (!Number.isFinite(at)) at = now + 10 * 60_000;
  const num = pick(o, 'bot_number', 'botNumber');
  return { code, expiresAt: at, botNumber: typeof num === 'string' ? num : '' };
}

/** whole seconds left, never negative */
export const secondsLeft = (expiresAt: number, now = Date.now()) => Math.max(0, Math.ceil((expiresAt - now) / 1000));

/** 9:05 */
export function formatCountdown(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

/** digits only, 7–15 of them (E.164 without +), else '' */
export function digitsOf(num: string): string {
  const d = num.replace(/\D/g, '');
  return d.length >= 7 && d.length <= 15 ? d : '';
}

/** https://wa.me/<number>?text=<code>, '' while the bot's number is unknown */
export function waLink(botNumber: string, code: string): string {
  const d = digitsOf(botNumber);
  return d ? `https://wa.me/${d}${code ? `?text=${encodeURIComponent(code)}` : ''}` : '';
}

/** «+7 701 ••• •• 67»-style display for a number the server did not mask itself: first 4 and last 2 digits stay */
export function maskPhone(num: string): string {
  const d = num.replace(/\D/g, '');
  if (d.length < 8) return num;
  return `+${d.slice(0, 4)}${'•'.repeat(d.length - 6)}${d.slice(-2)}`;
}

/** the code with spaces between characters, so a screen reader spells it out */
export const spellCode = (code: string) => code.split('').join(' ');

/** the bot's number from the build environment (NEXT_PUBLIC_WA_BOT_NUMBER), '' when unset */
export const envBotNumber = (): string => process.env.NEXT_PUBLIC_WA_BOT_NUMBER ?? '';

/** the first words of a message to SIVA, so the question starts with her name */
export const ASK_PREFILL = 'Сива, ';

/** https://wa.me/<digits>?text=Сива%2C%20 — the «ask SIVA» click-to-chat link; '' while the number is unknown or invalid */
export function askLink(botNumber: string, prefill = ASK_PREFILL): string {
  const d = digitsOf(botNumber);
  return d ? `https://wa.me/${d}?text=${encodeURIComponent(prefill)}` : '';
}

/** the number to link to: public config `botNumber` first, then the build env, then the signed-in status; '' when none is valid */
export function resolveBotNumber(...sources: (string | undefined | null)[]): string {
  for (const n of sources) if (n && digitsOf(n)) return n;
  return '';
}
