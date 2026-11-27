/* The Platonus gradebook on «Бағалар» and in the Platonus tab: cards on a phone, a full table on a laptop, the detail
   sheet with «емтиханнан қанша керек». Mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';

const SHOTS = '/tmp/claude-1000/-home-midoriya/85bf25cd-a8eb-49a4-adab-5af0c6d3e262/scratchpad/ia';
const UNIS = [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }];
const user = (lang: string) => ({ id: 902, telegramId: null, email: null, emailVerified: false, platonusLinked: true, username: null, name: null, lang, role: 'student',
  university: 'Сейфуллин университеті', faculty: null, course: null, city: null, consentAt: '2026-10-01T00:00:00Z', isAdult: true, createdAt: '2026-10-01T00:00:00Z', scopes: [], blocked: false });
const wk = (o: Record<number, string>) => Object.fromEntries(Array.from({ length: 15 }, (_, i) => [String(i + 1), o[i + 1] ?? '']));
const grp = (code: string, teacher: string, weeks: Record<number, string>) => ({ code, teacher, weeks: wk(weeks), tk1: '', tk2: '' });
const subj = (name: string, groups: unknown[], p: Record<string, string>) => ({ name, groups, tk1: '', rk1: '', r1: '', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {}, ...p });
const np = { 1: 'н.п.', 2: 'н.п.', 3: 'н.п.' };
const BOOK = {
  year: 2026, term: 1, subjects: [
    subj('Вероятность и статистика в компьютерных науках', [grp('VSKN 112152-17-L', 'Преподавателев А.А.', { ...np, 4: 'н', 5: '95', 6: '90', 7: '72' }), grp('VSKN 112152-23-SRSP', 'Преподавателев А.А.', { 4: 'н', 8: '45' })],
      { tk1: '80.0', rk1: '81', r1: '80.67', tk2: '21.08', admission: '80.67' }),
    subj('Философия', [grp('PHIL-201-L', 'Сидорова С.С.', { 1: '88', 2: '76', 3: 'н', 4: '60', 5: 'н.п.', 6: '92' })], { tk1: '78', rk1: '70', r1: '75', rk2: '60', r2: '64.5', admission: '69.8' }),
    subj('Физическая культура', [grp('PE-1-P', 'Петров П.П.', { 1: '100', 2: '100' })], { r1: '100', rk1: '100', rk2: '100', r2: '100', admission: '100', finalControl: '92', finalPercent: '96', finalLetter: 'A' }),
    // three groups with their own marks (live shape): lecture, lab, СРСП
    subj('Программирование на языке Python', [
      grp('PYaP 112252-15-SRSP', 'Иванов И.И.', { 7: '85', 9: 'н.п.', 10: 'н.п.', 11: '90' }),
      grp('PYaP 112252-35-Lab', 'Лабов Л.Л.', { 2: '95', 3: 'н', 11: '95', 12: '95' }),
      grp('PYaP 112252-16-L', 'Иванов И.И.', { 2: '90', 4: '92', 11: '95' }),
    ], { finalControl: 'недоп.', finalPercent: '0', finalLetter: 'F', admission: '40' }),
  ],
};
const DATA = { status: 'active', manualEvery: 600, sync: { dailyAt: '2026-11-23T05:00:00Z', semesterAt: null, semesterKey: '2026-1', status: 'ok', error: null, running: false },
  data: {
    gradebook: { fetchedAt: '2026-11-23T05:00:00Z', data: BOOK },
    calendar: { fetchedAt: '2026-11-23T05:00:00Z', data: { title: 't', yearFrom: 2026, yearTo: 2027, events: [
      { semester: 'Осенний', section: '', name: 'Рубежный контроль 2', kind: 'boundary', number: 2, raw: '', start: '2099-12-01', end: '2099-12-05' }] } },
  } };

async function mock(page: Page, lang: string) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, platonusLogin: true, platonusConnect: true, platonusUniversities: UNIS } }));
  await page.route('**/api/me', r => r.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', r => r.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: '2***5', connectedAt: null, lastCheckedAt: null } }));
  await page.route('**/api/me/platonus/data', r => r.fulfill({ json: DATA }));
  await page.route('**/api/me/platonus/certificates', r => r.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
}

