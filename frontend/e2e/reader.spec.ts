/* The in-app reader (/read/<id>, FEATURE_READER), mocked API, at 390 px (kk, ru) and 1440 px (kk-1440). The book is a
   small PDF generated here with pdf-lib (not a real book), served for the library's file 148; its text-mode JSON is a
   fixture too. /files/* is served the way the edge Caddy serves it (docs/READER.md «Файлдарға кіру»): only with a
   session (the sh_session cookie or the Mini App's Bearer token), 401 otherwise. Signed out: the library and the reader
   ask to sign in and no file is fetched. Signed in: open, highlight, draw, sticky note, flashcard, reload → everything
   is still there, export with the marks burned in; the marks go to POST /api/reader/books/148/sync and come back from
   the server on another device. A session that ran out (401 from /files): «sign in again», not a broken page. Mini App:
   the book, the text and a figure load with the Bearer token, «Жүктеу» saves through a blob. Text mode: a highlight
   made in the text shows on the PDF page. Screenshots go to READER_SHOTS (the report's scratchpad) when set. */
import type { Page, Request } from '@playwright/test';
import { PDFDocument, PDFName, PDFArray, StandardFonts, rgb } from 'pdf-lib';
import { test, expect, onboard, label, deviceState, fits } from './fixtures';
import type { Lang } from '../src/lib/types';

const BOOK = '148';
const SHOTS = process.env.READER_SHOTS || '';
const LINES = [
  ['Unit 1. Collocations with make', 'Students often make a decision before they make an effort.', 'Make progress every day and make a plan.'],
  ['Unit 2. Collocations with do', 'Do your homework and do research carefully.', 'Do a favour, do business, do the dishes.'],
  ['Unit 3. Review', 'Write five sentences with make and do.', 'Check the answers with a partner.'],
];

let pdfBytes: Buffer;
test.beforeAll(async () => {
  const doc = await PDFDocument.create();
  const font = await doc.embedFont(StandardFonts.Helvetica);
  const bold = await doc.embedFont(StandardFonts.HelveticaBold);
  for (const [head, ...body] of LINES) {
    const p = doc.addPage([420, 595]);
    p.drawRectangle({ x: 0, y: 0, width: 420, height: 595, color: rgb(1, 1, 1) });
    p.drawText(head, { x: 40, y: 530, size: 18, font: bold });
    body.forEach((t, i) => p.drawText(t, { x: 40, y: 480 - i * 30, size: 12, font }));
  }
  pdfBytes = Buffer.from(await doc.save());
});

const reflow = {
  v: 1, fileId: BOOK, pages: 3, lang: 'en', tool: 'fixture',
  toc: LINES.map((l, i) => ({ id: `p${i + 1}-1`, level: 1, text: l[0] })),
  blocks: [
    ...LINES.flatMap((l, i) => [
      { id: `p${i + 1}-1`, t: 'h1', page: i + 1, text: l[0] },
      { id: `p${i + 1}-2`, t: 'p', page: i + 1, text: l[1] },
      { id: `p${i + 1}-3`, t: 'p', page: i + 1, text: l[2] },
    ]),
    { id: 'p3-4', t: 'img', page: 3, src: `${BOOK}/fig-1.webp`, w: 2, h: 2, alt: 'Figure 1' },
  ],
};
/** a 2×2 PNG (served as the figure) */
const FIGURE = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAFklEQVR4nGP8z8DAwMDAxMDAwMDAAAANHQEDasKb6QAAAABJRU5ErkJggg==', 'base64');

const SESSION = { name: 'sh_session', value: 'e2e-session' };
const MINI_TOKEN = 'e2e-mini-app-token';
/** the request carries a session, as the edge Caddy's forward_auth asks the API (cookie or Mini App Bearer) */
async function hasSession(req: Request) {
  const h = await req.allHeaders();
  return (h.cookie ?? '').includes(`${SESSION.name}=`) || h.authorization === `Bearer ${MINI_TOKEN}`;
}
const refused = { status: 401, json: { error: { code: 'unauthorized', message: 'Алдымен аккаунтқа кіріңіз (Telegram не email).' } } };

/** /files/* as in production: the file with a session, 401 without; GET /api/auth/files (the same check, which the
    reader asks before opening a book) answers 204 / 401 alike. `asked` collects every file request. */
