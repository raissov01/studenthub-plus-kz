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

test('phone: a card per subject with the number that matters, a status in words and the full name; the weeks open in the sheet', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('#gradebook')).toBeVisible();
  await expect(page.locator('#gbTable')).toHaveCount(0);
  await expect(page.locator('.gb-card')).toHaveCount(4);
  await expect(page.locator('#gbTerm')).toContainText('2026–2027');
  await expect(page.locator('#gbFetched')).toContainText('23.11.2026');
  await expect(page.locator('[data-tile="count"]')).toContainText('4');
  await expect(page.locator('[data-tile="abs"]')).toContainText('4'); // н: two in the first subject (lecture + SRSP), one in Философия, one in the Python lab
  await expect(page.locator('[data-tile="rk"]')).toContainText('РК2');
  // the legend and the abbreviations are one tap away, not in front of the subjects
  await expect(page.locator('#gbLegend')).toBeHidden();
  await page.locator('#gbKey > summary').click();
  await expect(page.locator('#gbLegend')).toBeVisible();
  await expect(page.locator('#gbLegend')).toContainText(t('қатыспадыңыз', 'отсутствовали'));
  await expect(page.locator('#gbLegend')).toContainText(t('баға қарастырылмаған', 'не предусмотрена'));
  const card = page.locator('.gb-card[data-subject^="Вероятность"]');
  // the full name, no clamp; no week strips or abbreviation chips on the card
  await expect(card.locator('.gb-name')).toHaveText('Вероятность и статистика в компьютерных науках');
  await expect(card.locator('.gb-name')).toHaveCSS('-webkit-line-clamp', 'none');
  await expect(card.locator('.gb-wc, .gb-chip')).toHaveCount(0);
  await expect(card.locator('[data-result="rating"]')).toContainText('80.7');
  await expect(card.locator('[data-result="rating"]')).toContainText('Р1');
  await expect(card.locator('.gb-now-l')).toContainText(t('1-рейтинг (Р1)', 'Рейтинг 1 (Р1)'));
  await expect(card).toHaveAttribute('data-status', 'good');
  await expect(card.locator('.gb-status')).toHaveText(t('Жақсы', 'Хорошо'));
  await expect(card.locator('.gb-meta-abs')).toContainText('2');
  await expect(card.locator('.gb-why')).toContainText(t('Р2-ден кемінде 19.3', 'на Р2 хватит 19.3')); // only Р1 in: the Р2 for admission
  // the button is named by its content: the name, the number, the status and the sentence
  await expect(card.locator('.gb-head')).not.toHaveAttribute('aria-label', /./);
  await expect(card.locator('.gb-head')).toHaveAccessibleName(/Вероятность.*80\.7.*(Жақсы|Хорошо).*(кемінде 19\.3|хватит 19\.3)/);
  // both ratings in: the admission rating is the number and decides the status (Platonus' 69.8, not Р2 64.5)
  const ph = page.locator('.gb-card[data-subject="Философия"]');
  await expect(ph.locator('[data-result="admission"]')).toContainText('69.8');
  await expect(ph.locator('.gb-now-l')).toContainText(t('Рұқсат рейтингі', 'Рейтинг допуска'));
  await expect(ph.locator('.gb-status')).toHaveText(t('Шекте', 'На грани'));
  await expect(ph.locator('.gb-why')).toContainText(t('Рұқсат рейтингі 69.8', 'Рейтинг допуска 69.8'));
  // the final result shows % and letter; «недоп.» is a risk in words, not a number
  const pe = page.locator('.gb-card[data-subject^="Физическая"]');
  await expect(pe.locator('[data-result="final"]')).toContainText('96');
  await expect(pe.locator('[data-result="final"]')).toContainText('A');
  await expect(pe.locator('.gb-why')).toContainText(t('Пән жабылды: A', 'Предмет закрыт: A'));
  await expect(pe).toHaveAttribute('data-status', 'passed');
  await expect(pe.locator('.gb-status')).toHaveText(t('Өтті', 'Сдано'));
  const py = page.locator('.gb-card[data-subject^="Программирование"]');
  await expect(py.locator('[data-result]')).toHaveCount(0);
  await expect(py).toHaveAttribute('data-status', 'risk');
  await expect(py.locator('.gb-status')).toHaveText(t('Қауіпті', 'Опасно'));
  await expect(py.locator('.gb-why')).toContainText('недоп.');
  // every tap target on the card is at least 44 px high
  const h = await card.locator('.gb-head').evaluate(el => el.getBoundingClientRect().height);
  expect(h).toBeGreaterThanOrEqual(44);
  await fits(page);
  // the weeks: per group in the sheet, the lecture first, week numbers and marks, «н» and «н.п.» told apart
  await card.click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.locator('.gb-grp-row')).toHaveCount(2);
  await expect(sheet.locator('.gb-grp-row').nth(0)).toHaveAttribute('data-group', 'lecture');
  await expect(sheet.locator('.gb-grp-row').nth(1)).toHaveAttribute('data-group', 'srsp');
  await expect(sheet.locator('.gb-grp-row').nth(0).locator('.gb-wc')).toHaveCount(15);
  const lec = sheet.locator('[data-group="lecture"]'), srsp = sheet.locator('[data-group="srsp"]');
  await expect(lec.locator('.gb-grp-h')).toContainText(t('Дәріс', 'Лекция'));
  await expect(srsp.locator('.gb-grp-h')).toContainText(t('ОСӨЖ', 'СРСП'));
  await expect(lec.locator('[data-week="5"]')).toHaveClass(/gb-b-a/);
  await expect(lec.locator('[data-week="5"] .gb-wc-n')).toHaveText('5');
  await expect(lec.locator('[data-week="5"] .gb-wc-v')).toHaveText('95');
  await expect(lec.locator('[data-week="7"]')).toHaveClass(/gb-b-c/);
  await expect(lec.locator('[data-week="8"]')).toHaveAttribute('data-kind', 'empty');
  await expect(srsp.locator('[data-week="8"]')).toHaveClass(/gb-b-d/);
  await expect(lec.locator('[data-week="4"]')).toHaveAttribute('data-kind', 'abs');
  await expect(lec.locator('[data-week="4"] .gb-wc-v')).toHaveText('н');
  await expect(lec.locator('[data-week="1"]')).toHaveAttribute('data-kind', 'np');
  await expect(lec.locator('[data-week="1"] .gb-wc-v')).toHaveText('н.п.');
  await expect(srsp.locator('[data-week="1"]')).toHaveAttribute('data-kind', 'empty');
  await expect(lec.locator('[data-week="5"] .gb-wc-sr')).toHaveText(t('5-апта: 95', '5-я неделя: 95')); // read out, not an aria-label
  await expect(lec.locator('[data-week="4"] .gb-wc-sr')).toHaveText(t('4-апта: қатыспады (н)', '4-я неделя: отсутствие (н)'));
  // the marks are at least 15 px
  const fs = await lec.locator('[data-week="5"] .gb-wc-v').evaluate(el => parseFloat(getComputedStyle(el).fontSize));
  expect(fs).toBeGreaterThanOrEqual(15);
  await expect(sheet.locator('#gbLegendDet')).toBeVisible();
  await expect(sheet.locator('[data-chip="r1"]')).toContainText('80.67');
  await fits(page);
  await page.keyboard.press('Escape');
  // the three-group subject: three labelled grids in the order lecture, lab, СРСП, none merged away
  await py.click();
  const ps = page.getByRole('dialog');
  await expect(ps.locator('.gb-grp-row')).toHaveCount(3);
  await expect(ps.locator('.gb-grp-row').evaluateAll(els => els.map(e => e.getAttribute('data-group')))).resolves.toEqual(['lecture', 'lab', 'srsp']);
  await expect(ps.locator('[data-group="lab"] .gb-grp-h')).toContainText(t('Зертханалық', 'Лабораторная'));
  await expect(ps.locator('[data-group="lab"] .gb-grp-meta')).toContainText('Лабов');
  await expect(ps.locator('[data-group="lab"] [data-week="12"]')).toHaveAttribute('data-kind', 'num');
  await expect(ps.locator('[data-group="lecture"] [data-week="12"]')).toHaveAttribute('data-kind', 'empty');
  await expect(ps.locator('[data-group="srsp"] [data-week="9"]')).toHaveAttribute('data-kind', 'np');
  await expect(ps.locator('[data-group="srsp"] [data-week="7"] .gb-wc-sr')).toHaveText(t('7-апта: 85', '7-я неделя: 85'));
  await expect(ps.locator('dd.bad[data-chip="exam"]')).toContainText('недоп.');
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
  await expect(sheet.locator('#gbStatus')).toContainText(t('Рұқсат рейтингі 69.8: емтиханға жіберілуге жетеді', 'Рейтинг допуска 69.8: хватает для допуска'));
  await expect(sheet.locator('.gb-status')).toHaveText(t('Шекте', 'На грани'));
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

