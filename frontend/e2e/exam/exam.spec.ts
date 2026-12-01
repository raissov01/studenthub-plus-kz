import type { BrowserContext, Page } from '@playwright/test';
import { test, expect, sql, type Actor } from '../real-api/helpers';
import { ieltsBundle, satBundle } from './bundles';

// Exam simulator runner against the real Go API and Postgres: start → answer → flag → reload resumes → offline/online
// → time-up auto-submit → next module → results and answer review; the single-tab lock with takeover; the IELTS
// Reading split pane. Content is an ORIGINAL sample bundle (e2e/exam/bundles.ts) imported through the admin API.

const SHOTS = process.env.SIM_SHOTS_DIR || 'test-results/exam/shots';
/** the phone projects (360 and 390 px) use the navigator sheet and the stacked split pane */
const phone = (project: string) => !project.endsWith('1440');
/** nothing sticks out sideways: no page scroll and no clipped runner chrome (header, footer, question area) */
async function noSideways(page: Page, name: string) {
  const bad = await page.evaluate(() => {
    const out: string[] = [];
    const root = document.scrollingElement!;
    if (root.scrollWidth > root.clientWidth + 1) out.push(`page ${root.scrollWidth} > ${root.clientWidth}`);
    for (const sel of ['.xr-head', '.xr-foot', '.xr-main', '.xr-pane:not(.off)', '.simp']) {
      document.querySelectorAll<HTMLElement>(sel).forEach(el => {
        if (el.offsetParent !== null && el.scrollWidth > el.clientWidth + 1) out.push(`${sel} ${el.scrollWidth} > ${el.clientWidth}`);
      });
    }
    return out;
  });
  expect(bad, `horizontal overflow on «${name}»`).toEqual([]);
}
const shot = async (page: Page, name: string, project: string) => {
  await noSideways(page, name);
  await page.screenshot({ path: `${SHOTS}/simfe-${name}-${project.replace(/^kk-/, '')}.png` });
};

/** import as the admin, approve every key (the human key check is the admin UI's job), publish, make the exam live */
async function publish(admin: Actor, baseURL: string, bundle: { exam: string; form: { slug: string } }): Promise<number> {
  const r = await admin.page.request.post('/api/admin/exam/imports', { headers: { Origin: baseURL }, data: bundle });
  expect(r.status(), await r.text()).toBe(201);
  const { form_id } = await r.json() as { form_id: number };
  sql(`update exam_items set review_status = 'approved', key_checked_at = now() where form_id = $1`, form_id);
  sql(`update exam_forms set status = 'published', published_at = now() where id = $1`, form_id);
  sql(`update exams set is_live = true where code = $1`, bundle.exam);
  return form_id;
}

/** the Desmos script is replaced by a stub with the same entry point (no third-party network in tests) */
async function fakeDesmos(context: BrowserContext) {
  await context.route('https://www.desmos.com/**', route => route.fulfill({
    contentType: 'application/javascript',
    body: `window.Desmos = { GraphingCalculator(el) { el.innerHTML = '<p data-testid="fake-desmos">Desmos stub</p>';
      return { destroy() {}, getState() { return {}; }, setState() {}, resize() {} }; } };`,
  }));
}

async function startAttempt(page: Page, formId: number) {
  // the first visit of /sim/<id> in a run makes `next dev` compile the route and reload the page. That reload either
  // aborts this navigation (net::ERR_ABORTED) or, when the page being left reloads itself first, quietly lands on the
  // previous URL (seen in CI: /sim/<id> ended on /sim without a single /api/exam/form request). Dev-server artefacts
  // only: navigate again until the intro of this form is really there.
  const start = page.getByRole('button', { name: 'Тестті бастау' });
  await expect(async () => {
    await page.goto(`/sim/${formId}`).catch((e: Error) => { if (!/ERR_ABORTED/.test(e.message)) throw e; });
    await expect(start).toBeDisabled({ timeout: 8_000 });
  }).toPass({ timeout: 60_000 });
  await page.getByLabel('Ережелермен таныстым').check();
  await start.click();
  await page.waitForURL(/\/sim\/a\/\d+$/);
  const attemptId = Number(page.url().split('/').pop());
  await page.getByRole('button', { name: 'Бастау' }).click();
  await expect(page.getByRole('timer', { name: 'Қалған уақыт' })).toBeVisible();
  return attemptId;
}

