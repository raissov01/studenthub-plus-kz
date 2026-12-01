/* Platonus data screen: transcript shaping, upcoming calendar events, chat action parsing, the GPA simulator adapter.
   Run: npx tsx --test src/lib/platonus-view.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { newestFetch, certAcceptedId, certBody, certErrorText, cleanSubjectName, groupServices, serviceState, nameKey, subjectTitle, termChoices, certDraftReady, emptyCertDraft, gpaTiles, isExtraPeriod, parseCertAction, shapeTranscript, transcriptForGpa, upcomingEvents, type CalendarEvent, type Transcript, type TranscriptSubject } from './platonus-view';
import { fromTranscript } from './gpa-sim';

const sub = (name: string, credits: number, percentage: number | null, letter = 'B'): TranscriptSubject =>
  ({ name, code: '', credits, ects: credits, percentage, points: null, letter, traditional: '', retake: false, passed: false });
const term = (name: string, sequence: number, gpa: number, credits: number, subjects: TranscriptSubject[] = []) => ({ name, gpa, credits, sequence, subjects });

/* the shape of a real KATU transcript: sequences restart in every course, extra periods carry 0 credits */
const TRANSCRIPT: Transcript = {
  gpa: 3.1, creditsTotal: 60, creditsEarned: 60, ectsEarned: 60, ectsTotal: 120, currentCourse: 2,
  courses: [
    { number: 2, name: '2 Курс', gpa: 0, terms: [
      term('дополнительный академический период 4', 2.5, 0, 0),
      term('Академический период 4', 2, 0, 30, [sub('Базы данных', 5, null, 'F')]),
      term('дополнительный академический период 3', 1.5, 0, 0),
      term('Академический период 3', 1, 0, 28, [sub('Философия', 5, null, 'F'), sub('Физкультура', 2, null, 'F')]),
    ] },
    { number: 1, name: '1 Курс', gpa: 3.35, terms: [
      term('Академический период 2', 2, 3.17, 28, [sub('Физкультура', 2, 83, 'B')]),
      term('дополнительный академический период 1', 1.5, 0, 0),
      term('Академический период 1', 1, 3.54, 30, [sub('Алгоритмы', 4, 80, 'B'), sub('ИКТ', 5, 69, 'B')]),
    ] },
  ],
};

test('transcript: terms by course then sequence, empty extra periods hidden', () => {
  const t = shapeTranscript(TRANSCRIPT);
  assert.ok(t);
  assert.deepEqual(t.terms.map(x => x.name), ['Академический период 1', 'Академический период 2', 'Академический период 3', 'Академический период 4']);
  assert.deepEqual(t.terms.map(x => x.course), [1, 1, 2, 2]);
  assert.equal(t.gpa, 3.1);
  assert.equal(t.ectsTotal, 120);
});

test('transcript: the first term with GPA 0 and no marks is current, the next one is ahead', () => {
  const t = shapeTranscript(TRANSCRIPT);
  assert.deepEqual(t?.terms.map(x => x.state), ['done', 'done', 'current', 'ahead']);
});

test('transcript: a term with marks is never current even when its GPA is 0', () => {
  const x: Transcript = { ...TRANSCRIPT, courses: [{ number: 1, name: '', gpa: 0, terms: [term('Академический период 1', 1, 0, 5, [sub('A', 5, 40, 'F')])] }] };
  assert.equal(shapeTranscript(x)?.terms[0].state, 'done');
});

test('extra period: only the empty one (0 credits) is hidden; Kazakh and English names count', () => {
  assert.equal(isExtraPeriod({ name: 'дополнительный академический период 2', credits: 0 }), true);
  assert.equal(isExtraPeriod({ name: 'Қосымша академиялық кезең 1', credits: 0 }), true);
  assert.equal(isExtraPeriod({ name: 'Additional academic period 1', credits: 0 }), true);
  assert.equal(isExtraPeriod({ name: 'дополнительный академический период 2', credits: 3 }), false);
  assert.equal(isExtraPeriod({ name: 'Академический период 2', credits: 0 }), false);
  assert.equal(shapeTranscript(null), null);
  assert.deepEqual(shapeTranscript({ ...TRANSCRIPT, courses: [] })?.terms, []);
});

const ev = (name: string, start?: string, end?: string): CalendarEvent => ({ semester: 's', section: '', name, kind: 'other', raw: '', start, end });