test('term picker: failed and mismatched results never show another semester; retry and cached results follow the selection', async ({ page, lang }) => {
  await mock(page, lang);
  const opt = (value: string, label: string, selected = false) => ({ value, label, selected });
  const withPickers = { ...DATA, data: { ...DATA.data, gradebook: { fetchedAt: '2026-11-23T05:00:00Z', data: { ...BOOK,
    years: [opt('2025', '2025 - 2026'), opt('2026', '2026 - 2027', true)], terms: [opt('1', '1', true), opt('2', '2'), opt('-1', 'Доп 1'), opt('-2', 'Доп 2')] } } } };
  await page.route('**/api/me/platonus/data', r => r.fulfill({ json: withPickers }));
  const asked: string[] = [];
  await page.route('**/api/me/platonus/gradebook**', r => {
    const u = new URL(r.request().url());
    const year = Number(u.searchParams.get('year')), term = Number(u.searchParams.get('term'));
    const key = `${year}:${term}`;
    const first = !asked.includes(key);
    asked.push(key);
    if (first && year === 2025) return r.fulfill({ status: 429, json: { error: { code: 'rate_limited', message: 'Try again' } } });
    // When the upstream returns a different period with HTTP 200, its marks still cannot be displayed.
    if (year === 2026 && term === 2) return r.fulfill({ json: { cached: false, fetchedAt: '2026-11-25T05:00:00Z', data: BOOK } });
    const subject = { ...BOOK.subjects[1], name: key };
    return r.fulfill({ json: { cached: term === 1, fetchedAt: '2026-11-25T05:00:00Z', data: { year, term, subjects: [subject] } } });
  });
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('.gb-card')).toHaveCount(4);
  await expect(page.locator('#gbYear option')).toHaveCount(2);
  await expect(page.locator('#gbTermSel option')).toHaveCount(4);
  const year = page.locator('#gbYear'), term = page.locator('#gbTermSel');
  const retry = page.getByRole('button', { name: label(lang, 'Қайта көру', 'Повторить') });
  await year.selectOption('2025');
  await expect(retry).toBeVisible();
  await expect(year).toHaveValue('2025');
  await expect(page.locator('#gradebook')).toHaveCount(0);
  await retry.click();
  await expect(page.locator('.gb-card')).toHaveAttribute('data-subject', '2025:1');
  await expect(page.locator('#gbCached')).toContainText('25.11.2026');
  await term.selectOption('2');
  await expect(retry).toBeVisible();
  await expect(term).toHaveValue('2');
  await expect(page.locator('#gradebook, #gbCached')).toHaveCount(0);
  await retry.click();
  await expect(page.locator('.gb-card')).toHaveAttribute('data-subject', '2025:2');
  await expect(page.locator('#gbCached')).toHaveCount(0);
  await year.selectOption('2026');
  await expect(retry).toBeVisible();
  await expect(page.locator('#gradebook')).toHaveCount(0);
  await term.selectOption('1');
  await expect(page.locator('.gb-card')).toHaveCount(4);
  expect(asked).toEqual(['2025:1', '2025:1', '2025:2', '2025:2', '2026:2']);
  await expect(page.locator('#gbTranscript')).toBeVisible();
  await fits(page);
});

