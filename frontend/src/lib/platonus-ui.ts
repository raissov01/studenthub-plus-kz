/* Platonus sign-in and the «connect Platonus» nudge: pure helpers (no React, no network), tested in platonus-ui.test.ts.
   Nothing here touches a password. The only thing kept on the device is the nudge's snooze state. */

type TT = (kk: string, ru: string) => string;
type Uni = { id: string; name: string; names: Partial<Record<'kk' | 'ru' | 'en', string>> };

/** the message for a failed Platonus call, by the server's error code (docs/PLATONUS.md); anything else keeps the
    server's own text, then the fallback */
export function platonusErrorText(e: unknown, tt: TT): string {
  const code = typeof e === 'object' && e && 'code' in e ? String((e as { code: unknown }).code) : '';
  const message = typeof e === 'object' && e && 'message' in e ? String((e as { message: unknown }).message || '') : '';
  switch (code) {
    case 'platonus_invalid': return tt('Platonus логині немесе құпиясөзі қате. Логин — университеттің толық email-ы.', 'Неверный логин или пароль Platonus. Логин — полный email университета.');
    case 'platonus_unavailable': return tt('Platonus қазір жауап бермей тұр. Кейінірек қайталаңыз.', 'Platonus сейчас не отвечает. Повторите позже.');
    case 'platonus_unexpected': return tt('Platonus күтпеген жауап қайтарды. Кейінірек қайталаңыз.', 'Platonus вернул неожиданный ответ. Повторите позже.');
    case 'rate_limited': return tt('Тым көп әрекет. Біраздан соң қайталаңыз.', 'Слишком много попыток. Повторите чуть позже.');
    case 'platonus_taken': return tt('Бұл Platonus аккаунты басқа SIVA аккаунтына байланған. Аккаунттар біріктірілмейді.', 'Этот аккаунт Platonus уже привязан к другому аккаунту SIVA. Аккаунты не объединяются.');
    case 'platonus_mismatch': return tt('Бұл SIVA аккаунтына басқа Platonus аккаунты байланған.', 'К этому аккаунту SIVA привязан другой аккаунт Platonus.');
    case 'platonus_not_configured': return tt('Platonus байланысы серверде әзірге бапталмаған.', 'Подключение Platonus на сервере пока не настроено.');
    case 'platonus_university': return tt('Университет таңдалмаған немесе қолдау көрсетілмейді.', 'Университет не выбран или не поддерживается.');
    default: return message || tt('Болмады', 'Не получилось');
  }
}

/** the university's name in the UI language, falling back to Kazakh, then the short name */
export const universityName = (u: Uni | undefined, lang: 'kk' | 'ru' | 'en'): string => (u ? u.names[lang] ?? u.names.kk ?? u.name : '');

const norm = (s: string) => s.toLowerCase().replace(/[«»"'.,]/g, ' ').replace(/\s+/g, ' ').trim();

/** does the profile's university (free text) belong to a Platonus-enabled one? An empty profile university is not
    «another university», so it passes. */
export function universityOffered(profileUni: string | null | undefined, unis: Uni[]): boolean {
  if (!unis.length) return false;
  const p = norm(profileUni ?? '');
  if (!p) return true;
  for (const u of unis) {
    const names = [u.name, ...Object.values(u.names)].filter((x): x is string => !!x).map(norm).filter(Boolean);
    if (names.some(n => p.includes(n) || n.includes(p))) return true;
    // KATU is also «Сейфуллин университеті» in profiles
    if (u.id === 'kazatu' && /сейфуллин|seifullin|қату|кату|katu|kazatu/.test(p)) return true;
  }
  return false;
}

/* ---------- the nudge: «Бағаларың SIVA-да өзі көрінсін» ---------- */
export const NUDGE_KEY = 'studenthub.pltNudge';
export const SNOOZE_MS = 7 * 86_400_000;
/** after this many «Кейін» the home screen stops showing the card; Бағалар keeps a small entry */
export const HOME_MAX_DISMISSALS = 3;
export interface Dismissal { until: number; count: number }
export type KV = Pick<Storage, 'getItem' | 'setItem'>;

export function readDismissal(ls: KV | null): Dismissal {
  try {
    const j = JSON.parse(ls?.getItem(NUDGE_KEY) || 'null') as Partial<Dismissal> | null;
    const until = Number(j?.until), count = Number(j?.count);
    return { until: Number.isFinite(until) ? until : 0, count: Number.isFinite(count) && count > 0 ? Math.floor(count) : 0 };
  } catch { return { until: 0, count: 0 }; }
}
/** «Кейін»: hide for 7 days and count it */
export function dismiss(ls: KV | null, now: number): Dismissal {
  const d = readDismissal(ls);
  const next = { until: now + SNOOZE_MS, count: d.count + 1 };
  try { ls?.setItem(NUDGE_KEY, JSON.stringify(next)); } catch { /* private mode: the card just comes back */ }
  return next;
}
/** what a surface shows: the full card, the small entry (Бағалар after the last dismissal) or nothing */
export function nudgeMode(d: Dismissal, now: number, surface: 'home' | 'grades'): 'card' | 'entry' | 'hidden' {
  if (d.count >= HOME_MAX_DISMISSALS) return surface === 'grades' ? 'entry' : 'hidden';
  return now < d.until ? 'hidden' : 'card';
}

/* ---------- Бағалар: what an empty list says ---------- */
export type GradesEmpty = 'gradebook-empty' | 'connect' | 'manual' | 'error';
/** why the list is empty, so the text can say what to do: Platonus is connected but its gradebook has no subjects;
    not connected while the university is offered (KATU keeps no timetable in Platonus, the gradebook is the source);
    otherwise only the manual add. `failed`: the first load of the Platonus data failed and there is no answer to go on —
    that is «error» (retry), never «manual»: a failure must not look like «you calculate by hand» */
export function gradesEmptyKind(a: { offered: boolean; signedIn: boolean; status: 'none' | 'active' | 'expired' | null; gradebookSubjects: number; failed?: boolean }): GradesEmpty {
  if (a.failed && a.status == null) return 'error';
  if (a.status === 'active' || a.status === 'expired') return a.gradebookSubjects === 0 ? 'gradebook-empty' : 'manual';
  if (a.offered && a.signedIn && a.status === 'none') return 'connect';
  return 'manual';
}

/** «Бағалар»: the «Platonus is paused» notice. Only a config the server has just answered can say the switch is off
    (the default before /api/config loads, a failed load and a cached copy cannot), and only a linked account sees it.
    `saved`: the device has rows that came from Platonus earlier, so «below are the grades saved on this device» is true. */
export function pausedNotice(a: { linked: boolean; source: 'unknown' | 'unavailable' | 'cache' | 'server'; platonusConnect: boolean; scores: { pl?: unknown }[] }): 'saved' | 'plain' | null {
  if (!a.linked || a.source !== 'server' || a.platonusConnect) return null;
  return a.scores.some(e => !!e.pl) ? 'saved' : 'plain';
}
