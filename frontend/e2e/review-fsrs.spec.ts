import type { Page } from '@playwright/test';
import { test, expect, onboard, label } from './fixtures';
import { cardKey } from '../src/lib/srs';

const DECK = { id: 'deck-fsrs', name: 'FSRS', cards: [{ q: 'Сұраныс заңы', a: 'Баға өссе, сұраныс азаяды' }, { q: 'Икемділік', a: 'Пайыздық өзгеріс' }, { q: 'Тапшылық', a: 'Ресурс аз' }] };
const almatyToday = () => new Date(Date.now() + 5 * 3600_000).toISOString().slice(0, 10);
const plusDays = (d: string, n: number) => new Date(Date.parse(d + 'T00:00:00Z') + n * 86400_000).toISOString().slice(0, 10);

function idbAll(page: Page, store: string) {
  return page.evaluate(s => new Promise<Record<string, unknown>[]>((resolve, reject) => {
    const r = indexedDB.open('studenthub-study');
    r.onerror = () => reject(r.error);
    r.onsuccess = () => {
      const q = r.result.transaction(s).objectStore(s).getAll();
      q.onsuccess = () => { resolve(q.result); r.result.close(); };
      q.onerror = () => reject(q.error);
    };
  }), store);
}
function idbPut(page: Page, store: string, rows: Record<string, unknown>[]) {
  return page.evaluate(([s, list]) => new Promise<void>((resolve, reject) => {
    const r = indexedDB.open('studenthub-study');
    r.onerror = () => reject(r.error);
    r.onsuccess = () => {
      const t = r.result.transaction(s as string, 'readwrite');
      for (const x of list as Record<string, unknown>[]) t.objectStore(s as string).put(x);
      t.oncomplete = () => { r.result.close(); resolve(); };
      t.onerror = () => reject(t.error);
    };
  }), [store, rows] as const);
}
async function seedDeck(page: Page) {
  await page.evaluate(deck => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    s.decks = [deck];
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  }, DECK);
}
/** the days written under the four buttons, in the page language */
async function hints(page: Page, lang: 'kk' | 'ru') {
  const group = page.getByRole('group', { name: label(lang, 'Қаншалықты есте қалды?', 'Насколько хорошо помните?') });
  const texts = await group.getByRole('button').locator('.num').allTextContents();
  expect(texts).toHaveLength(4);
  return texts.map(x => (/\d+/.test(x) ? Number(x.match(/\d+/)![0]) : 0));
}

test('FSRS session: intervals under the buttons grow hard < good < easy, an answer is saved and survives a reload', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await seedDeck(page);
  await page.goto('/review');
  await expect(page.locator('#reviewLeft')).toContainText('3');
  await expect(page.locator('.flash .q')).toHaveText('Сұраныс заңы');
  await page.getByRole('button', { name: t('Жауапты көрсету', 'Показать ответ') }).click();

  const [again, hard, good, easy] = await hints(page, lang);
  expect(again).toBe(0);
  expect(hard).toBeGreaterThanOrEqual(1);
  expect(good).toBeGreaterThan(hard);
  expect(easy).toBeGreaterThan(good);
  const group = page.getByRole('group', { name: t('Қаншалықты есте қалды?', 'Насколько хорошо помните?') });
  await expect(group.getByRole('button').first()).toContainText(t('Қайта', 'Снова'));
  await expect(group.getByRole('button').first()).toContainText(t('бүгін', 'сегодня'));

  await group.getByRole('button', { name: new RegExp('^' + t('Жақсы', 'Хорошо')) }).click();
  await expect(page.locator('#reviewLeft')).toContainText('2');
  await expect.poll(async () => (await idbAll(page, 'srs')).map(x => x.due)).toEqual([plusDays(almatyToday(), good)]);
  const [row] = await idbAll(page, 'srs');
  expect(row).toMatchObject({ key: cardKey(DECK.id, DECK.cards[0].q, DECK.cards[0].a), v: 2, interval: good, phase: 2, reps: 1 });
  expect(row.stability).toBeGreaterThan(0);

  // «Қайта» keeps the card in today's queue and stores it as due today
  await page.getByRole('button', { name: t('Жауапты көрсету', 'Показать ответ') }).click();
  await group.getByRole('button', { name: new RegExp('^' + t('Қайта', 'Снова')) }).click();
  await expect(page.locator('#reviewLeft')).toContainText('2'); // 1 left + the forgotten card again
  await expect.poll(async () => (await idbAll(page, 'srs')).length).toBe(2);

  // after a reload the answered card is not due, the forgotten one is
  await page.goto('/review');
  await expect(page.locator('#reviewLeft')).toContainText('2'); // the forgotten card and the untouched third
  const rows = await idbAll(page, 'srs');
  expect(rows.map(x => x.due).sort()).toEqual([almatyToday(), plusDays(almatyToday(), good)].sort());
  expect(rows.find(x => x.due === almatyToday())).toMatchObject({ phase: 1, interval: 0 });
});

