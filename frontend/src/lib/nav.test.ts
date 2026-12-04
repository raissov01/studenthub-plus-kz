import assert from 'node:assert/strict';
import test from 'node:test';
import { CONFIG, type FeatureName } from './config';
import { HUBS, HUB_IDS, LEARN_MAIN, LEGACY_DESTINATIONS, MODULES, MODULE_ALIASES, TAB_IDS, TABS, allSections, hubMenu, hubSections, learnLayout, menuModule, moduleById, moduleCount, moduleHoldingView, moduleOfView, moduleShown, moduleTab, searchModules, tabOfModule, tabOfView, tileLabel, type NavCtx } from './nav';
import { PAGES, pageOfView, pickPageTab, pageTabView, signInGatedTab, visiblePageTabs } from './pages';
import { PLAIN, ROOTS, pathOf, viewOfPath } from './routes';
import { cleanIds } from './pins';
import type { SectionData } from './sections';

/** a feed where every section and sub-tab holds something */
const FULL: SectionData = {
  jobs: [{ subtype: 'parttime' }, { subtype: 'youthpractice' }, { subtype: 'fulltime' }],
  opportunities: [{ type: 'company' }, { type: 'mobility' }, { type: 'intl' }, { type: 'grant' }, { type: 'grant', subtype: 'workandtravel' }, { type: 'grant', subtype: 'competition' }, { type: 'grant', subtype: 'hackathon' }],
  events: [{ cat: 'conf' }, { cat: 'hackathon' }, { cat: 'contest' }], discounts: [1, 2], clubs: true, market: true,
};

const ALL_ON: NavCtx = {
  features: Object.fromEntries(Object.keys(CONFIG.features).map(k => [k, true])) as Record<FeatureName, boolean>,
  sections: FULL, signedIn: true, console: true, platonus: true, social: true,
};
const ALL_OFF: NavCtx = { features: {}, sections: { ...FULL, clubs: false, market: false } };

test('four tabs in order (Бүгін · Оқу · ЖИ · Барлығы); each is a root screen with a path of its own; the profile is not a tab', () => {
  assert.deepEqual(TAB_IDS, ['home', 'learn', 'ai', 'all']);
  assert.deepEqual(TABS.map(t => t.label[0]), ['Бүгін', 'Оқу', 'ЖИ', 'Барлығы']);
  assert.ok(!(ROOTS as string[]).includes('profile'), 'the profile (header avatar) has a back button');
  assert.equal(viewOfPath(pathOf('profile')), 'profile');
  assert.deepEqual(ROOTS, TAB_IDS);
  for (const h of TAB_IDS) {
    const p = pathOf(h);
    assert.equal(viewOfPath(p), h, `${h} -> ${p} round-trips`);
  }
  assert.equal(pathOf('all'), '/all');
  assert.equal(pathOf('ai'), '/ai');
  // the category pages stay at their addresses (opened from «Барлығы», with a back button)
  assert.deepEqual(HUB_IDS, ['learn', 'opportunities', 'campus-life', 'profile']);
  for (const h of ['opportunities', 'campus-life']) {
    assert.ok((PLAIN as readonly string[]).includes(h));
    assert.equal(viewOfPath(pathOf(h)), h);
    assert.ok(!(ROOTS as string[]).includes(h));
  }
});

/** modules that live inside a page which is not a tab page: the map's own «Жақын маңда» switch, the sub-tabs of
    «Іс-шаралар», the rows of «Университет қызметтері» and the verification block of the «Мен» page */
const INSIDE_OTHER = ['near', 'hackathons', 'fairs', 'verify', 'masters', 'gradintern'];

test('every former menu destination and every orphan module is still reachable: in a hub (primary or «Тағы») or inside its page, and found by search', () => {
  for (const v of LEGACY_DESTINATIONS) {
    // a screen that became a tab of a page (the roadmap, the materials) is held by that page's entry
    const mod = MODULES.find(x => x.view === v) ?? moduleHoldingView(v);
    assert.ok(mod, `${v}: no module`);
    assert.ok(moduleShown(mod, ALL_ON), `${v}: hidden with every switch on`);
    if (mod.slot === 'console') { assert.ok(hubMenu(mod.hub, ALL_ON).console.includes(mod), `${v}: not in the console slot`); continue; }
    const owner = menuModule(mod);
    assert.ok(hubSections(owner.hub, ALL_ON).some(s => s.items.includes(owner)), `${v}: not in the ${owner.hub} hub`);
    // and a tile of «Барлық қызметтер»
    assert.ok(allSections(ALL_ON).some(s => s.items.includes(owner)), `${v}: not in «Барлығы»`);
    // the Kazakh and the Russian name both find it
    for (const name of mod.label) assert.ok(searchModules(name, ALL_ON).includes(mod), `${v}: search «${name}» misses it`);
    // the old URL still resolves to the same screen
    const p = pathOf(v);
    assert.ok(viewOfPath(p.replace(/\?.*$/, '')), `${v}: ${p} is not a screen`);
  }
});

