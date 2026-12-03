import { test, expect, fits, label, withContent } from './fixtures';
import { content, experiencedJob, job, youthJob } from './content';

const second = { ...experiencedJob, skills: ['excel'] };
const jobs = [job, second, youthJob];
const missingId = 'unavailable-vacancy';

test.beforeEach(async ({ page, lang }) => {
  await page.addInitScript(language => {
    localStorage.setItem('studenthub.v1', JSON.stringify({
      lang: language,
      onboarded: true,
      profile: { name: 'Аружан Тест', exp: 'Fixture experience' },
    }));
  }, lang);
});

test('the empty matcher waits for the feed and offers a keyboard-accessible link to jobs', async ({ page, lang }) => {
  const pending = Promise.withResolvers<void>();
  await page.route('**/api/content', async route => {
    await pending.promise;
    await route.fulfill({ json: { ...content, jobs: [] } });
  });
  await page.goto('/match');
  const main = page.getByRole('main');
  const heading = main.getByRole('heading', { name: label(lang, 'Әзірге вакансия жоқ', 'Вакансий пока нет') });
  try {
    await expect(main.getByRole('status', { name: label(lang, 'Жүктелуде', 'Загрузка') })).toBeVisible();
    await expect(heading).toHaveCount(0);
  } finally {
    pending.resolve();
  }

  await expect(heading).toBeVisible();
  await expect(main.getByRole('combobox')).toHaveCount(0);
  await expect(main.locator('.big-num')).toHaveCount(0);
  await fits(page);
  const browse = main.getByRole('link', { name: label(lang, 'Вакансиялар тізімін ашу', 'Открыть список вакансий') });
  await expect(browse).toHaveAttribute('href', '/jobs');
  await main.focus();
  await page.keyboard.press('Tab');
  await expect(browse).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/jobs$/);
});

test('a direct link to the second job and the matcher picker show the selected job’s score', async ({ page }) => {
  await withContent(page, { jobs });
  await page.goto(`/match/${second.id}`);
  const main = page.getByRole('main');
  const picker = main.getByRole('combobox', { name: 'Вакансия' });
  const score = main.locator('.big-num');
  await expect(picker).toHaveValue(second.id);
  await expect(score).toHaveText('50%');

  await page.goto('/match');
  await expect(picker).toHaveValue(job.id);
  await expect(score).toHaveText('100%');
  await picker.selectOption(second.id);
  await expect(page).toHaveURL(new RegExp(`/match/${second.id}$`));
  await expect(picker).toHaveValue(second.id);
  await expect(score).toHaveText('50%');
});

test('a stale job link shows the unavailable state without other vacancies, scores or recommendations', async ({ page, lang }) => {
  await withContent(page, { jobs });
  await page.goto(`/match/${missingId}`);
  const main = page.getByRole('main');
  await expect(main.getByRole('heading', { name: label(lang, 'Бұл вакансия қолжетімсіз', 'Эта вакансия недоступна') })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/match/${missingId}$`));
  await expect(main.getByRole('combobox')).toHaveCount(0);
  await expect(main.locator('.big-num')).toHaveCount(0);
  await expect(main.getByRole('heading', { name: label(lang, 'Нені жақсартуға болады', 'Что можно улучшить') })).toHaveCount(0);
  for (const vacancy of jobs) {
    await expect(main).not.toContainText(vacancy.title[lang]);
  }
  await fits(page);
  await main.getByRole('link', { name: label(lang, 'Вакансиялар тізімін ашу', 'Открыть список вакансий') }).click();
  await expect(page).toHaveURL(/\/jobs$/);
});

test('a feed error reports that jobs could not load', async ({ page, lang }) => {
  await page.route('**/api/content', route => route.fulfill({ status: 503, json: {} }));
  await page.goto(`/match/${missingId}`);
  const main = page.getByRole('main');
  await expect(main.getByRole('heading', { name: label(lang, 'Вакансиялар жүктелмеді', 'Не удалось загрузить вакансии') })).toBeVisible();
  await expect(main.getByRole('combobox')).toHaveCount(0);
  await expect(main.getByRole('link', { name: label(lang, 'Вакансиялар тізімін ашу', 'Открыть список вакансий') })).toHaveAttribute('href', '/jobs');
});
