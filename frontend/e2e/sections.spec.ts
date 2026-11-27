import path from 'node:path';
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, openTab, openFromHub, hubRow } from './fixtures';
import { config, content, contestOpp, event, job, opportunity, watOpp, youthJob } from './content';

/* Empty sub-tabs are not offered (UX audit P0), so these specs give every sub-tab an item: a mobility programme, an
   exchange, a grant, a hackathon and a conference besides the shared fixture. */
const fullFeed = {
  ...content,
  opportunities: [...content.opportunities,
    { ...opportunity, id: 'e2e-mob', deadline: null, type: 'mobility' as const, title: { kk: 'Академиялық ұтқырлық: Польша', ru: 'Академическая мобильность: Польша' } },
    { ...opportunity, id: 'e2e-exch', deadline: null, type: 'intl' as const, title: { kk: 'Жазғы алмасу', ru: 'Летний обмен' } },
    { ...opportunity, id: 'e2e-grant', deadline: null, type: 'grant' as const, title: { kk: 'Ғылыми грант', ru: 'Научный грант' } }],
  events: [{ ...event, id: 601, cat: 'hackathon', title_kk: 'Кампус хакатоны', title_ru: 'Хакатон кампуса' }, { ...event, id: 602, cat: 'conf', title_kk: 'Студенттік форум', title_ru: 'Студенческий форум' }],
};

async function withData(page: Page, market = false) {
  await page.route('**/api/content', route => route.fulfill({ json: fullFeed }));
  if (market) {
    await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, market: true } } }));
    await page.route('**/api/market/**', route => route.fulfill({ json: { items: [], nextBefore: null } }));
  }
}

const tabs = (page: Page) => page.getByRole('tablist');
const selected = (page: Page) => tabs(page).locator('[role=tab][aria-selected=true]');

test('each section opens from the «Мүмкіндіктер» tab with its own sub-tabs and no generic chip row', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await withData(page);
  await onboard(page, lang);
  const sections: [string, RegExp, string[]][] = [
    [t('Жұмыс', 'Работа'), /\/jobs$/, [t('Қосымша жұмыс', 'Подработка'), t('Жастар практикасы', 'Молодёжная практика')]],
    // «Практика», «Зерттеу» and «Лагерь мен саммиттер» sit between them but are only offered when they hold something (none here)
    [t('Тағылымдама', 'Стажировки'), /\/internships$/, [t('Компаниядағы тағылымдама', 'Стажировки в компаниях'), 'Work & Travel']],
    // its own page and menu item: grants, academic mobility and exchange programmes
    [t('Гранттар мен стипендиялар', 'Гранты и стипендии'), /\/grants$/, [t('Гранттар мен стипендиялар', 'Гранты и стипендии'), t('Академиялық ұтқырлық', 'Академическая мобильность'),
      t('Алмасу бағдарламалары', 'Программы обмена')]],
    [t('Іс-шаралар', 'Мероприятия'), /\/events$/, [t('Барлығы', 'Все'), t('Байқаулар', 'Конкурсы'), t('Хакатондар', 'Хакатоны'), t('Конференциялар мен форумдар', 'Конференции и форумы')]],
    [t('Курстар', 'Курсы'), /\/courses$/, []],
    [t('Жеңілдіктер', 'Скидки'), /\/discounts$/, []], // «Тегін беремін» is behind FEATURE_MARKET (off here)
  ];
  for (const [name, url, want] of sections) {
    await openFromHub(page, 'opportunities', name);
    await expect(page).toHaveURL(url);
    await expect(page.locator('#title')).toHaveText(name);
    await expect(page.locator('.search-cats')).toHaveCount(0);
    await expect(page.getByRole('group', { name: t('Санат', 'Категория'), exact: true })).toHaveCount(0);
    if (want.length) {
      await expect(tabs(page)).toHaveAttribute('aria-label', name);
      await expect(tabs(page).getByRole('tab')).toHaveText(want);
      await expect(selected(page)).toHaveText(want[0]);
      await expect(page.getByRole('tabpanel')).toBeVisible();
    } else {
      await expect(tabs(page)).toHaveCount(0);
    }
    await fits(page);
  }
  // «Мобильдік» is no longer a section of its own, and «Іздеу» has the search box without chips
  await page.goto('/search');
  await expect(page.getByRole('searchbox')).toBeVisible();
  await expect(tabs(page)).toHaveCount(0);
  await expect(page.locator('.chip')).toHaveCount(0);
});