test('every module is listed once: primary, «Тағы», inside another page (found by search) or apart (console)', () => {
  for (const x of MODULES) {
    if (x.slot === 'sub') {
      const owner = moduleById(x.in ?? '');
      assert.ok(owner, `${x.id}: unknown page ${x.in}`);
      assert.ok(!owner.slot || owner.slot === 'more', `${x.id}: its page ${owner.id} is not a menu entry`);
      assert.equal(owner.hub, x.hub, `${x.id}: lives in another hub than its page`);
      // the page holds it as a tab, or is one of the pages that already show it
      const name = x.view.split(/[:?]/)[0];
      assert.ok(pageOfView(name) || INSIDE_OTHER.includes(x.id), `${x.id}: no page holds ${x.view}`);
    } else assert.equal(x.in, undefined, `${x.id}: only a sub module has a page`);
  }
});

test('the category lists: academic first, rarely used ones in «Тағы»; «Оқу» as tiles', () => {
  const ids = (hub: Parameters<typeof hubMenu>[0], c: NavCtx = ALL_ON) => { const m = hubMenu(hub, c); return { primary: m.primary.map(x => x.id), more: m.more.map(x => x.id), console: m.console.map(x => x.id) }; };
  for (const h of ['opportunities', 'campus-life'] as const) assert.ok(ids(h).primary.length <= (h === 'opportunities' ? 7 : 6), `${h}: ${ids(h).primary.length} primary entries`);
  assert.deepEqual(ids('opportunities', { ...ALL_ON, features: { ...ALL_ON.features, feed: false } }).primary, ['grants', 'internships', 'events', 'jobs', 'courses', 'applications']);
  assert.deepEqual(ids('opportunities'), { primary: ['foryou', 'grants', 'internships', 'events', 'jobs', 'courses', 'applications'], more: ['mentors', 'discounts', 'ambassador', 'suggest'], console: [] });
  assert.deepEqual(ids('campus-life'), { primary: ['services', 'map', 'clubs', 'campus', 'social', 'feedback'], more: ['cafe', 'coworking', 'print', 'lostfound', 'market', 'roommates', 'wellbeing'], console: [] });
  // «Мен»: Platonus only while the server offers it to a signed-in account; «Хабарламалар» lives here (and the bell)
  assert.deepEqual(ids('profile'), { primary: ['edit', 'platonus', 'portfolio', 'saved', 'notif', 'settings', 'privacy'], more: [], console: ['admin'] });
  assert.ok(!ids('profile', { ...ALL_ON, platonus: false }).primary.includes('platonus'));
  // the «Оқу» tab: the academic core as tiles, the study tools as shortcuts, «ЖИ» not repeated (it is a tab)
  const l = learnLayout(ALL_ON);
  assert.deepEqual(l.main.map(x => x.id), LEARN_MAIN);
  assert.deepEqual(l.tools.map(x => x.id), ['notes', 'cards', 'review', 'focus', 'studyfiles', 'quiz']);
  assert.deepEqual(l.more.map(x => x.id), ['sim', 'qa', 'useful']);
  assert.ok(![...l.main, ...l.tools, ...l.more].some(x => x.id === 'ai'));
  // every learn module is somewhere on the «Оқу» tab (or is the «ЖИ» tab, or lives inside one of the tiles' pages)
  for (const x of MODULES.filter(y => y.hub === 'learn' && y.slot !== 'sub' && moduleShown(y, ALL_ON))) {
    assert.ok(x.id === 'ai' || [...l.main, ...l.tools, ...l.more].includes(x), `${x.id} missing from «Оқу»`);
  }
  assert.deepEqual(learnLayout(ALL_OFF).main.map(x => x.id), LEARN_MAIN.filter(id => id !== 'group'), 'switched-off modules are not tiles');
  // the console entry needs a console and never sits in the list of «Мен»
  assert.deepEqual(ids('profile', { ...ALL_ON, console: false }).console, []);
  assert.ok(!hubSections('profile', ALL_ON).flatMap(s => s.items).some(i => i.id === 'admin'));
  // a module that is switched off is in neither list: «Тағы» included
  const m = hubMenu('campus-life', ALL_OFF);
  for (const x of [...m.primary, ...m.more]) assert.ok(moduleShown(x, ALL_OFF), `${x.id} listed while off`);
  assert.ok(!m.more.some(x => ['cafe', 'print', 'lostfound', 'market', 'roommates', 'wellbeing'].includes(x.id)));
  assert.equal(hubMenu('campus-life', { ...ALL_OFF, features: { cafe: true } }).more[0].id, 'cafe');
});

