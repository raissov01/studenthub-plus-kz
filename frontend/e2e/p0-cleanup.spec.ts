import { test, expect, onboard, fits, label, withContent, openTab, hubRow } from './fixtures';
import { config, content, contestOpp, opportunity } from './content';
import type { Opportunity } from '../src/lib/types';

/* The P0 cleanup of the 2026-11-14 UX audit: no sample shops for real students, empty sections not offered,
   hackathons under Іс-шаралар › Хакатондар, an unverified digital student card says so, home tiles that never
   break words or lead to empty modules, the phone calendar opens as a list. Phone widths, kk and ru. */

// the shops prod served on 2026-11-14
const demoCafe = { id: 1, nameKk: 'Демо кофейня', nameRu: 'Демо кофейня', building: 'Бас ғимарат', placeKk: 'Үлгі: тапсырыс нақты орындалмайды', placeRu: 'Пример: заказы не выполняются',
  openTime: '08:00', closeTime: '20:00', openDays: [1, 2, 3, 4, 5, 6, 7], slotMinutes: 10, slotCapacity: 6, leadMinutes: 10, active: true, paymentMode: 'pickup', isDemo: true, openNow: true, payments: ['pickup'] };
const demoPrint = { id: 1, nameKk: 'Демо полиграфия', nameRu: 'Демо полиграфия', building: 'Бас ғимарат', placeKk: 'Үлгі: тапсырыс нақты орындалмайды', placeRu: 'Пример: заказы не выполняются',
  openTime: '08:30', closeTime: '18:00', openDays: [1, 2, 3, 4, 5, 6], slotMinutes: 15, leadMinutes: 20, minOrder: 0, accepts: ['pdf'], retentionDays: 3, active: true, paymentMode: 'pickup',
  noteKk: 'Бұл — көрсетуге арналған демо', noteRu: 'Это демо для показа', openNow: false, payments: ['pickup'] };

async function shopsOn(page: import('@playwright/test').Page, sampleShops = false) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, sampleShops, features: { ...config.features, cafe: true, print: true } } }));
  await page.route('**/api/cafes', route => route.fulfill({ json: { cafes: [demoCafe] } }));
  await page.route('**/api/print/shops', route => route.fulfill({ json: { shops: [demoPrint] } }));
}

test('only sample shops: no «Демо», no café promo, «coming soon» with a partner link', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await shopsOn(page);
  await onboard(page, lang);
  await expect(page.locator('#homePins')).toBeVisible();
  await expect(page.locator('#cafeShortcut')).toHaveCount(0);
  await expect(page.locator('#homePins')).not.toContainText(t('Кофехана', 'Кофейня'));
  await expect(page.locator('#homePins')).not.toContainText(t('Полиграфия', 'Полиграфия'));
  for (const [path, id] of [['/cafe', 'cafe'], ['/print', 'print']]) {
    await page.goto(path);
    await expect(page.locator(`#${id}Soon`)).toBeVisible();
    await expect(page.locator('#main')).not.toContainText(/Демо|үлгі|Пример/);
    const partner = page.locator(`#${id}Partner`);
    await expect(partner).toHaveText(t('Серіктес болу', 'Стать партнёром'));
    expect(await partner.getAttribute('href')).toMatch(/^https:\/\//);
    await fits(page);
  }
});

test('a demo build (sampleShops) still lists the sample shops', async ({ page, lang }) => {
  await shopsOn(page, true);
  await onboard(page, lang);
  await page.goto('/cafe');
  await expect(page.getByText('Демо кофейня')).toBeVisible();
  await page.goto('/print');
  await expect(page.getByText('Демо полиграфия')).toBeVisible();
});

const hack: Opportunity = { ...opportunity, id: 'e2e-hack', deadline: null, type: 'grant', subtype: 'hackathon', title: { kk: 'Vibe-a-thon онлайн хакатоны', ru: 'Онлайн-хакатон Vibe-a-thon' } };

