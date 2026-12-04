import { test, expect, onboard, fits } from './fixtures';
import { none, signedIn } from './admin-helpers';

/* /admin/appeals on a laptop (the kk-1280 project): the admin section list names it under «Модерация» while the social
   feed is on, and the card with the note field and both decisions fits beside the list. */

test('appeals on a laptop: the section list entry, the card fits, keyboard reaches the decision', async ({ page }) => {
  await signedIn(page, 'kk', 'admin', [], { social_feed: true });
  await page.route('**/api/console/me', route => route.fulfill({ json: { ...none, admin: true, moderator: true, moderation: { pending: 0, reports: 0 } } }));
  await page.route('**/api/social/**', route => route.fulfill({ json: { topics: [] } }));
  await page.route('**/api/admin/social/appeals**', route => route.fulfill({ json: { items: [{
    id: 21, target: 'post', item_id: 'p5', post_id: 'p5', title: 'Емтихан кестесі', body: 'Кесте ауысты ма?', status: 'removed', mod_reason: 'spam',
    removed_by_admin: false, hold_reason: null, deleted: false, note: null, author_user_id: 80, author_name: 'Асель Нұрова',
    reports: 0, reasons: {}, notes: [], created_at: '2026-12-02T04:00:00Z', appeal_status: 'open', decided_at: null, decided_by_name: null, decision_note: null,
  }] } }));
  await onboard(page, 'kk');
  await page.goto('/admin/appeals');
  const adm = page.locator('.adm-nav');
  await expect(adm.getByRole('button', { name: 'Ағын апелляциялары', exact: true })).toBeVisible();
  const card = page.getByRole('article', { name: 'Емтихан кестесі' });
  await expect(card).toContainText('Модератор өшірген');
  await expect(card).toContainText('Шағым жоқ (модератор шешімі)');
  await expect(card).toContainText('Түсіндірме жазылмаған.');
  const note = card.getByLabel('Студентке түсіндірме (міндетті емес)');
  await note.focus();
  await page.keyboard.press('Tab');
  await expect(card.getByRole('button', { name: 'Шешімді қалдыру' })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(card.getByRole('button', { name: 'Қайтару және жариялау' })).toBeFocused();
  await fits(page);
});