async function serveBook(page: Page, asked: string[] = []) {
  await page.route('**/api/auth/files', async route => ((await hasSession(route.request())) ? route.fulfill({ status: 204 }) : route.fulfill(refused)));
  await page.route('**/files/swr/**', async route => {
    asked.push(route.request().url());
    if (!await hasSession(route.request())) return route.fulfill(refused);
    return route.fulfill({ status: 200, contentType: 'application/pdf', body: pdfBytes, headers: { 'content-length': String(pdfBytes.length) } });
  });
  await page.route('**/files/swr-text/**', async route => {
    asked.push(route.request().url());
    if (!await hasSession(route.request())) return route.fulfill(refused);
    if (route.request().url().endsWith('.webp')) return route.fulfill({ contentType: 'image/png', body: FIGURE });
    return route.fulfill({ json: reflow });
  });
  return asked;
}

/** the browser holds the session cookie (HttpOnly in production; here only the mocks look at it) */
async function sessionCookie(page: Page) {
  await page.context().addCookies([{ ...SESSION, url: test.info().project.use.baseURL! }]);
}

const user = (lang: Lang) => ({ id: 717, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті' });

/** a stateful mock of the reader API, signed in with the session cookie (`cookie: false`: /api/me says signed in, but
    the browser has no session any more, so /files answers 401) */
async function readerApi(page: Page, lang: Lang, start: Record<string, unknown>[] = [], { cookie = true } = {}) {
  if (cookie) await sessionCookie(page);
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/applications/my', route => route.fulfill({ json: { applications: [] } }));
  let items = [...start];
  const syncs: { upserts: Record<string, unknown>[]; deletes: unknown[] }[] = [];
  const progress: unknown[] = [];
  await page.route('**/api/reader/**', async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === '/api/reader/books') return route.fulfill({ json: { items: [] } });
    if (path === `/api/reader/books/${BOOK}` && req.method() === 'GET') return route.fulfill({ json: { items, progress: null, max: 3000 } });
    if (path === `/api/reader/books/${BOOK}/sync`) {
      const b = req.postDataJSON();
      syncs.push(b);
      for (const u of b.upserts) items = [...items.filter(x => x.id !== u.id), u];
      for (const d of b.deletes) items = items.map(x => (x.id === d.id ? { ...x, deleted: true, rev: d.rev } : x));
      return route.fulfill({ json: { items: [...b.upserts, ...b.deletes.map((d: { id: string }) => items.find(x => x.id === d.id)).filter(Boolean)] } });
    }
    if (path === `/api/reader/books/${BOOK}/progress`) { progress.push(req.postDataJSON()); return route.fulfill({ json: { ok: true } }); }
    return route.fallback();
  });
  return { syncs, progress, items: () => items };
}

async function openBook(page: Page) {
  await page.goto(`/read/${BOOK}`);
  await expect(page.locator('.rd-page[data-page="1"] canvas')).toBeVisible();
  await expect(page.locator('.rd-page[data-page="1"] .textLayer span').first()).toBeAttached({ timeout: 20_000 });
}

/** select exactly these words in the page's text layer (as a long-press / drag would) and lift the pointer there;
    a mouse drag is approximate in a proportional font, so the range is set through the DOM */
async function selectWords(page: Page, pageNo: number, words: string) {
  const span = page.locator(`.rd-page[data-page="${pageNo}"] .textLayer span`, { hasText: words }).first();
  await span.scrollIntoViewIfNeeded();
  await span.evaluate((el, w) => {
    const node = el.firstChild!;
    const at = (node.textContent ?? '').indexOf(w);
    const r = document.createRange();
    r.setStart(node, at); r.setEnd(node, at + w.length);
    const sel = window.getSelection()!;
    sel.removeAllRanges(); sel.addRange(r);
    el.dispatchEvent(new PointerEvent('pointerup', { bubbles: true }));
  }, words);
}