test('calendar: upcoming = not over yet; running first, then by start; undated left out', () => {
  const list = [
    ev('past', '2026-09-01', '2026-09-05'),
    ev('later', '2026-12-14', '2026-12-25'),
    ev('running', '2026-09-01', '2026-12-11'),
    ev('today', '2026-11-23', '2026-11-23'),
    ev('soon', '2026-12-07', '2026-12-11'),
    ev('undated'),
  ];
  assert.deepEqual(upcomingEvents(list, '2026-11-23').map(e => e.name), ['running', 'today', 'soon', 'later']);
  assert.deepEqual(upcomingEvents(list, '2026-12-12').map(e => e.name), ['later']);
  assert.deepEqual(upcomingEvents(list, '2027-01-01'), []);
  assert.deepEqual(upcomingEvents(list, '2026-11-23', 2).map(e => e.name), ['running', 'today']);
  assert.deepEqual(upcomingEvents(undefined, '2026-11-23'), []);
});

test('chat action: a certificate draft in ids or codes, junk dropped', () => {
  const d = parseCertAction({ type: 'platonus_certificate', draft: { languages: [2, 'ru', 'kk', 9, 'xx'], orgName: '  Банк   ЦентрКредит ', orgType: 3, regionQuery: 'Астана', institute: 'eng' } });
  assert.deepEqual(d, { languages: ['kz', 'ru'], orgName: 'Банк ЦентрКредит', regionQuery: 'Астана', regionId: 0, regionName: '', institute: 'eng' });
  assert.equal(certDraftReady(d!), false, 'no region chosen yet');
  const ok = parseCertAction({ type: 'platonus_certificate', draft: { languages: ['en'], orgName: 'X', regionCatoID: 1889, regionName: 'г.Астана' } });
  assert.equal(certDraftReady(ok!), true);
  assert.deepEqual(certBody(ok!), { languages: ['en'], orgName: 'X', regionCatoID: 1889, regionName: 'г.Астана', confirm: true });
  assert.deepEqual(certBody({ ...ok!, regionNameRu: '710000000 г.Астана', regionNameKz: '710000000 Астана қ.' }),
    { languages: ['en'], orgName: 'X', regionCatoID: 1889, regionName: 'г.Астана', regionNameRu: '710000000 г.Астана', regionNameKz: '710000000 Астана қ.', confirm: true });
  assert.equal(certDraftReady(emptyCertDraft()), false);
});

test('chat action: other types and malformed answers give null', () => {
  assert.equal(parseCertAction(undefined), null);
  assert.equal(parseCertAction('x'), null);
  assert.equal(parseCertAction({ type: 'other', draft: {} }), null);
  assert.equal(parseCertAction({ type: 'platonus_certificate' }), null);
  assert.equal(parseCertAction({ type: 'platonus_certificate', draft: { languages: 'kz', orgName: 5, regionCatoID: -3 } })?.regionId, 0);
});

test('transcriptForGpa: the official GPA and earned credits, subjects only on request', () => {
  assert.deepEqual(transcriptForGpa(TRANSCRIPT), { gpa: 3.1, credits: 60 });
  const withSubjects = transcriptForGpa(TRANSCRIPT, { subjects: true });
  assert.deepEqual(withSubjects?.subjects?.map(s => s.n), ['Алгоритмы', 'ИКТ', 'Физкультура'], 'only subjects with a mark in finished terms');
  assert.equal(transcriptForGpa(null), null);
  assert.equal(transcriptForGpa({ ...TRANSCRIPT, gpa: 0, creditsEarned: 0 }), null);
  assert.deepEqual(transcriptForGpa({ ...TRANSCRIPT, gpa: 0 }), { gpa: null, credits: 60 });
});

test('transcriptForGpa feeds fromTranscript (the simulator hook)', () => {
  const t = transcriptForGpa(TRANSCRIPT);
  assert.ok(t);
  const r = fromTranscript(t);
  assert.deepEqual(r.standing, { gpa: 3.1, credits: 60 });
  assert.equal(r.sim.usePast, false);
  const r2 = fromTranscript(transcriptForGpa(TRANSCRIPT, { subjects: true })!);
  assert.equal(r2.sim.usePast, true);
  assert.equal(r2.sim.past.length, 3);
});

test('gpaTiles: the four card GPAs, none without a card', () => {
  assert.deepEqual(gpaTiles(null), []);
  const c = { academicGpa: 3.1, integralGpa: 3.2, scientificGpa: 0, socialGpa: 4 } as Parameters<typeof gpaTiles>[0];
  assert.deepEqual(gpaTiles(c).map(t => `${t.key}:${t.v}`), ['academic:3.1', 'integral:3.2', 'scientific:0', 'social:4']);
});

