/* Review screenshots of every «Бағалар» state for the first-time-student audit (docs/design/session-calc/README.md).
   Runs only when GRADES_SHOTS points at a folder; GRADES_TAG names the set («before» / «after»). kk 360 and 390.
     GRADES_SHOTS=../docs/design/session-calc/shots GRADES_TAG=after npx playwright test grades-shots --project=kk-360 --project=kk-390 */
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
async function mock(page: Page, lang: string, state: State) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, platonusLogin: true, platonusConnect: true, platonusUniversities: UNIS } }));
  if (state === 'guest') { await page.route('**/api/me', r => r.fulfill({ json: { user: null, needsConsent: false } })); return; }
  const linked = state !== 'none';
  await page.route('**/api/me', r => r.fulfill({ json: { user: user(lang, linked), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', r => r.fulfill({ json: linked ? { connected: true, status: state === 'expired' ? 'expired' : 'active', university: 'kazatu', loginMask: '2***5', connectedAt: null, lastCheckedAt: null } : { connected: false, status: 'none' } }));
  await page.route('**/api/me/platonus/data', r => (linked ? r.fulfill({ json: DATA(state === 'expired' ? 'expired' : 'active', state === 'empty' ? [] : BOOK.subjects) }) : r.fulfill({ status: 404, json: { error: { code: 'not_connected' } } })));
  await page.route('**/api/me/platonus/certificates', r => r.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
  await page.route('**/api/subject-reviews**', r => r.fulfill({ json: { items: {}, reviews: [], mine: null } }));
}

/** the «skip to content» link shows up in a stitched full-page capture once focus lands on it: hidden for the shots only */
const shot = async (page: Page, name: string, w: number, full = true) => {
  await page.addStyleTag({ content: '.skip-link { display: none !important; }' });
  await page.screenshot({ path: `${SHOTS}/${TAG}-${w}-${name}.png`, fullPage: full });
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