test('phone: a card per subject with the week strip, chips, result, summary, legend; the table is not rendered', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('#gradebook')).toBeVisible();
  await expect(page.locator('#gbTable')).toHaveCount(0);
  await expect(page.locator('.gb-card')).toHaveCount(4);
  await expect(page.locator('#gbTerm')).toContainText('2026–2027');
  await expect(page.locator('[data-tile="count"]')).toContainText('4');
  await expect(page.locator('[data-tile="abs"]')).toContainText('4'); // н: two in the first subject (lecture + SRSP), one in Философия, one in the Python lab
  await expect(page.locator('[data-tile="rk"]')).toContainText('РК2');
  await expect(page.locator('#gbLegend')).toBeVisible();
  const card = page.locator('.gb-card[data-subject^="Вероятность"]');
  // one strip per group, the lecture first; each keeps its own marks
  await expect(card.locator('.gb-grp-row')).toHaveCount(2);
  await expect(card.locator('.gb-grp-row').nth(0)).toHaveAttribute('data-group', 'lecture');
  await expect(card.locator('.gb-grp-row').nth(1)).toHaveAttribute('data-group', 'srsp');
  await expect(card.locator('.gb-grp-row').nth(0).locator('.gb-c')).toHaveCount(15);
  const lec = card.locator('[data-group="lecture"]'), srsp = card.locator('[data-group="srsp"]');
  await expect(lec.locator('.gb-grp-h')).toContainText(t('Дәріс', 'Лекция'));
  await expect(srsp.locator('.gb-grp-h')).toContainText(t('ОСӨЖ', 'СРСП'));
  // lecture: week 5 = 95 (band a), 6 = 90, 7 = 72 (c), week 4 «н», weeks 1–3 «н.п.»; SRSP: week 8 = 45 (d), week 4 «н»
  await expect(lec.locator('[data-week="5"]')).toHaveClass(/gb-b-a/);
  await expect(lec.locator('[data-week="7"]')).toHaveClass(/gb-b-c/);
  await expect(lec.locator('[data-week="8"]')).toHaveAttribute('data-kind', 'empty');
  await expect(srsp.locator('[data-week="8"]')).toHaveClass(/gb-b-d/);
  await expect(lec.locator('[data-week="4"]')).toHaveAttribute('data-kind', 'abs');
  await expect(lec.locator('[data-week="1"]')).toHaveAttribute('data-kind', 'np');
  await expect(lec.locator('[data-week="1"]')).toHaveText('н.п'); // «н.п.» is labelled, unlike an empty (dashed) week
  await expect(srsp.locator('[data-week="1"]')).toHaveAttribute('data-kind', 'empty');
  await expect(lec.locator('[data-week="12"]')).toHaveAttribute('data-kind', 'empty');
  await expect(lec.locator('[data-week="5"]')).toHaveAttribute('aria-label', t('5-апта: 95', '5-я неделя: 95'));
  await expect(card.locator('[data-chip="rk1"]')).toContainText('81');
  // the three-group subject: three labelled strips in the order lecture, lab, СРСП, none merged away
  const py = page.locator('.gb-card[data-subject^="Программирование"]');
  await expect(py.locator('.gb-grp-row')).toHaveCount(3);
  await expect(py.locator('.gb-grp-row').evaluateAll(els => els.map(e => e.getAttribute('data-group')))).resolves.toEqual(['lecture', 'lab', 'srsp']);
  await expect(py.locator('[data-group="lab"] .gb-grp-h')).toContainText(t('Зертханалық', 'Лабораторная'));
  await expect(py.locator('[data-group="lab"] .gb-grp-h')).toContainText('Лабов');
  await expect(py.locator('[data-group="lecture"] .gb-grp-h')).not.toContainText('Иванов');
  await expect(py.locator('[data-group="lab"] [data-week="12"]')).toHaveAttribute('data-kind', 'num');
  await expect(py.locator('[data-group="lecture"] [data-week="12"]')).toHaveAttribute('data-kind', 'empty');
  await expect(py.locator('[data-group="srsp"] [data-week="9"]')).toHaveAttribute('data-kind', 'np');
  await expect(py.locator('[data-group="srsp"] [data-week="7"]')).toHaveAttribute('aria-label', t('7-апта: 85', '7-я неделя: 85'));
  await expect(card.locator('[data-result="rating"]')).toContainText('80.7');
  await expect(card.locator('[data-result="rating"]')).toContainText('Р1');
  await expect(card.locator('[data-chip="r1"]')).toContainText('80.67');
  // the final result shows % and letter; «недоп.» is flagged, not a result
  await expect(page.locator('.gb-card[data-subject^="Физическая"] [data-result="final"]')).toContainText('96');
  await expect(page.locator('.gb-card[data-subject^="Физическая"] [data-result="final"]')).toContainText('A');
  await expect(page.locator('.gb-card[data-subject^="Программирование"] .gb-chip-bad')).toContainText('недоп.');
  await expect(page.locator('.gb-card[data-subject^="Программирование"] [data-result]')).toHaveCount(0);
  await fits(page);
});

