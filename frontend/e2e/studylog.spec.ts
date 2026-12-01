/* «Оқу белсенділігі» (FEATURE_STUDYLOG): the grid and the week line from the device's study log. Cards graded in the
   review write one unit each; with the switch off nothing is written; a broken log reads as empty; a signed-in student
   gets the quizzes of the week named in the line. Mocked API; runs on CI only. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, label, fits } from './fixtures';
import { config } from './content';

const LOG_KEY = 'studenthub.studylog.v1';
const almaty = (ms: number) => new Date(ms + 5 * 3600_000).toISOString().slice(0, 10);

async function flags(page: Page, features: Record<string, boolean>) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, ...features } } }));
}
const logOf = (page: Page) => page.evaluate(k => JSON.parse(localStorage.getItem(k) || '{}'), LOG_KEY);

test('studylog: five reviewed cards make today a level-2 cell; with the switch off the review writes nothing', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const deck = { id: 'deck-log', name: 'Log', cards: [1, 2, 3, 4, 5].map(i => ({ q: `Сұрақ ${i}`, a: `Жауап ${i}` })) };
  const review = async () => {
    await page.evaluate(d => { const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}'); s.decks = [d]; localStorage.setItem('studenthub.v1', JSON.stringify(s)); }, deck);
    await page.goto('/review');
    for (let i = 0; i < 5; i++) {
      await page.getByRole('button', { name: t('Жауапты көрсету', 'Показать ответ') }).click();
      await page.getByRole('group', { name: t('Қаншалықты есте қалды?', 'Насколько хорошо помните?') }).getByRole('button').nth(2).click();
    }
  };
  // switch off
  await onboard(page, lang);
  await review();
  await expect(page.locator('#activityGrid')).toHaveCount(0);
  expect(await logOf(page)).toEqual({});

  // switch on, on a device with a broken log
  await page.unroute('**/api/config');
  await flags(page, { studylog: true });
  await page.evaluate(([k, v]) => { localStorage.setItem(k, '{oops'); localStorage.removeItem(v); }, [LOG_KEY, 'studenthub.srs'] as const);
  await page.evaluate(() => new Promise<void>(res => { const r = indexedDB.deleteDatabase('studenthub-study'); r.onsuccess = r.onerror = r.onblocked = () => res(); }));
  await page.reload();
  await review();
  const today = almaty(Date.now());
  const cell = page.locator(`#activityGrid .act-cell[data-ymd="${today}"]`);
  await expect(cell).toHaveAttribute('data-l', '2');
  await expect(page.locator('#activityWeek')).toContainText(t('5 карточка', '5 карточек'));
  await expect(page.locator('#activityGrid [role="img"]')).toHaveAttribute('aria-label', new RegExp(t('Оқу белсенділігі', 'Учебная активность')));
  expect((await logOf(page))[today].cards).toBe(5);
  await fits(page);
});

test('studylog: a signed-in student with an empty device sees an empty grid and «no entries yet»; the quizzes of the week are named', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, points: true, studylog: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 501, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'KATU', faculty: 'IT' }, needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/points/**', route => {
    const p = new URL(route.request().url()).pathname;
    if (p === '/api/points/daily') return route.fulfill({ json: { award: null, me: summary } });
    if (p === '/api/points/me') return route.fulfill({ json: summary });
    return route.fulfill({ json: { rewards: [], redemptions: [] } });
  });
  let asked = 0;
  await page.route('**/api/quiz/attempts**', route => { asked++; return route.fulfill({ json: { attempts: [{ id: 1, quizId: 9, quizTitle: 'Тест', percentage: 80, total: 10, createdAt: new Date().toISOString() }] } }); });
  await onboard(page, lang);
  await page.goto('/points');
  await expect(page.locator('#activityGrid')).toBeVisible();
  await expect(page.locator('#activityWeek')).toHaveText(t('Әзірге жазба жоқ', 'Пока записей нет'));
  expect(await page.locator('#activityGrid .act-cell[data-l="0"]').count()).toBeGreaterThan(0);
  expect(await page.locator('#activityGrid .act-grid .act-cell:not([data-l="0"])').count()).toBe(0);
  expect(asked).toBeGreaterThan(0);
  await fits(page);
  // one card today: the week line names the card and the quiz
  await page.evaluate(([k, d]) => localStorage.setItem(k, JSON.stringify({ [d]: { cards: 1, focusMin: 0, bySubject: {} } })), [LOG_KEY, almaty(Date.now())] as const);
  await page.reload();
  await expect(page.locator('#activityWeek')).toContainText(t('1 карточка', '1 карточка'));
  await expect(page.locator('#activityWeek')).toContainText(t('1 квиз', '1 квиз'));
});

const summary = {
  xp: 150, level: 2, levelXp: 100, nextLevelXp: 300, coins: 5,
  streak: { days: 4, best: 6, freezes: 0, maxFreezes: 1, freezeCost: 20, activeToday: true },
  today: { xp: 5, coins: 1, xpCap: 150, coinsCap: 30 },
  tasks: [], settings: { leaderboardOptOut: false, studyGroup: 'ИС-21' }, recent: [],
};
