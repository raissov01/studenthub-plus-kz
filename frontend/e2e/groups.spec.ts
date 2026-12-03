import type { Page, Route } from '@playwright/test';
import { test, expect, onboard, fits, label } from './fixtures';
import { config } from './content';
import type { Lang } from '../src/lib/types';

/* Study groups (FEATURE_GROUPS) against an in-memory mock of /api/groups. The Go side (RLS, parity, override precedence,
   notification dedup, limits) is covered by backend/internal/groups tests. */

const pad = (n: number) => String(n).padStart(2, '0');
// The browser's clock starts on a Wednesday morning in Almaty inside the term the mocks describe, so «today», the
// next class and «no more classes today» do not depend on when CI runs (an evening run used to find no class left).
// The helpers below read the same moment; the app's «today» is Almaty's (the browser runs in that zone).
const NOW = new Date('2026-11-25T05:00:00Z'); // Wed 25.11.2026 10:00 Asia/Almaty
const now = () => new Date(NOW);
const almaty = (d: Date) => new Date(d.toLocaleString('en-US', { timeZone: 'Asia/Almaty' }));
const ymd = (d: Date) => { const a = almaty(d); return `${a.getFullYear()}-${pad(a.getMonth() + 1)}-${pad(a.getDate())}`; };
const todayWd = () => (almaty(now()).getDay() + 6) % 7;
// install(): the page starts at NOW and its time keeps flowing (a frozen Date.now would stall the app's own debounces)
test.beforeEach(async ({ page }) => { await page.clock.install({ time: NOW }); });