test('profileFill: only empty device fields, only known institutes', async () => {
  const { profileFill } = await import('./platonus-view');
  const known = (k: string) => k === 'business', spec = () => 'it';
  assert.deepEqual(profileFill({ course: 0, spec: '' }, { course: 2, faculty: 'business' }, known, spec), { course: 2, institute: 'business', spec: 'it' });
  assert.equal(profileFill({ course: 3, institute: 'agro', spec: 'agro' }, { course: 2, faculty: 'business' }, known, spec), null, 'device values stay');
  assert.deepEqual(profileFill({ course: 0, institute: 'agro', spec: 'agro' }, { course: 2, faculty: 'business' }, known, spec), { course: 2 });
  assert.equal(profileFill({ course: 0, spec: '' }, { course: null, faculty: 'IT' }, known, spec), null);
  assert.equal(profileFill({ course: 0, spec: '' }, null, known, spec), null);
});

test('profileFill: programme and name from Platonus, never over what the student typed', async () => {
  const { profileFill, profileKnown } = await import('./platonus-view');
  const known = (k: string) => k === 'business', spec = (i: string, c?: string) => (c ? `it:${c}` : `s:${i}`), prog = (c: string) => c === 'B057';
  const u = { course: 2, faculty: 'business', speciality: 'B057', name: '  Аружан   Серікова ' };
  assert.deepEqual(profileFill({ name: '', course: 0, spec: '' }, u, known, spec, prog),
    { course: 2, institute: 'business', programme: 'B057', spec: 'it:B057', name: 'Аружан Серікова' });
  assert.equal(profileFill({ name: 'Айдос', course: 3, institute: 'business', programme: 'B058', spec: 'econ' }, u, known, spec, prog), null, 'typed values stay');
  assert.deepEqual(profileFill({ name: ' ', course: 3, institute: 'business', programme: 'B058', spec: 'econ' }, u, known, spec, prog), { name: 'Аружан Серікова' });
  assert.deepEqual(profileFill({ name: '', course: 0, spec: '' }, { ...u, speciality: 'ZZZ' }, known, spec, prog)?.programme, undefined, 'unknown programme code');
  assert.equal(profileKnown({ course: 2, institute: 'business' }), true);
  assert.equal(profileKnown({ course: 0, institute: 'business' }), false);
  assert.equal(profileKnown({ course: 2 }), false);
});

test('certificate errors show Platonus\'s own words once', () => {
  assert.equal(certErrorText('Platonus өтінішті қабылдамады.', { platonusMessage: 'У вас имеется невыполненная заявка' }),
    'Platonus өтінішті қабылдамады. Platonus: «У вас имеется невыполненная заявка»');
  assert.equal(certErrorText('Өтінім бар (статус: В работе).', {}), 'Өтінім бар (статус: В работе).');
  assert.equal(certErrorText('x', undefined), 'x');
});

test('certAcceptedId: «sent» only for a server answer that names the application', () => {
  assert.equal(certAcceptedId({ application: { id: 9 }, state: 'pending' }), 9);
  assert.equal(certAcceptedId({ application: { id: 9 }, state: 'ready' }), 9);
  assert.equal(certAcceptedId({ state: 'unknown', applicationId: 12 }), 12, '202 with applicationId');
  assert.equal(certAcceptedId({ application: { id: 5 }, state: 'failed' }), 5, 'a created application the university refused is still on the list');
  assert.equal(certAcceptedId({ state: 'unknown' }), null, 'no application id: nothing known to follow');
  assert.equal(certAcceptedId({ application: null, state: 'pending' }), null);
  assert.equal(certAcceptedId({ application: { id: 0 }, state: 'pending' }), null);
  assert.equal(certAcceptedId({ application: { id: 3 }, state: 'weird' }), null);
  assert.equal(certAcceptedId({ application: { id: 3 } }), null);
  assert.equal(certAcceptedId(null), null);
  assert.equal(certAcceptedId(undefined), null);
});

test('gradebook term picker: Platonus options as numbers, newest year first, additional periods last', () => {
  const opt = (value: string, label = value) => ({ value, label });
  assert.deepEqual(termChoices({ year: 2026, term: 1, years: [opt('2025', '2025 - 2026'), opt('2026', '2026 - 2027'), opt('x')], terms: [opt('-1'), opt('1'), opt('2'), opt('-2'), opt('7')] }),
    { years: [2026, 2025], terms: [1, 2, -1, -2] });
  // an old snapshot without pickers: the current term only
  assert.deepEqual(termChoices({ year: 2026, term: 2 }), { years: [2026], terms: [2] });
});

