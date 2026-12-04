/* «Студенттік жол» (/journey, /journey/<key>), the home «Сіздің кезеңіңіз» block (FEATURE_JOURNEY), «Шетелде магистратура»
   (/masters) and «Шетелде тағылымдама» (/grad-internships): kk and ru at 390 px, and the laptop width (1440 px).
   Screenshots go to E2E_SHOTS (when set). The checks read the data files, so they hold when the data is replaced. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, deviceState } from './fixtures';
import { config, opportunity } from './content';
import { GUIDES, STAGE_INTRO } from '../src/features/journey/data/guides';
import { SCHOLARSHIPS } from '../src/features/journey/data/scholarships';
import { GRAD_INTERNSHIPS } from '../src/features/journey/data/grad-internships';
import { UNIVERSITIES } from '../src/features/journey/data/universities';

const SHOTS = process.env.E2E_SHOTS;
async function shot(page: Page, name: string) {
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/journey-${name}.png`, fullPage: true });
}

// phones: the 390 px projects; the 360 px ones are covered by the other specs' layout checks
test.beforeEach(({}, info) => { test.skip(!/-390$/.test(info.project.name), '390 px projects only'); });

test('home block for the 2nd year -> guide page: facts, a ticked step shared with the plan, live items -> /journey with the stage open', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang, '2');
  const block = page.locator('#homeStage');
  await expect(block).toBeVisible();
  await expect(block.getByRole('heading')).toContainText(STAGE_INTRO.y2.title[lang]);
  const rows = block.locator('.row');
  expect(await rows.count()).toBeGreaterThanOrEqual(2);
  expect(await rows.count()).toBeLessThanOrEqual(4);
  // the nearest deadline among the stage's live items: the fixture internship (25 days)
  await expect(block).toContainText(opportunity.title[lang]);
  await fits(page);
  await shot(page, `home-${lang}-390`);

  // the internship guide: facts, steps, «Қазір ашық» with the fixture internship
  const g = GUIDES.find(x => x.key === 'internship')!;
  await page.goto('/journey/internship');
  await expect(page.locator('#title')).toHaveText(g.title[lang]);
  await expect(page.locator('#guideSteps .row')).toHaveCount(g.steps.length);
  await page.locator('#guideSteps input[type=checkbox]').first().check();
  expect((await deviceState(page)).roadmap.done.internship).toEqual([0]);
  const open = page.locator('#jrOpen');
  await expect(open.getByRole('heading')).toHaveText(t('Қазір ашық', 'Сейчас открыто'));
  expect(await open.locator('.row').count()).toBeLessThanOrEqual(5);
  await expect(open.locator('.row', { hasText: opportunity.title[lang] })).toHaveCount(1);
  await fits(page);
  await shot(page, `guide-${lang}-390`);
  // the same step is ticked in the plan screen's item (shared state), after a reload too
  await page.reload();
  await expect(page.locator('#guideSteps input[type=checkbox]').first()).toBeChecked();

  // the timeline: the 2nd year open and marked, the 1st folded and opens on a tap
  await page.goto('/journey');
  await expect(page.locator('#title')).toHaveText(t('Менің жолым', 'Мой путь'));
  const y2 = page.locator('#jr-y2 .jr-head');
  await expect(y2).toHaveAttribute('aria-expanded', 'true');
  await expect(y2).toContainText(t('Сіз осындасыз', 'Вы здесь'));
  await expect(page.locator('#jr-y2 .row', { hasText: g.title[lang] })).toContainText(`1/${g.steps.length}`);
  const y1 = page.locator('#jr-y1 .jr-head');
  await expect(y1).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('#jr-y1-body')).toHaveCount(0);
  await y1.click();
  await expect(y1).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#jr-y1-body .row').first()).toBeVisible();
  await fits(page);
  await shot(page, `timeline-${lang}-390`);
  // a row opens its guide
  await page.locator('#jr-y2 .row', { hasText: g.title[lang] }).click();
  await expect(page).toHaveURL(/\/journey\/internship$/);
});

test('«Менің жолым» is a tile of the «Оқу» tab; the plan is its second tab and /roadmap still opens it', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.locator('nav.tabbar #tab-learn').click();
  const row = page.locator('#hub-learn .svc[data-mod="journey"]');
  await expect(row).toHaveCount(1);
  await row.click();
  await expect(page).toHaveURL(/\/journey$/);
  await expect(page.getByRole('tablist', { name: t('Менің жолым', 'Мой путь') }).getByRole('tab').first()).toHaveText(t('Студенттік жол', 'Студенческий путь'));
  await page.getByRole('tab', { name: t('Даму жоспары', 'План развития'), exact: true }).click();
  await expect(page).toHaveURL(/\/journey\?t=roadmap$/);
  await page.goto('/roadmap');
  await expect(page.getByRole('tab', { name: t('Даму жоспары', 'План развития'), exact: true })).toHaveAttribute('aria-selected', 'true');
});

test('a guide the 24-item picker lacks: added from its page, shown as a chip in the picker, removable from both', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const g = GUIDES.find(x => x.key === 'volunteering')!;
  await onboard(page, lang);
  await page.goto('/journey/volunteering');
  const plan = page.locator('#guidePlan');
  await plan.getByRole('button', { name: t('Даму жоспарына қосу', 'Добавить в план развития') }).click();
  expect((await deviceState(page)).roadmap.chosen).toEqual(['volunteering']);
  await plan.getByRole('button', { name: t('Жоспардан алып тастау', 'Убрать из плана') }).click();
  expect((await deviceState(page)).roadmap.chosen).toEqual([]);
  await plan.getByRole('button', { name: t('Даму жоспарына қосу', 'Добавить в план развития') }).click();
  // the plan's picker lists it apart, pressed; a tap removes it
  await page.goto('/roadmap');
  const chip = page.locator('#rmExtra').getByRole('button', { name: g.title[lang] });
  await expect(chip).toHaveAttribute('aria-pressed', 'true');
  await chip.click();
  await expect(page.locator('#rmExtra')).toHaveCount(0);
  expect((await deviceState(page)).roadmap.chosen).toEqual([]);
  await fits(page);
});

test('stored v1 plan ticks are moved to the guides\' steps once, by step text', async ({ page, lang }) => {
  await onboard(page, lang);
  await page.evaluate(() => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    s.roadmap = { chosen: ['internship', 'military', 'sport'], done: { internship: [0, 1, 2], military: [0, 1], sport: [0] }, activeWeeks: [], pausedWeeks: [] };
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  });
  await page.goto('/journey/internship');
  await expect(page.locator('#guideSteps input[type=checkbox]').first()).toBeChecked();
  await expect(page.locator('#guideSteps input:checked')).toHaveCount(1);
  // persisted with the new version on the next save
  await page.locator('#guideSteps input[type=checkbox]').nth(1).check();
  const r = (await deviceState(page)).roadmap;
  expect(r.v).toBe(2);
  expect(r.done).toEqual({ internship: [0, 1], sport: [0] });
});

test('switched off: no home block, the journey itself stays', async ({ page, lang }) => {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, journey: false } } }));
  await onboard(page, lang);
  await expect(page.locator('#homeToday')).toBeVisible();
  await expect(page.locator('#homeStage')).toHaveCount(0);
  await page.goto('/journey');
  await expect(page.locator('#journey')).toBeVisible();
});

test('masters: scholarships with filters, the chance estimate, universities with a detail sheet, deadlines', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.goto('/masters');
  await expect(page.locator('#title')).toHaveText(t('Шетелде магистратура', 'Магистратура за рубежом'));
  const masters = SCHOLARSHIPS.filter(s => s.level.includes('master'));
  await expect(page.locator('#mScholarships .jr-card')).toHaveCount(masters.length);
  await page.locator('#mScholarships').getByRole('button', { name: t('Толық грант', 'Полный грант'), exact: true }).click();
  await expect(page.locator('#mScholarships .jr-card')).toHaveCount(masters.filter(s => s.funding === 'full').length);
  // every card has its official link
  for (const a of await page.locator('#mScholarships .jr-card a.jr-ext').all()) await expect(a).toHaveAttribute('href', /^https?:\/\//);
  await fits(page);
  await shot(page, `masters-${lang}-390`);

  // the chance form: an estimate, low IELTS marks the ones that need more
  await page.getByRole('tab', { name: t('Шансым', 'Шансы') }).click();
  await expect(page.locator('.jr-estimate')).toBeVisible();
  await page.locator('#c-ielts').fill('5');
  await page.locator('#c-gpa').fill('3.5');
  const withLang = masters.filter(s => s.req.ielts != null);
  if (withLang.length) await expect(page.locator('#cList .jr-short').first()).toContainText('IELTS');
  await expect(page.locator('#cList .row')).toHaveCount(masters.length);
  // the 100-point scale converts to 4.0 by the national table
  await page.getByRole('tab', { name: t('100 балл', '100 баллов') }).click();
  await page.locator('#c-gpa').fill('91');
  await expect(page.locator('#cGpa4')).toContainText('3.67');
  await fits(page);
  await shot(page, `chance-${lang}-390`);

  // universities: master's by default, the card opens its sheet with the «check the official site» note
  await page.getByRole('tab', { name: t('Университеттер', 'Университеты') }).click();
  const unis = UNIVERSITIES.filter(u => u.levels.includes('master'));
  await expect(page.locator('#uniList .jr-uni')).toHaveCount(Math.min(20, unis.length));
  await page.locator('#uniList .jr-uni').first().click();
  await expect(page.locator('#uniSheet h2')).toBeVisible();
  await page.keyboard.press('Escape');

  // deadlines: 12 months, the current one marked
  await page.getByRole('tab', { name: t('Мерзімдер', 'Сроки') }).click();
  await expect(page.locator('.jr-month')).toHaveCount(12);
  await expect(page.locator('.jr-month.jr-now')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('#mUpcoming')).toBeVisible();
  await fits(page);
  await shot(page, `deadlines-${lang}-390`);
});

test('graduate internships: a card per programme with duration and the official link', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await page.goto('/grad-internships');
  await expect(page.locator('#title')).toHaveText(t('Шетелде тағылымдама', 'Стажировки за рубежом'));
  const cards = page.locator('#gradIntern .jr-card');
  await expect(cards).toHaveCount(GRAD_INTERNSHIPS.length);
  const g = GRAD_INTERNSHIPS[0];
  await expect(cards.first()).toContainText(g.name);
  await expect(cards.first().locator('a.jr-ext')).toHaveAttribute('href', g.url);
  await fits(page);
  await shot(page, `grad-${lang}-390`);
});

test.describe('laptop 1440 px', () => {
  test.use({ viewport: { width: 1440, height: 900 } });
  test('journey, a guide, masters and the home block fit the wide layout', async ({ page, lang }) => {
    test.skip(lang !== 'kk', 'one language on the laptop');
    await onboard(page, lang, '3');
    await expect(page.locator('#homeStage')).toContainText(STAGE_INTRO.y3.title.kk);
    await fits(page);
    await shot(page, 'home-kk-1440');
    await page.goto('/journey');
    await expect(page.locator('#jr-y3 .jr-head')).toHaveAttribute('aria-expanded', 'true');
    await fits(page);
    await shot(page, 'timeline-kk-1440');
    await page.goto('/journey/masters_abroad');
    await expect(page.locator('#guideSteps')).toBeVisible();
    await fits(page);
    await shot(page, 'guide-kk-1440');
    await page.goto('/masters');
    await expect(page.locator('#mScholarships')).toBeVisible();
    await fits(page);
    await shot(page, 'masters-kk-1440');
    await page.getByRole('tab', { name: 'Мерзімдер' }).click();
    await shot(page, 'deadlines-kk-1440');
  });
});
