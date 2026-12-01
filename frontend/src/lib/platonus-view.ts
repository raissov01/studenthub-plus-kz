/* Platonus data screen: types of GET /api/me/platonus/data (backend internal/platonus/live/view.go) and the pure
   shaping the screen needs (transcript terms, upcoming calendar events, the GPA simulator's input, the chat action).
   No React, no network: tested in platonus-view.test.ts. */

export type PlatonusLinkStatus = 'none' | 'active' | 'expired';

export interface Card {
  studentId: number; status: string; course: number; facultyId: number; cafedraId: number; professionId: number; groupId: number;
  academicGpa: number; integralGpa: number; scientificGpa: number; socialGpa: number;
  terms: { year: number; term: number; academic: number; integral: number }[];
  /** from the student service centre application (the card's ids are 0 at KATU); empty until the student has one */
  specializationId?: number; groupName?: string;
  /** professionID in the KATU programme list (names: katu data by platonusID) */
  programme?: { platonusId: number; code: string; institute: string; level: string } | null;
  /** institute key Platonus implies: certificate (own 72-78 application) | programme | faculty (learned facultyID) */
  institute?: string; instituteSource?: '' | 'certificate' | 'programme' | 'faculty';
}
export interface TranscriptSubject {
  name: string; code: string; credits: number; ects: number; percentage: number | null; points: number | null;
  letter: string; traditional: string; retake: boolean; passed: boolean;
}
export interface TranscriptTerm { name: string; gpa: number; credits: number; sequence: number; subjects: TranscriptSubject[] }
export interface TranscriptCourse { number: number; name: string; gpa: number; terms: TranscriptTerm[] }
export interface Transcript {
  gpa: number; creditsTotal: number; creditsEarned: number; ectsEarned: number; ectsTotal: number; currentCourse: number; courses: TranscriptCourse[];
}
export interface Exam {
  subject: string; code?: string; examiner: string; building: string; room: string; group: string; type: string; when: string;
  startsAt: string | null; durationMin: number; online: boolean; additional: boolean;
}
export interface Exams { year: number; term: number; exams: Exam[] }
export interface GradeGroup { code: string; teacher: string; weeks: Record<string, string>; tk1: string; tk2: string }
export interface GradeSubject {
  name: string; groups: GradeGroup[]; tk1: string; rk1: string; r1: string; tk2: string; rk2: string; r2: string; admission: string;
  finalControl: string; finalPercent: string; finalLetter: string; coursework: string; practice: string; research: string; columns: Record<string, string>;
}
export interface TermOption { value: string; label: string; selected?: boolean }
export interface Gradebook { year: number; term: number; subjects: GradeSubject[]; /** the page's pickers (start years; terms 1, 2, -1, -2 = additional periods) */ years?: TermOption[]; terms?: TermOption[] }

/** the gradebook's year / term choices from Platonus' own pickers: numbers only, years newest first, terms 1, 2, then
    the additional periods; the current year/term is added when the page did not list it */
export function termChoices(g: Pick<Gradebook, 'year' | 'term' | 'years' | 'terms'>): { years: number[]; terms: number[] } {
  const nums = (o: TermOption[] | undefined, ok: (n: number) => boolean) =>
    [...new Set((o ?? []).map(x => Number(x.value)).filter(n => Number.isInteger(n) && ok(n)))];
  const years = nums(g.years, n => n >= 2000 && n <= 2100);
  if (g.year >= 2000 && !years.includes(g.year)) years.push(g.year);
  const terms = nums(g.terms, n => n === 1 || n === 2 || n === -1 || n === -2);
  if ([1, 2, -1, -2].includes(g.term) && !terms.includes(g.term)) terms.push(g.term);
  const order = (n: number) => (n > 0 ? n : 10 - n);
  return { years: years.sort((a, b) => b - a), terms: terms.sort((a, b) => order(a) - order(b)) };
}
export interface IupSubject { category: string; elective: boolean; code: string; name: string; credits: number; control: string; mark: string }
export interface IupPeriod { course: number; studyYear: string; period: number; term: number; additional: boolean; totalCredits: number; subjects: IupSubject[] }
export interface Iup { warnings: string[]; periods: IupPeriod[] }
export interface CalendarEvent { semester: string; section: string; name: string; kind: string; number?: number; raw: string; start?: string; end?: string; weeks?: number }
export interface PlatonusCalendar { title: string; yearFrom: number; yearTo: number; events: CalendarEvent[] }
export type CertState = 'pending' | 'ready' | 'failed' | 'unknown';
export interface CertApplication {
  id: number; serviceId: number; service: string; created: string; statusId: number; status: string; state: 'pending' | 'ready' | 'failed' | 'unknown';
  languages: number[]; certificate: boolean; downloadable: boolean;
  /** Platonus' planned ready date ("dd-mm-yyyy HH:MM"); "pdf" = download here, "office" = collect at ЦОО */
  plannedDate?: string; delivery?: 'pdf' | 'office' | 'unknown'; tier?: number; group?: string;
}