test('«Барлық қызметтер»: four categories, every listed module once, switched-off ones left out, short tile names', () => {
  const secs = allSections(ALL_ON);
  assert.deepEqual(secs.map(s => s.hub.id), ['learn', 'opportunities', 'campus-life', 'profile']);
  const all = secs.flatMap(s => s.items.map(x => x.id));
  assert.equal(new Set(all).size, all.length, 'a module in two categories');
  // everything a menu lists is a tile: the primary lists, «Тағы» and the console entry
  for (const x of MODULES.filter(y => !y.searchOnly && y.slot !== 'sub' && moduleShown(y, ALL_ON))) assert.ok(all.includes(x.id), `${x.id} not in «Барлығы»`);
  assert.ok(!allSections(ALL_OFF).flatMap(s => s.items).some(x => x.id === 'cafe' || x.id === 'admin'));
  // a tile name is 1–2 words and fits a 4-column phone grid
  for (const x of MODULES) for (const n of tileLabel(x)) assert.ok(n.split(/\s+/).length <= 3 && n.length <= 24, `${x.id}: tile name «${n}» is too long`);
});

test('«Соңғы ашылғандар»: the module a screen is', () => {
  assert.equal(moduleOfView('timetable')?.id, 'timetable');
  assert.equal(moduleOfView('opps:intern')?.id, 'internships');
  assert.equal(moduleOfView('opps:grants')?.id, 'grants');
  assert.equal(moduleOfView('map:near')?.id, 'near');
  assert.equal(moduleOfView('calendar')?.id, 'calendar', 'the calendar and the tasks are one entry');
  assert.equal(moduleOfView('notes')?.id, 'notes');
  assert.equal(moduleOfView('cafe')?.id, 'cafe');
  for (const v of ['home', 'learn', 'ai', 'all', 'profile', 'opportunities', 'campus-life', 'job:j1', 'search']) assert.equal(moduleOfView(v), undefined, v);
  assert.equal(moduleOfView('docs')?.id, 'certificates', '/docs is a tab of «Анықтама мен құжаттар»');
  assert.equal(moduleOfView('roadmap')?.id, 'journey');
  assert.equal(moduleOfView('announcements')?.id, 'campus');
});

test('a page with tabs is in the menu while any of its tabs is on: surveys without feedback', () => {
  const only = (features: Record<string, boolean>): NavCtx => ({ ...ALL_OFF, features });
  const ids = (c: NavCtx) => hubMenu('campus-life', c).primary.map(x => x.id);
  assert.ok(ids(only({ surveys: true })).includes('feedback'));
  assert.ok(ids(only({ feedback: true })).includes('feedback'));
  assert.ok(!ids(only({})).includes('feedback'));
  const fb = PAGES.find(p => p.id === 'feedback')!;
  const env = (features: Record<string, boolean>) => ({ features, signedIn: false });
  assert.equal(pickPageTab(fb, 'feedback', null, env({ surveys: true })), 'surveys', 'opens on the first tab that is on');
  assert.equal(pickPageTab(fb, 'feedback', 'feedback', env({ surveys: true })), 'surveys', '?t= of a tab that is off is ignored');
});