test('«Қайталау қарқыны»: a higher retention shortens the gaps and is remembered', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await seedDeck(page);
  await page.goto('/review');
  await page.getByRole('button', { name: t('Жауапты көрсету', 'Показать ответ') }).click();
  const pace = page.locator('#reviewPace');
  await expect(pace).toContainText(t('Қайталау қарқыны', 'Темп повторения'));
  await expect(pace.getByRole('button', { name: '90%' })).toHaveAttribute('aria-pressed', 'true'); // the default
  const at90 = await hints(page, lang);
  await pace.getByRole('button', { name: '95%' }).click();
  await expect(pace.getByRole('button', { name: '95%' })).toHaveAttribute('aria-pressed', 'true');
  const at95 = await hints(page, lang);
  await pace.getByRole('button', { name: '85%' }).click();
  const at85 = await hints(page, lang);
  expect(at95[3]).toBeLessThan(at90[3]);
  expect(at90[3]).toBeLessThan(at85[3]);
  for (const h of [at85, at90, at95]) { expect(h[1]).toBeLessThan(h[2]); expect(h[2]).toBeLessThan(h[3]); }
  await pace.getByRole('button', { name: '95%' }).click();
  await page.reload();
  await expect(page.locator('#reviewPace').getByRole('button', { name: '95%' })).toHaveAttribute('aria-pressed', 'true');
  expect(await page.evaluate(() => localStorage.getItem('studenthub.retention'))).toBe('0.95');
});

test('cards saved by the old SM-2 scheduler are migrated, keep their due day, and keep working', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const today = almatyToday();
  const key = (i: number) => cardKey(DECK.id, DECK.cards[i].q, DECK.cards[i].a);
  await onboard(page, lang);
  await seedDeck(page);
  await page.goto('/review'); // creates the study database
  await expect(page.locator('#reviewLeft')).toContainText('3');
  const futureDue = plusDays(today, 9);
  await idbPut(page, 'srs', [
    { key: key(0), reps: 4, interval: 13, ease: 2.2, due: futureDue, lapses: 1, last: plusDays(futureDue, -13) }, // not due for 9 more days
    { key: key(1), reps: 3, interval: 6, ease: 2.5, due: plusDays(today, -1), lapses: 0, last: plusDays(today, -7) }, // overdue
    { key: key(2), reps: 0, interval: 0, ease: 1.9, due: today, lapses: 2, last: today }, // forgotten today
  ]);
  await page.goto('/review');
  await expect(page.locator('#reviewLeft')).toContainText('2'); // the future card is not suddenly due
  await expect(page.locator('.flash .q')).toHaveText('Икемділік'); // the most overdue first
  await expect.poll(async () => (await idbAll(page, 'srs')).every(x => x.v === 2)).toBe(true);
  const rows = Object.fromEntries((await idbAll(page, 'srs')).map(x => [x.key as string, x]));
  expect(rows[key(0)]).toMatchObject({ due: futureDue, interval: 13, stability: 13, phase: 2, lapses: 1 });
  expect(rows[key(1)]).toMatchObject({ due: plusDays(today, -1), phase: 2 });
  expect(rows[key(2)]).toMatchObject({ due: today, phase: 3, interval: 0, lapses: 2 });

  // answering the migrated overdue card grows its interval beyond the old 6 days
  await page.getByRole('button', { name: t('Жауапты көрсету', 'Показать ответ') }).click();
  const [, , good] = await hints(page, lang);
  expect(good).toBeGreaterThan(6);
  await page.getByRole('group').getByRole('button', { name: new RegExp('^' + t('Жақсы', 'Хорошо')) }).click();
  await expect.poll(async () => (await idbAll(page, 'srs')).find(x => x.key === key(1))?.due).toBe(plusDays(today, good));
});

test.describe('the scheduler chunk fails to load', () => {
  test.use({ serviceWorkers: 'block' }); // page.route does not see requests a service worker answers
  test('a message and «Қайта жүктеу» appear instead of an endless loading state', async ({ page, lang }) => {
    const t = (kk: string, ru: string) => label(lang, kk, ru);
    await onboard(page, lang);
    await seedDeck(page);
    let blocked = 0;
    await page.route('**/_next/static/chunks/*.js', async route => {
      const res = await route.fetch();
      if ((await res.text()).includes('request_retention')) { blocked++; await route.fulfill({ status: 404, body: 'gone' }); } else await route.fulfill({ response: res });
    });
    await page.goto('/review');
    const alert = page.locator('#main').getByRole('alert');
    await expect(alert).toContainText(t('Қайталау жүктелмеді', 'Не удалось загрузить повторение'));
    expect(blocked).toBeGreaterThan(0);
    await expect(page.locator('#reviewLeft')).toHaveCount(0);
    await page.unroute('**/_next/static/chunks/*.js');
    await alert.getByRole('button', { name: t('Қайта жүктеу', 'Перезагрузить') }).click();
    await expect(page.locator('#reviewLeft')).toContainText('3');
  });
});