const shot = async (page: Page, name: string, info: { project: { name: string } }) => {
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/reader-${name}-${info.project.name}.png` });
};

test.beforeEach(async ({}, info) => {
  test.skip(info.project.name.endsWith('-360'), 'the reader is checked at 390 and 1440 px');
});

const signInHeading = /Аккаунтқа кіру|Telegram арқылы кіру|Вход в аккаунт|Вход через Telegram/;

test('signed out: the library and the reader ask to sign in, no file is fetched', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const asked = await serveBook(page);
  await onboard(page, lang);
  await page.goto('/useful');
  await page.getByRole('tab', { name: t('Файлдар кітапханасы', 'Библиотека файлов') }).click();
  // the list is there as before, with a sign-in card above it
  await expect(page.getByText(t('Файлдарды жүктеу және оқу үшін аккаунтқа кіріңіз.', 'Чтобы скачивать и читать файлы, войдите в аккаунт.'), { exact: false })).toBeVisible();
  await page.getByLabel(t('Файлдардан іздеу', 'Поиск по файлам')).fill('IELTS WRITING COLLOCATIONS');
  const card = page.locator('article.card', { hasText: 'IELTS WRITING COLLOCATIONS' }).first();
  // «Оқу»: the sign-in sheet, the page stays
  await card.locator(`a.read-link[href="/read/${BOOK}"]`).click();
  await expect(page.getByRole('dialog').getByRole('heading', { name: signInHeading })).toBeVisible();
  await expect(page).toHaveURL(/\/useful/);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  // «Жүктеу»: the sign-in sheet, no download
  let downloads = 0;
  page.on('download', () => { downloads++; });
  await card.getByRole('link', { name: new RegExp(t('Жүктеу', 'Скачать')) }).first().click();
  await expect(page.getByRole('dialog').getByRole('heading', { name: signInHeading })).toBeVisible();
  await page.keyboard.press('Escape');
  // /read/<id> opened directly: a sign-in screen, not a broken reader
  await page.goto(`/read/${BOOK}`);
  await expect(page.locator('#rdNeedSignIn')).toHaveText(t('Кітапты оқу үшін кіріңіз', 'Войдите, чтобы читать книгу'));
  await expect(page.locator('.rd-page')).toHaveCount(0);
  await fits(page);
  expect(asked).toEqual([]);
  expect(downloads).toBe(0);
});

test('signed in: highlight, draw, note and card stay after a reload; export burns them in', async ({ page, lang }, info) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await serveBook(page);
  await readerApi(page, lang);
  await onboard(page, lang);
  // the library offers «Оқу» for hosted PDFs
  await page.goto('/useful');
  await page.getByRole('tab', { name: t('Файлдар кітапханасы', 'Библиотека файлов') }).click();
  await page.getByLabel(t('Файлдардан іздеу', 'Поиск по файлам')).fill('IELTS WRITING COLLOCATIONS');
  await page.locator(`a.read-link[href="/read/${BOOK}"]`).first().click();
  await expect(page).toHaveURL(new RegExp(`/read/${BOOK}$`));
  await expect(page.locator('.rd-page[data-page="1"] .textLayer span').first()).toBeAttached({ timeout: 20_000 });
  await expect(page.locator('.rd-title b')).toContainText('IELTS WRITING COLLOCATIONS');
  await fits(page);

  // highlight with the highlighter tool
  await page.locator('#rdHl').click();
  await selectWords(page, 1, 'make a decision');
  await expect(page.locator('.rd-page[data-page="1"] .rd-hl i[data-c="yellow"]')).toHaveCount(1);

  // draw with the pen
  await page.locator('#rdPen').click();
  const pg = (await page.locator('.rd-page[data-page="1"]').boundingBox())!;
  // a zigzag under the text, inside the visible part of the page at any width
  const y0 = pg.y + Math.min(pg.height * 0.6, 360);
  await page.mouse.move(pg.x + pg.width * 0.2, y0);
  await page.mouse.down();
  for (let i = 1; i <= 10; i++) await page.mouse.move(pg.x + pg.width * (0.2 + i * 0.04), y0 + (i % 2) * 12);
  await page.mouse.up();
  await expect(page.locator('.rd-page[data-page="1"] .rd-ink path[d^="M"]')).toHaveCount(1);
  // undo / redo the stroke
  await page.locator('#rdUndo').click();
  await expect(page.locator('.rd-page[data-page="1"] .rd-ink path[d^="M"]')).toHaveCount(0);
  // at 390 px redo sits in the bottom bar's «⋯» menu (the bar never scrolls sideways)
  if (await page.locator('#rdRedo').isVisible()) await page.locator('#rdRedo').click();
  else { await page.locator('#rdToolMore').click(); await page.locator('#rdRedoM').click(); }
  await expect(page.locator('.rd-page[data-page="1"] .rd-ink path[d^="M"]')).toHaveCount(1);

  // sticky note
  await page.locator('#rdNote').click();
  await page.mouse.click(pg.x + pg.width * 0.8, pg.y + Math.min(pg.height * 0.15, 120));
  await page.locator('#rdNoteText').fill(t('Мұны емтиханға дейін қайтала', 'Повторить перед экзаменом'));
  await page.locator('#rdNoteSave').click();
  await expect(page.locator('.rd-page[data-page="1"] .rd-notepin')).toHaveCount(1);

  // a flashcard from a selection
  await page.getByRole('button', { name: t('Оқу және белгілеу', 'Чтение и выделение') }).click();
  await selectWords(page, 1, 'make an effort');
  await expect(page.locator('#rdPop')).toBeVisible();
  await page.locator('#rdPop').getByRole('button', { name: t('Карточка жаса', 'Сделать карточку') }).click();
  await page.locator('#rdCardA').fill(t('күш салу', 'приложить усилие'));
  await page.locator('#rdCardSave').click();
  const st = await deviceState(page);
  const deck = st.decks.find((d: { id: string }) => d.id === `book-${BOOK}`);
  expect(deck.cards).toEqual([{ q: 'make an effort', a: t('күш салу', 'приложить усилие'), src: `IELTS WRITING COLLOCATIONS, ${t('1-бет', 'с. 1')}` }]);
  await shot(page, 'page', info);

  // reload: all marks come back
  await page.reload();
  await expect(page.locator('.rd-page[data-page="1"] .rd-hl i[data-c="yellow"]')).toHaveCount(1);
  await expect(page.locator('.rd-page[data-page="1"] .rd-ink path[d^="M"]')).toHaveCount(1);
  await expect(page.locator('.rd-page[data-page="1"] .rd-notepin')).toHaveCount(1);
  // the bottom bar fits the screen: no sideways scroll, with the colour row open too
  await page.locator('#rdHl').click();
  expect(await page.locator('.rd-tools').evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  await page.getByRole('button', { name: t('Оқу және белгілеу', 'Чтение и выделение') }).click();
  await page.locator('#rdMarks').click();
  await expect(page.locator('#rdMarksPanel .rd-item')).toHaveCount(3);
  await shot(page, 'marks', info);
  await page.locator('#rdMarks').click();

  // export: the PDF copy carries the note as an annotation and is bigger than the source
  await page.locator('#rdMore').click();
  const [dl] = await Promise.all([page.waitForEvent('download'), page.locator('#rdExport').click()]);
  expect(dl.suggestedFilename()).toMatch(/\(SIVA\)\.pdf$/);
  const out = await PDFDocument.load(await (await import('node:fs/promises')).readFile((await dl.path())!));
  expect(out.getPageCount()).toBe(3);
  expect(out.getPage(0).node.lookupMaybe(PDFName.of('Annots'), PDFArray)?.size()).toBe(1);

  // «Менің кітаптарым» lists the book with its page
  await page.goto('/useful');
  await page.getByRole('tab', { name: t('Файлдар кітапханасы', 'Библиотека файлов') }).click();
  await expect(page.locator('#myBooks')).toContainText('IELTS WRITING COLLOCATIONS');
});

test('signed in: marks sync to the account and come back on another device', async ({ page, lang, browser }) => {
  await serveBook(page);
  const api = await readerApi(page, lang);
  await onboard(page, lang);
  await openBook(page);
  await page.locator('#rdHl').click();
  await page.locator('#rdHl ~ .rd-dots [data-c="green"]').click();
  await selectWords(page, 2, 'do research');
  await expect(page.locator('.rd-page[data-page="2"] .rd-hl i[data-c="green"]')).toHaveCount(1);
  await expect.poll(() => api.syncs.flatMap(s => s.upserts).length, { timeout: 30_000 }).toBeGreaterThan(0);
  const sent = api.syncs.flatMap(s => s.upserts)[0] as { kind: string; page: number; color: string; data: { quote: string; rects: number[][] } };
  expect(sent).toMatchObject({ kind: 'highlight', page: 2, color: 'green', data: { quote: 'do research' } });
  // page-relative rectangles, inside the page
  for (const r of sent.data.rects) for (const v of r) expect(v >= 0 && v <= 1).toBe(true);
  await expect(page.locator('#rdSignIn')).toHaveCount(0);

  // a fresh device (empty IndexedDB) gets it from the server
  const ctx2 = await browser.newContext({ viewport: page.viewportSize()!, locale: lang === 'kk' ? 'kk-KZ' : 'ru-RU' });
  const p2 = await ctx2.newPage();
  await p2.route('**/api/**', route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/config') return route.fulfill({ json: { features: {} } });
    if (path === '/api/content') return route.fulfill({ json: {} });
    return route.fulfill({ status: 404, json: { error: { code: 'not_found' } } });
  });
  await serveBook(p2);
  await readerApi(p2, lang, api.items());
  await p2.goto(`/read/${BOOK}`);
  await p2.locator('#rdPage').waitFor();
  await p2.evaluate(() => document.querySelector('[data-page="2"]')?.scrollIntoView());
  await expect(p2.locator('.rd-page[data-page="2"] .rd-hl i[data-c="green"]')).toHaveCount(1, { timeout: 20_000 });
  await ctx2.close();
});

test('text mode: SIVA typography, a highlight made in the text shows on the PDF page', async ({ page, lang }, info) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await serveBook(page);
  await readerApi(page, lang);
  await onboard(page, lang);
  await openBook(page);
  await page.locator('#rdMode').click();
  const article = page.getByTestId('reader-text');
  await expect(article.locator('h2').first()).toHaveText('Unit 1. Collocations with make');
  const font = await article.locator('p').first().evaluate(el => getComputedStyle(el).fontFamily);
  expect(font).toContain('Golos Text');
  // the figure is a plain same-origin <img> with a cookie session (the cookie goes with it)
  await expect(article.locator('figure img')).toHaveAttribute('src', `/files/swr-text/${BOOK}/fig-1.webp`);
  // larger text, sepia paper
  await page.locator('#rdMore').click();
  await page.locator('#rdFs').fill('22');
  await page.getByRole('button', { name: t('Сепия', 'Сепия') }).click();
  await page.locator('#rdMore').click();
  expect(await article.locator('p').first().evaluate(el => getComputedStyle(el).fontSize)).toBe('22px');
  await expect(page.locator('.rd')).toHaveAttribute('data-paper', 'sepia');
  await expect(page.locator('.rd-tools')).toContainText(t('тек бет режимінде', 'только в режиме страниц'));
  // highlight «make progress» in the text
  await page.locator('#rdHl').click();
  const p = article.locator('p', { hasText: 'Make progress every day' });
  const box = (await p.boundingBox())!;
  await page.mouse.move(box.x + 2, box.y + 10);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width * 0.35, box.y + 10, { steps: 8 });
  await page.mouse.up();
  await expect(article.locator('mark[data-c="yellow"]')).toHaveCount(1);
  await shot(page, 'text', info);
  // back to the page: the same words are highlighted on the PDF
  await page.locator('#rdMode').click();
  await expect(page.locator('.rd-page[data-page="1"] .rd-hl i[data-c="yellow"]').first()).toBeVisible({ timeout: 20_000 });
  await fits(page);
});

test('no text version served: page mode only, no toggle and no error; «Менің кітаптарым» in Оқу құралдары', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.route('**/files/swr/**', async route => (await hasSession(route.request())
    ? route.fulfill({ status: 200, contentType: 'application/pdf', body: pdfBytes, headers: { 'content-length': String(pdfBytes.length) } })
    : route.fulfill(refused)));
  let asked = 0;
  await page.route('**/files/swr-text/**', async route => { asked++; return (await hasSession(route.request())) ? route.fulfill({ status: 404, body: 'not found' }) : route.fulfill(refused); });
  await readerApi(page, lang);
  await onboard(page, lang);
  // «Менің кітаптарым» before any book: how to start
  await page.goto('/tools?t=books');
  await expect(page.locator('#myBooksOpenLib')).toBeVisible();
  await openBook(page);
  await expect.poll(() => asked).toBeGreaterThan(0);
  await expect(page.locator('#rdMode')).toHaveCount(0);
  await expect(page.locator('.rd-state')).toHaveCount(0);
  await expect(page.getByRole('button', { name: t('Артқа', 'Назад') }).first()).toBeVisible();
  await fits(page);
  // the book is now listed under Оқу құралдары → Менің кітаптарым, and opens again
  await page.goto('/tools?t=books');
  await expect(page.locator('#myBooks')).toContainText('IELTS WRITING COLLOCATIONS');
  await page.locator(`#myBooks a[href="/read/${BOOK}"]`).click();
  await expect(page).toHaveURL(new RegExp(`/read/${BOOK}$`));
});