/** a ЦОО service as SIVA lists it (GET /api/me/platonus/services; backend live/services.go) */
export interface PltService {
  id: number; group: string; tier: number; name: { kk: string; ru: string; en: string }; purpose: { kk: string; ru: string; en: string };
  online: boolean; delivery: string; days: number; fields: string[] | null; verified: boolean; family?: string;
  /** scanned documents required: not filed through SIVA («құжатпен ЦОО-ға»); closed: Platonus' filing-period text */
  needsDocs?: boolean; closed?: string;
}

/** what a catalog item offers: the form (online; «бета» until the first real submit), a closed period, documents
    at ЦОО, or Platonus/ЦОО */
export function serviceState(s: PltService): 'online' | 'beta' | 'closed' | 'docs' | 'offline' {
  if (s.closed) return 'closed';
  if (s.needsDocs) return 'docs';
  if (!s.online) return 'offline';
  return s.verified ? 'online' : 'beta';
}
export interface PltServices { services: PltService[]; denied: { id: number; name: { kk: string; ru: string; en: string } }[]; platonusUrl: string; perDay: number }

export const SERVICE_GROUPS = ['general', 'social', 'military', 'study', 'contracts', 'applications', 'important'] as const;

/** the catalog for display: grouped in SERVICE_GROUPS order, the 72-78 family as one item */
export function groupServices(list: PltService[]): { group: string; items: PltService[] }[] {
  const seen = new Set<string>();
  const out: { group: string; items: PltService[] }[] = [];
  for (const g of SERVICE_GROUPS) {
    const items = list.filter(s => s.group === g && (!s.family || (!seen.has(s.family) && seen.add(s.family))));
    if (items.length) out.push({ group: g, items });
  }
  return out;
}

export interface Snap<T> { data: T; fetchedAt: string; semesterKey?: string }
export interface SyncState { dailyAt: string | null; semesterAt: string | null; semesterKey: string | null; status: string | null; error: string | null; running: boolean }
export interface PlatonusData {
  status: PlatonusLinkStatus;
  sync: SyncState;
  data: Partial<{ card: Snap<Card>; transcript: Snap<Transcript>; exams: Snap<Exams>; gradebook: Snap<Gradebook>; iup: Snap<Iup>; calendar: Snap<PlatonusCalendar>; applications: Snap<{ items: CertApplication[] }>; names: Snap<SubjectNames> }>;
  /** seconds between two manual refreshes */
  manualEvery: number;
}

/** the newest fetch time among the snapshots. The sync's own dates (dailyAt, semesterAt) are not data ages: a partial
    run moves them while a failed kind keeps its old snapshot, so each section shows its own snapshot's age. */
export function newestFetch(d: Pick<PlatonusData, 'data'>): string | null {
  const times = Object.values(d.data).map(s => s?.fetchedAt).filter((x): x is string => !!x);
  return times.length ? times.reduce((a, b) => (a > b ? a : b)) : null;
}

/* ---------- transcript ---------- */

export interface ShapedTerm {
  course: number; name: string; gpa: number; credits: number; sequence: number; subjects: TranscriptSubject[];
  /** no mark yet: the semester in progress (the first such term) or one still ahead */
  state: 'done' | 'current' | 'ahead';
}
export interface ShapedTranscript {
  gpa: number; creditsEarned: number; creditsTotal: number; ectsEarned: number; ectsTotal: number; currentCourse: number; terms: ShapedTerm[];
}

/** «дополнительный академический период N» (an empty extra period between two semesters) */
export const isExtraPeriod = (t: Pick<TranscriptTerm, 'name' | 'credits'>) =>
  t.credits === 0 && /(дополнит|қосымша|additional).*(академ|academ)/i.test(t.name);

const hasMark = (s: TranscriptSubject) => s.percentage != null;

/** terms by course then sequence, extra periods with 0 credits dropped; a term with GPA 0, credits and no marks is
    «current» (the first of them) or «ahead» (the following) */