test('merged pages: tab in the URL, every old address opens its tab, switched-off tabs are not offered', () => {
  const env = { features: ALL_ON.features, signedIn: true };
  const off = { features: {}, signedIn: false };
  const tools = PAGES.find(p => p.id === 'tools')!;
  assert.deepEqual(visiblePageTabs(tools, env).map(t => t.id), ['notes', 'cards', 'review', 'files', 'exam', 'books']);
  assert.deepEqual(visiblePageTabs(tools, off).map(t => t.id), ['notes', 'cards', 'review', 'exam'], 'files need studyai + quiz, «Менің кітаптарым» the reader');
  // old addresses -> the page and the tab
  for (const [name, page, tab] of [['notes', 'tools', 'notes'], ['cards', 'tools', 'cards'], ['review', 'tools', 'review'], ['materials', 'tools', 'notes'], ['exam', 'tools', 'exam'], ['tools', 'tools', 'notes'],
    ['journey', 'journey', 'journey'], ['roadmap', 'journey', 'roadmap'], ['certificates', 'certificates', 'certificates'], ['docs', 'certificates', 'docs'],
    ['gpa', 'grades', 'gpa'], ['grades', 'grades', 'grades'], ['alerts', 'applications', 'alerts'], ['surveys', 'feedback', 'surveys'], ['points', 'portfolio', 'points'],
    ['privacy', 'settings', 'privacy'], ['mine', 'settings', 'mine'], ['edit', 'edit', 'edit']] as const) {
    const p = pageOfView(name);
    assert.equal(p?.id, page, name);
    assert.equal(pickPageTab(p!, name, null, env), tab, name);
  }
  // ?t= wins; an unknown one falls back to the old address' tab
  assert.equal(pickPageTab(tools, 'tools', 'cards', env), 'cards');
  assert.equal(pickPageTab(tools, 'review', 'nope', env), 'review');
  // a tab that is switched off is never picked: ?t=files without the study switches opens the first tab
  assert.equal(pickPageTab(tools, 'tools', 'files', off), 'notes');
  assert.equal(pickPageTab(tools, 'tools', 'files', env), 'files');
  assert.equal(pageTabView(tools, 'notes'), 'tools');
  assert.equal(pageTabView(tools, 'cards'), 'tools?t=cards');
  assert.ok((PLAIN as readonly string[]).includes('tools'));
  // the page's address and the old addresses are all screens
  for (const p of PAGES) for (const v of [p.view, ...p.tabs.flatMap(t => (t.view ? [t.view] : [])), ...Object.keys(p.aliases ?? {})]) assert.ok(viewOfPath(pathOf(v).replace(/\?.*$/, '')), `${v} is not a screen`);
});

test('module views are real screens and ids are unique', () => {
  const ids = new Set<string>();
  for (const x of MODULES) {
    assert.ok(!ids.has(x.id), `duplicate id ${x.id}`);
    ids.add(x.id);
    assert.ok(viewOfPath(pathOf(x.view).replace(/\?.*$/, '')), `${x.id}: ${x.view} is not a screen`);
    assert.ok(HUBS.some(h => h.id === x.hub), `${x.id}: unknown hub ${x.hub}`);
  }
});

test('switched-off modules are hidden everywhere; empty ones only from the hubs', () => {
  const flagged = MODULES.filter(x => x.flags?.length);
  assert.ok(flagged.length >= 15);
  for (const x of flagged) {
    assert.equal(moduleShown(x, ALL_OFF), false, `${x.id} shows with its switch off`);
    assert.ok(!hubSections(x.hub, ALL_OFF).some(s => s.items.includes(x)), `${x.id} in a hub with its switch off`);
    assert.ok(!searchModules(x.label[0], ALL_OFF).includes(x), `${x.id} found by search with its switch off`);
  }
  // one switch at a time: clubs only
  const clubsOnly: NavCtx = { ...ALL_OFF, features: { clubs: true } };
  assert.ok(hubSections('campus-life', clubsOnly).some(s => s.items.some(i => i.id === 'clubs')));
  assert.ok(!hubSections('campus-life', clubsOnly).some(s => s.items.some(i => i.id === 'cafe')));
  // no jobs / discounts in the feed: gone from the hub, still found by name
  const empty: NavCtx = { ...ALL_ON, sections: { ...FULL, jobs: [], discounts: [], market: false, opportunities: [{ type: 'company' }], events: [{ cat: 'contest' }] } };
  const opp = hubSections('opportunities', empty).flatMap(s => s.items.map(i => i.id));
  assert.ok(!opp.includes('jobs') && !opp.includes('discounts'));
  // an empty sub-tab module goes too; the counted section stays with its count
  assert.ok(!opp.includes('grants') && !opp.includes('hackathons') && !opp.includes('fairs'));
  assert.ok(opp.includes('internships') && opp.includes('events'));
  assert.equal(moduleCount(MODULES.find(x => x.id === 'internships')!, empty), 1);
  assert.equal(moduleCount(MODULES.find(x => x.id === 'courses')!, empty), null);
  assert.deepEqual(searchModules('Жұмыс', empty).map(x => x.id).slice(0, 1), ['jobs']);
  // feed not loaded yet: nothing is hidden for being empty
  const loading: NavCtx = { ...empty, sections: { ...empty.sections!, loading: true } };
  assert.ok(hubSections('opportunities', loading).flatMap(s => s.items).some(i => i.id === 'jobs'));
  assert.equal(moduleCount(MODULES.find(x => x.id === 'jobs')!, loading), null);
  const byId = (id: string) => moduleById(id)!;
  assert.ok(moduleShown(byId('studyfiles'), ALL_ON) && !moduleShown(byId('studyfiles'), ALL_OFF));
  assert.ok(moduleShown(byId('alerts'), ALL_ON) && !moduleShown(byId('alerts'), ALL_OFF));
  // a segment left with nothing is dropped; the admin entry needs a console
  assert.ok(hubSections('learn', ALL_OFF).every(s => s.items.length > 0));
  assert.ok(!hubMenu('profile', { ...ALL_ON, console: false }).console.length && hubMenu('profile', ALL_ON).console.length === 1);
});

