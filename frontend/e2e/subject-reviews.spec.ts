/* «Пәндерге пікір» (FEATURE_SUBJECT_REVIEWS), mocked API, at 390 px (kk, ru). (1) An eligible student opens a subject
   from the Platonus gradebook: four reviews say «Пікір аз»; a tip naming the teacher is refused with the words shown;
   the fixed review is sent and the fifth review makes the averages and the moderated tips appear, with «Шағым».
   (2) A student whose Platonus does not have the subject sees no «Пікір жазу». */
import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

test.beforeEach(async ({}, info) => {
  test.skip(info.project.name.endsWith('-360'), 'checked at 390 px');
});

const CODE = 'PHIL 1101';
const UNIS = [{ id: 'kazatu', name: 'KATU', names: { kk: 'ҚАТУ', ru: 'КАТУ' } }];
const user = (lang: Lang) => ({ id: 903, telegramId: null, email: null, emailVerified: false, platonusLinked: true, username: null, name: null, lang, role: 'student',
  university: 'Сейфуллин университеті', faculty: null, course: null, city: null, consentAt: '2026-10-01T00:00:00Z', isAdult: true, createdAt: '2026-10-01T00:00:00Z', scopes: [], blocked: false });
const wk = () => Object.fromEntries(Array.from({ length: 15 }, (_, i) => [String(i + 1), '']));
const subj = (name: string, teacher: string) => ({ name, groups: [{ code: 'PHIL-201-L', teacher, weeks: wk(), tk1: '', tk2: '' }],
  tk1: '78', rk1: '70', r1: '75', tk2: '', rk2: '', r2: '', admission: '', finalControl: '', finalPercent: '', finalLetter: '', coursework: '', practice: '', research: '', columns: {} });
const DATA = { status: 'active', manualEvery: 600, sync: { dailyAt: '2026-11-23T05:00:00Z', semesterAt: null, semesterKey: '2026-1', status: 'ok', error: null, running: false },
  data: {
    gradebook: { fetchedAt: '2026-11-23T05:00:00Z', data: { year: 2026, term: 1, subjects: [subj('Философия (PHIL-201-L)', 'Сидорова С.С.')] } },
    names: { fetchedAt: '2026-11-23T05:00:00Z', data: { byCode: { [CODE]: { ru: 'Философия', kk: 'Философия', codeRu: CODE } }, byName: { 'философия': CODE } } },
  } };