test('«Сессия калькуляторы»: steps hint → risky first → chip 70 fills the remaining weeks → verdict and exam list → per-week mode → reload keeps it → clear → leave', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  const sent: string[] = [];
  // Product analytics batches POST /api/events on a 1.5 s timer (features/analytics/track.ts); it is not mark data.
  page.on('request', r => { if (r.method() !== 'GET' && r.url().includes('/api/') && new URL(r.url()).pathname !== '/api/events') sent.push(`${r.method()} ${r.url()}`); });
  await onboard(page, lang);
  await page.goto('/grades');
  await expect(page.locator('#scOpen')).toContainText(t('Емтиханға жіберілесіз бе', 'Допустят ли к экзамену'));
  await page.locator('#scOpen').click();
  const calc = page.locator('#sessCalc');
  await expect(calc).toBeVisible();
  await expect(page.locator('.gb-card')).toHaveCount(0); // the normal view steps aside
  await expect(calc).toContainText(t('болжам', 'прогноз'));
  // the three-step hint the first time, dismissed once per device
  await expect(page.locator('#scSteps li')).toHaveCount(3);
  await page.locator('#scStepsOk').click();
  await expect(page.locator('#scSteps')).toHaveCount(0);
  // where to act first: the not-admitted subject leads, the closed exam is last; each row says its status in words
  const rows = calc.locator('.sc-card');
  // «недоп.» while weeks are still empty is not a verdict: the subject is open, the forecast decides
  await expect(rows.first()).toHaveAttribute('data-subject', /^Программирование/);
  await expect(rows.first().locator('[data-status="open"]')).toContainText(t('Әзірше белгісіз', 'Пока неизвестно'));
  await expect(rows.last().locator('[data-status="exam"]')).toContainText(t('Емтихан бағасы қойылды', 'Экзамен в журнале'));
  const card = calc.locator('.sc-card[data-subject^="Вероятность"]');
  // closed: the status only; Р1 is Platonus' own 80.67, Р2 from the one СРСП mark (45) → admission 63
  await expect(card.locator('[data-status="admitted"]')).toContainText(t('Жіберілді · рұқсат 63', 'Допущен · 63'));
  await card.locator('.sc-head').click();
  await expect(card.locator('.sc-head')).toHaveAttribute('aria-expanded', 'true');
  // one question, one input (numeric keyboard) and the quick chips; the weeks are folded away
  await expect(card.locator('.sc-q-h')).toHaveText(t('Қалған сабақтарда орта есеппен қанша балл аласыз?', 'Сколько баллов в среднем получите на оставшихся занятиях?'));
  const avg = card.locator('[data-avg-input]');
  await expect(avg).toHaveAttribute('inputmode', 'numeric');
  await expect(card.locator('[data-chip-avg]')).toHaveCount(5);
  await expect(card.locator('.sc-adv')).not.toHaveAttribute('open', '');
  await expect(card.locator('[data-slot="VSKN 112152-17-L#0|9"] input')).toBeHidden();
  await expect(card.locator('[data-row="r1"]')).toContainText('80.7');
  sent.length = 0; // from here on the typed marks must stay on the device
  // tap 70: every empty week of both groups gets 70 → admission 65, a plain sentence and the exam list follow
  await card.locator('[data-chip-avg="70"]').click();
  await expect(card.locator('[data-chip-avg="70"]')).toHaveAttribute('aria-pressed', 'true');
  await fits(page); // the open calculator with the question, chips, verdict, letter list and table: no sideways scroll at 360
  // only the verdict sentence is a live region (not the letter list or the table)
  await expect(card.locator('[aria-live]')).toHaveCount(1);
  await expect(card.locator('.sc-verdict')).toHaveAttribute('aria-live', 'polite');
  await expect(avg).toHaveValue('70');
  await expect(card.locator('[data-verdict="admitted"]')).toContainText(t('Емтиханға жіберілесіз (рұқсат 65).', 'Вы допущены к экзамену (допуск 65).'));
  await expect(card.locator('[data-status="admitted"]')).toContainText(t('Жіберіледі · рұқсат 65', 'Допуск будет · 65'));
  await expect(card.locator('[data-letter="A"]')).toContainText(t('жетпейді', 'недостижимо'));
  await expect(card.locator('[data-letter="A"]')).toHaveClass(/sc-need-no/);
  await expect(card.locator('[data-reach]')).toContainText(t('Ең жақын қолжетімді баға', 'Ближайшая достижимая оценка'));
  const stored = JSON.parse((await page.evaluate(() => localStorage.getItem('siva.sesscalc.v1:902:2026:1')))!);
  const marks = Object.values(stored[BOOK.subjects[0].name]) as number[];
  expect(marks.length).toBe(8 + 13); // lecture weeks 8–15, СРСП every week but 4 (н) and 8 (45)
  expect(marks.every(m => m === 70)).toBe(true);
  // typed by hand: an invalid value is flagged and changes nothing
  await avg.fill('150');
  await expect(avg).toHaveAttribute('aria-invalid', 'true');
  await expect(card.locator('[data-verdict="admitted"]')).toContainText('65');
  await avg.fill('30');
  await expect(card.locator('[data-verdict="not-admitted"]')).toContainText(t('Жіберілмейсіз: рұқсат', 'Не допущены: допуск'));
  await expect(card.locator('[data-verdict="not-admitted"]')).toContainText(t('орта есеппен кемінде', 'в среднем не меньше'));
  await card.locator('[data-chip-avg="70"]').click();
  // the advanced mode still works: one week by hand → the weeks are «mixed», the number follows
  await card.locator('.sc-adv > summary').click();
  const lec = card.locator('[data-group="lecture"]');
  await expect(lec.locator('[data-slot="VSKN 112152-17-L#0|5"]')).toHaveCount(0); // a real mark is read-only
  await expect(lec.locator('[data-week="5"]')).toHaveAttribute('aria-label', t('5-апта: 95', '5-я неделя: 95'));
  const wk9 = lec.locator('[data-slot="VSKN 112152-17-L#0|9"] input');
  await expect(wk9).toHaveValue('70');
  await wk9.fill('100');
  await expect(card.locator('[data-hint="mixed"]')).toBeVisible();
  await expect(card.locator('[data-chip-avg="70"]')).toHaveAttribute('aria-pressed', 'false');
  await expect(lec.locator('[data-week="9"]')).toHaveAttribute('data-kind', 'typed');
  for (const bad of ['150', '8a']) { await wk9.fill(bad); await expect(wk9).toHaveAttribute('aria-invalid', 'true'); }
  await wk9.fill('70');
  await expect(card.locator('[data-chip-avg="70"]')).toHaveAttribute('aria-pressed', 'true');
  // «бұл не?» on the admission rating
  await card.locator('[data-row="adm"] .tip-btn').click();
  await expect(card.locator('[data-row="adm"] .tip-text')).toContainText('(Р1 + Р2) / 2');
  expect(sent).toEqual([]);
  await fits(page);
  // kept per account + year + term; the hint stays dismissed
  await page.reload();
  await page.locator('#scOpen').click();
  await expect(page.locator('#scSteps')).toHaveCount(0);
  await expect(page.locator('.sc-card[data-subject^="Вероятность"] [data-status="admitted"]')).toContainText('65');
  // clear the subject, then «clear all»
  await page.locator('.sc-card[data-subject^="Вероятность"] .sc-head').click();
  await page.locator('.sc-card[data-subject^="Вероятность"] .sc-clear').click();
  await expect(page.locator('.sc-card[data-subject^="Вероятность"] [data-status="admitted"]')).toContainText('63');
  await expect(page.locator('#scClearAll')).toHaveCount(0);
  expect(await page.evaluate(() => localStorage.getItem('siva.sesscalc.v1:902:2026:1'))).toBeNull();
  await page.locator('.sc-card[data-subject^="Философия"] .sc-head').click();
  await page.locator('.sc-card[data-subject^="Философия"] [data-chip-avg="90"]').click();
  await expect(page.locator('.sc-card[data-subject^="Философия"] [data-typed]')).toBeVisible();
  await page.locator('#scClearAll').click();
  await expect(page.locator('.sc-card[data-subject^="Философия"] [data-typed]')).toHaveCount(0);
  // Platonus says «недоп.» but weeks are still empty: a note, and the question is asked as for any open subject
  const py = page.locator('.sc-card[data-subject^="Программирование"]');
  await py.locator('.sc-head').click();
  await expect(py.locator('[data-hint="pending"]')).toContainText(t('бағалар әлі толық емес', 'оценки ещё не полные'));
  await expect(py.locator('.sc-q')).toBeVisible();
  await py.locator('[data-chip-avg="80"]').click();
  await expect(py.locator('[data-verdict="admitted"]')).toBeVisible();
  await page.locator('#scClearAll').click();
  // the exam is in (PE): no question, the status says the mark is in the journal
  const pe = page.locator('.sc-card[data-subject^="Физическая"]');
  await pe.locator('.sc-head').click();
  await expect(pe.locator('.sc-q')).toHaveCount(0);
  await expect(pe.locator('[data-verdict="exam"]')).toContainText(t('Емтихан бағасы журналда', 'Экзамен в журнале'));
  await fits(page);
  // leaving restores the normal gradebook
  await page.locator('#scExit').click();
  await expect(page.locator('#sessCalc')).toHaveCount(0);
  await expect(page.locator('.gb-card')).toHaveCount(4);
});