test('old URLs land on the right section and sub-tab', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await withData(page);
  await onboard(page, lang);
  const cases: [string, RegExp, string][] = [
    ['/jobs', /\/jobs$/, t('Қосымша жұмыс', 'Подработка')],
    ['/jobs?t=youth', /\/jobs\?t=youth$/, t('Жастар практикасы', 'Молодёжная практика')],
    ['/internships', /\/internships$/, t('Компаниядағы тағылымдама', 'Стажировки в компаниях')],
    ['/internships?t=wat', /\/internships\?t=wat$/, 'Work & Travel'],
    ['/events?t=hackathons', /\/events\?t=hackathons$/, t('Хакатондар', 'Хакатоны')],
    ['/search?k=jobs', /\/jobs$/, t('Қосымша жұмыс', 'Подработка')],
    ['/internships?t=mobility', /\/grants\?t=mobility$/, t('Академиялық ұтқырлық', 'Академическая мобильность')],
    ['/internships?t=exchange', /\/grants\?t=exchange$/, t('Алмасу бағдарламалары', 'Программы обмена')],
    ['/internships?t=grants', /\/grants$/, t('Гранттар мен стипендиялар', 'Гранты и стипендии')],
    ['/grants', /\/grants$/, t('Гранттар мен стипендиялар', 'Гранты и стипендии')],
    ['/search?k=mobility', /\/grants\?t=mobility$/, t('Академиялық ұтқырлық', 'Академическая мобильность')],
    ['/search?k=grant', /\/grants$/, t('Гранттар мен стипендиялар', 'Гранты и стипендии')],
    ['/search?k=intern', /\/internships$/, t('Компаниядағы тағылымдама', 'Стажировки в компаниях')],
    ['/search?k=events', /\/events$/, t('Барлығы', 'Все')],
    ['/jobs?t=nonsense', /\/jobs\?t=nonsense$/, t('Қосымша жұмыс', 'Подработка')],
  ];
  for (const [from, url, tab] of cases) {
    await page.goto(from);
    await expect(page).toHaveURL(url);
    await expect(selected(page)).toHaveText(tab);
  }
  for (const [from, url] of [['/search?k=courses', /\/courses$/], ['/search?k=deals', /\/discounts$/], ['/search?k=market', /\/discounts\?t=free$/]] as const) {
    await page.goto(from);
    await expect(page).toHaveURL(url);
    await expect(page.locator('#title')).toHaveText(from.endsWith('courses') ? t('Курстар', 'Курсы') : t('Жеңілдіктер', 'Скидки'));
  }
});

test('sub-tabs: items sort by subtype, arrow keys move, the tab is in the URL and survives «back»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await withData(page);
  await onboard(page, lang);
  await page.goto('/jobs');
  await expect(page.getByRole('link', { name: new RegExp(job.title[lang]) })).toBeVisible();
  await expect(page.getByRole('link', { name: new RegExp(youthJob.title[lang]) })).toHaveCount(0);
  await page.getByRole('tab', { name: t('Жастар практикасы', 'Молодёжная практика'), exact: true }).click();
  await expect(page).toHaveURL(/\/jobs\?t=youth$/);
  await expect(page.getByRole('link', { name: new RegExp(job.title[lang]) })).toHaveCount(0);
  await page.getByRole('link', { name: new RegExp(youthJob.title[lang]) }).click();
  await expect(page).toHaveURL(/\/job\/e2e-youth$/);
  await page.goBack();
  await expect(page).toHaveURL(/\/jobs\?t=youth$/);
  await expect(selected(page)).toHaveText(t('Жастар практикасы', 'Молодёжная практика'));

  // keyboard: one tab stop, arrows and Home/End select and focus
  await page.goto('/grants');
  const first = selected(page);
  await first.focus();
  await page.keyboard.press('ArrowRight');
  await expect(page).toHaveURL(/\/grants\?t=mobility$/);
  await expect(page.getByRole('tab', { name: t('Академиялық ұтқырлық', 'Академическая мобильность'), exact: true })).toBeFocused();
  await page.keyboard.press('End');
  await expect(selected(page)).toHaveText(t('Алмасу бағдарламалары', 'Программы обмена'));
  await expect(page.locator('[role=tab][tabindex="0"]')).toHaveCount(1);
  await page.keyboard.press('ArrowRight');
  await expect(page).toHaveURL(/\/grants$/);
  await page.keyboard.press('ArrowLeft');
  await expect(page).toHaveURL(/\/grants\?t=exchange$/);
  await page.getByRole('tab', { name: t('Гранттар мен стипендиялар', 'Гранты и стипендии'), exact: true }).click();
  await expect(page).toHaveURL(/\/grants$/);
  // a competition is not a grant: it sits under «Іс-шаралар / Байқаулар»
  await expect(page.getByText(contestOpp.title[lang])).toHaveCount(0);
  await page.goto('/internships');
  await page.getByRole('tab', { name: 'Work & Travel', exact: true }).click();
  await expect(page).toHaveURL(/\/internships\?t=wat$/);
  await expect(page.getByText(watOpp.title[lang]).first()).toBeVisible();
  await page.goto('/events?t=contests');
  await expect(page.getByText(contestOpp.title[lang]).first()).toBeVisible();
  await fits(page);
});