test('phone: tapping a card opens the detail sheet with absences, groups and the exam maths', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  await page.locator('.gb-card[data-subject^="Философия"]').click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.getByRole('heading', { name: 'Философия' })).toBeVisible();
  await expect(sheet.locator('#gbAbsCount')).toContainText('1');
  await expect(sheet.locator('[data-group="lecture"] .gb-grp-abs')).toContainText('1');
  await expect(sheet.locator('#gbNeedTable')).toBeVisible();
  await expect(sheet.locator('#gbNeedTable')).toContainText('A');
  await expect(sheet).toContainText(t('Емтиханнан қанша керек', 'Сколько нужно на экзамене'));
  await fits(page);
  // РК2 not in yet: no exam maths
  await page.keyboard.press('Escape');
  await page.locator('.gb-card[data-subject^="Вероятность"]').click();
  await expect(page.getByRole('dialog').locator('#gbNeedTable')).toHaveCount(0);
});

test('laptop: a full table with a sticky subject column, week headers under ТК1/ТК2, labelled cells', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.setViewportSize({ width: 1280, height: 900 });
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  const table = page.locator('#gbTable');
  await expect(table).toBeVisible();
  await expect(page.locator('.gb-card')).toHaveCount(0);
  await expect(table.locator('thead th[scope="colgroup"]')).toHaveCount(2);
  await expect(table.locator('tr[data-subject]')).toHaveCount(4);
  await expect(table.locator('tr.gb-grp-tr')).toHaveCount(7); // 2 + 1 + 1 + 3
  // a subject row carries the subject-level marks, one sub-row per group carries its 15 weeks
  await expect(table.locator('tr[data-subject^="Вероятность"]').locator('[data-week]')).toHaveCount(0);
  const lec = table.locator('tr.gb-grp-tr[data-group-of^="Вероятность"][data-group="lecture"]');
  await expect(lec.locator('th')).toContainText(t('Дәріс', 'Лекция'));
  await expect(lec.locator('[data-week]')).toHaveCount(15);
  await expect(lec.locator('[data-week="5"]')).toHaveAttribute('aria-label', t('5-апта: 95', '5-я неделя: 95'));
  await expect(lec.locator('[data-week="5"]')).toHaveClass(/gb-b-a/);
  await expect(lec.locator('[data-week="4"]')).toHaveText('н');
  await expect(lec.locator('[data-week="1"]')).toHaveText('н.п');
  const srsp = table.locator('tr.gb-grp-tr[data-group-of^="Вероятность"][data-group="srsp"]');
  await expect(srsp.locator('[data-week="8"]')).toHaveClass(/gb-b-d/);
  await expect(srsp.locator('[data-week="5"]')).toHaveClass(/gb-t-empty/);
  await expect(table.locator('tr.gb-grp-tr[data-group-of^="Программирование"]')).toHaveCount(3);
  // the sticky first column stays put while the card scrolls sideways; the page itself does not
  const sticky = await page.evaluate(() => {
    const box = document.querySelector('.gb-scroll') as HTMLElement;
    const th = document.querySelector('#gbTable tbody th') as HTMLElement;
    const scrollable = box.scrollWidth > box.clientWidth;
    box.scrollLeft = 300;
    return { scrollable, left: Math.round(th.getBoundingClientRect().left - box.getBoundingClientRect().left), pageOverflow: document.documentElement.scrollWidth > window.innerWidth };
  });
  expect(sticky.scrollable).toBe(true);
  expect(sticky.left).toBeLessThanOrEqual(1);
  expect(sticky.pageOverflow).toBe(false);
  await table.locator('tr[data-subject^="Философия"] .gb-name-btn').click();
  await expect(page.getByRole('dialog').getByRole('heading', { name: 'Философия' })).toBeVisible();
});