export function shapeTranscript(t: Transcript | null | undefined): ShapedTranscript | null {
  if (!t) return null;
  const all: ShapedTerm[] = [];
  for (const c of t.courses ?? []) {
    for (const tm of c.terms ?? []) {
      if (isExtraPeriod(tm)) continue;
      all.push({ course: c.number, name: tm.name, gpa: tm.gpa, credits: tm.credits, sequence: tm.sequence, subjects: tm.subjects ?? [], state: 'done' });
    }
  }
  all.sort((a, b) => a.course - b.course || a.sequence - b.sequence);
  let seen = false;
  for (const tm of all) {
    if (tm.gpa === 0 && tm.credits > 0 && !tm.subjects.some(hasMark)) { tm.state = seen ? 'ahead' : 'current'; seen = true; }
  }
  return { gpa: t.gpa, creditsEarned: t.creditsEarned, creditsTotal: t.creditsTotal, ectsEarned: t.ectsEarned, ectsTotal: t.ectsTotal, currentCourse: t.currentCourse, terms: all };
}

/* ---------- calendar ---------- */

/** events that are not over on `today` (YYYY-MM-DD), the running ones first, then by start date; events whose date
    text was not understood are left out */
export function upcomingEvents(events: CalendarEvent[] | null | undefined, today: string, limit = 12): CalendarEvent[] {
  const list = (events ?? []).filter(e => e.start && (e.end || e.start) >= today);
  list.sort((a, b) => {
    const ar = (a.start as string) <= today ? 0 : 1, br = (b.start as string) <= today ? 0 : 1;
    return ar - br || (a.start as string).localeCompare(b.start as string) || (a.end ?? '').localeCompare(b.end ?? '');
  });
  return list.slice(0, limit);
}

/* ---------- GPA simulator ---------- */

/** the transcript as the simulator's input (lib/gpa-sim.ts Transcript): Platonus' own GPA and earned credits; the
    subject list only on request, because a GPA computed from letters differs a little from the official one */
export function transcriptForGpa(t: Transcript | null | undefined, opts: { subjects?: boolean } = {}):
  { gpa: number | null; credits: number; subjects?: { n: string; cr: number; l: string }[] } | null {
  if (!t) return null;
  const gpa = Number.isFinite(t.gpa) && t.gpa > 0 ? t.gpa : null;
  const credits = Number.isFinite(t.creditsEarned) && t.creditsEarned > 0 ? t.creditsEarned : 0;
  if (gpa == null && credits === 0) return null;
  const out: { gpa: number | null; credits: number; subjects?: { n: string; cr: number; l: string }[] } = { gpa, credits };
  if (opts.subjects) {
    const sh = shapeTranscript(t);
    out.subjects = (sh?.terms ?? []).filter(x => x.state === 'done').flatMap(x => x.subjects)
      .filter(s => s.percentage != null && s.credits > 0 && s.letter).map(s => ({ n: s.name, cr: s.credits, l: s.letter }));
  }
  return out;
}

/* ---------- misc ---------- */

export const CERT_LANGS = [{ id: 1, code: 'ru' }, { id: 2, code: 'kz' }, { id: 3, code: 'en' }] as const;
export type CertLang = (typeof CERT_LANGS)[number]['code'];
export const langCode = (id: number): CertLang | null => CERT_LANGS.find(l => l.id === id)?.code ?? null;

/** the card's GPA tiles that carry a number (a tile of 0 is a student without that GPA) */
export const gpaTiles = (c: Card | null | undefined): { key: 'academic' | 'integral' | 'scientific' | 'social'; v: number }[] =>
  c ? [{ key: 'academic', v: c.academicGpa }, { key: 'integral', v: c.integralGpa }, { key: 'scientific', v: c.scientificGpa }, { key: 'social', v: c.socialGpa }] : [];

/* ---------- AI chat action ---------- */

/** a certificate request the student has not confirmed yet (the form's state and the chat card's) */
export interface CertDraft { languages: CertLang[]; orgName: string; regionQuery: string; regionId: number; regionName: string; /** the region's ru / kz names when the lookup gave them (Platonus wants all three) */ regionNameRu?: string; regionNameKz?: string; /** institute key the certificate is issued by (shown, not sent) */ institute?: string;
  /** another ЦОО service (0/absent = «справка по месту требования»), its reason text, the tier-2 second confirmation;
      noRegion: the service has no region/organisation block */
  serviceId?: number; reason?: string; confirmImportant?: boolean; noRegion?: boolean;
  /** «Өтініш мәтінімен таныстым және толық келісемін»: Platonus requires `agreement` on submit (since 2026-11) */
  agree?: boolean }
export const emptyCertDraft = (): CertDraft => ({ languages: [], orgName: '', regionQuery: '', regionId: 0, regionName: '' });

