import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { none, signedIn } from './admin-helpers';

/* /admin/appeals with a mocked API: the open appeals of «Студент ағыны» (the item, why it was hidden, the report
   reasons and notes, the student's note), reverse (the card leaves the open list), uphold with a note to the student,
   a comment its author deleted (no reverse), the decided filter, a failed load with «Қайталау», and the switch off.
   Server-side rules and authz are covered by backend/internal/social/appeals_test.go. */

type Appeal = Record<string, unknown> & { id: number };

const held = (): Appeal => ({
  id: 11, target: 'post', item_id: 'p1', post_id: 'p1', title: 'Жатақхана туралы', body: 'Жатақханада су жоқ, кім біледі неге?',
  status: 'pending', mod_reason: 'bullying', removed_by_admin: false, hold_reason: 'reports', deleted: false,
  note: 'Бұл ешкімді қудаламайды, тек сұрақ', author_user_id: 77, author_name: 'Дана Ермекова',
  reports: 2, reasons: { bullying: 1, spam: 1 }, notes: ['Маған қатысты жазылған'], created_at: '2026-12-03T05:00:00Z',
  appeal_status: 'open', decided_at: null, decided_by_name: null, decision_note: null,
});
const deletedComment = (): Appeal => ({
  id: 12, target: 'comment', item_id: 'c9', post_id: 'p2', title: null, body: '', status: 'removed', mod_reason: 'abuse',
  removed_by_admin: false, hold_reason: null, deleted: true, note: null, author_user_id: 78, author_name: 'Ерлан Сәбитов',
  reports: 1, reasons: { abuse: 1 }, notes: [], created_at: '2026-12-03T09:30:00Z',
  appeal_status: 'open', decided_at: null, decided_by_name: null, decision_note: null,
});

async function admin(page: Page, lang: 'kk' | 'ru', socialFeed = true) {
  await signedIn(page, lang, 'admin', [], { social_feed: socialFeed });
  await page.route('**/api/console/me', route => route.fulfill({ json: { ...none, admin: true, moderator: true, moderation: { pending: 0, reports: 0 } } }));
  await page.route('**/api/social/**', route => route.fulfill({ json: { topics: [] } }));
}