test('search: both languages and keywords, the best name match first, empty query finds nothing', () => {
  assert.deepEqual(searchModules('', ALL_ON), []);
  assert.equal(searchModules('кофе', ALL_ON)[0].id, 'cafe');
  assert.equal(searchModules('расписание', ALL_ON)[0].id, 'timetable');
  assert.ok(searchModules('общежитие', ALL_ON).some(x => x.id === 'roommates'));
  assert.ok(searchModules('верификация', ALL_ON).some(x => x.id === 'verify'));
  assert.equal(searchModules('бағ', ALL_ON)[0].id, 'grades');
  // every module is found by its Kazakh and its Russian name, merged or not
  for (const x of MODULES.filter(y => moduleShown(y, ALL_ON))) for (const name of x.label) assert.ok(searchModules(name, ALL_ON).includes(x), `«${name}» (${x.id}) not found`);
  // the old names of what became tabs
  for (const [q, id] of [['Конспектілер', 'notes'], ['Карточкалар', 'cards'], ['Қайталау', 'review'], ['GPA калькулятор', 'gpa'], ['Хакатондар', 'hackathons'],
    // the entries merged by the menu cleanup are still found by their old names (both languages)
    ['Тапсырмалар', 'calendar'], ['Задания', 'calendar'], ['Күнтізбе', 'calendar'], ['Құжаттарым', 'certificates'], ['Документы и справки', 'certificates'], ['Анықтама', 'certificates'],
    ['Оқу материалдары', 'tools'], ['Учебные материалы', 'tools'], ['Студенттік жол', 'journey'], ['План развития', 'journey'], ['Даму жоспары', 'journey'],
    ['Ресми хабарландырулар', 'campus'], ['Кампус сұрақтары', 'campus'], ['Вопросы кампуса', 'campus'], ['Әл-ауқат', 'wellbeing'], ['Сен үшін', 'foryou'], ['Для тебя', 'foryou'],
    ['Пайдалы материалдар', 'useful'], ['Полезные материалы', 'useful'], ['Шетелде магистратура', 'masters'], ['Шетелде тағылымдама', 'gradintern'], ['Сұхбатқа дайындық', 'jobs'], ['Мансап жәрмеңкелері', 'fairs'],
    ['Жақын маңда', 'near'], ['Сауалнамалар', 'surveys'], ['Құпиялылық', 'privacy'], ['Іс-әрекет тарихы', 'mine'], ['Ұпай', 'points'], ['Сақталған іздеулер', 'alerts']] as const) {
    assert.ok(searchModules(q, ALL_ON).some(x => x.id === id), `«${q}» does not find ${id}`);
  }
  assert.ok(searchModules('Оқу құралдары', ALL_ON).some(x => x.id === 'tools') && searchModules('flashcard', ALL_ON).some(x => x.id === 'tools'));
});

