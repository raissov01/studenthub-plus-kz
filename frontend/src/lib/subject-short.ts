/* The name a student sees for a subject: their own short name (device-only) > the generated short name > the full
   Platonus name. Pure helpers, no React; the only thing kept is the student's own names, in localStorage, behind
   try/catch (it can be blocked or full). Tested in subject-short.test.ts. */

export const SHORT_KEY = 'studenthub.subjectShort';
export const SHORT_MAX = 40;
export type KV = Pick<Storage, 'getItem' | 'setItem'>;
export type Overrides = Record<string, string>;

const clean = (s: unknown) => (typeof s === 'string' ? s.split(/\s+/).join(' ').trim().slice(0, SHORT_MAX) : '');

/** the stored own names by subject key; anything damaged is dropped */
export function parseOverrides(raw: string | null | undefined): Overrides {
  try {
    const j = JSON.parse(raw || 'null') as unknown;
    if (!j || typeof j !== 'object' || Array.isArray(j)) return {};
    const out: Overrides = {};
    for (const [k, v] of Object.entries(j as Record<string, unknown>).slice(0, 300)) {
      const name = clean(v);
      if (k && k.length <= 80 && name) out[k] = name;
    }
    return out;
  } catch { return {}; }
}
export function readOverrides(ls: KV | null): Overrides {
  try { return parseOverrides(ls?.getItem(SHORT_KEY)); } catch { return {}; }
}
/** set (or, with an empty name, reset) the student's own short name; returns what is stored now */
export function writeOverride(ls: KV | null, key: string, name: string): Overrides {
  const cur = readOverrides(ls);
  const n = clean(name);
  if (!key) return cur;
  if (n) cur[key] = n; else delete cur[key];
  try { ls?.setItem(SHORT_KEY, JSON.stringify(cur)); } catch { /* blocked or full: the name just stays for this visit */ }
  return cur;
}

/** override > generated short name > full name */
export function pickName(p: { override?: string; short?: string; full: string }): string {
  return p.override?.trim() || p.short?.trim() || p.full;
}