function mock(lang: Lang) {
  const STAROSTA = { id: 601, name: 'Дана Староста', role: 'student', lang, consentAt: '2026-01-01', isAdult: true, university: 'Сейфуллин университеті', faculty: 'IT' };
  const MEMBER = { ...STAROSTA, id: 602, name: 'Аружан Тест' };
  const s = {
    user: STAROSTA as typeof STAROSTA,
    group: null as null | { id: number; university: string; name: string; join_code: string; semester_start: string | null },
    members: [] as number[],
    entries: [] as Record<string, unknown>[],
    overrides: [] as Record<string, unknown>[],
    broadcasts: [] as Record<string, unknown>[],
    inbox: [] as Record<string, unknown>[],
    calls: [] as string[],
    seq: 100,
  };
  const role = () => (s.user.id === 601 ? 'starosta' : 'member');
  const g = () => ({ ...s.group!, role: role(), members: s.members.length });
  const notifyMember = (text: string, link: string) => s.inbox.push({ id: s.inbox.length + 1, category: 'groups', text, link, createdAt: now().toISOString(), readAt: null, read: false });
  const handle = async (route: Route) => {
    const req = route.request();
    const url = new URL(req.url());
    const p = url.pathname, m = req.method();
    const body = req.postData() ? req.postDataJSON() : null;
    s.calls.push(`${m} ${p}`);
    if (p === '/api/config') return route.fulfill({ json: { ...config, features: { ...config.features, groups: true } } });
    if (p === '/api/me') return route.fulfill({ json: { user: s.user, needsConsent: false, inboxUnread: 0 } });
    if (p === '/api/me/inbox') return route.fulfill({ json: { items: s.user.id === 602 ? s.inbox : [], unread: 0, nextBefore: null } });
    if (p === '/api/me/inbox/read') return route.fulfill({ json: { ok: true, marked: 0, unread: 0 } });
    const isMember = s.group && s.members.includes(s.user.id);
    if (p === '/api/groups/mine') {
      return route.fulfill({ json: isMember ? { groups: [g()], entries: s.entries, overrides: s.overrides, broadcasts: s.broadcasts, today: ymd(now()) }
        : { groups: [], entries: [], overrides: [], broadcasts: [], today: ymd(now()) } });
    }
    if (p === '/api/groups' && m === 'POST') {
      expect(body.name).toBe('ВТ-21-1');
      expect(body.university).toBe('Сейфуллин университеті');
      s.group = { id: 7, university: body.university, name: body.name, join_code: 'ABCDEFGH', semester_start: body.semester_start || null };
      s.members = [601];
      return route.fulfill({ status: 201, json: { group: g() } });
    }
    if (p === '/api/groups/join' && m === 'POST') {
      expect(body.code).toBe('ABCDEFGH');
      s.members.push(s.user.id);
      return route.fulfill({ json: { group: g() } });
    }
    if (p === '/api/groups/7' && m === 'GET') {
      if (!isMember) return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'no' } } });
      const members = role() === 'starosta' ? s.members.map(id => ({ user_id: id, name: id === 601 ? STAROSTA.name : MEMBER.name, username: null, role: id === 601 ? 'starosta' : 'member', joined_at: '2026-11-01T00:00:00Z' })) : undefined;
      return route.fulfill({ json: { group: g(), entries: s.entries, overrides: s.overrides, broadcasts: s.broadcasts, members } });
    }
    if (p === '/api/groups/7/entries' && m === 'POST') {
      expect(role(), 'only the starosta writes').toBe('starosta');
      const added = body.entries.map((e: Record<string, unknown>) => ({ ...e, id: ++s.seq, group_id: 7 }));
      s.entries.push(...added);
      return route.fulfill({ status: 201, json: { entries: added } });
    }
    const ov = /^\/api\/groups\/7\/entries\/(\d+)\/overrides\/(\d{4}-\d\d-\d\d)$/.exec(p);
    if (ov && m === 'PUT') {
      const e = s.entries.find(x => x.id === Number(ov[1]))!;
      s.overrides = s.overrides.filter(o => !(o.entry_id === e.id && o.date === ov[2]));
      const o = { entry_id: e.id, group_id: 7, date: ov[2], cancelled: !!body.cancelled, room: body.room ?? null, t: body.t ?? null, end: body.end ?? null, note: body.note || null };
      s.overrides.push(o);
      notifyMember(lang === 'ru' ? `ВТ-21-1: сегодня ${e.t} ${e.subject}\nауд. ${e.room} → ${body.room}` : `ВТ-21-1: бүгін ${e.t} ${e.subject}\nауд. ${e.room} → ${body.room}`, '/timetable');
      return route.fulfill({ json: { override: o } });
    }
    if (p === '/api/groups/7/broadcasts' && m === 'POST') {
      const b = { id: ++s.seq, group_id: 7, body: body.body, due_date: body.due_date || null, link_url: body.link_url || null, created_at: now().toISOString() };
      s.broadcasts.unshift(b);
      notifyMember(`ВТ-21-1: ${body.body}`, '/group?id=7');
      return route.fulfill({ status: 201, json: { broadcast: b } });
    }
    return route.fallback();
  };
  return { s, handle, STAROSTA, MEMBER };
}

async function setup(page: Page, lang: Lang) {
  const m = mock(lang);
  await page.route('**/api/**', m.handle);
  return m;
}

