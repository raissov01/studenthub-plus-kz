/* KATU (S. Seifullin Kazakh Agrotechnical Research University, the pilot) study structure: 7 institutes and 96
   educational programmes. The data lives in katu-structure.json.
   Source (copied from the JSON): Platonus platonus.kazatu.kz rest/applicant/allProfessions (ru/kz/en), 2026-11-23.
   The programme -> institute mapping was filled by hand 2026-11-23 (it is NOT from Platonus): verify with the
   university. sscServiceID is the Platonus certificate service id of the institute (kept for the certificate task).
   KATU-only: other universities keep no structure (structureFor() returns null for them). */
import type { Lang, LText } from '@/lib/types';
import { SEIFULLIN } from '@/lib/universities';
import { SPECS } from '@/lib/data/static';
import raw from '@/lib/data/katu-structure.json';

export type Level = 'bachelor' | 'master' | 'doctoral';
export interface Institute { key: string; sscServiceID: number; name: Required<LText> }
export interface Programme { platonusID: number; code: string; level: Level; institute: string; name: Required<LText> }

export const KATU_STRUCTURE_SOURCE: string = raw.source;
export const LEVELS_ORDER: readonly Level[] = ['bachelor', 'master', 'doctoral'];
export const LEVEL_NAME: Record<Level, Required<LText>> = {
  bachelor: { kk: 'Бакалавриат', ru: 'Бакалавриат', en: 'Bachelor' },
  master: { kk: 'Магистратура', ru: 'Магистратура', en: 'Master' },
  doctoral: { kk: 'Докторантура', ru: 'Докторантура', en: 'Doctoral' },
};
/** the "other" choice of both pickers */
export const OTHER = 'other';
export const OTHER_NAME: Required<LText> = { kk: 'Басқа / Другое', ru: 'Другое', en: 'Other' };

type RawInst = { sscServiceID: number; ru: string; kk: string; en: string };
export const INSTITUTES: readonly Institute[] = Object.entries(raw.institutes as Record<string, RawInst>)
  .map(([key, v]) => ({ key, sscServiceID: v.sscServiceID, name: { kk: v.kk, ru: v.ru, en: v.en } }));
export const PROGRAMMES: readonly Programme[] = (raw.programmes as { platonusID: number; code: string; level: string; institute: string; ru: string; kk: string; en: string }[])
  .map(p => ({ platonusID: p.platonusID, code: p.code, level: p.level as Level, institute: p.institute, name: { kk: p.kk, ru: p.ru, en: p.en } }));

const INST_BY_KEY = new Map(INSTITUTES.map(i => [i.key, i]));
const PROG_BY_CODE = new Map(PROGRAMMES.map(p => [p.code, p]));
const pick = (t: Required<LText>, lang: Lang) => (lang === 'en' ? t.en : lang === 'ru' ? t.ru : t.kk) || t.ru;
const clean = (s: string) => s.replace(/\s+/g, ' ').trim();

export const instituteByKey = (key: string | null | undefined) => (key ? INST_BY_KEY.get(key) : undefined);
export const programmeByCode = (code: string | null | undefined) => (code ? PROG_BY_CODE.get(code) : undefined);
export const programmesOf = (institute: string): Programme[] => PROGRAMMES.filter(p => p.institute === institute);
export const instituteName = (key: string, lang: Lang) => (key === OTHER ? pick(OTHER_NAME, lang) : INST_BY_KEY.has(key) ? pick(INST_BY_KEY.get(key)!.name, lang) : key);
export const programmeName = (p: Programme, lang: Lang) => clean(pick(p.name, lang));
/** "B057 Информационные технологии" in the UI language */
export const programmeLabel = (p: Programme, lang: Lang) => `${p.code} ${programmeName(p, lang)}`;

/** the programmes of an institute grouped by level, in bachelor, master, doctoral order; empty levels are left out */
export function programmeGroups(institute: string): { level: Level; items: Programme[] }[] {
  const all = programmesOf(institute);
  return LEVELS_ORDER.map(level => ({ level, items: all.filter(p => p.level === level) })).filter(g => g.items.length);
}

/** the structure for a university id (the stored university name); only KATU has one */
export function structureFor(university: string | null | undefined): { institutes: readonly Institute[]; programmes: readonly Programme[] } | null {
  return university === SEIFULLIN ? { institutes: INSTITUTES, programmes: PROGRAMMES } : null;
}

/* ---------- matching categories ----------
   Jobs, opportunities, materials and the AI catalog (frontend and backend/internal/chat) still name the OLD specialty
   keys econ/acc/it/agro/vet/eng/energy/other (static.ts SPECS). Profile.spec keeps holding one of them, derived from
   the chosen programme, so every matcher keeps working unchanged. */