async function mock(page: Page, lang: Lang) {
  await page.route('**/api/config', r => r.fulfill({ json: { ...config, platonusLogin: true, platonusConnect: true, platonusUniversities: UNIS, features: { ...config.features, subject_reviews: true } } }));
  await page.route('**/api/me', r => r.fulfill({ json: { user: user(lang), needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/platonus', r => r.fulfill({ json: { connected: true, status: 'active', university: 'kazatu', loginMask: '2***5', connectedAt: null, lastCheckedAt: null } }));
  await page.route('**/api/me/platonus/data', r => r.fulfill({ json: DATA }));
  await page.route('**/api/me/platonus/certificates', r => r.fulfill({ json: { items: [], perDay: 3, usedToday: 0, institute: 'business', serviceId: 73, cached: false } }));
  await page.route('**/api/me/notifications**', r => r.fulfill({ json: { items: [], unread: 0 } }));
}

/** a stateful mock of /api/subject-reviews: `others` reviews by other students (their ratings), the student's own */
function reviewsApi(opts: { canWrite: boolean; why?: string; others: number[][]; tips: string[] }) {
  const st = { mine: null as null | Record<string, unknown>, puts: [] as Record<string, unknown>[], codes: [] as string[] };
  const handle = async (route: Route) => {
    const req = route.request();
    const url = new URL(req.url());
    if (url.pathname === '/api/subject-reviews/summary') return route.fulfill({ json: { items: {}, min: 5 } });
    if (req.method() === 'PUT') {
      const b = req.postDataJSON() as Record<string, unknown>;
      st.puts.push(b);
      if (typeof b.tip === 'string' && b.tip.includes('Сидорова')) {
        return route.fulfill({ status: 400, json: { error: { code: 'teacher_name', words: ['Сидорованың'], message: 'Пікір пән туралы ғана: оқытушының атын жазбаңыз. Мына сөздерді алып тастаңыз: «Сидорованың».' } } });
      }
      st.mine = { term: b.term, difficulty: b.difficulty, usefulness: b.usefulness, workload: b.workload, tip: b.tip, tipStatus: b.tip ? 'pending' : 'none', tipReason: null, updatedAt: '2026-11-27T10:00:00Z' };
      return route.fulfill({ json: { code: CODE, mine: st.mine } });
    }
    st.codes.push(url.searchParams.get('code') || '');
    const all = st.mine ? [...opts.others, [st.mine.difficulty as number, st.mine.usefulness as number, st.mine.workload as number]] : opts.others;
    const enough = all.length >= 5;
    const avg = (i: number) => Math.round(all.reduce((s, r) => s + r[i], 0) / all.length * 10) / 10;
    return route.fulfill({ json: {
      code: CODE, enough, min: 5, canWrite: opts.canWrite, why: opts.why, mine: st.mine,
      tips: enough ? opts.tips.map((text, i) => ({ id: `6f1c2d3e-0000-4000-8000-00000000000${i}`, text })) : [],
      ...(enough ? { countAtLeast: 5, avg: { difficulty: avg(0), usefulness: avg(1), workload: avg(2) } } : {}),
    } });
  };
  return { st, handle };
}

async function openSubject(page: Page, lang: Lang, first = true) {
  if (first) {
    await onboard(page, lang);
    await page.goto('/grades');
  }
  await page.locator('.gb-card[data-subject^="Философия"]').click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.locator('#subjReviews')).toBeVisible();
  return sheet;
}

test('eligible: «Пікір аз» below 5, a teacher name is refused, the 5th review shows averages and tips', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  const api = reviewsApi({ canWrite: true, others: [[2, 4, 3], [3, 4, 3], [4, 4, 3], [2, 4, 3]], tips: ['Әр семинарға эссе дайындаңыз.'] });
  await page.route(u => u.pathname.startsWith('/api/subject-reviews'), api.handle);
  let sheet = await openSubject(page, lang);
  // the code comes from the names map (the gradebook name carries a group code)
  expect(api.st.codes).toContain(CODE);
  await expect(sheet.locator('#srvFew')).toContainText(t('Пікір аз', 'Отзывов мало'));
  await expect(sheet.locator('#srvAvgs')).toHaveCount(0);
  await expect(sheet.locator('#srvTips')).toHaveCount(0);
  await fits(page);

  await sheet.locator('#srvWrite').click();
  const form = page.getByRole('dialog').locator('#srvForm');
  await expect(form).toBeVisible();
  await expect(form.locator('#srvSave')).toBeDisabled(); // three ratings first
  await form.locator('[data-rate="difficulty"] .chip', { hasText: '5' }).click();
  await form.locator('[data-rate="usefulness"] .chip', { hasText: '2' }).click();
  await form.locator('[data-rate="workload"] .chip', { hasText: '5' }).click();
  await form.locator('#srvYear').selectOption('2025');
  await form.locator('#srvTerm').selectOption('2');
  // a phone is flagged while typing
  await form.locator('#srvTip').fill('Сұрақ болса +7 701 234 5678');
  await expect(form.getByRole('alert')).toContainText(t('Телефон', 'телефон'));
  // the server refuses a teacher name and the student sees which word
  await form.locator('#srvTip').fill('Сидорованың семинарына дайындалыңыз');
  await form.locator('#srvSave').click();
  await expect(form.getByRole('alert')).toContainText('Сидорованың');
  await fits(page);
  await form.locator('#srvTip').fill('Әр семинарға дейін дереккөзді оқып келіңіз');
  await form.locator('#srvSave').click();
  expect(api.st.puts.at(-1)).toMatchObject({ code: CODE, term: '2025-2', difficulty: 5, usefulness: 2, workload: 5, tip: 'Әр семинарға дейін дереккөзді оқып келіңіз' });

  // the 5th review: averages, the count, the published tip with «Шағым»; the own tip waits for the moderator
  await expect(page.locator('#srvForm')).toHaveCount(0);
  sheet = await openSubject(page, lang, false);
  await expect(sheet.locator('#srvAvgs')).toBeVisible();
  await expect(sheet.locator('[data-avg="difficulty"]')).toContainText('3,2');
  await expect(sheet.locator('[data-avg="usefulness"]')).toContainText('3,6');
  await expect(sheet.locator('[data-avg="workload"]')).toContainText('3,4');
  await expect(sheet.locator('#srvCount')).toContainText('5+');
  await expect(sheet.locator('.srv-tip')).toHaveCount(1);
  await expect(sheet.locator('.srv-tip')).not.toContainText('дереккөзді оқып');
  await expect(sheet.locator('.srv-tip .cm-report')).toBeVisible();
  await expect(sheet.locator('#srvMine')).toContainText(t('модератор', 'модератор'));
  await expect(sheet.locator('#srvWrite')).toContainText(t('Пікірімді өзгерту', 'Изменить отзыв'));
  await expect(sheet.locator('#subjReviews')).not.toContainText('Сидорова'); // the gradebook above shows Platonus' own teacher line
  await fits(page);
  // «Шағым» on a tip: the shared reasons plus «written about a teacher», sent with the tip's random key
  let reported: Record<string, unknown> | null = null;
  await page.route('**/api/reports', r => { reported = r.request().postDataJSON(); return r.fulfill({ json: { ok: true, hidden: false } }); });
  await sheet.locator('.srv-tip .cm-report').click();
  const rep = page.getByRole('dialog');
  await rep.getByRole('button', { name: t('Оқытушы туралы жазылған', 'Написано о преподавателе') }).click();
  await rep.getByRole('button', { name: t('Жіберу', 'Отправить') }).click();
  await expect.poll(() => reported).toMatchObject({ kind: 'subject_review_tip', id: '6f1c2d3e-0000-4000-8000-000000000000' });
});

test('ineligible: the subject is not in the student\'s Platonus — no «Пікір жазу», the reason is shown', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await mock(page, lang);
  const api = reviewsApi({ canWrite: false, why: 'not_taken', others: [[3, 3, 3]], tips: [] });
  await page.route(u => u.pathname.startsWith('/api/subject-reviews'), api.handle);
  const sheet = await openSubject(page, lang);
  await expect(sheet.locator('#srvFew')).toBeVisible();
  await expect(sheet.locator('#srvWrite')).toHaveCount(0);
  await expect(sheet.locator('#srvWhy')).toContainText(t('транскриптіңізде', 'транскрипте'));
  expect(api.st.puts).toHaveLength(0);
});