test('groups: starosta creates a group, enters the timetable fast, changes today\'s room, posts an announcement; a member joins by link and sees it all', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const m = await setup(page, lang);
  await onboard(page, lang);

  // /timetable points to the group
  await page.goto('/timetable');
  await page.locator('#ttGroupOpen').click();
  await expect(page).toHaveURL(/\/group$/);
  await page.locator('#gcUni').selectOption('Сейфуллин университеті');
  await page.locator('#gcName').fill('ВТ-21-1');
  await page.locator('#gcStart').fill('2026-09-01');
  await page.getByRole('button', { name: t('Топ құру', 'Создать группу'), exact: true }).click();
  await expect(page).toHaveURL(/\/group\?id=7$/);
  await expect(page.locator('#groupCode')).toHaveText('ABCDEFGH');
  await expect(page.locator('#groupParity')).toContainText(t('Бұл апта', 'Эта неделя'));

  // one class through the form, on today's weekday
  await page.locator('#geSubject').fill('Математика');
  await page.locator('#geDay').selectOption(String(todayWd()));
  await page.locator('#geStart').fill('23:00');
  await page.locator('#geEnd').fill('23:50');
  await page.locator('#geRoom').fill('305');
  await page.locator('#groupEntryForm').getByRole('button', { name: t('Қосу', 'Добавить'), exact: true }).click();
  await expect(page.locator('#groupWeek .tt-row', { hasText: 'Математика' })).toHaveCount(1);

  // paste from a spreadsheet: one bad line is reported, two classes are read
  await page.locator('#groupPaste summary').click();
  // the pasted classes sit on the next two weekdays, so they are never today's earlier «next class» (the form class is at 23:00 today)
  const dayNames = ['Дүйсенбі', 'Сейсенбі', 'Сәрсенбі', 'Бейсенбі', 'Жұма', 'Сенбі', 'Жексенбі'];
  const physicsWd = (todayWd() + 1) % 7, historyWd = (todayWd() + 2) % 7;
  await page.locator('#gpText').fill(`${dayNames[physicsWd]}\t08:00-09:20\tФизика\t214\tАхметов\tЗертханалық\tалым\n${dayNames[historyWd]};10:00;Тарих;101\nFunday\t10:00\tX`);
  await expect(page.locator('#gpPreview')).toContainText('2');
  await expect(page.locator('#gpPreview')).toContainText('3');
  await page.locator('#groupPaste').getByRole('button', { name: t('Кестеге қосу', 'Добавить в расписание') }).click();
  await expect(page.locator('#groupWeek .tt-row')).toHaveCount(3);
  expect(m.s.entries.find(e => e.subject === 'Физика')).toMatchObject({ kind: 'lab', parity: 'num', wd: physicsWd, t: '08:00', end: '09:20' });
  await fits(page);

  // today's room change for one day
  await page.locator('#groupWeek .tt-row', { hasText: 'Математика' }).getByRole('button', { name: new RegExp(t('Бір күнге өзгерту', 'Изменить на один день')) }).click();
  await page.locator('#ovRoom').fill('412');
  await page.locator('#ovSave').click();
  await expect(page.locator('.toast')).toContainText(t('Топқа хабарланды', 'Группа уведомлена'));
  expect(m.s.calls).toContain(`PUT /api/groups/7/entries/101/overrides/${ymd(now())}`);

  // an announcement with a date
  const due = now();
  await page.locator('#gbBody').fill('СӨЖ-ді тапсыру');
  await page.locator('#gbDue').fill(ymd(due));
  await page.getByRole('button', { name: t('Топқа жіберу', 'Отправить группе') }).click();
  await expect(page.locator('#groupNews')).toContainText('СӨЖ-ді тапсыру');
  await expect(page.locator('#groupMembers')).toContainText('Дана Староста');

  // a classmate opens the join link
  m.s.user = m.MEMBER;
  await page.goto('/group?join=ABCDEFGH');
  await expect(page.locator('#gjCode')).toHaveValue('ABCDEFGH');
  await page.getByRole('button', { name: t('Қосылу', 'Вступить'), exact: true }).click();
  await expect(page).toHaveURL(/\/group\?id=7$/);
  await expect(page.locator('#groupEntryForm')).toHaveCount(0); // members do not edit
  await expect(page.locator('#groupMembers')).toHaveCount(0);
  await expect(page.locator('#groupToday')).toContainText('412');
  await fits(page);

  // home: today's group class with the changed room, and the change notice
  await page.goto('/');
  await expect(page.locator('#nextClass')).toContainText('Математика');
  await expect(page.locator('#homeToday .tt-change')).toContainText('412');
  // the announcement's date is in the calendar
  await page.goto('/calendar');
  await expect(page.locator('.cal-day .cal-item', { hasText: 'СӨЖ-ді тапсыру' }).first()).toBeVisible();
  await page.goto('/notifications');
  await expect(page.getByText('412').first()).toBeVisible();
  await fits(page);
});