test('appeals: list, reverse leaves the open list, uphold a deleted comment with a note, decided filter', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await admin(page, lang);
  let open = [held(), deletedComment()];
  const decided: Appeal[] = [];
  const bodies: { id: string; body: unknown }[] = [];
  let lists = 0;
  let release: () => void = () => {};
  const gate = new Promise<void>(r => { release = r; });
  await page.route('**/api/admin/social/appeals**', async (route: Route) => {
    const req = route.request(), url = new URL(req.url());
    if (req.method() === 'GET' && url.pathname === '/api/admin/social/appeals') {
      lists++;
      // the first load fails: the screen says so and offers «Қайталау»
      if (lists === 1) return route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'boom' } } });
      return route.fulfill({ json: { items: url.searchParams.get('status') === 'decided' ? decided : open } });
    }
    const m = url.pathname.match(/\/appeals\/(\d+)\/decision$/);
    if (req.method() === 'POST' && m) {
      const id = Number(m[1]);
      const body = req.postDataJSON() as { action: string; note?: string };
      bodies.push({ id: m[1], body });
      if (id === 11) await gate; // the reverse is in progress until the spec releases it
      const a = open.find(x => x.id === id)!;
      open = open.filter(x => x.id !== id);
      const reversed = body.action === 'reverse';
      decided.unshift({ ...a, appeal_status: reversed ? 'reversed' : 'upheld', status: reversed ? 'published' : 'removed', decided_at: '2026-12-04T07:00:00Z', decided_by_name: 'Аружан Тест', decision_note: body.note ?? null });
      return route.fulfill({ json: { status: reversed ? 'reversed' : 'upheld', item_status: reversed ? 'published' : 'removed' } });
    }
    return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'not found' } } });
  });
  await onboard(page, lang);
  await page.goto('/admin/appeals');

  // the screen's own error card (the app-wide offline bar may show its own «Қайталау» too)
  const failed = page.locator('#adminAppeals .net-state');
  await expect(failed).toBeVisible();
  await failed.getByRole('button', { name: t('Қайталау', 'Повторить') }).click();

  const list = page.getByRole('list', { name: t('Шешілмеген апелляциялар', 'Нерассмотренные апелляции') });
  const first = list.getByRole('article', { name: 'Жатақхана туралы' });
  await expect(first).toBeVisible();
  await expect(first).toContainText('Дана Ермекова');
  await expect(first).toContainText('Жатақханада су жоқ');
  await expect(first).toContainText(t('Шағымдардан кейін жасырылған', 'Скрыто после жалоб'));
  await expect(first).toContainText(t('Буллинг: біреуді әдейі қудалау', 'Травля: целенаправленные нападки на человека'));
  await expect(first).toContainText('Маған қатысты жазылған');
  await expect(first).toContainText('Бұл ешкімді қудаламайды, тек сұрақ');
  await expect(first).toContainText('2026-12-03 10:00'); // Kazakhstan time
  await expect(first.getByRole('link', { name: t('Ағында ашу', 'Открыть в ленте') })).toHaveAttribute('href', '/feed?id=p1');
  await expect(list.locator(':scope > li')).toHaveCount(2);
  await fits(page);

  // reverse: both buttons wait while the request runs, then the card leaves the open list
  const reverse = first.getByRole('button', { name: t('Қайтару және жариялау', 'Восстановить и опубликовать') });
  await reverse.click();
  await expect(first.getByRole('button', { name: t('Шешімді қалдыру', 'Оставить решение') })).toBeDisabled();
  await expect(first.getByRole('button', { name: t('Сақталып жатыр…', 'Сохраняем…') })).toBeDisabled();
  release();
  await expect(page.locator('.toast')).toContainText(t('жазба қайта жарияланды', 'запись снова опубликована'));
  await expect(first).toHaveCount(0);
  await expect(list.locator(':scope > li')).toHaveCount(1);
  expect(bodies[0]).toEqual({ id: '11', body: { action: 'reverse' } });

  // a comment its author deleted: no text, no reverse, uphold with a note to the student
  const second = list.getByRole('article', { name: t('Пікір', 'Комментарий') });
  await expect(second).toContainText(t('Автор бұл пікірді өшірген', 'Автор удалил этот комментарий'));
  await expect(second.getByRole('button', { name: t('Қайтару және жариялау', 'Восстановить и опубликовать') })).toBeDisabled();
  await second.getByLabel(t('Студентке түсіндірме (міндетті емес)', 'Пояснение студенту (необязательно)')).fill('  Ережені қайта оқыңыз  ');
  await second.getByRole('button', { name: t('Шешімді қалдыру', 'Оставить решение') }).click();
  await expect(page.locator('.toast')).toContainText(t('өшірулі күйінде қалды', 'остаётся удалённой'));
  expect(bodies[1]).toEqual({ id: '12', body: { action: 'uphold', note: 'Ережені қайта оқыңыз' } });
  await expect(page.getByText(t('Апелляция жоқ', 'Апелляций нет'))).toBeVisible();

  // the decided ones, newest decision first, with the note sent to the student
  await page.getByRole('button', { name: t('Шешілген', 'Рассмотренные'), exact: true }).click();
  const done = page.getByRole('list', { name: t('Шешілген апелляциялар', 'Рассмотренные апелляции') });
  await expect(done.locator(':scope > li')).toHaveCount(2);
  await expect(done.locator(':scope > li').first()).toContainText('Ережені қайта оқыңыз');
  await expect(done.locator(':scope > li').first()).toContainText(t('Шешім өзгеріссіз', 'Решение оставлено'));
  await expect(done.locator(':scope > li').nth(1)).toContainText(t('Қайтарылды', 'Восстановлено'));
  await expect(done.getByRole('button', { name: t('Шешімді қалдыру', 'Оставить решение') })).toHaveCount(0);
  await fits(page);
});

test('appeals: an appeal gone meanwhile (404) leaves the list with a message', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  await admin(page, lang);
  let gone = false;
  await page.route('**/api/admin/social/appeals**', route => {
    const req = route.request();
    if (req.method() === 'GET') return route.fulfill({ json: { items: gone ? [] : [held()] } });
    gone = true;
    return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'not found' } } });
  });
  await onboard(page, lang);
  await page.goto('/admin/appeals');
  await page.getByRole('button', { name: t('Шешімді қалдыру', 'Оставить решение') }).click();
  await expect(page.locator('.toast')).toContainText(t('Бұл апелляция енді жоқ', 'Этой апелляции уже нет'));
  await expect(page.getByText(t('Апелляция жоқ', 'Апелляций нет'))).toBeVisible();
});

test('appeals: the social feed switched off is the neutral not-found screen, nothing is asked', async ({ page, lang }) => {
  await admin(page, lang, false);
  let asked = 0;
  await page.route('**/api/admin/social/**', route => { asked++; return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'x' } } }); });
  await onboard(page, lang);
  await page.goto('/admin/appeals');
  await expect(page.getByText(label(lang, 'Мұндай бет жоқ.', 'Такой страницы нет.'))).toBeVisible();
  expect(asked).toBe(0);
});
