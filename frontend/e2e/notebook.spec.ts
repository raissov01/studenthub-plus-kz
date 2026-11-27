/* «Кітаптан сұра» (FEATURE_NOTEBOOK), mocked API, at 390 px (kk, ru). The library book is a small PDF generated here
   with pdf-lib, served for file 148. (1) In the reader: the first question finds the book not indexed (202), the panel
   shows the progress, asks again by itself and gets an answer whose citation opens page 3; a link /read/148#page=2
   opens at page 2; cards made from pages go into the book's deck. (2) «Менің кітаптарым → Жүктеу»: upload a PDF, ask
   about it, the citation opens the own file in a new tab, delete it. */
import type { Page } from '@playwright/test';
import { PDFDocument, StandardFonts } from 'pdf-lib';
import { test, expect, onboard, label, deviceState } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

const BOOK = '148';
let pdfBytes: Buffer;
test.beforeAll(async () => {
  const doc = await PDFDocument.create();
  const font = await doc.embedFont(StandardFonts.Helvetica);
  for (const t of ['Unit 1. Make', 'Unit 2. Do', 'Unit 3. Review: make a decision, do research.']) {
    const p = doc.addPage([420, 595]);
    p.drawText(t, { x: 40, y: 530, size: 16, font });
  }
  pdfBytes = Buffer.from(await doc.save());
});

test.beforeEach(async ({}, info) => {
  test.skip(info.project.name.endsWith('-360'), 'checked at 390 px');
});

const user = (lang: Lang) => ({ id: 717, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті' });

async function base(page: Page, lang: Lang) {
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, reader: true, notebook: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/applications/my', route => route.fulfill({ json: { applications: [] } }));
  await page.route('**/files/swr/**', route => route.fulfill({ status: 200, contentType: 'application/pdf', body: pdfBytes, headers: { 'content-length': String(pdfBytes.length) } }));
  await page.route('**/api/reader/**', route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/reader/books') return route.fulfill({ json: { items: [] } });
    if (path === `/api/reader/books/${BOOK}`) return route.fulfill({ json: { items: [], progress: null, max: 3000 } });
    return route.fulfill({ json: { ok: true, items: [] } });
  });
}

const answer = (book: string, page: number, lang: Lang) => ({
  found: true,
  text: `Make collocations are reviewed [${label(lang, 'б.', 'с.')} ${page}].`,
  segments: [{ text: 'Make collocations are reviewed ' }, { cite: { book, page } }, { text: '.' }],
  citations: [{ book, page, snippet: 'Unit 3. Review: make a decision, do research.' }],
});

test('in the reader: ask → indexing → cited answer → the citation opens the page; cards into the deck', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await base(page, lang);
  let asks = 0, polls = 0;
  const bodies: Record<string, unknown>[] = [];
  await page.route('**/api/notebook/**', async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === '/api/notebook/ask') {
      bodies.push(req.postDataJSON());
      asks++;
      if (asks === 1) return route.fulfill({ status: 202, json: { book: BOOK, kind: 'library', title: 'IELTS WRITING COLLOCATIONS', status: 'pending', pages: 0, donePages: 0, chunks: 0 } });
      return route.fulfill({ json: answer(BOOK, 3, lang) });
    }
    if (path === `/api/notebook/books/${BOOK}`) {
      polls++;
      return route.fulfill({ json: { book: BOOK, kind: 'library', title: 'x', status: polls > 1 ? 'ready' : 'indexing', pages: 3, donePages: polls > 1 ? 3 : 1, chunks: 3 } });
    }
    if (path === '/api/notebook/study') {
      return route.fulfill({ json: { kind: 'cards', found: true, book: BOOK, from: 1, to: 3, title: 'Collocations', dropped: 1,
        cards: [{ q: 'make a ___', a: 'decision', page: 3, quote: 'make a decision' }, { q: 'do ___', a: 'research', page: 3, quote: 'do research' }] } });
    }
    return route.fallback();
  });
  await onboard(page, lang);
  await page.goto(`/read/${BOOK}`);
  await expect(page.locator('.rd-page[data-page="1"] canvas')).toBeVisible();
  await expect(page.locator('#rdPage')).toContainText('1 / 3');

  await page.locator('#rdAsk').click();
  await page.locator('#nbQ').fill('What does unit 3 review?');
  await page.locator('#nbAsk').click();
  await expect(page.locator('#nbIndexing')).toBeVisible();
  const ans = page.locator('.nb-answer').first();
  await expect(ans).toContainText('Make collocations are reviewed', { timeout: 20_000 });
  await expect(page.locator('#nbIndexing')).toHaveCount(0);
  expect(asks).toBe(2);
  expect(bodies[0]).toEqual({ book: BOOK, question: 'What does unit 3 review?', lang });
  const cite = ans.locator('.nb-cite');
  await expect(cite).toHaveText(t('3-бет', 'с. 3'));
  await cite.click();
  await expect(page.locator('#rdPage')).toContainText('3 / 3');
  await expect(page).toHaveURL(new RegExp(`/read/${BOOK}#page=3$`));
  // at 390 px the panel closes so the page shows
  await expect(page.locator('#rdAskPanel')).toHaveCount(0);

  // cards from pages 1–3 into the book's deck (the same deck as the reader's «Карточка жаса»)
  await page.locator('#rdAsk').click();
  await page.locator('#nbTab-cards').click();
  await page.locator('#nbFrom').fill('1');
  await page.locator('#nbTo').fill('3');
  await page.locator('#nbMake').click();
  await expect(page.locator('#nbResult .nb-cards li')).toHaveCount(2);
  await page.locator('#nbSaveCards').click();
  const st = await deviceState(page);
  const deck = st.decks.find((d: { id: string }) => d.id === `book-${BOOK}`);
  expect(deck.cards).toEqual([
    { q: 'make a ___', a: 'decision', src: `IELTS WRITING COLLOCATIONS, ${t('3-бет', 'с. 3')}` },
    { q: 'do ___', a: 'research', src: `IELTS WRITING COLLOCATIONS, ${t('3-бет', 'с. 3')}` },
  ]);

  // a citation link opens the reader at its page
  await page.goto(`/read/${BOOK}#page=2`);
  await expect(page.locator('#rdPage')).toContainText('2 / 3');
});