test('the tab that lights up', () => {
  assert.equal(tabOfView('timetable'), 'learn');
  assert.equal(tabOfView('tools'), 'learn');
  assert.equal(tabOfView('gpa'), 'learn');
  assert.equal(tabOfView('ai'), 'ai');
  assert.equal(tabOfView('chat'), 'ai');
  assert.equal(tabOfView('resume'), 'ai');
  assert.equal(tabOfView('opps'), 'all');
  assert.equal(tabOfView('bonus'), 'all');
  assert.equal(tabOfView('cafe'), 'all');
  assert.equal(tabOfView('campus'), 'all');
  assert.equal(tabOfView('club'), 'all');
  assert.equal(tabOfView('job'), 'all');
  assert.equal(tabOfView('opportunities'), 'all');
  assert.equal(tabOfView('campus-life'), 'all');
  assert.equal(tabOfView('search'), 'all');
  // the profile modules belong to no tab (the header avatar): the shell keeps the tab they were opened from
  assert.equal(tabOfView('points'), '');
  assert.equal(tabOfView('privacy'), '');
  assert.equal(tabOfView('notif'), '');
  assert.equal(tabOfView('profile'), '');
  assert.equal(tabOfModule(moduleById('ai')!), 'ai');
  // shared screens belong to no module: the shell keeps the tab they were opened from
  assert.equal(moduleTab('job'), '');
  assert.equal(moduleTab('search'), '');
  assert.equal(moduleTab('learn'), 'learn');
  assert.equal(moduleTab('all'), 'all');
});

test('menu cleanup 2026-11-27: every old module id, view and URL resolves to its new destination', () => {
  // old module id -> the entry that took it over (a saved pin or a recent keeps working)
  const OLD_IDS: [string, string][] = [
    ['assignments', 'calendar'], ['calendar', 'calendar'], ['mydocs', 'certificates'], ['docs', 'certificates'], ['certificates', 'certificates'],
    ['materials', 'tools'], ['roadmap', 'journey'], ['journey', 'journey'], ['announcements', 'campus'], ['campus', 'campus'],
    ['masters', 'masters'], ['gradintern', 'gradintern'], ['useful', 'useful'], ['foryou', 'foryou'], ['wellbeing', 'wellbeing'],
  ];
  for (const [old, now] of OLD_IDS) assert.equal(moduleById(old)?.id, now, `${old} -> ${now}`);
  assert.deepEqual(Object.keys(MODULE_ALIASES).sort(), ['announcements', 'assignments', 'docs', 'materials', 'mydocs', 'roadmap']);
  for (const [old, now] of Object.entries(MODULE_ALIASES)) assert.ok(!MODULES.some(x => x.id === old) && MODULES.some(x => x.id === now), `${old} is an alias, ${now} a module`);
  // old view -> the entry that holds it and the tab it opens on; the old URL is still a screen
  const env = { features: ALL_ON.features, signedIn: true, platonus: true };
  const OLD_VIEWS: [string, string, string | null][] = [
    ['materials', 'tools', 'notes'], ['exam', 'tools', 'exam'], ['roadmap', 'journey', 'roadmap'], ['journey', 'journey', 'journey'],
    ['docs', 'certificates', 'docs'], ['certificates', 'certificates', 'certificates'], ['announcements', 'campus', null],
    ['masters', 'masters', null], ['grad-internships', 'gradintern', null], ['foryou', 'foryou', null], ['useful', 'useful', null],
    ['wellbeing', 'wellbeing', null], ['campus', 'campus', null], ['calendar', 'calendar', null],
  ];
  for (const [view, entry, tab] of OLD_VIEWS) {
    const url = pathOf(view);
    assert.equal(viewOfPath(url), view, `${view}: ${url} still opens it`);
    const holder = MODULES.find(x => x.view === view) ?? moduleHoldingView(view);
    assert.equal(holder?.id, entry, `${view} -> ${entry}`);
    const page = pageOfView(view);
    if (tab) assert.equal(pickPageTab(page!, view, null, env), tab, `${view} opens the ${tab} tab`);
    else assert.equal(page, undefined, `${view} is no tab`);
    // the entry is on a menu somewhere (primary, «Тағы» or inside its page) and found by search
    const owner = menuModule(moduleById(entry)!);
    assert.ok(allSections(ALL_ON).some(sec => sec.items.includes(owner)), `${entry}: ${owner.id} not in «Барлығы»`);
  }
  // the merged entries
  assert.ok(!MODULES.some(x => ['assignments', 'mydocs', 'docs', 'materials', 'roadmap', 'announcements'].includes(x.id)));
  assert.deepEqual(moduleById('calendar')!.label, ['Күнтізбе мен тапсырмалар', 'Календарь и задания']);
  assert.deepEqual(moduleById('certificates')!.label, ['Анықтама мен құжаттар', 'Справки и документы']);
  assert.deepEqual(moduleById('useful')!.label, ['Кітапхана мен материалдар', 'Библиотека и материалы']);
  assert.deepEqual(moduleById('journey')!.label, ['Менің жолым', 'Мой путь']);
  assert.deepEqual(moduleById('foryou')!.label, ['Саған сай', 'Подобрано для тебя']);
  assert.deepEqual(moduleById('campus')!.label, ['Университет жаңалықтары', 'Новости университета']);
  assert.deepEqual(moduleById('wellbeing')!.label, ['Психологиялық қолдау', 'Психологическая поддержка']);
  // the journey page: the path first, the plan second
  assert.deepEqual(PAGES.find(p => p.id === 'journey')!.tabs.map(t => t.id), ['journey', 'roadmap']);
  assert.deepEqual(PAGES.find(p => p.id === 'certificates')!.tabs.map(t => t.id), ['certificates', 'docs']);
  // masters / grad internships live inside the grants / internships sections, not as entries of their own
  for (const [id, owner] of [['masters', 'grants'], ['gradintern', 'internships']] as const) {
    const x = moduleById(id)!;
    assert.equal(x.slot, 'sub'); assert.equal(x.in, owner);
    assert.ok(!hubMenu('opportunities', ALL_ON).primary.includes(x) && !hubMenu('opportunities', ALL_ON).more.includes(x));
    assert.equal(menuModule(x).id, owner);
  }
  // visible entries per hub (every switch on, signed in, a full feed)
  const n = (h: Parameters<typeof hubMenu>[0]) => { const m = hubMenu(h, ALL_ON); return m.primary.length + m.more.length; };
  assert.deepEqual(HUB_IDS.map(n), [13, 11, 13, 7]);
  // old pins and recents are cleaned to the new ids, once
  assert.deepEqual(cleanIds(['assignments', 'calendar', 'roadmap', 'nope', 'docs', 'certificates'], 8), ['calendar', 'journey', 'certificates']);
});

