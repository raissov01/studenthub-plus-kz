import { test, expect, onboard, fits, label, deviceState, timetable } from './fixtures';
import { config } from './content';

// Spec 02 «Тапсырмалар»: assignments with a status, a subject, a due moment; reminders through the server copy.
const almatyToday = () => new Date(Date.now() + 5 * 3600_000).toISOString().slice(0, 10);
const plusDays = (d: string, n: number) => new Date(Date.parse(d + 'T00:00:00Z') + n * 86400_000).toISOString().slice(0, 10);

test('old to-dos migrate (status from done, subject from the title); Upcoming is overdue-first; filters, board, home card and subject tab', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const today = almatyToday();
  await onboard(page, lang);
  // data saved before assignments existed: no status, no subject
  await page.evaluate(([tt, yesterday, soon, tomorrow]) => {
    const s = JSON.parse(localStorage.getItem('studenthub.v1') || '{}');
    s.timetable = tt;
    s.deadlines = [
      { id: 'dlold1', title: 'Статистика: есеп 4', date: soon, time: '', note: '', created: 1, prio: 'mid', done: 0, end: '', place: '', color: 0 },
      { id: 'dlold2', title: 'Микроэкономика СӨЖ 2', date: yesterday, time: '18:00', note: 'эссе', created: 2, prio: 'mid', done: 0, end: '', place: '', color: 0 },
      { id: 'dlold3', title: 'Курстық жұмыс', date: tomorrow, time: '', note: '', created: 3, prio: 'low', done: 1700000000000, end: '', place: '', color: 0 },
    ];
    localStorage.setItem('studenthub.v1', JSON.stringify(s));
  }, [timetable(), plusDays(today, -1), plusDays(today, 3), plusDays(today, 1)] as const);
  await page.reload();

  // home: the overdue one comes first, says so in words, and names its subject
  const card = page.locator('#homeDeadlines');
  const first = card.locator('.cal-home-row').first();
  await expect(first).toContainText('Микроэкономика СӨЖ 2');
  await expect(first.locator('.row-sub')).toContainText('Микроэкономика');
  await expect(first).toContainText(t('Мерзімі өтті', 'Просрочено'));
  await expect(card.locator('.cal-home-row').nth(1).locator('.row-sub')).toContainText('Статистика');

  await page.goto('/calendar');
  await page.getByRole('button', { name: t('Тапсырмалар', 'Задачи'), exact: true }).click();
  const late = page.getByRole('region', { name: new RegExp('^' + t('Мерзімі өтті', 'Просрочено')) });
  const ahead = page.getByRole('region', { name: new RegExp('^' + t('Алда', 'Предстоит')) });
  await expect(late.locator('.task-title')).toHaveText(['Микроэкономика СӨЖ 2']);
  await expect(late.locator('.asg-late')).toHaveText(t('Мерзімі өтті', 'Просрочено'));
  await expect(ahead.locator('.task-title')).toHaveText(['Статистика: есеп 4']);
  await expect(ahead.locator('.asg-subj')).toHaveText('Статистика');
  // the checked-off one is «Тапсырылды», folded away, nothing lost
  await expect(page.locator('details.task-g-done .task-title')).toHaveText(['Курстық жұмыс']);
  await expect(page.locator('.asg-col.st-submitted b')).toHaveText('1');
  await expect(page.locator('.asg-col.st-todo b')).toHaveText('2');
  await fits(page);

  // filters: subject, then status (the board columns)
  await page.locator('#taskSubjFilter').selectOption({ label: 'Статистика' });
  await expect(page.locator('.task-title')).toHaveText(['Статистика: есеп 4']);
  await page.locator('#taskSubjFilter').selectOption('');
  await page.locator('.asg-col.st-submitted').click();
  await expect(page.locator('.asg-col.st-submitted')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.task-title')).toHaveText(['Курстық жұмыс']);
  await page.locator('.asg-col.st-submitted').click();

  // a tap writes the migrated record with every old field intact
  await late.locator('.st-pill').click();
  const saved = (await deviceState(page)).deadlines.find((d: { id: string }) => d.id === 'dlold2');
  expect(saved).toMatchObject({ title: 'Микроэкономика СӨЖ 2', time: '18:00', note: 'эссе', created: 2, status: 'doing', subject: expect.stringMatching(/^s/), grade: null, link: '', remind: true });
  const old3 = (await deviceState(page)).deadlines.find((d: { id: string }) => d.id === 'dlold3');
  expect(old3).toMatchObject({ status: 'submitted', done: 1700000000000, subject: '' });

  // the subject page lists its assignments and adds one with the subject preset
  await page.goto('/subjects');
  await page.locator('#subjectList').getByText('Статистика', { exact: true }).click();
  const tab = page.locator('#subjTaskList');
  await expect(tab.locator('.task-title')).toHaveText(['Статистика: есеп 4']);
  await tab.getByRole('button', { name: '+ ' + t('Тапсырма', 'Задание') }).click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.locator('#dlSubject')).toHaveValue(/^s/);
  await sheet.getByLabel(t('Атауы', 'Название')).fill(t('РК дайындық', 'Подготовка к РК'));
  await sheet.getByRole('button', { name: t('Қосу', 'Добавить'), exact: true }).click();
  await expect(tab.locator('.task-title')).toHaveCount(2);
  await fits(page);
});