const BY_INSTITUTE: Record<string, string> = { energy: 'energy', business: 'econ', humanities: OTHER, land: 'eng', agro: 'agro', vet: 'vet', eng: 'eng' };
/** programmes whose category differs from the institute default (the business institute mixes three old ones);
    codes are per level: B045/D073/M073 are all audit and taxation, B057/D094/M094 all information technologies */
const BY_PROGRAMME: Record<string, string> = { B045: 'acc', D073: 'acc', M073: 'acc', B057: 'it', D094: 'it', M094: 'it' };
export function specCategory(institute: string | null | undefined, programme?: string | null): string {
  const p = programmeByCode(programme);
  if (p) return BY_PROGRAMME[p.code] ?? BY_INSTITUTE[p.institute] ?? OTHER;
  return (institute && BY_INSTITUTE[institute]) || OTHER;
}

/* ---------- old values ---------- */
/** old SPECS keys -> institute, only where the answer is certain: "eng" (Строительство и инженерия) is split between
    the land and the engineering institutes and "other" says nothing, so both stay unmapped */
export const LEGACY_SPEC_INSTITUTE: Record<string, string> = { econ: 'business', acc: 'business', it: 'business', agro: 'agro', vet: 'vet', energy: 'energy' };
/** the labels the old picker saved to users.faculty (SPECS in the three languages) and the old faculty names of
    campus.ts, lower case without the word "факультет(і)" */
const LEGACY_LABEL_INSTITUTE: Record<string, string> = {
  'экономика': 'business', 'economics': 'business', 'есеп және аудит': 'business', 'учёт и аудит': 'business', 'учет и аудит': 'business',
  'accounting and audit': 'business', 'ақпараттық жүйелер': 'business', 'информационные системы': 'business', 'information systems': 'business',
  'агрономия': 'agro', 'agronomy': 'agro', 'агрономический': 'agro', 'ветеринария': 'vet', 'veterinary medicine': 'vet',
  'ветеринария және мал шаруашылығы технологиясы': 'vet', 'ветеринарии и технологии животноводства': 'vet',
  'энергетика': 'energy', 'power engineering': 'energy', 'энергетический': 'energy', 'экономический': 'business',
};
const norm = (s: string) => clean(s).toLowerCase().replace(/\s*(факультеті|факультет|faculty)\s*$/u, '');
/** institute key for a stored value: an institute key, an institute name in any language, an old SPECS key or an old
    label; null for anything else (and for "other"), which then stays as it is */
export function instituteOfValue(value: string | null | undefined): string | null {
  if (!value) return null;
  const v = clean(value);
  if (INST_BY_KEY.has(v)) return v;
  const l = norm(v);
  for (const i of INSTITUTES) if ([i.name.ru, i.name.kk, i.name.en].some(n => n.toLowerCase() === l)) return i.key;
  return LEGACY_LABEL_INSTITUTE[l] ?? LEGACY_SPEC_INSTITUTE[v] ?? null;
}
/** institute of a device profile: the stored institute, else the one the old spec key certainly means */
export function instituteOfProfile(p: { spec: string; institute?: string }): string {
  return p.institute || LEGACY_SPEC_INSTITUTE[p.spec] || '';
}
/** the value written to users.faculty (and compared by mentors, Q&A, survey audiences): the institute key, which is
    language independent and short (survey_responses.faculty is limited to 40 characters), or '' when none is chosen. A profile from before the structure falls back to the institute its old spec key
    certainly means (see LEGACY_SPEC_INSTITUTE) */
export function facultyValue(p: { spec: string; institute?: string }): string {
  if (p.institute) return p.institute === OTHER ? '' : p.institute;
  return LEGACY_SPEC_INSTITUTE[p.spec] ?? '';
}
/** show a stored faculty value (users.faculty, survey segments): an institute key becomes its name in the UI language,
    anything else (old labels, free text) is shown as it is */
export function facultyLabel(value: string | null | undefined, lang: Lang): string {
  if (!value) return '';
  return INST_BY_KEY.has(value) ? pick(INST_BY_KEY.get(value)!.name, lang) : value;
}

/** the student's study line for the UI: "B057 Информационные технологии", else the institute, else the old specialty
    label of a profile saved before the structure existed ('' when nothing is chosen) */
export function studyLabel(p: { spec: string; institute?: string; programme?: string }, lang: Lang): string {
  const prog = programmeByCode(p.programme);
  if (prog) return programmeLabel(prog, lang);
  if (p.institute) return instituteName(p.institute, lang);
  return SPECS[p.spec] ? pick({ kk: SPECS[p.spec].kk, ru: SPECS[p.spec].ru, en: SPECS[p.spec].en ?? SPECS[p.spec].ru }, lang) : '';
}
/** the specialty phrase of the CV text: the programme name without the code */
export function studyName(p: { spec: string; institute?: string; programme?: string }, lang: Lang): string {
  const prog = programmeByCode(p.programme);
  return prog ? programmeName(prog, lang) : studyLabel(p, lang);
}
