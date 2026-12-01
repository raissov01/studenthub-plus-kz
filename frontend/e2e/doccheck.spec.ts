/* «Құжаттарды дайындау»: an opportunity's documents as the student's checklist (tick → progress → after a reload →
   «Менің өтінімдерім»), the Platonus shortcut that only opens the certificate page, a vetted programme page
   (/prep/<key>) with its sources and an own date, the general guide, and the server copy of a signed-in student's
   lists. kk and ru at 390 px, mocked API. */
import type { Page } from '@playwright/test';
import { test, expect, onboard, fits, label, withContent, deviceState } from './fixtures';
import { content, opportunity } from './content';
import { PROGRAMMES } from '../src/features/doccheck/data';
import { textKey, type DocCheck } from '../src/features/doccheck/logic';
import type { Lang } from '../src/lib/types';

test.beforeEach(({}, info) => { test.skip(!/-390$/.test(info.project.name), '390 px projects only'); });

const docs = [
  { kk: 'Түйіндеме', ru: 'Резюме' },
  { kk: 'Транскрипт (ағылшынша)', ru: 'Транскрипт (на английском)' },
  { kk: 'Оқу орнынан анықтама', ru: 'Справка с места учёбы' },
];
const withDocs = (page: Page) => withContent(page, { opportunities: [{ ...opportunity, docs }, ...content.opportunities.slice(1)] });

test('opportunity: tick documents -> progress and days left -> kept after a reload -> in «Менің өтінімдерім»', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await withDocs(page);
  await onboard(page, lang);
  await page.goto('/opportunity/e2e-intern');
  const box = page.locator('#docPrep');
  await expect(box.getByRole('heading')).toHaveText(t('Құжаттарды дайындау', 'Подготовка документов'));
  await expect(box.locator('.doc-item')).toHaveCount(3);
  await expect(box.locator('[data-progress]')).toHaveAttribute('data-progress', '0/3');
  await expect(box).toContainText(t('25 күн қалды', 'Осталось 25 дней'));
  // the transcript and the certificate of study open SIVA's Platonus request page; nothing else does
  await expect(box.locator('.doc-plt')).toHaveCount(2);

  await box.getByLabel(docs[0][lang], { exact: true }).check();
  await box.getByLabel(docs[1][lang], { exact: true }).check();
  await expect(box.locator('[data-progress]')).toHaveAttribute('data-progress', '2/3');
  await expect(box.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '67');
  await fits(page);
  const st = await deviceState(page);
  const list = st.docChecks.find((c: { key: string }) => c.key === 'opp-e2e-intern');
  expect(list.done.sort()).toEqual([textKey(docs[0]), textKey(docs[1])].sort());
  expect(list.total).toBe(3);

  await page.reload();
  await expect(page.locator('#docPrep [data-progress]')).toHaveAttribute('data-progress', '2/3');
  await expect(page.locator('#docPrep').getByLabel(docs[0][lang], { exact: true })).toBeChecked();

  await page.goto('/applications');
  const row = page.locator('#docLists article[data-key="opp-e2e-intern"]');
  await expect(row).toContainText(opportunity.title[lang]);
  await expect(row.locator('[data-progress]')).toHaveAttribute('data-progress', '2/3');
  await expect(row).toContainText(t('25 күн қалды', 'Осталось 25 дней'));
  await fits(page);
  // the row opens the opportunity again
  await row.getByRole('button', { name: opportunity.title[lang] }).click();
  await expect(page).toHaveURL(/\/opportunity\/e2e-intern$/);

  // the shortcut only opens the certificate page: no request is sent from the checklist
  const posts: string[] = [];
  page.on('request', r => { if (r.method() !== 'GET' && /platonus/.test(r.url())) posts.push(r.url()); });
  await page.locator('#docPrep .doc-plt').first().click();
  await expect(page).toHaveURL(/\/certificates$/);
  expect(posts).toEqual([]);
});

test('old ticks of the opportunity page carry over to the new checklist', async ({ page, lang }) => {
  await withDocs(page);
  await onboard(page, lang);
  await page.evaluate(() => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1')!);
    s.oppDocs = { 'e2e-intern': { 2: true } };
    delete s.docChecks;
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  });
  await page.goto('/opportunity/e2e-intern');
  await expect(page.locator('#docPrep [data-progress]')).toHaveAttribute('data-progress', '1/3');
  await expect(page.locator('#docPrep').getByLabel(docs[2][lang], { exact: true })).toBeChecked();
});