test('full form: inline new subject, due time, link, grade; reminders go to the server for a signed-in student and leave when done', async ({ page, lang }) => {
  const t = (kk: string, ru: string) => label(lang, kk, ru);
  const puts: { key: string; body: { title: string; dueAt: string; allDay: boolean } }[] = [];
  const dels: string[] = [];
  const events: string[] = [];
  await page.route('**/api/config', route => route.fulfill({ json: { ...config, features: { ...config.features, assignments: true } } }));
  await page.route('**/api/me', route => route.fulfill({ json: { user: { id: 77, name: 'Аружан Тест', role: 'student', lang, consentAt: '2026-01-01', isAdult: true }, needsConsent: false, inboxUnread: 0 } }));
  await page.route('**/api/me/task-reminders/*', route => {
    const key = decodeURIComponent(new URL(route.request().url()).pathname.split('/').pop()!);
    if (route.request().method() === 'PUT') puts.push({ key, body: route.request().postDataJSON() });
    else dels.push(key);
    return route.fulfill({ json: { ok: true } });
  });
  await page.route('**/api/events', route => {
    try { for (const e of route.request().postDataJSON().events ?? []) events.push(e.name + ':' + (e.props?.source ?? '')); } catch { /* beacon body */ }
    return route.fulfill({ json: { ok: true } });
  });
  await onboard(page, lang);
  const tomorrow = plusDays(almatyToday(), 1);
  await page.goto('/calendar');
  await page.getByRole('button', { name: t('Тапсырмалар', 'Задачи'), exact: true }).click();
  await page.locator('#taskMore').click();
  const sheet = page.getByRole('dialog');
  await expect(sheet.getByRole('heading', { name: t('Тапсырма қосу', 'Добавить задание') })).toBeVisible();
  await sheet.locator('#dlTitle').fill('СӨЖ 3: эссе');
  await sheet.locator('#dlSubject').selectOption('+');
  await sheet.locator('#dlNewSubj').fill('Экология');
  await sheet.locator('#dlDate').fill(tomorrow);
  await sheet.locator('#dlTime').fill('18:00');
  await sheet.locator('#dlLink').fill('ftp://bad');
  await sheet.getByRole('button', { name: t('Қосу', 'Добавить'), exact: true }).click();
  await expect(sheet.getByRole('alert')).toContainText('https://');
  await sheet.locator('#dlLink').fill('https://lms.example.kz/task/3');
  await expect(sheet.locator('#dlRemind')).toBeChecked();
  await fits(page);
  await sheet.getByRole('button', { name: t('Қосу', 'Добавить'), exact: true }).click();
  await expect(sheet).toHaveCount(0);

  const row = page.locator('.task', { hasText: 'СӨЖ 3: эссе' });
  await expect(row.locator('.asg-subj')).toHaveText('Экология');
  await expect(row).toContainText('18:00');
  const rec = (await deviceState(page)).deadlines[0];
  expect(rec).toMatchObject({ title: 'СӨЖ 3: эссе', date: tomorrow, time: '18:00', link: 'https://lms.example.kz/task/3', status: 'todo', remind: true, subject: expect.stringMatching(/^c/) });
  await expect.poll(() => puts.length, { timeout: 10_000 }).toBe(1);
  expect(puts[0]).toEqual({ key: rec.id, body: { title: 'СӨЖ 3: эссе', dueAt: `${tomorrow}T18:00:00+05:00`, allDay: false } });

  // doing keeps the reminder; submitted removes it; graded takes a grade
  await row.locator('.st-pill').click();
  await row.locator('.st-pill').click();
  await expect(row.locator('.st-pill')).toHaveAttribute('data-status', 'submitted');
  await expect.poll(() => dels, { timeout: 10_000 }).toEqual([rec.id]);
  await expect.poll(() => events, { timeout: 10_000 }).toEqual(expect.arrayContaining(['deadline_saved:own', 'task_done:own']));

  await page.locator('details.task-g-done summary').click();
  await page.locator('.task', { hasText: 'СӨЖ 3: эссе' }).getByRole('button', { name: new RegExp('^' + t('Өзгерту: ', 'Изменить: ')) }).click();
  await sheet.getByRole('radio', { name: t('Бағаланды', 'Оценено') }).check();
  await sheet.locator('#dlGrade').fill('150');
  await sheet.getByRole('button', { name: t('Сақтау', 'Сохранить'), exact: true }).click();
  await expect(sheet.getByRole('alert')).toBeVisible();
  await sheet.locator('#dlGrade').fill('92,5');
  await sheet.getByRole('button', { name: t('Сақтау', 'Сохранить'), exact: true }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.locator('.asg-grade')).toHaveText(t('Баға: 92.5', 'Оценка: 92.5'));
  expect((await deviceState(page)).deadlines[0]).toMatchObject({ status: 'graded', grade: 92.5 });
  expect(puts).toHaveLength(1);
});
