import { readFile } from 'node:fs/promises';
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, deviceState, seedTimetable } from './fixtures';
import { config, content } from './content';

const almatyToday = () => new Date(Date.now() + 5 * 3600_000).toISOString().slice(0, 10);
const plusDays = (d: string, n: number) => new Date(Date.parse(d + 'T00:00:00Z') + n * 86400_000).toISOString().slice(0, 10);

/** every record of a store in the study database (IndexedDB) */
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

const AI_ANSWER = [
  '**ҚОРЫТЫНДЫ:**', 'Сұраныс баға өскенде азаяды.', '',
  '**КАРТОЧКАЛАР:**', 'С: Сұраныс заңы | Ж: Баға өссе, сұраныс азаяды', 'С: Икемділік | Ж: Пайыздық жауап',
].join('\n');

const walKey = 'studenthub.notes.wal';
type StorageFixture = { db: 'normal' | 'unavailable' | 'abort'; wal: 'normal' | 'quota' | 'unavailable'; abortTitle?: string };

async function mockNoteStorage(page: Page, policy: StorageFixture) {
  await page.addInitScript(({ policy, walKey }) => {
    if (sessionStorage.getItem('note-wal-recovered') === '1') policy.wal = 'normal';
    const setItem = Storage.prototype.setItem;
    const getItem = Storage.prototype.getItem;
    Storage.prototype.setItem = function (key, value) {
      if (key === walKey && policy.wal !== 'normal') {
        throw new DOMException('Synthetic write failure', policy.wal === 'quota' ? 'QuotaExceededError' : 'SecurityError');
      }
      setItem.call(this, key, value);
    };
    Storage.prototype.getItem = function (key) {
      if (key === walKey && policy.wal === 'unavailable') throw new DOMException('Synthetic read failure', 'SecurityError');
      return getItem.call(this, key);
    };
    window.addEventListener('note-wal-quota', () => { policy.wal = 'quota'; });
    window.addEventListener('note-wal-recover', () => { policy.wal = 'normal'; sessionStorage.setItem('note-wal-recovered', '1'); });
    window.addEventListener('note-idb-recover', () => { policy.db = 'normal'; });
    if (policy.db === 'unavailable') Object.defineProperty(window, 'indexedDB', { value: undefined });
    if (policy.db === 'abort') {
      const put = IDBObjectStore.prototype.put;
      IDBObjectStore.prototype.put = function (value, key) {
        const request = key === undefined ? put.call(this, value) : put.call(this, value, key);
        if (policy.db === 'abort' && this.name === 'notes' && (!policy.abortTitle || value.title === policy.abortTitle)) request.addEventListener('success', () => {
          sessionStorage.setItem('note-put-succeeded', '1');
          this.transaction.abort();
        });
        return request;
      };
    }
  }, { policy, walKey });
}

async function openNewLecture(page: Page, lang: 'kk' | 'ru') {
  await onboard(page, lang);
  await seedTimetable(page, [1]);
  await page.goto('/notes');
  await page.getByRole('button', { name: label(lang, 'Жаңа конспект', 'Новый конспект') }).click();
  await page.getByRole('dialog').getByRole('button', { name: new RegExp('^' + label(lang, 'Лекция', 'Лекция')) }).click();
  await expect(page).toHaveURL(/\/notes\?id=/);
  return page.getByLabel(label(lang, 'Конспект тақырыбы', 'Тема конспекта'));
}

for (const wal of ['quota', 'unavailable'] as const) {
  test(`notes: IndexedDB unavailable and WAL ${wal}, draft stays open for export and retry`, async ({ page, lang }) => {
    const t = (kk: string, ru: string) => label(lang, kk, ru);
    await mockNoteStorage(page, { db: 'unavailable', wal });
    const title = await openNewLecture(page, lang);
    const status = page.locator('#noteStatus');
    const retry = page.getByRole('button', { name: t('Қайта сақтау', 'Повторить сохранение'), exact: true });
    const unsaved = new RegExp('^' + t('Конспект сақталмады', 'Конспект не сохранился'));
    await expect(status).toHaveText(unsaved);
    await title.fill('Synthetic draft');
    await expect(status).toHaveText(unsaved);
    await expect(title).toHaveValue('Synthetic draft');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: '.md', exact: true }).click()]);
    expect(await readFile(await download.path(), 'utf8')).toContain('# Synthetic draft');

    await page.goBack();
    await expect(page).toHaveURL(/\/notes$/);
    await page.getByRole('button', { name: /Synthetic draft/ }).click();
    await expect(title).toHaveValue('Synthetic draft');
    await expect(status).toHaveText(unsaved);

    await page.evaluate(() => window.dispatchEvent(new Event('note-wal-recover')));
    await retry.click();
    await expect(status).toHaveText(new RegExp('^' + t('Сақталды', 'Сохранено') + ' \\d\\d:\\d\\d$'));
    await page.reload();
    await expect(title).toHaveValue('Synthetic draft');
  });
}