// keys pressed back to back: the router applies history.replaceState to useSearchParams later, so each key must see the
// tab the previous key picked, not the one the URL hook still reports
test('sub-tab keys pressed back to back land on the right tab', async ({ page, lang }) => {
  await withData(page);
  await onboard(page, lang);
  await page.goto('/grants');
  await selected(page).focus();
  for (const k of ['ArrowRight', 'End', 'ArrowRight', 'ArrowLeft', 'ArrowLeft', 'Home', 'ArrowLeft']) await page.keyboard.press(k);
  // grants -> mobility -> exchange -> grants -> exchange -> mobility -> grants -> exchange
  await expect(page).toHaveURL(/\/grants\?t=exchange$/);
  await expect(selected(page)).toHaveAttribute('id', 'st-grants-exchange');
  await expect(page.locator('#st-grants-exchange')).toBeFocused();
});

test('«Тағылымдама» and «Гранттар мен стипендиялар» are two pages: a grant is not an internship', async ({ page, lang }) => {
  await withData(page);
  await onboard(page, lang);
  const grant = page.getByText(fullFeed.opportunities.find(o => o.id === 'e2e-grant')!.title[lang]);
  const mobility = page.getByText(fullFeed.opportunities.find(o => o.id === 'e2e-mob')!.title[lang]);
  const intern = page.getByText(opportunity.title[lang]).first();
  await page.goto('/grants');
  await expect(grant.first()).toBeVisible();
  await expect(intern).toHaveCount(0);
  await page.goto('/grants?t=mobility');
  await expect(mobility.first()).toBeVisible();
  await page.goto('/internships');
  await expect(intern).toBeVisible();
  await expect(grant).toHaveCount(0);
  await expect(mobility).toHaveCount(0);
});

test('«Жеңілдіктер» has «Тегін беремін» when the market is on', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await withData(page, true);
  await onboard(page, lang);
  await page.goto('/discounts');
  await expect(tabs(page).getByRole('tab')).toHaveText([t('Жеңілдіктер', 'Скидки'), t('Тегін беремін', 'Отдам даром')]);
  await page.getByRole('tab', { name: t('Тегін беремін', 'Отдам даром'), exact: true }).click();
  await expect(page).toHaveURL(/\/discounts\?t=free$/);
  await expect(page.getByRole('button', { name: t('Зат беру', 'Отдать вещь'), exact: true }).first()).toBeVisible();
  await openTab(page, 'opportunities');
  await expect(hubRow(page, t('Жеңілдіктер', 'Скидки'))).toHaveCount(1);
});

test('home («Бүгін»): search in the header, then the grid, the quick actions and the day; no hero, no greeting', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await expect(page.locator('.hero3d, .hero3d-scene, canvas')).toHaveCount(0);
  await expect(page.getByText(/Сәлем|Привет/)).toHaveCount(0);
  await expect(page.locator('#topSearch')).toBeVisible();
  // owner's order (no Platonus offered in e2e and nothing reminded: no banner): grid, 2×2 actions, «Бүгін»
  const order = await page.locator('main > *').evaluateAll(els => els.map(e => e.id).filter(Boolean));
  expect(order.slice(0, 3)).toEqual(['homePins', 'homeActions', 'homeToday']);
  await expect(page.locator('#homeTodayH')).toHaveText(t('Бүгін', 'Сегодня'));
  await expect(page.locator('#homeActions .home-act')).toHaveCount(4);
  await page.locator('#topSearch').click();
  await expect(page).toHaveURL(/\/search$/);
});

// Screenshots for docs/design/sections (E2E_SHOTS=1, 390 px projects only)
test('section screenshots', async ({ page, lang }, info) => {
  test.skip(process.env.E2E_SHOTS !== '1' || !info.project.name.endsWith('-390'), 'E2E_SHOTS=1 at 390 px only');
  await withData(page, true);
  await onboard(page, lang);
  const dir = path.resolve(process.cwd(), '../docs/design/sections');
  const shots: [string, string][] = [
    ['home', '/'], ['search', '/search'], ['jobs', '/jobs'], ['jobs-youth', '/jobs?t=youth'],
    ['internships', '/internships'], ['grants', '/grants'], ['grants-mobility', '/grants?t=mobility'],
    ['events', '/events'], ['events-contests', '/events?t=contests'], ['courses', '/courses'], ['discounts', '/discounts'], ['discounts-free', '/discounts?t=free'],
  ];
  for (const [name, url] of shots) {
    await page.goto(url);
    await expect(page.locator('main')).not.toBeEmpty();
    await page.waitForTimeout(300);
    await page.screenshot({ path: path.join(dir, `${name}-${lang}.png`) });
  }
  await page.goto('/opportunities');
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(dir, `menu-${lang}.png`) });
});