/** «Сұрақ N / M»: in the header on wide screens, the footer pill's name on a phone (below 420 px only the pill) */
const qCount = (page: Page, text: string) => page.getByText(text).or(page.getByRole('button', { name: text })).filter({ visible: true }).first();
const waitSync = (page: Page) => page.waitForResponse(r => /\/api\/exam\/attempts\/\d+\/sync$/.test(r.url()) && r.ok());

test('SAT: answer, flag, reload resumes, offline queue, time-up auto-submit, results and review', async ({ actor, baseURL }, info) => {
  const project = info.project.name;
  const admin = await actor(`Exam admin ${project}`, { admin: true });
  const formId = await publish(admin, baseURL!, satBundle(`sat-e2e-${Date.now().toString(36)}`));
  const s = await actor(`Exam student ${project}`);
  const page = s.page;
  page.on('dialog', d => d.accept());
  await fakeDesmos(page.context());

  // S01 catalogue: the form card and the disclaimer
  await page.goto('/sim');
  await expect(page.getByRole('main').getByRole('heading', { name: 'Емтихан симуляторлары', level: 1, exact: true })).toBeVisible();
  await expect(page.getByText('SIVA — студенттер жасаған бейресми қосымша', { exact: false })).toBeVisible();
  await expect(page.getByText('Тыңдалым · жақында').first()).toBeVisible();
  await shot(page, 'catalog', project);

  const attemptId = await startAttempt(page, formId);
  const [run] = sql<{ id: number }>(`select id from exam_module_runs where attempt_id = $1 order by position limit 1`, attemptId);

  // Q1: pick A by click; Q2: keyboard (arrow keys move and select within the radio group) and flag it
  await page.getByRole('radio').nth(0).click();
  await expect(page.getByRole('radio').nth(0)).toHaveAttribute('aria-checked', 'true');
  await page.getByRole('button', { name: 'Келесі' }).click();
  await page.getByRole('radio').nth(0).focus();
  await page.keyboard.press('ArrowDown');
  await expect(page.getByRole('radio').nth(1)).toHaveAttribute('aria-checked', 'true');
  await page.getByRole('button', { name: 'Қарауға белгілеу' }).click();
  await expect(page.getByRole('button', { name: 'Белгіленді' })).toHaveAttribute('aria-pressed', 'true');
  // Q3: the eliminator crosses out D
  await page.getByRole('button', { name: 'Келесі' }).click();
  await page.getByRole('button', { name: /ABC|Жауап жою құралы/ }).click();
  await page.getByRole('button', { name: 'D нұсқасын жою' }).click();
  await expect(page.getByRole('button', { name: 'D нұсқасын қайтару' })).toBeVisible();
  await waitSync(page);
  await expect.poll(() => sql<{ n: number }>(`select count(*)::int n from exam_responses where attempt_id = $1 and (value is not null or marked or cardinality(eliminated) > 0)`, attemptId)[0].n).toBe(3);
  await shot(page, 'sat-rw', project);

  // navigator: Q1 answered, Q2 answered + flagged, Q3 current (desktop side panel or the phone sheet)
  if (phone(project)) await page.getByRole('button', { name: /Сұрақ 3 \/ 5/ }).click();
  const nav = page.getByRole('list', { name: 'Сұрақтар навигаторы' });
  await expect(nav.getByRole('button', { name: 'Сұрақ 2, жауап берілді, белгіленген' })).toBeVisible();
  await expect(nav.getByRole('button', { name: /^Сұрақ 3, жауапсыз, қазіргі$/ })).toBeVisible();
  // arrow keys move along the grid
  await nav.getByRole('button', { name: /^Сұрақ 3/ }).focus();
  await page.keyboard.press('ArrowRight');
  await expect(nav.getByRole('button', { name: /^Сұрақ 4/ })).toBeFocused();
  if (phone(project)) { await shot(page, 'navigator', project); await page.keyboard.press('Escape'); }

  // display settings: yellow on black, then back
  await page.getByRole('button', { name: 'Көрініс' }).click();
  await page.getByRole('dialog').getByLabel('Сары / қара').check();
  await expect(page.locator('.xr')).toHaveAttribute('data-exam-contrast', 'yob');
  await page.keyboard.press('Escape');
  await shot(page, 'sat-rw-yob', project);
  await page.getByRole('button', { name: 'Көрініс' }).click();
  await page.getByRole('dialog').getByLabel('Стандарт').check();
  await page.keyboard.press('Escape');

  // reload: answers, flag and the current question come back
  await page.reload();
  await expect(qCount(page, 'Сұрақ 3 / 5')).toBeVisible();
  await expect(page.getByRole('button', { name: 'D нұсқасын қайтару' })).toBeHidden(); // the ABC tool is off after a reload…
  await page.getByRole('button', { name: 'Артқа' }).click();
  await expect(page.getByRole('radio').nth(1)).toHaveAttribute('aria-checked', 'true');
  await expect(page.getByRole('button', { name: 'Белгіленді' })).toHaveAttribute('aria-pressed', 'true');

  // offline: the answer stays on the device, the banner says so; online again → synced
  await page.context().setOffline(true);
  await page.getByRole('button', { name: 'Келесі' }).click();
  await page.getByRole('button', { name: 'Келесі' }).click();
  await page.getByRole('radio').nth(0).click(); // Q4 = A
  await expect(page.getByRole('status').filter({ hasText: 'Интернет жоқ' })).toBeVisible();
  await shot(page, 'offline', project);
  const synced = waitSync(page);
  await page.context().setOffline(false);
  await synced;
  await expect(page.getByRole('status').filter({ hasText: 'Барлық жауап серверде' })).toBeVisible();
  await expect.poll(() => sql<{ v: string }>(`select value #>> '{}' v from exam_responses r join exam_items i on i.id = r.item_id where r.attempt_id = $1 and i.number = 4 and r.run_id = $2`, attemptId, run.id)[0]?.v).toBe('A');

  // time up: the server deadline moves to 4 s from now; the client follows deadline_at after a reload
  sql(`update exam_module_runs set deadline_at = now() + interval '4 seconds' where id = $1`, run.id);
  await page.reload();
  const modal = page.getByRole('dialog', { name: 'Уақыт бітті' });
  await expect(modal).toBeVisible({ timeout: 20_000 });
  await expect(modal.getByText(/Барлық \d+ жауап серверде сақталды/)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(modal).toBeVisible(); // not dismissible
  await shot(page, 'time-up', project);
  expect(sql<{ status: string }>(`select status from exam_module_runs where id = $1`, run.id)[0].status).toBe('submitted');
  await modal.getByRole('button', { name: /«Математика» бөлімін бастау/ }).click();

  // SAT Math: Desmos (stub) and the reference sheet; a grid-in answer
  await expect(qCount(page, 'Сұрақ 1 / 5')).toBeVisible();
  await page.getByRole('button', { name: 'Калькулятор' }).click();
  await expect(page.getByTestId('fake-desmos')).toBeVisible();
  // on a phone the calculator is a bottom sheet: the student scrolls the question up above it
  if (phone(project)) await page.getByRole('radio').nth(1).evaluate(el => el.scrollIntoView({ block: 'start' }));
  await page.getByRole('radio').nth(1).click();
  await shot(page, 'sat-math-desmos', project);
  await page.getByRole('button', { name: 'Калькуляторды жабу' }).click();
  await page.getByRole('button', { name: 'Формулалар' }).click();
  await expect(page.getByRole('dialog', { name: 'Формулалар' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Формулалар' })).toBeHidden();
  await page.getByRole('button', { name: 'Келесі' }).click();
  await page.getByRole('button', { name: 'Келесі' }).click();
  const grid = page.getByLabel('Жауабыңды енгіз (сан, бөлшек не ондық)');
  await grid.fill('3/4x');
  await expect(grid).toHaveValue('3/4');
  await grid.blur();
  await waitSync(page);

  // S14 review → submit with unanswered questions → confirm → finished → result
  await page.getByRole('button', { name: 'Келесі' }).click();
  await page.getByRole('button', { name: 'Келесі' }).click();
  await page.getByRole('button', { name: 'Шолу', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Жұмысыңды тексер' })).toBeVisible();
  await shot(page, 'review-screen', project);
  await page.getByRole('button', { name: 'Модульді жіберу' }).first().click();
  const confirm = page.getByRole('dialog', { name: 'Модульді жібересің бе?' });
  await expect(confirm).toBeVisible();
  await confirm.getByRole('button', { name: 'Жіберу', exact: true }).click();
  await page.waitForURL(/\/sim\/a\/\d+\/result$/);

  // S22: raw/max per section labelled as an estimate, the disclaimer
  await expect(page.getByText('Жалпы балл · болжам')).toBeVisible();
  await expect(page.getByText('SIVA — студенттер жасаған бейресми қосымша', { exact: false })).toBeVisible();
  const scores = sql<{ section: string; raw: number; raw_max: number }>(`select section_kind section, raw::float8 raw, raw_max::float8 raw_max from exam_scores where attempt_id = $1 and section_kind <> 'overall' order by section_kind`, attemptId);
  expect(scores).toEqual([{ section: 'math', raw: 2, raw_max: 5 }, { section: 'rw', raw: 3, raw_max: 5 }]);
  await shot(page, 'result', project);

  // S24: wrong filter, the explanation after finishing
  await page.getByRole('link', { name: 'Жауаптарды талдау' }).click();
  await expect(page.getByRole('heading', { name: 'Жауаптарды талдау' })).toBeVisible();
  await page.getByRole('button', { name: 'Қате', exact: true }).click();
  const list = page.getByRole('list', { name: 'Сұрақтар' });
  // a response row without a value (only eliminated, or only time spent) counts as wrong; RW Q3 is one of them
  await expect(list.getByRole('button').first()).toBeVisible();
  await list.getByRole('button').first().click();
  await expect(page.getByRole('heading', { name: 'Түсіндірме' })).toBeVisible();
  await shot(page, 'answer-review', project);
});

test('single tab: a second tab is locked until it takes over, then the first one locks', async ({ actor, baseURL }, info) => {
  const project = info.project.name;
  const admin = await actor(`Exam admin lock ${project}`, { admin: true });
  const formId = await publish(admin, baseURL!, satBundle(`sat-lock-${Date.now().toString(36)}`));
  const s = await actor(`Exam student lock ${project}`);
  const first = s.page;
  const attemptId = await startAttempt(first, formId);
  await first.getByRole('radio').nth(0).click();
  await waitSync(first);

  const second = await first.context().newPage();
  await second.goto(`/sim/a/${attemptId}`);
  await expect(second.getByRole('heading', { name: 'Тест басқа қойындыда жалғасуда' })).toBeVisible();
  await shot(second, 'tab-lock', project);
  await second.getByRole('button', { name: 'Осы жерде жалғастыру' }).click();
  await expect(second.getByRole('timer', { name: 'Қалған уақыт' })).toBeVisible();
  // the new tab opens at the first unanswered question; Q1 keeps the answer made in the first tab
  await expect(qCount(second, 'Сұрақ 2 / 5')).toBeVisible();
  await second.getByRole('button', { name: 'Артқа' }).click();
  await expect(second.getByRole('radio').nth(0)).toHaveAttribute('aria-checked', 'true');
  // the first tab locks (BroadcastChannel at once; a write would get 409 session_taken anyway)
  await expect(first.getByRole('heading', { name: 'Тест басқа қойындыда жалғасуда' })).toBeVisible();
  expect(sql<{ n: number }>(`select count(*)::int n from exam_events where attempt_id = $1 and kind = 'takeover'`, attemptId)[0].n).toBe(1);
  await second.close();
});

test('IELTS Reading: split pane with the passage, TRUE/FALSE/NOT GIVEN and a gap', async ({ actor, baseURL }, info) => {
  const project = info.project.name;
  const admin = await actor(`Exam admin ielts ${project}`, { admin: true });
  const formId = await publish(admin, baseURL!, ieltsBundle(`ielts-e2e-${Date.now().toString(36)}`));
  const s = await actor(`Exam student ielts ${project}`);
  const page = s.page;
  await startAttempt(page, formId);
  await expect(page.getByRole('button', { name: 'Жасыру' })).toHaveCount(0); // IELTS cannot hide the timer
  if (phone(project)) {
    await page.getByRole('tab', { name: 'Мәтін' }).click();
    await expect(page.getByRole('heading', { name: 'Lanterns of the Old Bazaar' })).toBeVisible();
    await shot(page, 'ielts-passage', project);
    await page.getByRole('tab', { name: /Сұрақтар/ }).click();
  } else {
    await expect(page.getByRole('heading', { name: 'Lanterns of the Old Bazaar' })).toBeVisible();
    await expect(page.getByRole('separator')).toBeVisible();
  }
  await page.getByRole('radio', { name: 'TRUE' }).first().click();
  await expect(page.getByRole('radio', { name: 'TRUE' }).first()).toHaveAttribute('aria-checked', 'true');
  // (the keyboard: at 390 px the dev-only Next.js badge sits over the footer's left corner)
  await page.getByLabel('Қарауға', { exact: true }).focus();
  await page.keyboard.press('Space');
  await expect(page.getByLabel('Қарауға', { exact: true })).toBeChecked();
  await shot(page, 'ielts-reading', project);
});
