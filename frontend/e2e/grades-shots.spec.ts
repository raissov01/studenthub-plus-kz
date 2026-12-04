/* Review screenshots of every «Бағалар» state for the first-time-student audit (docs/design/session-calc/README.md).
   Runs only when GRADES_SHOTS points at a folder; GRADES_TAG names the set («before» / «after»). kk 360 and 390.
     GRADES_SHOTS=../docs/design/session-calc/shots GRADES_TAG=after npx playwright test grades-shots --project=kk-360 --project=kk-390
   The second test («a real term on a phone») also runs in Russian: add --project=ru-390. Every shot asserts that the page
   does not scroll sideways. */
import type { Page } from '@playwright/test';
import { test, expect, onboard } from './fixtures';
import { config } from './content';

const SHOTS = process.env.GRADES_SHOTS || '';
const TAG = process.env.GRADES_TAG || 'shot';
test.skip(!SHOTS, 'GRADES_SHOTS not set');

const UNIS = [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }];
const user = (lang: string, linked: boolean) => ({ id: 903, telegramId: null, email: null, emailVerified: false, platonusLinked: linked, username: null, name: null, lang, role: 'student',
  university: 'Сейфуллин университеті', faculty: null, course: 1, city: null, consentAt: '2026-10-01T00:00:00Z', isAdult: true, createdAt: '2026-10-01T00:00:00Z', scopes: [], blocked: false });
const wk = (o: Record<number, string>) => Object.fromEntries(Array.from({ length: 15 }, (_, i) => [String(i + 1), o[i + 1] ?? '']));
const grp = (code: string, teacher: string, weeks: Record<number, string>) => ({ code, teacher, weeks: wk(weeks), tk1: '', tk2: '' });
const subj = (name: string, groups: unknown[], p: Record<string, string>) => ({ name, groups, tk1: '', rk1: '', r1: '', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {}, ...p });
const np = { 1: 'н.п.', 2: 'н.п.', 3: 'н.п.' };
/* a term in its 10th week: weeks 11–15 empty everywhere, nothing printed for the second half yet */
const MID = { 1: '80', 2: '75', 3: '90', 4: '85', 5: '70', 6: '80', 7: '90', 8: '75', 9: '80', 10: '70' };
const BOOK = {
  year: 2026, term: 1, subjects: [
    subj('Математика', [grp('MAT 1-L', 'Ахметова А.А.', { 3: '90', 7: '80', 10: '85' }), grp('MAT 2-P', 'Ахметова А.А.', MID), grp('MAT 3-SRSP', 'Ахметова А.А.', { 5: '85', 9: '90' })],
      { tk1: '82.3', rk1: '83', r1: '82.65' }),
    subj('Химия', [grp('CHE 1-L', 'Бекова Б.Б.', { 2: '40', 6: 'н', 9: '45' }), grp('CHE 2-Lab', 'Бекова Б.Б.', { 1: '50', 2: '40', 3: 'н', 4: '45', 5: '30', 6: '50', 7: '40', 8: '35', 9: '40', 10: 'н' }), grp('CHE 3-SRSP', 'Бекова Б.Б.', { 4: '50', 8: '40' })],
      { tk1: '38', rk1: '40', r1: '39' }),
    subj('Вероятность и статистика в компьютерных науках', [grp('VSKN 112152-17-L', 'Преподавателев А.А.', { ...np, 4: 'н', 5: '95', 6: '90', 7: '72' }), grp('VSKN 112152-23-SRSP', 'Преподавателев А.А.', { 4: 'н', 8: '45' })],
      { tk1: '80.0', rk1: '81', r1: '80.67', tk2: '21.08', admission: '80.67' }),
    subj('Физическая культура', [grp('PE-1-P', 'Петров П.П.', { 1: '100', 2: '100' })], { r1: '100', rk1: '100', rk2: '100', r2: '100', admission: '100', finalControl: '92', finalPercent: '96', finalLetter: 'A' }),
  ],
};
const sub = (name: string, credits: number, percentage: number | null, letter: string) => ({ name, code: '', credits, ects: credits, percentage, points: null, letter, traditional: '', retake: false, passed: false });
const SNAP = '2026-11-23T05:00:00Z';
const DATA = (status: 'active' | 'expired', subjects = BOOK.subjects) => ({
  status, manualEvery: 600, sync: { dailyAt: SNAP, semesterAt: SNAP, semesterKey: '2026-1', status: 'ok', error: null, running: false },
  data: {
    card: { fetchedAt: SNAP, data: { studentId: 1, status: 'ok', course: 1, facultyId: 7, cafedraId: 31, professionId: 215, groupId: 5, academicGpa: 3.1, integralGpa: 2.9, scientificGpa: 0, socialGpa: 0, terms: [] } },
    transcript: { fetchedAt: SNAP, data: { gpa: 3.12, creditsTotal: 240, creditsEarned: 30, ectsEarned: 30, ectsTotal: 240, currentCourse: 1, courses: [
      { number: 1, name: '1 курс', gpa: 3.12, terms: [{ name: 'Академический период 1', gpa: 0, credits: 30, sequence: 1, subjects: [sub('Математика', 5, null, ''), sub('Химия', 5, null, '')] }] }] } },
    exams: { fetchedAt: SNAP, data: { year: 2026, term: 1, exams: [] } },
    gradebook: { fetchedAt: SNAP, data: { ...BOOK, subjects } },
    iup: { fetchedAt: SNAP, data: { warnings: [], periods: [] } },
    calendar: { fetchedAt: SNAP, data: { title: 't', yearFrom: 2026, yearTo: 2027, events: [
      { semester: 'Осенний', section: '', name: 'Рубежный контроль 2', kind: 'boundary', number: 2, raw: '', start: '2099-12-01', end: '2099-12-05' }] } },
    applications: { fetchedAt: SNAP, data: { items: [] } },
  } });