test('Platonus tab uses the same gradebook', async ({ page, lang }) => {
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades?t=platonus');
  await expect(page.locator('#pltBook #gradebook')).toBeVisible();
  await expect(page.locator('#pltBook')).toContainText('Философия');
});

test('screenshots: 390 and 1440', async ({ page, lang }, info) => {
  test.skip(info.project.name !== 'kk-390' && info.project.name !== 'ru-390', 'one language pair is enough');
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('.gb-card').first()).toBeVisible();
  await page.screenshot({ path: `${SHOTS}/gb-groups-390-${lang}.png`, fullPage: true });
  await page.locator('.gb-card[data-subject^="Программирование"]').click();
  await expect(page.locator('.gb-det-group [data-group="srsp"]')).toBeVisible();
  await page.waitForTimeout(600); // the sheet slides in
  await page.screenshot({ path: `${SHOTS}/gb-groups-390-${lang}-sheet.png` });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.keyboard.press('Escape');
  await page.goto('/grades');
  await expect(page.locator('#gbTable')).toBeVisible();
  await page.screenshot({ path: `${SHOTS}/gb-groups-1440-${lang}.png`, fullPage: true });
});

test('term picker: another year / term loads from Platonus, the current term comes back, «Транскрипт» link', async ({ page, lang }) => {
  await mock(page, lang);
  const opt = (value: string, label: string, selected = false) => ({ value, label, selected });
  const withPickers = { ...DATA, data: { ...DATA.data, gradebook: { fetchedAt: '2026-11-23T05:00:00Z', data: { ...BOOK,
    years: [opt('2025', '2025 - 2026'), opt('2026', '2026 - 2027', true)], terms: [opt('1', '1', true), opt('2', '2'), opt('-1', 'Доп 1'), opt('-2', 'Доп 2')] } } } };
  await page.route('**/api/me/platonus/data', r => r.fulfill({ json: withPickers }));
  const asked: string[] = [];
  await page.route('**/api/me/platonus/gradebook**', r => {
    const u = new URL(r.request().url());
    asked.push(`${u.searchParams.get('year')}:${u.searchParams.get('term')}`);
    r.fulfill({ json: { cached: false, fetchedAt: '2026-11-25T05:00:00Z', data: { year: 2025, term: 2, subjects: [BOOK.subjects[1]], years: [], terms: [] } } });
  });
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('.gb-card')).toHaveCount(4);
  await expect(page.locator('#gbYear option')).toHaveCount(2);
  await expect(page.locator('#gbTermSel option')).toHaveCount(4);
  await page.locator('#gbYear').selectOption('2025');
  await page.locator('#gbTermSel').selectOption('2');
  await expect(page.locator('.gb-card')).toHaveCount(1);
  expect(asked).toContain('2025:2');
  // back to the current term: no request, the synced gradebook
  const n = asked.length;
  await page.locator('#gbYear').selectOption('2026');
  await page.locator('#gbTermSel').selectOption('1');
  await expect(page.locator('.gb-card')).toHaveCount(4);
  expect(asked.length).toBe(n + 1); // only the intermediate 2026:2 pick asked
  await expect(page.locator('#gbTranscript')).toBeVisible();
  await fits(page);
});

