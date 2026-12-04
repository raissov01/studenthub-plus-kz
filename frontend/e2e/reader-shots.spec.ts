/* Review screenshots of real library books in both reader modes (docs/READER.md). Runs only when READER_BOOKS points
   at a folder with the books (<served name>.pdf) and READER_TEXT at the reflow output (<id>.json, <id>/fig-N.webp);
   the books are licensed material and never committed. Shots go to READER_SHOTS. */
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { test, expect } from './fixtures';

const BOOKS = process.env.READER_BOOKS || '';
const TEXT = process.env.READER_TEXT || '';
const SHOTS = process.env.READER_SHOTS || '.';
const ONLY = (process.env.READER_IDS || '').split(',').filter(Boolean);
const SAMPLES = ([['147', 10], ['148', 3], ['337', 2]] as [string, number][]).filter(([id]) => !ONLY.length || ONLY.includes(id));

test.skip(!BOOKS || !TEXT, 'READER_BOOKS / READER_TEXT not set');

for (const [id, pageNo] of SAMPLES) {
  test(`book ${id}: page mode and text mode`, async ({ page }, info) => {
    test.skip(info.project.name.endsWith('-360') || info.project.name.startsWith('ru-'), 'kk 390 and 1440 only');
    await page.route('**/files/swr/**', async route => {
      const name = decodeURIComponent(new URL(route.request().url()).pathname.split('/').pop()!);
      await route.fulfill({ body: await readFile(join(BOOKS, name)), contentType: 'application/pdf' });
    });
    await page.route('**/files/swr-text/**', async route => {
      const rel = decodeURIComponent(new URL(route.request().url()).pathname.replace('/files/swr-text/', ''));
      await route.fulfill({ body: await readFile(join(TEXT, rel)), contentType: rel.endsWith('.json') ? 'application/json' : 'image/webp' });
    });
    // the library files are for signed-in accounts (docs/READER.md «Файлдарға кіру»)
    await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 717, name: 'Тест', role: 'student', lang: 'kk', consentAt: '2026-01-01', isAdult: true }, needsConsent: false, inboxUnread: 0 } }));
    await page.route('**/api/applications/my', route => route.fulfill({ json: { applications: [] } }));
    await page.route('**/api/reader/**', route => route.fulfill({ json: { items: [], progress: null, max: 3000 } }));
    await page.addInitScript(() => localStorage.setItem('studenthub.v1', JSON.stringify({ v: 1, lang: 'kk', onboarded: true, theme: 'light', profile: { name: 'Тест', course: '2', spec: 'econ', gpa: null, phone: '', skills: [] } })));
    await page.goto(`/read/${id}`);
    await expect(page.locator('.rd-page[data-page="1"] canvas')).toBeVisible({ timeout: 30_000 });
    for (let i = 1; i < pageNo; i++) { await page.keyboard.press('ArrowRight'); await page.waitForTimeout(350); }
    await page.waitForTimeout(2500);
    await page.screenshot({ path: `${SHOTS}/reader-book${id}-page-${info.project.name}.png` });
    await page.locator('#rdMode').click();
    await expect(page.getByTestId('reader-text').locator('[data-b]').first()).toBeVisible({ timeout: 20_000 });
    await page.waitForTimeout(800);
    await page.screenshot({ path: `${SHOTS}/reader-book${id}-text-${info.project.name}.png` });
  });
}