const text = (v: unknown, max: number) => (typeof v === 'string' ? v.replace(/[\u0000-\u001f\u007f]/g, ' ').replace(/\s+/g, ' ').trim().slice(0, max) : '');

/** the `action` of a POST /api/chat answer: {type: "platonus_certificate", draft: {languages, orgName, regionQuery…}} → the
    draft, else null. Languages come as ids (1 ru, 2 kz, 3 en) or codes; unknown ones are dropped. Never submits anything. */
export function parseCertAction(action: unknown): CertDraft | null {
  if (!action || typeof action !== 'object') return null;
  const a = action as { type?: unknown; draft?: unknown };
  if (a.type !== 'platonus_certificate' || !a.draft || typeof a.draft !== 'object') return null;
  const d = a.draft as Record<string, unknown>;
  const langs: CertLang[] = [];
  for (const x of Array.isArray(d.languages) ? d.languages : []) {
    const code = typeof x === 'number' ? langCode(x) : typeof x === 'string' ? (x.toLowerCase() === 'kk' ? 'kz' : (CERT_LANGS.find(l => l.code === x.toLowerCase())?.code ?? null)) : null;
    if (code && !langs.includes(code)) langs.push(code);
  }
  const id = typeof d.regionCatoID === 'number' && Number.isInteger(d.regionCatoID) && d.regionCatoID > 0 ? d.regionCatoID : 0;
  return { languages: langs, orgName: text(d.orgName, 200), regionQuery: text(d.regionQuery ?? d.region, 60), regionId: id, regionName: text(d.regionName, 200), ...(text(d.institute, 40) ? { institute: text(d.institute, 40) } : {}) };
}

/** the draft can be confirmed: where it goes, at least one language and a chosen region */
export const certDraftReady = (d: CertDraft) => d.languages.length > 0 && (d.noRegion || (d.orgName.length > 0 && d.regionId > 0));

/** the POST /api/me/platonus/certificates body of a confirmed draft */
export const certBody = (d: CertDraft) => ({
  languages: d.languages,
  ...(d.noRegion ? {} : { orgName: d.orgName, regionCatoID: d.regionId, regionName: d.regionName, ...(d.regionNameRu ? { regionNameRu: d.regionNameRu } : {}), ...(d.regionNameKz ? { regionNameKz: d.regionNameKz } : {}) }),
  ...(d.serviceId ? { serviceId: d.serviceId } : {}),
  ...(d.reason?.trim() ? { reason: d.reason.trim() } : {}),
  ...(d.confirmImportant ? { confirmImportant: true } : {}),
  ...(d.agree ? { agree: true } : {}),
  confirm: true as const,
});

/* ---------- profile autofill ---------- */

/** what the server learned from Platonus (users.course, users.faculty = institute key, users.speciality = programme code,
    users.name from the student card) put into the device profile, only where the device field is empty: a later «account
    sync» then cannot overwrite it with blanks, and nothing the student typed is replaced. null = nothing to do */
export interface PlatonusFacts { course: number | null; faculty: string | null; speciality?: string | null; name?: string | null }
export function profileFill(
  p: { name?: string; course: number; institute?: string; programme?: string; spec: string },
  u: PlatonusFacts | null | undefined,
  knownInstitute: (key: string) => boolean, specOf: (institute: string, programme?: string) => string,
  knownProgramme: (code: string) => boolean = () => false,
): { course?: number; institute?: string; programme?: string; spec?: string; name?: string } | null {
  if (!u) return null;
  const out: { course?: number; institute?: string; programme?: string; spec?: string; name?: string } = {};
  if (!(p.course > 0) && u.course != null && u.course >= 1 && u.course <= 8) out.course = u.course;
  const inst = p.institute || (u.faculty && knownInstitute(u.faculty) ? u.faculty : '');
  if (!p.institute && inst) out.institute = inst;
  if (inst && !p.programme && u.speciality && knownProgramme(u.speciality)) out.programme = u.speciality;
  if (inst && !p.spec && (out.institute || out.programme)) out.spec = specOf(inst, out.programme ?? p.programme);
  const nm = (u.name ?? '').replace(/\s+/g, ' ').trim();
  if (!(p.name ?? '').trim() && nm) out.name = nm.slice(0, 80);
  return Object.keys(out).length ? out : null;
}

/** does the device profile already say the two things onboarding asks about (course and institute)? */
export const profileKnown = (p: { course: number; institute?: string }) => p.course > 0 && !!p.institute;

/** the text of a failed certificate request: the server's message, plus Platonus's own words when it sent them
    (platonus_rejected, platonus_open_application: `platonusMessage` in the error body) */
