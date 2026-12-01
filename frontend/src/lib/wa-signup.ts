/* Sign-up and sign-in through WhatsApp (docs/WA_SIGNUP.md): pure helpers for the «WhatsApp арқылы кіру» form and the
   one-time link page /wa-link. The endpoints: POST /api/auth/whatsapp/request, /verify and /link (backend/internal/wabot
   signup_http.go). The link's token rides in the URL fragment (#t=…), so it never reaches a server log or a Referer.
   Run: npx tsx --test src/lib/wa-signup.test.ts */
import { digitsOf, waLink } from '@/lib/wa';

/** sessionStorage flag: this browser session was opened from a WhatsApp link, so Settings can say «return to WhatsApp» */
export const RETURN_KEY = 'siva.waReturn';
/** where a consumed link leads when the server names nothing usable */
export const DEFAULT_REDIRECT = '/grades?t=platonus';

/** «#t=<43 url-safe characters>» → the token, '' for anything else */
export function linkTokenFromHash(hash: string): string {
  const m = /^#?t=([A-Za-z0-9_-]{43})$/.exec(hash.trim());
  return m ? m[1] : '';
}

/** only a path of this site: «/grades?t=platonus» passes, «//evil.example» and «https://…» fall back */
export function safeRedirect(p: unknown): string {
  return typeof p === 'string' && /^\/(?![/\\])[A-Za-z0-9/_?=&%.#-]{0,200}$/.test(p) ? p : DEFAULT_REDIRECT;
}

/** a plausible phone number as typed: 10-15 digits, spaces, +, dashes and brackets allowed */
export function phoneOk(raw: string): boolean {
  if (!/^[+\d\s().-]{7,24}$/.test(raw)) return false;
  const d = raw.replace(/\D/g, '');
  return d.length >= 10 && d.length <= 15;
}

/** «1234 5678» → «12345678»; '' unless it is exactly eight digits */
export function cleanCode(raw: string): string {
  const d = raw.replace(/[\s-]/g, '');
  return /^\d{8}$/.test(d) ? d : '';
}

/** the wa.me link that opens the bot's chat (no text), '' while the number is unknown */
export const botChatLink = (botNumber: string): string => (digitsOf(botNumber) ? waLink(botNumber, '') : '');

/** what the sign-in form says after «send code»: seconds until a new code may be asked (never reveals the account) */
export const RESEND_SECONDS = 60;