type State = 'guest' | 'none' | 'active' | 'expired' | 'empty';
async function mock(page: Page, lang: string, state: State, data?: unknown) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, platonusLogin: true, platonusConnect: true, platonusUniversities: UNIS } }));
  if (state === 'guest') { await page.route('**/api/me', r => r.fulfill({ json: { user: null, needsConsent: false } })); return; }
  const linked = state !== 'none';
  await page.route('**/api/me', r => r.fulfill({ json: { user: user(lang, linked), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', r => r.fulfill({ json: linked ? { connected: true, status: state === 'expired' ? 'expired' : 'active', university: 'kazatu', loginMask: '2***5', connectedAt: null, lastCheckedAt: null } : { connected: false, status: 'none' } }));
  await page.route('**/api/me/platonus/data', r => (linked ? r.fulfill({ json: data ?? DATA(state === 'expired' ? 'expired' : 'active', state === 'empty' ? [] : BOOK.subjects) }) : r.fulfill({ status: 404, json: { error: { code: 'not_connected' } } })));
  await page.route('**/api/me/platonus/certificates', r => r.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/subject-reviews**', r => r.fulfill({ json: { items: {}, reviews: [], mine: null } }));
}

/** the «skip to content» link shows up in a stitched full-page capture once focus lands on it: hidden for the shots only */
const shot = async (page: Page, name: string, w: number, full = true, lang = 'kk') => {
  await page.addStyleTag({ content: '.skip-link { display: none !important; }' });
  await page.screenshot({ path: `${SHOTS}/${TAG}-${lang === 'kk' ? '' : lang + '-'}${w}-${name}.png`, fullPage: full });
  const o = await page.evaluate(() => ({ client: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth }));
  expect.soft(o.scroll, `${name}: the page scrolls sideways`).toBeLessThanOrEqual(o.client);
};

test('grades: every state a first-year student meets', async ({ page, lang }, info) => {
  test.skip(lang !== 'kk', 'Kazakh only');
  test.setTimeout(180_000);
  const w = page.viewportSize()!.width;
  const go = async (state: State, path: string) => {
    await mock(page, lang, state);
    await page.goto(path);
    await page.waitForTimeout(900);
  };
  await mock(page, lang, 'active');
  await onboard(page, lang, '1');
  // 1. connected: the journal, top and full
  await go('active', '/grades');
  await expect(page.locator('#gradebook')).toBeVisible();
  await shot(page, '01-journal-top', w, false);
  await shot(page, '02-journal-full', w);
  // 2. the subject sheet
  await page.locator('.gb-card').first().click();
  await page.waitForTimeout(700);
  await shot(page, '03-subject-sheet', w, false);
  await page.keyboard.press('Escape');
  // 3. the explainer, when there is one
  const key = page.locator('#gbKey > summary');
  if (await key.count()) { await key.click(); await page.waitForTimeout(300); await shot(page, '04a-key-open', w, false); }
  const how = page.locator('#gbHow');
  if (await how.count()) { await how.click(); await page.waitForTimeout(700); await shot(page, '04-how-sheet', w, false); await page.keyboard.press('Escape'); }
  // 4. the session calculator: list, then a subject open
  await page.locator('#scOpen').click();
  await expect(page.locator('#sessCalc')).toBeVisible();
  await page.locator('#sessCalc').scrollIntoViewIfNeeded();
  await shot(page, '05-calc-list', w);
  await page.locator('.sc-card .sc-head').first().click();
  await page.waitForTimeout(300);
  await shot(page, '06-calc-subject', w);
  const chip = page.locator('.sc-card[data-open] [data-chip-avg="70"]');
  if (await chip.count()) { await chip.click(); await page.waitForTimeout(300); await shot(page, '07-calc-chip70', w); }
  // 5. own calculation, GPA, Platonus tab
  await page.goto('/grades');
  await page.waitForTimeout(800);
  const own = page.locator('#gradeOwn > summary');
  if (await own.count()) { await own.click(); await page.locator('#gradeOwn').scrollIntoViewIfNeeded(); await shot(page, '08-own-calc', w); }
  await go('active', '/gpa');
  await shot(page, '09-gpa', w);
  await go('active', '/grades?t=platonus');
  await shot(page, '10-platonus-tab', w);
  // 6. the other states
  await go('expired', '/grades');
  await shot(page, '11-expired', w);
  await go('empty', '/grades');
  await shot(page, '12-gradebook-empty', w);
  await go('none', '/grades');
  await shot(page, '13-not-connected', w);
  await go('guest', '/grades');
  await shot(page, '14-guest', w);
  void info;
});

/* ---------- a real first-year term: 9 subjects, long Russian names, three groups each, 15 weeks ---------- */
const days = (pattern: string[]) => Object.fromEntries(pattern.map((v, i) => [i + 1, v]).filter(([, v]) => v !== ''));
/** a week strip from a compact pattern: «-» empty, «np» н.п., «n» н, a number */
const pat = (s: string) => days(s.split(' ').map(x => (x === '-' ? '' : x === 'np' ? 'н.п.' : x === 'n' ? 'н' : x)));
const three = (code: string, t1: string, t2: string, kind2: 'P' | 'Lab', l: string, p: string, srsp: string) => [
  grp(`${code}-11-L`, t1, pat(l)), grp(`${code}-32-${kind2}`, t2, pat(p)), grp(`${code}-17-SRSP`, t1, pat(srsp))];
const LONG = [
  subj('Современная история Казахстана', three('SIK 110012', 'Жумабекова Г.Т.', 'Касымов Е.Б.', 'P',
    'np 85 90 n 88 90 85 np 80 85 90 - 88 90 85', '90 85 95 90 n 85 90 95 90 85 90 95 90 85 90', 'np np 90 90 95 np 90 np 85 90 95 np 90 90 95'),
    { tk1: '88.4', rk1: '88', r1: '88.2', tk2: '87.9', rk2: '88', r2: '87.95', admission: '88.08', finalControl: '91', finalPercent: '89.2', finalLetter: 'B+' }),
  subj('Информационно-коммуникационные технологии (на английском языке)', three('IKT 110103', 'Смагулов Н.А.', 'Лабораторов Д.С.', 'Lab',
    'np 70 75 70 np 65 70 75 np 70 75 - 70 - -', '60 65 n 70 55 60 65 70 n 65 70 60 - - -', 'np np 70 np 75 70 np 65 70 np 75 - - - -'),
    { tk1: '66.5', rk1: '67', r1: '66.75', tk2: '68.1', rk2: '68', r2: '68.05', admission: '67.4' }),
  subj('Иностранный язык (английский) уровень B1', [grp('IYa 110021-05-P', 'Brown J.', pat('95 90 95 100 95 90 95 100 95 90 95 100 95 90 95'))],
    { tk1: '94.3', rk1: '94', r1: '94.15', tk2: '95', rk2: '95', r2: '95', admission: '94.58', finalControl: '96', finalPercent: '95.1', finalLetter: 'A' }),
  subj('Высшая математика (линейная алгебра и математический анализ)', three('VM 110204', 'Ахметова А.А.', 'Ахметова А.А.', 'P',
    'np 45 50 n 40 55 50 np 45 n 50 - - - -', '40 n 45 50 n 40 45 50 n 45 40 - - - -', 'np np 50 np 45 n np 40 50 np 45 - - - -'),
    { tk1: '45.2', rk1: '45', r1: '45.1', tk2: '44.8', rk2: '45', r2: '44.9', admission: '45' }),
  subj('Химия', three('CHE 110305', 'Бекова Б.Б.', 'Бекова Б.Б.', 'Lab',
    'np 60 55 60 np 55 60 50 np 55 60 - - - -', '55 50 n 60 55 50 55 n 60 55 50 - - - -', 'np np 55 np 60 55 np 50 55 np 60 - - - -'),
    { tk1: '56.3', rk1: '56', r1: '56.15', tk2: '55.7', rk2: '56', r2: '55.85', admission: '56' }),
  subj('Казахский (русский) язык', [grp('KRYa 110001-08-P', 'Нурланова А.К.', pat('80 85 80 n 85 80 85 80 85 80 85 - - - -'))],
    { tk1: '82', rk1: '82', r1: '82', tk2: '83', rk2: '83', r2: '83', admission: '82.5' }),
  subj('Физическая культура', [grp('FK 110002-21-P', 'Петров П.П.', pat('100 100 100 100 100 100 100 100 100 100 100 100 100 100 100'))],
    { tk1: '100', rk1: '100', r1: '100', tk2: '100', rk2: '100', r2: '100', admission: '100', finalControl: 'зачет', finalPercent: '100', finalLetter: 'A' }),
  subj('Модуль социально-политических знаний (социология, политология)', three('MSPZ 110013', 'Серикова Л.М.', 'Серикова Л.М.', 'P',
    'np 75 80 np 75 80 75 np 80 75 - - - - -', '75 80 75 80 75 n 80 75 80 75 - - - - -', 'np np 80 np 75 80 np 75 80 np - - - - -'),
    { tk1: '77.1', rk1: '77', r1: '77.05', admission: '' }),
  subj('Основы экономики, предпринимательства, лидерства и инноваций', three('OEPLI 110014', 'Даулетов Р.Р.', 'Даулетов Р.Р.', 'P',
    'np 30 n 35 np 40 n np 30 n - - - - -', 'n 35 30 n 40 30 n 35 n 30 - - - - -', 'np np n np 35 n np 30 n np - - - - -'),
    { tk1: '31.5', rk1: '31', r1: '31.25' }),
  // the review's scenarios: the card must say what the open sheet says
  //   Р2 is fine but the admission rating (20 + 75) / 2 = 47.5 is below 50 → not admitted
  subj('Физика', [grp('FIZ 110401-11-L', 'Оспанов К.К.', pat('20 20 n 20 20 20 20 75 75 75 75 75 75 75 75'))],
    { tk1: '20', rk1: '20', r1: '20', tk2: '75', rk2: '75', r2: '75' }),
  //   Р2 is low but the admission rating (80 + 44.9) / 2 = 62.45 is enough → admitted
  subj('Философия', [grp('FIL 110402-11-L', 'Абенова Ж.Ж.', pat('80 80 80 80 80 80 80 45 45 45 n 45 45 45 45'))],
    { tk1: '80', rk1: '80', r1: '80', tk2: '44.9', rk2: '44.9', r2: '44.9' }),
  //   a failed pass/fail subject: «незачет» must not read as a pass
  subj('Учебная практика', [grp('UP 110403-21-P', 'Нуриев Т.Т.', pat('60 60 60 60 60 60 60 60 60 60 60 60 60 60 60'))],
    { tk1: '60', rk1: '60', r1: '60', tk2: '60', rk2: '60', r2: '60', admission: '60', finalControl: 'незачет' }),
  //   a finished subject with C-: «Өтті», not «Шекте»
  subj('Экология и устойчивое развитие', [grp('EUR 110404-11-L', 'Иманова С.С.', pat('60 60 60 60 60 60 60 62 62 62 62 62 62 62 62'))],
    { tk1: '60', rk1: '60', r1: '60', tk2: '62', rk2: '62', r2: '62', admission: '61', finalControl: '63', finalPercent: '61.8', finalLetter: 'C-' }),
];
const opt = (value: string, label: string, selected = false) => ({ value, label, selected });
const FULL = { ...BOOK, subjects: LONG, years: [opt('2026', '2026 - 2027', true)], terms: [opt('1', '1', true), opt('2', '2'), opt('-1', 'Доп 1')] };
const FULL_DATA = (() => { const d = DATA('active', LONG); return { ...d, data: { ...d.data, gradebook: { fetchedAt: SNAP, data: FULL } } }; })();
/** a manual sheet (no Platonus): what the device keeps in AppState.scores; the `pl` rows came from an earlier Platonus sync */
const SCORES = [
  { subject: 'c-hist', name: 'История Казахстана', rk1: 85, rk2: 90, exam: null, retake: null, absences: 1, absenceLimit: null, updated: 1, source: 'self' },
  { subject: 'c-math', name: 'Высшая математика (линейная алгебра и математический анализ)', rk1: 45, rk2: null, exam: null, retake: null, absences: 4, absenceLimit: 5, updated: 1, source: 'self' },
  { subject: 'c-eng', name: 'Иностранный язык', rk1: 94, rk2: 95, exam: 96, retake: null, absences: 0, absenceLimit: null, updated: 1, source: 'self', pl: { rk1: 94, rk2: 95, exam: 96 } },
  { subject: 'c-chem', name: 'Химия', rk1: 40, rk2: 45, exam: null, retake: null, absences: 2, absenceLimit: null, updated: 1, source: 'self', pl: { rk1: 40, rk2: 45, exam: null } },
];
async function seedScores(page: Page) {
  await page.evaluate(list => { const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}'); s.scores = list; localStorage.setItem('studenthub.v1', JSON.stringify(s)); }, SCORES);
}

test('grades: a real term on a phone (full term, subject, picker, manual sheet, Platonus switched off)', async ({ page, lang }) => {
  test.setTimeout(240_000);
  // a common phone screen: 360×780 / 390×780, so «the first card on the first screen» is checked on the short one
  await page.setViewportSize({ width: page.viewportSize()!.width, height: 780 });
  const w = page.viewportSize()!.width;
  const go = async (state: State, path: string, data?: unknown) => { await mock(page, lang, state, data); await page.goto(path); await page.waitForTimeout(900); };
  await mock(page, lang, 'active', FULL_DATA);
  await onboard(page, lang, '1');
  // 1. the end of a term: 13 subjects, some with the exam in, some waiting, some at risk
  await go('active', '/grades', FULL_DATA);
  await expect(page.locator('#gradebook')).toBeVisible();
  // the first subject card (name, number, status, sentence) is whole on the first screen, above the tab bar
  const first = await page.evaluate(() => {
    const head = document.querySelector('.gb-card .gb-head')!.getBoundingClientRect();
    const bar = document.querySelector('.tabbar')?.getBoundingClientRect();
    return { bottom: head.bottom, limit: bar ? bar.top : window.innerHeight };
  });
  expect.soft(first.bottom, 'the first subject card is cut by the first screen').toBeLessThanOrEqual(first.limit);
  await shot(page, '20-term-top', w, false, lang);
  await shot(page, '21-term-full', w, true, lang);
  // 2. the term picker
  await page.locator('#gbTerm').scrollIntoViewIfNeeded();
  await shot(page, '22-term-picker', w, false, lang);
  // 3. one subject opened (the one at risk: three groups, many «н»)
  await page.locator('.gb-card[data-subject^="Высшая"]').click();
  await page.waitForTimeout(700);
  await shot(page, '23-subject-open', w, false, lang);
  const sheet = page.getByRole('dialog');
  if (await sheet.count()) {
    await sheet.evaluate(el => { const sc = [el, ...el.querySelectorAll('*')].find(x => x.scrollHeight > x.clientHeight + 20); if (sc) sc.scrollTop = sc.scrollHeight / 2; });
    await page.waitForTimeout(300);
    await shot(page, '24-subject-open-weeks', w, false, lang);
  }
  await page.keyboard.press('Escape');
  // 3b. the review's scenarios: the card and its open sheet say the same number, status and sentence
  for (const [name, file, status] of [['Физика', '23a-adm-below', 'risk'], ['Философия', '23b-adm-ok', 'edge'], ['Учебная', '23c-nezachet', 'risk'], ['Экология', '23d-finished-c', 'passed']] as const) {
    const card = page.locator(`.gb-card[data-subject^="${name}"]`);
    await card.scrollIntoViewIfNeeded();
    await expect(card).toHaveAttribute('data-status', status);
    const said = { why: (await card.locator('.gb-head > .gb-why').first().innerText()).trim(), st: (await card.locator('.gb-status').innerText()).trim(), n: ((await card.locator('.gb-res').textContent()) ?? '').trim() };
    await shot(page, `${file}-card`, w, false, lang);
    await card.click();
    const dlg = page.getByRole('dialog');
    await expect(dlg.locator('#gbStatus')).toHaveText(said.why);
    await expect(dlg.locator('.gb-status')).toHaveText(said.st);
    await expect(dlg.locator('.gb-res')).toHaveText(said.n);
    await page.waitForTimeout(400);
    await shot(page, `${file}-sheet`, w, false, lang);
    await page.keyboard.press('Escape');
    await expect(dlg).toHaveCount(0);
  }
  // 4. mid-term (weeks 11–15 empty), the earlier set
  await go('active', '/grades');
  await shot(page, '25-midterm', w, true, lang);
  // 5. the manual sheet: no Platonus at all, scores on the device
  await seedScores(page);
  await go('none', '/grades');
  await shot(page, '26-manual-list', w, true, lang);
  await go('none', '/grades?id=c-hist');
  await shot(page, '27-manual-subject', w, true, lang);
  // 6. Platonus linked, but the server has the Platonus switches off (prod now: FEATURE_PLATONUS_LOGIN/IMPORT=false):
  //    /api/config says platonusConnect:false, /api/me/platonus* answer 404; the device still has the earlier synced rows
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, platonusLogin: false, platonusConnect: false, platonusUniversities: [] } }));
  await page.route('**/api/me/platonus**', r => r.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'Not found' } } }));
  await page.route('**/api/me', r => r.fulfill({ json: { user: user(lang, true), needsConsent: false, inboxUnread: 0 } }));
  await page.goto('/grades');
  await page.waitForTimeout(900);
  await shot(page, '28-platonus-off', w, true, lang);
  // 7. empty: Platonus connected, nothing in the gradebook yet
  await go('empty', '/grades');
  await shot(page, '29-empty', w, true, lang);
});