test('notes: WAL quota does not prevent IndexedDB from saving a long block verbatim', async ({ page, lang }) => {
  await mockNoteStorage(page, { db: 'normal', wal: 'quota' });
  const title = await openNewLecture(page, lang);
  const body = page.getByRole('region', { name: label(lang, 'Конспект мәтіні', 'Текст конспекта'), exact: true }).getByRole('textbox').nth(1);
  const longBlock = 'a'.repeat(19_999) + '📚 preserved tail';
  await title.fill('Synthetic IndexedDB draft');
  await body.fill(longBlock);
  await expect(page.locator('#noteStatus')).toHaveText(new RegExp('^' + label(lang, 'Сақталды', 'Сохранено')));
  expect(await idbAll(page, 'notes')).toMatchObject([{ title: 'Synthetic IndexedDB draft' }]);
  expect(await page.evaluate(key => localStorage.getItem(key), walKey)).toBeNull();
  await page.reload();
  await expect(title).toHaveValue('Synthetic IndexedDB draft');
  await expect(body).toHaveValue(longBlock);
});

test('notes: abort uses the current WAL, and a stale WAL cannot replace a committed edit', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mockNoteStorage(page, { db: 'abort', wal: 'normal' });
  await page.clock.setFixedTime(new Date('2026-12-01T09:00:00Z'));
  const title = await openNewLecture(page, lang);
  const status = page.locator('#noteStatus');
  const saved = new RegExp('^' + t('Сақталды', 'Сохранено'));
  await title.fill('Synthetic WAL draft');
  await expect(status).toHaveText(saved);
  expect(await page.evaluate(() => sessionStorage.getItem('note-put-succeeded'))).toBe('1');
  expect(await idbAll(page, 'notes')).toEqual([]);
  await page.reload();
  await expect(title).toHaveValue('Synthetic WAL draft');

  await page.evaluate(() => window.dispatchEvent(new Event('note-wal-quota')));
  await title.fill('Synthetic newer draft');
  await expect(status).toHaveText(new RegExp('^' + t('Конспект сақталмады', 'Конспект не сохранился')));
  await expect(title).toHaveValue('Synthetic newer draft');
  expect(await idbAll(page, 'notes')).toEqual([]);
  expect(await page.evaluate(key => localStorage.getItem(key), walKey)).toContain('Synthetic WAL draft');

  // Both edits have the same timestamp. The old WAL cannot be replaced under quota pressure.
  await page.evaluate(() => window.dispatchEvent(new Event('note-idb-recover')));
  await page.getByRole('button', { name: t('Қайта сақтау', 'Повторить сохранение'), exact: true }).click();
  await expect(status).toHaveText(saved);
  expect(await idbAll(page, 'notes')).toMatchObject([{ title: 'Synthetic newer draft' }]);
  expect(await page.evaluate(key => localStorage.getItem(key), walKey)).toContain('Synthetic WAL draft');
  await page.reload();
  await expect(title).toHaveValue('Synthetic newer draft');
});

