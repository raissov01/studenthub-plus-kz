import assert from 'node:assert/strict';
import test from 'node:test';
import { CONFIG, type FeatureName } from './config';
import { HUBS, HUB_IDS, LEGACY_DESTINATIONS, MODULES, hubSections, moduleShown, moduleTab, searchModules, tabOfView, type NavCtx } from './nav';
import { PLAIN, ROOTS, pathOf, viewOfPath } from './routes';

const ALL_ON: NavCtx = {
  features: Object.fromEntries(Object.keys(CONFIG.features).map(k => [k, true])) as Record<FeatureName, boolean>,
  counts: { jobs: 3, discounts: 2 }, signedIn: true, console: true,
};
const ALL_OFF: NavCtx = { features: {}, counts: { jobs: 3, discounts: 2 } };

test('five tabs in order; each is a root screen with a path of its own', () => {
  assert.deepEqual(HUB_IDS, ['home', 'opportunities', 'learn', 'campus-life', 'profile']);
  assert.deepEqual(ROOTS, HUB_IDS);
  for (const h of HUB_IDS) {
    const p = pathOf(h);
    assert.equal(viewOfPath(p), h, `${h} -> ${p} round-trips`);
  }
  assert.equal(pathOf('opportunities'), '/opportunities');
  assert.equal(pathOf('learn'), '/learn');
  assert.equal(pathOf('campus-life'), '/campus-life');
  for (const h of ['opportunities', 'learn', 'campus-life']) assert.ok((PLAIN as readonly string[]).includes(h));
});

test('every former menu destination and every orphan module is still reachable: a module in a hub, found by search', () => {
  for (const v of LEGACY_DESTINATIONS) {
    const mod = MODULES.find(x => x.view === v);
    assert.ok(mod, `${v}: no module`);
    assert.ok(moduleShown(mod, ALL_ON), `${v}: hidden with every switch on`);
    const sec = hubSections(mod.hub, ALL_ON).find(s => s.items.includes(mod));
    assert.ok(sec, `${v}: not in the ${mod.hub} hub`);
    // the Kazakh and the Russian name both find it
    for (const name of mod.label) assert.ok(searchModules(name, ALL_ON).includes(mod), `${v}: search «${name}» misses it`);
    // the old URL still resolves to the same screen
    const p = pathOf(v);
    assert.ok(viewOfPath(p.replace(/\?.*$/, '')), `${v}: ${p} is not a screen`);
  }
});

test('module views are real screens and ids are unique', () => {
  const ids = new Set<string>();
  for (const x of MODULES) {
    assert.ok(!ids.has(x.id), `duplicate id ${x.id}`);
    ids.add(x.id);
    assert.ok(viewOfPath(pathOf(x.view).replace(/\?.*$/, '')), `${x.id}: ${x.view} is not a screen`);
    assert.ok(HUBS.find(h => h.id === x.hub)?.segs.some(s => s.id === x.seg), `${x.id}: unknown segment ${x.hub}/${x.seg}`);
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
  const empty: NavCtx = { ...ALL_ON, counts: { jobs: 0, discounts: 0 } };
  const opp = hubSections('opportunities', empty).flatMap(s => s.items.map(i => i.id));
  assert.ok(!opp.includes('jobs') && !opp.includes('discounts'));
  assert.ok(opp.includes('internships'));
  assert.deepEqual(searchModules('Жұмыс', empty).map(x => x.id).slice(0, 1), ['jobs']);
  // feed not loaded yet: nothing is hidden for being empty
  assert.ok(hubSections('opportunities', { ...ALL_ON, counts: undefined }).flatMap(s => s.items).some(i => i.id === 'jobs'));
  // a segment left with nothing is dropped; the admin entry needs a console
  assert.ok(hubSections('learn', ALL_OFF).every(s => s.items.length > 0));
  assert.ok(!hubSections('profile', { ...ALL_ON, console: false }).flatMap(s => s.items).some(i => i.id === 'admin'));
});

test('search: both languages and keywords, the best name match first, empty query finds nothing', () => {
  assert.deepEqual(searchModules('', ALL_ON), []);
  assert.equal(searchModules('кофе', ALL_ON)[0].id, 'cafe');
  assert.equal(searchModules('расписание', ALL_ON)[0].id, 'timetable');
  assert.ok(searchModules('общежитие', ALL_ON).some(x => x.id === 'roommates'));
  assert.ok(searchModules('верификация', ALL_ON).some(x => x.id === 'verify'));
  assert.equal(searchModules('бағ', ALL_ON)[0].id, 'grades');
});

test('the tab that lights up', () => {
  assert.equal(tabOfView('timetable'), 'learn');
  assert.equal(tabOfView('opps'), 'opportunities');
  assert.equal(tabOfView('bonus'), 'opportunities');
  assert.equal(tabOfView('cafe'), 'campus-life');
  assert.equal(tabOfView('campus'), 'campus-life');
  assert.equal(tabOfView('points'), 'profile');
  assert.equal(tabOfView('club'), 'campus-life');
  assert.equal(tabOfView('job'), 'opportunities');
  // shared screens belong to no module: the shell keeps the tab they were opened from
  assert.equal(moduleTab('job'), '');
  assert.equal(moduleTab('search'), '');
  assert.equal(moduleTab('learn'), 'learn');
});