test('signed-out Platonus link: the account-only tab asks for sign-in, nothing else does', () => {
  const grades = PAGES.find(p => p.id === 'grades')!;
  const env = (o: { signedIn: boolean; platonus?: boolean }) => ({ features: ALL_ON.features, ...o });
  assert.equal(signInGatedTab(grades, 'platonus', env({ signedIn: false, platonus: true })), 'platonus');
  assert.equal(signInGatedTab(grades, 'platonus', env({ signedIn: true, platonus: true })), null, 'signed in: the tab is simply shown');
  assert.equal(signInGatedTab(grades, 'platonus', env({ signedIn: false, platonus: false })), null, 'the server does not offer Platonus: nothing to sign in for');
  assert.equal(signInGatedTab(grades, 'gpa', env({ signedIn: false, platonus: true })), null, 'a tab open to guests');
  assert.equal(signInGatedTab(grades, 'nope', env({ signedIn: false, platonus: true })), null);
  assert.equal(signInGatedTab(grades, null, env({ signedIn: false, platonus: true })), null);
  // after signing in the same URL lands on the tab
  assert.equal(pickPageTab(grades, 'grades', 'platonus', env({ signedIn: true, platonus: true })), 'platonus');
  assert.equal(pickPageTab(grades, 'grades', 'platonus', env({ signedIn: false, platonus: true })), 'grades');
});

test('«Студент ағыны» shows only after /api/social answered 200 (it has no config switch)', () => {
  const ids = (c: NavCtx) => hubMenu('campus-life', c).primary.map(x => x.id);
  assert.ok(ids(ALL_ON).includes('social'));
  assert.ok(!ids({ ...ALL_ON, social: false }).includes('social'));
  assert.ok(!searchModules('Студент ағыны', { ...ALL_ON, social: undefined }).some(x => x.id === 'social'));
  assert.equal(moduleTab('feed'), 'all');
  assert.equal(pathOf('feed:3f2a'), '/feed?id=3f2a');
  assert.equal(viewOfPath('/feed'), 'feed');
});