test('«Сессия калькуляторы»: open → type into an empty week → admission and the exam table follow → reload keeps it → clear → leave', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  const sent: string[] = [];
  page.on('request', r => { if (r.method() !== 'GET' && r.url().includes('/api/')) sent.push(`${r.method()} ${r.url()}`); });
  await onboard(page, lang);
  await page.goto('/grades');
  await page.locator('#scOpen').click();
  const calc = page.locator('#sessCalc');
  await expect(calc).toBeVisible();
  await expect(page.locator('.gb-card')).toHaveCount(0); // the normal view steps aside
  await expect(calc).toContainText(t('болжам', 'прогноз'));
  const card = calc.locator('.sc-card[data-subject^="Вероятность"]');
  // closed: the status only; Р1 is Platonus' own 80.67, Р2 from the one СРСП mark (45) → admission 63
  await expect(card.locator('[data-status="admitted"]')).toContainText('63');
  await card.locator('.sc-head').click();
  await expect(card.locator('.sc-head')).toHaveAttribute('aria-expanded', 'true');
  const lec = card.locator('[data-group="lecture"]');
  // real marks are read-only: no field for a graded, absent or «н.п.» week
  await expect(lec.locator('[data-slot="VSKN 112152-17-L#0|5"]')).toHaveCount(0);
  await expect(lec.locator('[data-slot="VSKN 112152-17-L#0|4"]')).toHaveCount(0);
  await expect(lec.locator('[data-week="5"]')).toHaveAttribute('data-kind', 'num');
  await expect(lec.locator('[data-week="5"]')).toHaveAttribute('aria-label', t('5-апта: 95', '5-я неделя: 95')); // read out, not only seen
  // «н.п.» (weeks 1–3) is read-only too: shown as «н.п», no field; only truly empty weeks get one
  for (const w of [1, 2, 3]) {
    await expect(lec.locator(`[data-slot="VSKN 112152-17-L#0|${w}"]`)).toHaveCount(0);
    await expect(lec.locator(`[data-week="${w}"]`)).toHaveText('н.п');
  }
  await expect(lec.locator('[data-slot="VSKN 112152-17-L#0|8"] input')).toBeVisible();
  await expect(card.locator('[data-row="r1"]')).toContainText('80.7');
  sent.length = 0; // from here on the typed marks must stay on the device
  const wk9 = lec.locator('[data-slot="VSKN 112152-17-L#0|9"] input');
  await expect(wk9).toHaveAttribute('inputmode', 'decimal');
  await wk9.fill('100');
  // lecture 100 + СРСП 45 → Р2 69.75 → admission (80.67 + 69.75) / 2 = 75.2 → 75; B+ needs 99.7, A is out of reach
  await expect(card.locator('[data-row="r2"]')).toContainText('69.8');
  await expect(card.locator('[data-status="admitted"]')).toContainText('75');
  await expect(card.locator('[data-letter="B+"]')).toContainText('99.7');
  await expect(card.locator('[data-letter="A"]')).toContainText(t('жетпейді', 'недостижимо'));
  await expect(lec.locator('[data-week="9"]')).toHaveAttribute('data-kind', 'typed');
  // an invalid value («150», «8a») is flagged and takes the old 100 out of the calculation; a valid one brings it back
  for (const bad of ['150', '8a']) {
    await wk9.fill(bad);
    await expect(wk9).toHaveAttribute('aria-invalid', 'true');
    await expect(card.locator('[data-status="admitted"]')).toContainText('63');
  }
  await wk9.fill('100');
  await expect(wk9).not.toHaveAttribute('aria-invalid', 'true');
  await expect(card.locator('[data-status="admitted"]')).toContainText('75');
  // kept on this device only, per account + year + term; nothing was sent
  const stored = await page.evaluate(() => localStorage.getItem('siva.sesscalc.v1:902:2026:1'));
  expect(JSON.parse(stored!)).toEqual({ [BOOK.subjects[0].name]: { 'VSKN 112152-17-L#0|9': 100 } });
  expect(sent).toEqual([]);
  await fits(page);
  await page.reload();
  await page.locator('#scOpen').click();
  await expect(page.locator('.sc-card[data-subject^="Вероятность"] [data-status="admitted"]')).toContainText('75');
  // «Барлығын тазалау» / per subject «Пәнді тазалау»
  await page.locator('.sc-card[data-subject^="Вероятность"] .sc-head').click();
  await page.locator('.sc-card[data-subject^="Вероятность"] .sc-clear').click();
  await expect(page.locator('.sc-card[data-subject^="Вероятность"] [data-status="admitted"]')).toContainText('63');
  await expect(page.locator('#scClearAll')).toHaveCount(0);
  expect(await page.evaluate(() => localStorage.getItem('siva.sesscalc.v1:902:2026:1'))).toBeNull();
  await page.locator('.sc-card[data-subject^="Философия"] .sc-head').click();
  await page.locator('.sc-card[data-subject^="Философия"] [data-slot="PHIL-201-L#0|7"] input').fill('90');
  await page.locator('#scClearAll').click();
  await expect(page.locator('.sc-card[data-subject^="Философия"] [data-typed]')).toHaveCount(0);
  // leaving restores the normal gradebook
  await page.locator('#scExit').click();
  await expect(page.locator('#sessCalc')).toHaveCount(0);
  await expect(page.locator('.gb-card')).toHaveCount(4);
});