test('programme page: official sources, an own date, the card shows the progress, the general guide', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const p = PROGRAMMES.find(x => x.key === 'sch-chevening')!;
  await onboard(page, lang);
  await page.goto('/masters');
  await page.locator('[data-prep="sch-chevening"]').click();
  await expect(page).toHaveURL(/\/prep\/sch-chevening$/);
  const box = page.locator('#docPrep');
  await expect(box.locator('.doc-item')).toHaveCount(p.docs.length);
  // every item shows its official source
  await expect(box.locator('.doc-item a.doc-src')).toHaveCount(p.docs.length);
  expect(await box.locator('.doc-item a.doc-src').first().getAttribute('href')).toBe(p.docs[0].url);
  await box.getByLabel(p.docs[0].name[lang], { exact: true }).check();
  const day = new Date(Date.now() + 5 * 3600_000 + 40 * 86400_000).toISOString().slice(0, 10);
  await page.locator('#docOwnDate').fill(day);
  await expect(box).toContainText(t('40 күн қалды', 'Осталось 40 дней'));
  await expect(box.locator('[data-progress]')).toHaveAttribute('data-progress', `1/${p.docs.length}`);
  await fits(page);

  await page.goto('/masters');
  await expect(page.locator('[data-prep="sch-chevening"]')).toContainText(`1/${p.docs.length}`);
  await page.goto('/applications');
  await expect(page.locator('#docLists article[data-key="prog-sch-chevening"]')).toContainText(t('40 күн қалды', 'Осталось 40 дней'));
  // the student can clear a list: it leaves «Менің өтінімдерім» and the device
  await page.locator('#docLists article[data-key="prog-sch-chevening"] .doc-clear').click();
  await page.getByRole('dialog').getByRole('button', { name: t('Иә, тазалау', 'Да, очистить') }).click();
  await expect(page.locator('#docLists')).toHaveCount(0);
  expect((await deviceState(page)).docChecks).toEqual([]);
  // set it again for the guide step below
  await page.goto('/prep/sch-chevening');
  await page.locator('#docPrep').getByLabel(p.docs[0].name[lang], { exact: true }).check();

  await page.goto('/prep/sch-chevening');
  await page.locator('#prepGuide').click();
  await expect(page).toHaveURL(/\/docguide\/masters$/);
  await expect(page.locator('#docGuide')).toContainText(t('Жалпы бағдар', 'Общий ориентир'));
  await expect(page.locator('#docTopics [data-topic="passport"]')).toContainText(t('15 жұмыс күні', '15 рабочих дней'));
  await expect(page.locator('#docTopics [data-topic="transcript_en"] .doc-plt')).toBeVisible();
  await fits(page);
});

const user = (lang: Lang) => ({ id: 616, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'Экономика' });

const accountChecks = (page: Page): Promise<DocCheck[]> => page.evaluate(() => JSON.parse(localStorage.getItem('studenthub.doccheck.owner.616') || '[]'));

test('signed in: the server copy merges in and a tick is sent', async ({ page, lang }) => {
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/applications/my', route => route.fulfill({ json: { applications: [] } }));
  await page.route('**/api/me/opp-reminders**', route => route.fulfill({ json: { items: [] } }));
  const gks = PROGRAMMES.find(x => x.key === 'sch-gks')!;
  let items = [{ key: 'prog-sch-gks', title: { kk: 'GKS', ru: 'GKS' }, done: [gks.docs[0].key], total: gks.docs.length, deadline: '', at: Date.now() - 60_000 }];
  const puts: { key: string; done: string[] }[] = [];
  await page.route('**/api/me/doc-checklists**', async route => {
    const req = route.request();
    const key = decodeURIComponent(new URL(req.url()).pathname.split('/').pop()!);
    if (req.method() === 'GET') return route.fulfill({ json: { items } });
    if (req.method() === 'PUT') {
      const b = req.postDataJSON();
      puts.push({ key, done: b.done });
      items = [...items.filter(i => i.key !== key), { key, ...b }];
      return route.fulfill({ json: { key, applied: true } });
    }
    return route.fulfill({ json: { deleted: true } });
  });
  await onboard(page, lang);
  // the list from another device shows up
  await page.goto('/applications');
  await expect(page.locator('#docLists article[data-key="prog-sch-gks"] [data-progress]')).toHaveAttribute('data-progress', `1/${gks.docs.length}`);
  // a tick on this device goes to the server
  await page.goto('/prep/sch-gks');
  await expect(page.locator('#docPrep').getByLabel(gks.docs[0].name[lang], { exact: true })).toBeChecked();
  await page.locator('#docPrep').getByLabel(gks.docs[1].name[lang], { exact: true }).check();
  await expect.poll(() => puts.findLast(p => p.key === 'prog-sch-gks')?.done.length ?? 0).toBe(2);
  // clearing goes to the server as an empty copy (so the other devices clear it too) and then leaves this device
  await page.goto('/applications');
  await page.locator('#docLists article[data-key="prog-sch-gks"] .doc-clear').click();
  await page.getByRole('dialog').getByRole('button', { name: label(lang, 'Иә, тазалау', 'Да, очистить') }).click();
  await expect(page.locator('#docLists')).toHaveCount(0);
  await expect.poll(() => puts.findLast(p => p.key === 'prog-sch-gks')?.done.length ?? -1).toBe(0);
  await expect.poll(async () => (await accountChecks(page)).length).toBe(0);
});