test('notes: an earlier IndexedDB commit leaves the newer WAL after the clock goes backwards', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mockNoteStorage(page, { db: 'abort', wal: 'normal', abortTitle: 'Synthetic second edit' });
  const title = await openNewLecture(page, lang);
  await title.evaluate(input => {
    const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
    const nativeNow = Date.now;
    const editAndFlush = (value: string, at: number) => {
      Date.now = () => at;
      setValue.call(input, value);
      input.dispatchEvent(new Event('input', { bubbles: true }));
      window.dispatchEvent(new Event('pagehide'));
    };
    try {
      const now = Date.now();
      editAndFlush('Synthetic first edit', now);
      editAndFlush('Synthetic second edit', now - 1);
    } finally { Date.now = nativeNow; }
  });
  await expect.poll(() => page.evaluate(() => sessionStorage.getItem('note-put-succeeded'))).toBe('1');
  await expect(page.locator('#noteStatus')).toHaveText(new RegExp('^' + t('Сақталды', 'Сохранено')));
  expect(await idbAll(page, 'notes')).toMatchObject([{ title: 'Synthetic first edit' }]);
  expect(await page.evaluate(key => localStorage.getItem(key), walKey)).toContain('Synthetic second edit');
  await page.reload();
  await expect(title).toHaveValue('Synthetic second edit');
});

test('notes: an independent WAL draft survives another tab and can be downloaded or restored', async ({ page, context, lang }) => {
  test.setTimeout(90_000);
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const saved = new RegExp('^' + t('Сақталды', 'Сохранено'));
  const title = await openNewLecture(page, lang);
  await expect(page.locator('#noteStatus')).toHaveText(saved);

  const other = await context.newPage();
  await other.route('**/api/**', route => {
    const path = new URL(route.request().url()).pathname;
    const json = path === '/api/config' ? config : path === '/api/content' ? content : path === '/api/me' ? { user: null } : { ok: true };
    return route.fulfill({ json });
  });
  await other.route('https://fonts.googleapis.com/**', route => route.fulfill({ contentType: 'text/css', body: '' }));
  await other.route('https://telegram.org/js/**', route => route.fulfill({ contentType: 'application/javascript', body: '' }));
  await other.goto(page.url());
  const otherTitle = other.getByLabel(t('Конспект тақырыбы', 'Тема конспекта'));
  await expect(otherTitle).toBeVisible();

  for (const value of ['First tab intermediate', 'First tab committed version']) {
    await title.fill(value);
    await expect(page.locator('#noteStatus')).toHaveText(saved);
    expect(await idbAll(page, 'notes')).toMatchObject([{ title: value }]);
  }
  expect(await page.evaluate(key => localStorage.getItem(key), walKey)).toBeNull();

  // This tab can still write its WAL but cannot open a notes write transaction or read the first tab's revision.
  await other.evaluate(() => {
    const transaction = IDBDatabase.prototype.transaction;
    IDBDatabase.prototype.transaction = function (stores, mode, options) {
      if (stores === 'notes' && mode === 'readwrite') throw new DOMException('Synthetic IndexedDB failure', 'InvalidStateError');
      return transaction.call(this, stores, mode, options);
    };
  });
  await otherTitle.fill('Second tab alternate draft');
  await expect(other.locator('#noteStatus')).toHaveText(saved);
  expect(await other.evaluate(key => localStorage.getItem(key), walKey)).toContain('Second tab alternate draft');

  const conflictLabel = t('Конспектінің екі нұсқасы бар', 'Есть две версии конспекта');
  const conflict = other.getByRole('heading', { name: conflictLabel });
  const main = other.getByRole('region', { name: t('Негізгі нұсқа', 'Основная версия') });
  const alternate = other.getByRole('region', { name: t('Балама нұсқа', 'Другая версия') });
  const restore = alternate.getByRole('button', { name: t('Баламаны қалдыру', 'Оставить другую версию') });
  await other.bringToFront();
  await other.goto('/notes');
  await other.getByRole('searchbox', { name: t('Конспектілерден іздеу', 'Поиск по конспектам') }).fill('Second tab alternate draft');
  await other.getByRole('button', { name: /Second tab alternate draft/ }).click();
  await expect(conflict).toBeFocused();
  await other.reload();
  await expect(conflict).toBeFocused();
  await expect(main.getByText('First tab committed version', { exact: true })).toBeVisible();
  await expect(alternate.getByText('Second tab alternate draft', { exact: true })).toBeVisible();
  await alternate.getByText(t('Конспект мәтінін көру', 'Посмотреть текст конспекта'), { exact: true }).press('Enter');
  await expect(alternate.locator('details')).toHaveAttribute('open', '');
  const [download] = await Promise.all([other.waitForEvent('download'), alternate.getByRole('button', { name: t('Баламаны жүктеу', 'Скачать другую версию') }).click()]);
  expect(await readFile(await download.path(), 'utf8')).toContain('# Second tab alternate draft');

  await page.bringToFront();
  await title.fill('First tab advanced again');
  await expect(page.locator('#noteStatus')).toHaveText(saved);
  expect(await idbAll(page, 'notes')).toMatchObject([{ title: 'First tab advanced again' }]);
  expect(await other.evaluate(key => localStorage.getItem(key), walKey)).toContain('Second tab alternate draft');
  await other.bringToFront();
  await restore.click();
  await expect(other.getByRole('region', { name: conflictLabel }).getByRole('alert')).toContainText(t('Нұсқаны қалдыру мүмкін болмады.', 'Не удалось оставить версию.'));
  expect(await other.evaluate(key => localStorage.getItem(key), walKey)).toContain('Second tab alternate draft');

  await other.reload();
  await expect(main.getByText('First tab advanced again', { exact: true })).toBeVisible();
  await restore.click();
  await expect(otherTitle).toHaveValue('Second tab alternate draft');
  await expect(otherTitle).toBeFocused();
  expect(await idbAll(other, 'notes')).toMatchObject([{ title: 'Second tab alternate draft' }]);
  await other.reload();
  await expect(otherTitle).toHaveValue('Second tab alternate draft');

  // A further edit from the first tab is still an independent branch, even with both stores available.
  await page.bringToFront();
  await title.fill('Another independent draft');
  await expect(page.locator('#noteStatus')).toHaveText(saved);
  expect(await idbAll(page, 'notes')).toMatchObject([{ title: 'Second tab alternate draft' }]);
  expect(await page.evaluate(key => localStorage.getItem(key), walKey)).toContain('Another independent draft');
  await page.reload();
  await expect(page.getByRole('region', { name: t('Балама нұсқа', 'Другая версия') }).getByText('Another independent draft', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: t('Негізгі нұсқаны қалдыру', 'Оставить основную версию') }).click();
  await expect(title).toHaveValue('Second tab alternate draft');
  await expect(title).toBeFocused();
  expect(await page.evaluate(key => localStorage.getItem(key), walKey)).toBeNull();
});