test('subject names: requested -> ru -> kk -> raw, code from the row or the Russian name, codes out of the name', () => {
  const names = { byCode: { 'MAT 1101': { kk: 'Математика (каз)', ru: 'Математика', en: 'Mathematics' }, 'FIL 2': { ru: 'Философия' }, 'KZ 1': { kk: 'Қазақ тілі' } },
    byName: { [nameKey('Математика')]: 'MAT 1101', [nameKey('Философия')]: 'FIL 2' } };
  assert.deepEqual(subjectTitle(names, 'Математика', 'MAT 1101', 'en'), { title: 'Mathematics', code: 'MAT 1101' });
  // the JSP gradebook has no code: the Russian name finds it (case, spaces, ё)
  assert.deepEqual(subjectTitle(names, '  МАТЕМАТИКА ', undefined, 'en'), { title: 'Mathematics', code: 'MAT 1101' });
  assert.equal(subjectTitle(names, 'Философия', undefined, 'kk').title, 'Философия'); // no kk: ru
  assert.equal(subjectTitle(names, 'x', 'KZ 1', 'en').title, 'Қазақ тілі'); // no en, no ru: kk
  assert.deepEqual(subjectTitle(names, 'Вероятность  и статистика (VSKN 112152-17-L)', undefined, 'kk'), { title: 'Вероятность и статистика', code: 'VSKN 112152-17-L' });
  assert.deepEqual(subjectTitle(null, 'Иностранный язык (английский)', undefined, 'ru'), { title: 'Иностранный язык (английский)', code: '' });
  // localised codes: the code line follows the language, lookup stays by the ru code
  const n2 = { byCode: { 'ASDP 1201': { kk: 'Алгоритм', ru: 'Алгоритмы', en: 'Algorithms', codeKk: 'ADKB 1201', codeRu: 'ASDP 1201', codeEn: 'ADSAP 1201' } }, byName: { [nameKey('Алгоритмы')]: 'ASDP 1201' } };
  assert.deepEqual(subjectTitle(n2, 'Алгоритмы', 'ASDP 1201', 'kk'), { title: 'Алгоритм', code: 'ADKB 1201' });
  assert.deepEqual(subjectTitle(n2, 'Алгоритмы', undefined, 'en'), { title: 'Algorithms', code: 'ADSAP 1201' });
  assert.deepEqual(subjectTitle(n2, 'Алгоритмы', undefined, 'ru'), { title: 'Алгоритмы', code: 'ASDP 1201' });
  assert.deepEqual(cleanSubjectName('Физика (PHYS-1-L) (ЛК)'), { name: 'Физика (ЛК)', codes: ['PHYS-1-L'] });
});

test('ЦОО catalog: groups in order, the 72-78 family once, unknown groups left out', () => {
  const s = (id: number, group: string, family?: string) => ({ id, group, tier: 1, name: { kk: '', ru: '', en: '' }, purpose: { kk: '', ru: '', en: '' }, online: false, delivery: 'unknown', days: 0, fields: null, verified: false, family });
  const g = groupServices([s(72, 'general', 'region'), s(73, 'general', 'region'), s(9, 'military'), s(10, 'general'), s(29, 'important'), s(1, 'study'), s(5, 'nope')]);
  assert.deepEqual(g.map(x => [x.group, x.items.map(i => i.id)]), [['general', [72, 10]], ['military', [9]], ['study', [1]], ['important', [29]]]);
});

test('ЦОО services: state per item, schema-driven readiness and body', () => {
  const base = { id: 36, group: 'contracts', tier: 1, name: { kk: '', ru: '', en: '' }, purpose: { kk: '', ru: '', en: '' }, online: true, delivery: 'pdf', days: 0, fields: ['languages'], verified: false };
  assert.equal(serviceState(base), 'beta');
  assert.equal(serviceState({ ...base, verified: true }), 'online');
  assert.equal(serviceState({ ...base, online: false, needsDocs: true }), 'docs');
  assert.equal(serviceState({ ...base, online: false, closed: 'Период подачи …' }), 'closed');
  assert.equal(serviceState({ ...base, online: false }), 'offline');
  const d = { ...emptyCertDraft(), languages: ['ru' as const], serviceId: 36, noRegion: true };
  assert.equal(certDraftReady(d), true); // no region block: languages are enough
  assert.deepEqual(certBody({ ...d, reason: '  для визы ', confirmImportant: true }), { languages: ['ru'], serviceId: 36, reason: 'для визы', confirmImportant: true, confirm: true });
  assert.equal(certDraftReady({ ...d, noRegion: false }), false);
});

test('newestFetch: the newest snapshot only; a sync date does not stand in for a failed kind', () => {
  const snap = (fetchedAt: string) => ({ data: {} as never, fetchedAt });
  assert.equal(newestFetch({ data: {} }), null);
  assert.equal(newestFetch({ data: { gradebook: snap('2026-09-01T10:00:00Z'), transcript: snap('2026-12-01T10:00:00Z') } }), '2026-12-01T10:00:00Z');
});