test('own upload: upload → ask → the citation opens the file → delete', async ({ page, lang, context }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await base(page, lang);
  let items: Record<string, unknown>[] = [];
  let deleted = '';
  let fileReads = 0;
  const state = { book: 'u5', kind: 'upload', title: 'My lecture', status: 'ready', pages: 3, donePages: 3, chunks: 4, bytes: pdfBytes.length, createdAt: '2026-11-27T10:00:00Z' };
  await page.route('**/api/notebook/**', async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === '/api/notebook/uploads' && req.method() === 'GET') return route.fulfill({ json: { items, max: 10, maxMB: 20, maxPages: 300 } });
    if (path === '/api/notebook/uploads' && req.method() === 'POST') {
      expect(req.headers()['content-type']).toContain('multipart/form-data');
      items = [state];
      return route.fulfill({ status: 201, json: state });
    }
    if (path === '/api/notebook/ask') return route.fulfill({ json: answer('u5', 2, lang) });
    if (path === '/api/notebook/uploads/5/file') { fileReads++; return route.fulfill({ status: 200, contentType: 'application/pdf', body: pdfBytes }); }
    if (path === '/api/notebook/uploads/5' && req.method() === 'DELETE') { deleted = path; items = []; return route.fulfill({ json: { ok: true } }); }
    return route.fallback();
  });
  await onboard(page, lang);
  await page.goto('/tools?t=books');
  await expect(page.locator('#nbUploads')).toBeVisible();
  await page.locator('#nbFile').setInputFiles({ name: 'My lecture.pdf', mimeType: 'application/pdf', buffer: pdfBytes });
  const row = page.locator('.nb-up-row[data-book="u5"]');
  await expect(row).toContainText('My lecture');
  await expect(row).toContainText(t('3 бет · дайын', '3 стр. · готово'));

  await row.getByRole('button', { name: t('Сұрау', 'Спросить') }).click();
  await expect(page.locator('.nb-dialog [role="dialog"]')).toBeVisible();
  await page.locator('#nbQ').fill('What is reviewed?');
  await page.locator('#nbAsk').click();
  const cite = page.locator('.nb-answer .nb-cite');
  await expect(cite).toHaveText(t('2-бет', 'с. 2'));
  // the private file is fetched with the session and handed to a new tab at #page=2 (headless Chromium has no PDF
  // viewer, so the tab downloads it instead of showing it: only the hand-over is checked here)
  const [tab] = await Promise.all([context.waitForEvent('page'), cite.click()]);
  await expect.poll(() => fileReads).toBe(1);
  await tab.close();
  await page.locator('.nb-dialog header button').click();

  page.once('dialog', d => void d.accept());
  await row.getByRole('button', { name: t('«My lecture» өшіру', 'Удалить «My lecture»') }).click();
  await expect(page.locator('.nb-up-row')).toHaveCount(0);
  expect(deleted).toBe('/api/notebook/uploads/5');
});