test('study core: subject page from the menu, Cornell note survives reload, export, AI cards, spaced repetition', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await seedTimetable(page, [0, 1, 2, 3, 4, 5, 6]); // every day, so the home «next class» card has one in the morning

  await test.step('subject page (no menu entry: the section is reachable by its address only)', async () => {
    await page.goto('/subjects');
    await expect(page).toHaveURL(/\/subjects$/);
    await expect(page.locator('#subjectList .row')).toHaveCount(3);
    await fits(page);
    await page.locator('#subjectList').getByRole('button', { name: /^Микроэкономика/ }).click();
    await expect(page).toHaveURL(/\/subjects\?id=s[0-9a-z]+$/);
    await expect(page.getByRole('heading', { name: 'Микроэкономика', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: t('4-214 аудитория — картада', 'Аудитория 4-214 на карте') })).toBeVisible();
    await expect(page.getByRole('heading', { name: t('Емтихан', 'Экзамен') })).toBeVisible();
    await fits(page);
  });

  const subjectUrl = page.url();

  await test.step('a Cornell note: write in the three zones, saved, survives a reload', async () => {
    await page.getByRole('button', { name: t('Алғашқы конспект', 'Первый конспект') }).click();
    const sheet = page.getByRole('dialog');
    await sheet.getByRole('button', { name: new RegExp('^' + t('Cornell', 'Корнелл')) }).click();
    await expect(page).toHaveURL(/\/notes\?id=n[0-9a-z]+$/);
    await page.getByLabel(t('Конспект тақырыбы', 'Тема конспекта')).fill('Сұраныс заңы');
    await page.getByRole('region', { name: t('Сұрақтар мен кілт сөздер', 'Вопросы и ключевые слова'), exact: true }).getByRole('textbox').fill('Сұраныс неге азаяды?');
    const main = page.getByRole('region', { name: t('Жазба', 'Записи'), exact: true });
    await main.getByRole('textbox').first().fill('Баға өскенде сұраныс көлемі азаяды, басқа жағдайлар өзгермесе. Икемділік — пайыздық жауап.');
    await main.getByRole('button', { name: t('Тізім', 'Список'), exact: true }).click();
    await expect(main.getByRole('textbox')).toHaveCount(2);
    await expect(main.getByRole('textbox').nth(1)).toBeFocused();
    await page.keyboard.type('Тепе-теңдік баға');
    await page.getByRole('region', { name: t('Қорытынды', 'Итог'), exact: true }).getByRole('textbox').fill('Сұраныс пен баға кері байланысты.');
    await expect(page.locator('#noteStatus')).toHaveText(new RegExp('^' + t('Сақталды', 'Сохранено') + ' \\d\\d:\\d\\d$'));
    await fits(page);
    const stored = await idbAll(page, 'notes');
    expect(stored).toHaveLength(1);
    expect(stored[0]).toMatchObject({ template: 'cornell', title: 'Сұраныс заңы' });

    await page.reload();
    await expect(page.getByLabel(t('Конспект тақырыбы', 'Тема конспекта'))).toHaveValue('Сұраныс заңы');
    await expect(page.getByRole('region', { name: t('Жазба', 'Записи'), exact: true }).getByRole('textbox').nth(1)).toHaveValue('Тепе-теңдік баға');
    await expect(page.getByRole('region', { name: t('Қорытынды', 'Итог'), exact: true }).getByRole('textbox')).toHaveValue('Сұраныс пен баға кері байланысты.');
  });

  await test.step('export as Markdown', async () => {
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: '.md', exact: true }).click()]);
    expect(download.suggestedFilename()).toBe('сұраныс-заңы.md');
    const md = await readFile(await download.path(), 'utf8');
    expect(md).toContain('# Сұраныс заңы');
    expect(md).toContain('## ' + t('Сұрақтар мен кілт сөздер', 'Вопросы и ключевые слова') + '\n\nСұраныс неге азаяды?');
    expect(md).toContain('- Тепе-теңдік баға');
  });

  await test.step('AI unavailable: the reason is shown, nothing breaks', async () => {
    const off = (route: import('@playwright/test').Route) => route.fulfill({ status: 503, json: { error: { code: 'off', message: t('AI-чат уақытша қолжетімсіз.', 'AI-чат временно недоступен.') } } });
    await page.route('**/api/chat', off);
    await page.getByRole('button', { name: t('Қорытып, карточка жаса', 'Итог и карточки'), exact: true }).click();
    await expect(page.locator('.ai-err')).toHaveText(t('AI-чат уақытша қолжетімсіз.', 'AI-чат временно недоступен.'));
    await page.unroute('**/api/chat', off);
  });

  await test.step('AI summary and cards, edited before saving, become a deck of the subject', async () => {
    let sent = '';
    await page.route('**/api/chat', async route => {
      const body = route.request().postDataJSON();
      sent = body.messages.at(-1).content;
      expect(body.messages).toHaveLength(1);
      await route.fulfill({ json: { text: AI_ANSWER } });
    });
    await page.getByRole('button', { name: t('Қорытып, карточка жаса', 'Итог и карточки'), exact: true }).click();
    await expect(page.getByLabel(t('Сұрақ 1', 'Вопрос 1'))).toHaveValue('Сұраныс заңы');
    expect(sent).toContain('Баға өскенде сұраныс');
    expect(sent.length).toBeLessThanOrEqual(2000);
    await expect(page.locator('#aiSum')).toHaveValue('Сұраныс баға өскенде азаяды.');
    await page.getByLabel(t('Жауап 2', 'Ответ 2')).fill('Пайыздық өзгеріс');
    await fits(page);
    await page.getByRole('button', { name: t('Жиынға сақтау', 'Сохранить в набор') }).click();
    const s = await deviceState(page);
    expect(s.decks).toHaveLength(1);
    expect(s.decks[0].subject).toBe(new URL(subjectUrl).searchParams.get('id'));
    expect(s.decks[0].cards).toEqual([{ q: 'Сұраныс заңы', a: 'Баға өссе, сұраныс азаяды' }, { q: 'Икемділік', a: 'Пайыздық өзгеріс' }]);
    // the summary went into the note's summary zone
    await expect(page.getByRole('region', { name: t('Қорытынды', 'Итог'), exact: true }).getByRole('textbox')).toHaveCount(2);
  });

  await test.step('spaced repetition: «Жақсы» moves the card ahead by the days shown on the button; home shows what is still due', async () => {
    await page.goto(subjectUrl);
    await expect(page.getByText(t('Бүгін қайталау: 2 карточка', 'Повторить сегодня: 2 карточки'))).toBeVisible();
    await page.getByRole('button', { name: t('Қайталауды бастау', 'Начать повторение') }).click();
    await expect(page).toHaveURL(/\/review\?id=/);
    await expect(page.locator('.flash .q')).toHaveText('Сұраныс заңы');
    await page.getByRole('button', { name: t('Жауапты көрсету', 'Показать ответ') }).click();
    await expect(page.locator('.flash .q')).toHaveText('Баға өссе, сұраныс азаяды');
    await fits(page);
    const goodBtn = page.getByRole('group', { name: t('Қаншалықты есте қалды?', 'Насколько хорошо помните?') }).getByRole('button', { name: new RegExp('^' + t('Жақсы', 'Хорошо')) });
    const goodDays = Number((await goodBtn.innerText()).match(/\d+/)![0]); // FSRS: the interval is written under the button
    expect(goodDays).toBeGreaterThanOrEqual(1);
    await goodBtn.click();
    await expect(page.locator('#reviewLeft')).toContainText('1');
    await expect.poll(async () => (await idbAll(page, 'srs')).map(x => x.due)).toEqual([plusDays(almatyToday(), goodDays)]);

    // the subjects section has no entry points any more: the home «next class» card shows no subject link
    const morning = new Date(); morning.setHours(8, 0, 0, 0);
    await page.clock.setFixedTime(morning);
    await page.goto('/');
    await expect(page.locator('#homeReview')).toHaveText(t('Бүгін қайталау: 1 карточка', 'Повторить сегодня: 1 карточка'));
    await expect(page.locator('#ncSubject')).toHaveCount(0);
  });
});