test('a rejected new list stays on this device and can be retried', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  const gks = PROGRAMMES.find(x => x.key === 'sch-gks')!;
  const key = 'prog-sch-gks';
  let accepts = false;
  let items: DocCheck[] = [];
  const attempts: DocCheck[] = [];
  await page.route('**/api/me/doc-checklists**', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { items } });
    const sent = { ...route.request().postDataJSON(), key } as DocCheck;
    attempts.push(sent);
    if (!accepts) return route.fulfill({ status: 400, json: { error: { code: 'too_many', message: 'fixture' } } });
    items = [sent];
    return route.fulfill({ json: { key, applied: true } });
  });
  await onboard(page, lang);
  await page.goto('/prep/sch-gks');
  const doc = page.locator('#docPrep');
  const checkbox = doc.getByLabel(gks.docs[0].name[lang], { exact: true });
  await checkbox.check();
  const retry = doc.getByRole('button', { name: t('Синхрондауды қайталау', 'Повторить синхронизацию') });
  await expect(doc.getByRole('status')).toContainText(t('Құжат тізімдері синхрондалмады.', 'Списки документов не синхронизированы.'));
  await expect(checkbox).toBeChecked();
  expect(items).toEqual([]);
  expect(await accountChecks(page)).toEqual([attempts[0]]);
  accepts = true;
  await retry.focus();
  await retry.press('Enter');
  // the button is renamed while the sync runs, so its absence does not yet mean the PUT has landed
  await expect.poll(() => items).toEqual([attempts[0]]);
  await expect(retry).toHaveCount(0);
  expect(attempts).toHaveLength(2);
});

test('a concurrent clear wins even if it landed between pull and push', async ({ page, lang }) => {
  await page.route('**/api/me', route => route.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  const gks = PROGRAMMES.find(x => x.key === 'sch-gks')!;
  const key = 'prog-sch-gks';
  let server: DocCheck = { key, title: { kk: 'GKS', ru: 'GKS' }, done: [gks.docs[0].key], total: gks.docs.length, deadline: '', at: Date.now() - 60_000 };
  let pushes = 0;
  let pulls = 0;
  await page.route('**/api/me/doc-checklists**', route => {
    if (route.request().method() === 'GET') {
      pulls++;
      return route.fulfill({ json: { items: [server] } });
    }
    pushes++;
    const { at } = route.request().postDataJSON();
    server = { ...server, done: [], at }; // cleared on the second device with the same version time
    return route.fulfill({ json: { key, applied: false } });
  });
  await onboard(page, lang);
  await page.goto('/prep/sch-gks');
  const doc = page.locator('#docPrep');
  await expect(doc.getByLabel(gks.docs[0].name[lang], { exact: true })).toBeChecked();
  const initialPulls = pulls;
  await doc.getByLabel(gks.docs[1].name[lang], { exact: true }).check();
  await expect(doc.locator('[data-progress]')).toHaveAttribute('data-progress', `0/${gks.docs.length}`);
  expect(await accountChecks(page)).toEqual([]);
  expect(pulls).toBeGreaterThanOrEqual(initialPulls + 2);
  expect(pushes).toBe(1);
});