test('prod-like feed: empty sections and sub-tabs are not offered, counts are shown, hackathons are events', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  // jobs 0, discounts 0, no events: only internships and the hackathon / contest
  await withContent(page, { jobs: [], discounts: [], events: [], opportunities: [opportunity, contestOpp, hack] });
  await onboard(page, lang);
  // the «Мүмкіндіктер» tab: empty sections are not offered, the rest carry their count
  await openTab(page, 'opportunities');
  await expect(hubRow(page, t('Тағылымдама', 'Стажировки'))).toBeVisible();
  await expect(hubRow(page, t('Жұмыс', 'Работа'))).toHaveCount(0);
  await expect(hubRow(page, t('Жеңілдіктер', 'Скидки'))).toHaveCount(0);
  await expect(hubRow(page, t('Гранттар мен стипендиялар', 'Гранты и стипендии'))).toHaveCount(0);
  // hackathons are a tab of «Іс-шаралар», no menu row of their own
  await expect(hubRow(page, t('Хакатондар', 'Хакатоны'))).toHaveCount(0);
  const events = hubRow(page, t('Іс-шаралар', 'Мероприятия'));
  await expect(events.locator('.hub-count')).toHaveText('2');
  await events.click();
  // Events: «Барлығы», «Байқаулар», «Хакатондар»; no empty «Конференциялар»
  await expect(page.getByRole('tab')).toHaveCount(3);
  await expect(page.getByRole('tab', { name: t('Конференциялар мен форумдар', 'Конференции и форумы') })).toHaveCount(0);
  await page.getByRole('tab', { name: t('Хакатондар', 'Хакатоны') }).click();
  await expect(page.locator('#sList')).toContainText(hack.title[lang]);
  await expect(page.locator('#sList')).toContainText(t('Хакатон', 'Хакатон'));
  await expect(page.locator('#sList')).not.toContainText(contestOpp.title[lang]);
  await page.goto('/internships');
  await expect(page.locator('#sList')).not.toContainText(hack.title[lang]);
  // a module with nothing in it right now is not offered as a tile: no «Жұмыс» in «Барлығы» while there are no jobs
  // (the pins of «Бүгін» follow the same rule)
  await page.goto('/');
  await expect(page.locator('#homePins [data-mod="timetable"]')).toBeVisible();
  await page.goto('/all');
  await expect(page.locator('#all-cat-opportunities [data-mod="jobs"]')).toHaveCount(0);
  await expect(page.locator('#all-cat-opportunities [data-mod="events"]')).toHaveCount(1);
  await fits(page);
});

test('jobs: «Тәжірибесіз» is not on by default for a 1st-year student', async ({ page, lang }) => {
  await onboard(page, lang, '1');
  await page.goto('/jobs');
  await expect(page.locator('.active-filters')).toHaveCount(0);
  await expect(page.locator('#sList .row').first()).toBeVisible();
});

test('internships: no «Сізге сәйкес» on an almost empty profile', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.goto('/internships');
  await expect(page.locator('#sList .fav-card').first()).toBeVisible();
  await expect(page.getByText(t('Сізге сәйкес', 'Подходите'), { exact: true })).toHaveCount(0);
});

test('digital student card: «Расталмаған» until verified, no valid-ID look', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.goto('/discounts');
  const hero = page.getByRole('button', { name: new RegExp(t('Цифрлық студенттік', 'Цифровой студенческий')) });
  await expect(hero.locator('.unverified-mark')).toHaveText(t('Расталмаған', 'Не подтверждён'));
  await hero.click();
  await expect(page.locator('#studentUnverified .unverified-mark')).toBeVisible();
  await expect(page.locator('#studentUnverified .qr-dim')).toBeVisible();
  await expect(page.getByText(t('Бұл карта студенттік мәртебені растамайды', 'Эта карта не подтверждает статус студента'), { exact: false })).toBeVisible();
  await fits(page);
});

test('home tiles: no word broken in two at phone widths; deadline checkboxes are 24px with a label', async ({ page, lang }) => {
  await withContent(page, { opportunities: [{ ...opportunity, deadline: new Date(Date.now() + 5 * 864e5).toISOString().slice(0, 10) }] });
  await onboard(page, lang);
  // the deadline shows on home once the student asks for a reminder (pinned to the calendar)
  await page.goto('/internships');
  await page.getByRole('button', { name: label(lang, 'Күнтізбеге қосу: ', 'Добавить в календарь: ') + opportunity.title[lang] }).click();
  await page.goto('/');
  for (const width of [320, 360, 390]) {
    await page.setViewportSize({ width, height: 844 });
    const labels = page.locator('#homePins .svc-label');
    await expect(labels.first()).toBeVisible();
    // a label wraps only between words: no line is wider than its tile, i.e. no word had to be cut
    const over = await labels.evaluateAll(els => els.filter(e => e.scrollWidth > e.clientWidth + 1 || e.getBoundingClientRect().width > (e.parentElement!.clientWidth)).map(e => e.textContent));
    expect(over, `${width}px`).toEqual([]);
  }
  const box = await page.locator('#homeDeadlines .task-check').first().boundingBox();
  expect(box!.width).toBeGreaterThanOrEqual(24);
  await expect(page.locator('#homeDeadlines .task-check').first()).toHaveAttribute('aria-label', /.+/);
});

test('calendar on a phone opens as a day-by-day list, not the month grid', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.goto('/calendar');
  await expect(page.getByRole('button', { name: t('Апта', 'Неделя'), exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.cal-week')).toBeVisible();
  await expect(page.locator('.cal-grid')).toHaveCount(0);
  await page.getByRole('button', { name: t('Ай', 'Месяц'), exact: true }).click();
  await expect(page.locator('.cal-grid')).toBeVisible();
});

test('content is untouched by these rules: the regular fixture still offers every section', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  expect(content.jobs.length).toBeGreaterThan(0);
  await onboard(page, lang);
  await openTab(page, 'opportunities');
  await expect(hubRow(page, t('Жұмыс', 'Работа'))).toBeVisible();
  await expect(hubRow(page, t('Жеңілдіктер', 'Скидки'))).toBeVisible();
});