test('notes: search, a lecture template from the notes list, and offline opening', async ({ page, context, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await onboard(page, lang);
  await seedTimetable(page);
  await page.goto('/notes');
  await page.getByRole('button', { name: t('Жаңа конспект', 'Новый конспект') }).click();
  const sheet = page.getByRole('dialog');
  await sheet.getByLabel(t('Пән', 'Предмет')).selectOption({ label: 'Статистика' });
  await sheet.getByRole('button', { name: new RegExp('^' + t('Лекция', 'Лекция')) }).click();
  await expect(page).toHaveURL(/\/notes\?id=/);
  const main = page.getByRole('region', { name: t('Конспект мәтіні', 'Текст конспекта'), exact: true });
  await expect(main.getByRole('textbox').first()).toHaveValue(t('Негізгі ойлар', 'Главные мысли'));
  await main.getByRole('textbox').nth(1).fill('Медиана — реттелген қатардың ортасы');
  await expect(page.locator('#noteStatus')).toHaveText(new RegExp('^' + t('Сақталды', 'Сохранено')));
  await fits(page);

  await page.goto('/notes');
  await page.getByRole('searchbox', { name: t('Конспектілерден іздеу', 'Поиск по конспектам') }).fill('медиана');
  await expect(page.locator('#noteList .row')).toHaveCount(1);
  await page.getByRole('searchbox').fill('химия');
  await expect(page.locator('#noteList')).toHaveCount(0);
  await page.getByRole('searchbox').fill('');

  // the saved /notes page opens the note offline (the note id rides in the query)
  await expect.poll(() => page.evaluate(async () => !!(await caches.match(location.origin + '/notes'))), { timeout: 20_000 }).toBe(true);
  await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
  await page.locator('#noteList .row').first().click();
  await expect(page).toHaveURL(/\/notes\?id=n/);
  const url = page.url();
  await context.setOffline(true);
  await page.goto(url);
  await expect(page.getByRole('region', { name: t('Конспект мәтіні', 'Текст конспекта'), exact: true }).getByRole('textbox').nth(1)).toHaveValue('Медиана — реттелген қатардың ортасы');
  await expect(page.getByRole('button', { name: t('Қорытып, карточка жаса', 'Итог и карточки'), exact: true })).toBeDisabled();
  await expect(page.locator('#aiNoteWhy')).toContainText(t('интернет керек', 'нужен интернет'));
  await context.setOffline(false);
});