test('a session that ran out: /files answers 401, the reader asks to sign in again instead of a broken page', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const asked = await serveBook(page);
  await readerApi(page, lang, [], { cookie: false });
  await onboard(page, lang);
  await page.goto(`/read/${BOOK}`);
  await expect(page.locator('#rdNeedSignIn')).toHaveText(t('Қайта кіріңіз', 'Войдите снова'));
  await expect(page.locator('.rd-state')).toContainText(t('Кіру мерзімі бітті', 'Сессия истекла'));
  await expect(page.locator('.rd-page')).toHaveCount(0);
  // the check said 401 first: pdf.js never asked for the book
  expect(asked.filter(u => u.includes('/files/swr/'))).toEqual([]);
  await expect(page.locator('#rdSignInGo')).toBeVisible();
  await fits(page);
});

test('Mini App (Bearer token, no cookie): the book, text mode and a figure load with the token; «Жүктеу» saves through a blob', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const asked = await serveBook(page);
  // inside Telegram: the WebApp object is there, the session is the token the sign-in answers with (kept in memory)
  await page.addInitScript(([l]) => {
    sessionStorage.setItem('studenthub.inTelegram', '1');
    localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: l, onboarded: true, theme: 'light', profile: { name: 'Аружан Тест', course: '2', spec: 'econ', gpa: null, phone: '', skills: [] } }));
    const noop = () => {};
    (window as unknown as { Telegram: unknown }).Telegram = { WebApp: {
      initData: 'query_id=e2e&user=%7B%22id%22%3A717%7D&hash=x', initDataUnsafe: {}, colorScheme: 'light', themeParams: {},
      ready: noop, expand: noop, openTelegramLink: noop, onEvent: noop, BackButton: { show: noop, hide: noop, onClick: noop, offClick: noop },
    } };
  }, [lang]);
  const bearer = async (req: Request) => (await req.allHeaders()).authorization === `Bearer ${MINI_TOKEN}`;
  await page.route('**/api/me', async route => route.fulfill({ json: (await bearer(route.request())) ? { user: user(lang), needsConsent: false, inboxUnread: 0 } : { user: null, needsConsent: false } }));
  await page.route('**/api/auth/telegram/webapp', route => route.fulfill({ json: { user: user(lang), needsConsent: false, token: MINI_TOKEN } }));
  await page.route('**/api/applications/my', route => route.fulfill({ json: { applications: [] } }));
  await page.route('**/api/reader/**', route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/reader/books') return route.fulfill({ json: { items: [] } });
    if (path === `/api/reader/books/${BOOK}`) return route.fulfill({ json: { items: [], progress: null, max: 3000 } });
    return route.fulfill({ json: { ok: true, items: [] } });
  });
  await page.goto(`/read/${BOOK}`);
  await expect(page.locator('.rd-page[data-page="1"] canvas')).toBeVisible({ timeout: 20_000 });
  await expect(page.locator('.rd-page[data-page="1"] .textLayer span').first()).toBeAttached({ timeout: 20_000 });
  // text mode: the JSON came with the token, the figure is a blob made from a fetch with it
  await page.locator('#rdMode').click();
  const article = page.getByTestId('reader-text');
  await expect(article.locator('h2').first()).toHaveText('Unit 1. Collocations with make');
  // in Bearer mode a figure is fetched only once its place nears the screen (IntersectionObserver)
  await article.locator('figure').first().scrollIntoViewIfNeeded();
  const img = article.locator('figure img');
  await expect(img).toHaveAttribute('src', /^blob:/);
  await expect.poll(() => img.evaluate(el => (el as HTMLImageElement).naturalWidth)).toBe(2);
  // every /files request carried the token (a refused one would have been 401)
  expect(asked.some(u => u.includes('/files/swr/'))).toBe(true);
  expect(asked.some(u => u.endsWith('.json'))).toBe(true);
  expect(asked.some(u => u.endsWith('.webp'))).toBe(true);
  // «Түпнұсқа файлды жүктеу»: fetched with the token and saved under the served name
  await page.locator('#rdMore').click();
  const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('link', { name: new RegExp(t('Түпнұсқа файлды жүктеу', 'Скачать исходный файл')) }).click()]);
  expect(dl.suggestedFilename()).toBe('148_IELTS WRITING COLLOCATIONS.pdf');
  expect((await PDFDocument.load(await (await import('node:fs/promises')).readFile((await dl.path())!))).getPageCount()).toBe(3);
});