export function certErrorText(message: string, detail: Record<string, unknown> | undefined): string {
  const pm = typeof detail?.platonusMessage === 'string' ? detail.platonusMessage.trim().slice(0, 300) : '';
  return pm && !message.includes(pm) ? `${message} Platonus: «${pm}»` : message;
}

/** A named application can be followed. Its state still determines whether submission has been confirmed. */
export function certAcceptedId(r: { application?: { id?: number } | null; applicationId?: number; state?: string } | null | undefined): number | null {
  if (!r || typeof r !== 'object') return null;
  if (r.state !== 'ready' && r.state !== 'pending' && r.state !== 'unknown' && r.state !== 'failed') return null;
  const id = r.application?.id ?? r.applicationId;
  return typeof id === 'number' && Number.isInteger(id) && id > 0 ? id : null;
}

/* ---------- subject names in the interface language ---------- */

/** subject names by code in kk/ru/en (the transcript in the three Platonus languages) and the Russian name -> code map
    of the pages without a code (the JSP gradebook, IUP); backend live/view.go Names */
export interface SubjectNames { byCode: Record<string, { kk?: string; ru?: string; en?: string; codeKk?: string; codeRu?: string; codeEn?: string; shortKk?: string; shortRu?: string; shortEn?: string }>; byName: Record<string, string> }

/** the backend's NameKey: collapsed whitespace, lower case, ё as е */
export const nameKey = (s: string) => s.trim().split(/\s+/).join(' ').toLowerCase().replace(/ё/g, 'е');

/** a subject name for display: stream / group / code parts in parentheses go to `codes`, whitespace collapsed
    («Философия (PHIL-201-L)» -> «Философия», [PHIL-201-L]); words in parentheses stay («Иностранный язык (английский)») */
export function cleanSubjectName(raw: string): { name: string; codes: string[] } {
  const codes: string[] = [];
  const name = (raw || '').replace(/\s*\(([^()]*)\)/g, (all, inner: string) => {
    const t = inner.trim();
    if (t && /\d/.test(t) && !/[а-яәғқңөұүһі]{4,}/i.test(t)) { codes.push(t); return ''; }
    if (t && /^[A-Z0-9][A-Z0-9 ._/-]*$/.test(t)) { codes.push(t); return ''; }
    return all;
  }).split(/\s+/).join(' ').trim();
  return { name: name || (raw || '').trim(), codes };
}

/** the subject's name in `lang`: requested -> ru -> kk -> the raw name (cleaned); the code from the row, else the
    Russian name map, else a code found in the raw name */
export function subjectTitle(names: SubjectNames | null | undefined, raw: string, code: string | undefined, lang: 'kk' | 'ru' | 'en'): { title: string; code: string } {
  const clean = cleanSubjectName(raw);
  const c = (code || '').trim() || names?.byName?.[nameKey(raw)] || names?.byName?.[nameKey(clean.name)] || '';
  const t = c ? names?.byCode?.[c] : undefined;
  const picked = t ? (t[lang] || t.ru || t.kk || '') : '';
  // Platonus localises the code too: show it in the requested language (same fallback chain), keyed by the ru code
  const lc = t ? ((lang === 'kk' ? t.codeKk : lang === 'en' ? t.codeEn : t.codeRu) || t.codeRu || t.codeKk || '') : '';
  return { title: picked ? cleanSubjectName(picked).name : clean.name, code: lc || c || clean.codes[0] || '' };
}

/** the generated short name of a subject (backend live/shortnames.go) in the language its title came from, empty when
    there is none or it equals the title; `key` identifies the subject for the student's own short name on this device
    (the Russian code, else the normalised raw name) */
export function subjectShort(names: SubjectNames | null | undefined, raw: string, code: string | undefined, lang: 'kk' | 'ru' | 'en'): { short: string; key: string } {
  const clean = cleanSubjectName(raw);
  const c = (code || '').trim() || names?.byName?.[nameKey(raw)] || names?.byName?.[nameKey(clean.name)] || '';
  const t = c ? names?.byCode?.[c] : undefined;
  const from = t ? (lang === 'kk' && t.kk ? 'kk' : lang === 'en' && t.en ? 'en' : t.ru ? 'ru' : t.kk ? 'kk' : null) : null;
  const s = t && from ? (from === 'kk' ? t.shortKk : from === 'ru' ? t.shortRu : t.shortEn) ?? '' : '';
  const short = cleanSubjectName(s).name;
  const title = subjectTitle(names, raw, code, lang).title;
  return { short: short && short !== title ? short : '', key: c || nameKey(clean.name) };
}