test('«Бағалар қалай есептеледі?»: the explainer sheet, plain names and «бұл не?» in the subject sheet', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  await onboard(page, lang);
  await page.goto('/grades');
  await page.locator('#gbKey > summary').click();
  await expect(page.locator('#gbAbbr')).toContainText(t('ағымдағы бақылау', 'текущий контроль'));
  await page.locator('#gbHow').click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.locator('#gbHowSheet')).toBeVisible();
  await expect(sheet).toContainText('(Р1 + Р2) / 2');
  await expect(sheet.locator('.how-calc')).toContainText('= 75');
  await expect(sheet.locator('.how-letters li')).toHaveCount(11);
  await fits(page);
  await page.keyboard.press('Escape');
  await page.locator('.gb-card[data-subject^="Философия"]').click();
  const det = page.getByRole('dialog');
  await expect(det.locator('#gbMarks')).toContainText(t('1-рейтинг (Р1)', 'Рейтинг 1 (Р1)'));
  await det.locator('[data-mark="r1"] .tip-btn').click();
  await expect(det.locator('[data-mark="r1"] .tip-btn')).toHaveAttribute('aria-expanded', 'true');
  await expect(det.locator('[data-mark="r1"] .tip-text')).toContainText(t('1–7 апта', 'недели 1–7'));
  await fits(page);
});
