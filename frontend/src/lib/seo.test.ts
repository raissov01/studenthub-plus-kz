/* SEO: the sitemap lists only the public pages, everything private is noindex, robots.txt points at the sitemap,
   the JSON-LD is complete and honest, the search-engine verification answers only the configured files.
   Run: npx tsx --test src/lib/seo.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import robots from '../app/robots';
import sitemap from '../app/sitemap';
import { FAQ } from '../features/landing/faq';
import { faqPage, ldString, siteGraph } from './jsonld';
import { INDEXNOW_KEY, isIndexablePath, PAGE_DESCRIPTIONS, PUBLIC_PAGES, robotsFor, SEO_TEXT, SITE_URL, verificationFile, verificationMeta } from './seo';
import { PLAIN, viewOfPath } from './routes';

const PRIVATE = ['/profile', '/admin', '/admin/health', '/employer', '/employer/jobs/12/edit', '/organize', '/calendar', '/timetable', '/saved', '/notifications',
  '/settings', '/portfolio', '/grades', '/gpa', '/search', '/chat', '/ai', '/cafe', '/print', '/mine', '/wa-link', '/sim', '/quiz/new', '/quiz/join'];

test('sitemap: only public pages, absolute canonical URLs, no query or trailing slash', () => {
  const urls = sitemap().map(e => e.url);
  assert.deepEqual([...urls].sort(), PUBLIC_PAGES.map(p => (p.path === '/' ? SITE_URL : SITE_URL + p.path)).sort());
  for (const u of ['/welcome', '/quiz', '/useful', '/grants', '/masters', '/jobs', '/events']) assert.ok(urls.includes(SITE_URL + u), u);
  assert.equal(new Set(urls).size, urls.length, 'no duplicates');
  for (const u of urls) { assert.ok(u.startsWith('https://'), u); assert.ok(!u.includes('?') && !u.endsWith('/') || u === SITE_URL + '/', u); }
  for (const p of PRIVATE) assert.ok(!urls.includes(SITE_URL + p), `${p} must not be in the sitemap`);
});

test('sitemap: every entry has a self-referencing hreflang set with x-default', () => {
  for (const e of sitemap()) {
    const langs = e.alternates?.languages as Record<string, string>;
    assert.equal(langs['x-default'], e.url);
    assert.equal(langs['kk-KZ'], e.url);
  }
});

test('every sitemap page is a real screen and has its own description', () => {
  for (const { path } of PUBLIC_PAGES) {
    if (path === '/welcome' || path === '/quiz' || path === '/') continue;
    assert.ok(viewOfPath(path), `${path} is not a screen`);
    assert.ok(PAGE_DESCRIPTIONS[path] || path === '/privacy', `${path} has no description`);
  }
  const d = Object.values(PAGE_DESCRIPTIONS);
  assert.equal(new Set(d).size, d.length, 'descriptions are unique');
  for (const x of d) assert.ok(x.length <= 200 && !/ресми қосымша|официальное приложение/i.test(x.replace(/ресми емес/g, '')), x);
});

test('private screens are noindex, public ones are not', () => {
  for (const p of PRIVATE) {
    assert.equal(isIndexablePath(p), false, p);
    assert.deepEqual(robotsFor(p), { robots: { index: false, follow: false } }, p);
  }
  for (const { path } of PUBLIC_PAGES) assert.deepEqual(robotsFor(path), {}, path);
  // a screen added later is private by default
  for (const name of PLAIN) { const p = '/' + name; if (!PUBLIC_PAGES.some(x => x.path === p)) assert.equal(isIndexablePath(p), false, p); }
});

test('robots.txt points at the sitemap and blocks the API and staff areas, not the site', () => {
  const r = robots();
  assert.equal(r.sitemap, `${SITE_URL}/sitemap.xml`);
  const rule = (Array.isArray(r.rules) ? r.rules[0] : r.rules) as { allow: string; disallow: string[] };
  assert.equal(rule.allow, '/');
  for (const d of ['/api/', '/files/', '/admin', '/employer']) assert.ok(rule.disallow.includes(d), d);
  assert.ok(!rule.disallow.includes('/'));
  assert.ok(!rule.disallow.includes('/welcome'));
});

test('copy: kk / ru / en titles and descriptions name SIVA and Сива, are not "official"', () => {
  for (const l of ['kk', 'ru', 'en'] as const) {
    const t = SEO_TEXT[l];
    assert.ok(/SIVA/.test(t.title) && /Сива|Siva/.test(t.title), l);
    assert.ok(t.title.length <= 62, `${l} title ${t.title.length}`);
    assert.ok(t.description.length >= 100 && t.description.length <= 200, `${l} description ${t.description.length}`);
    assert.ok(!/(?<!не)официальн|(?<!емес )ресми(?! емес)|(?<!un)official/i.test(t.title + ' ' + t.description), `${l}: claims to be official`);
  }
  assert.match(SEO_TEXT.kk.description, /ресми емес/);
  assert.match(SEO_TEXT.ru.description, /неофициальное/);
  assert.match(SEO_TEXT.en.description, /unofficial/);
});

test('JSON-LD: Organization, WebSite with search, WebApplication; honest, no reviews or ratings', () => {
  const g = siteGraph()['@graph'] as Record<string, unknown>[];
  const by = (t: string) => g.find(n => n['@type'] === t) as Record<string, unknown>;
  assert.equal(by('Organization').name, 'SIVA');
  assert.deepEqual(by('Organization').alternateName, ['Сива', 'Siva']);
  assert.ok(by('WebSite').potentialAction);
  assert.equal(by('WebApplication').applicationCategory, 'EducationalApplication');
  const text = JSON.stringify(g);
  assert.ok(!/aggregateRating|"review"|ratingValue/.test(text));
  assert.ok(!/"sameAs"/.test(text), 'no invented profiles');
  assert.ok(!text.includes('<'));
});

test('JSON-LD FAQPage is built from the visible landing FAQ only', () => {
  const f = faqPage(FAQ.map(([qk, , ak]) => [qk, ak] as [string, string])) as { mainEntity: { name: string; acceptedAnswer: { text: string } }[] };
  assert.equal(f.mainEntity.length, FAQ.length);
  assert.deepEqual(f.mainEntity.map(e => e.name), FAQ.map(x => x[0]));
  assert.equal(ldString({ a: '</script><b>' }).includes('</script>'), false);
});

test('verification: meta tags and HTML files come from the environment, nothing else is served', () => {
  assert.equal(verificationMeta({} as NodeJS.ProcessEnv), undefined);
  assert.deepEqual(verificationMeta({ GSC_VERIFY: ' abc ', YANDEX_VERIFY: 'xyz' } as unknown as NodeJS.ProcessEnv), { google: 'abc', yandex: 'xyz' });
  const env = { GSC_HTML_FILE: 'google1a2b3c.html', YANDEX_HTML_FILE: 'yandex_9f8e7d.html' } as unknown as NodeJS.ProcessEnv;
  assert.equal(verificationFile('google1a2b3c.html', env), 'google-site-verification: google1a2b3c.html');
  assert.match(verificationFile('yandex_9f8e7d.html', env) ?? '', /Verification: 9f8e7d/);
  assert.equal(verificationFile('google999.html', env), null);
  assert.equal(verificationFile('google1a2b3c.html', {} as NodeJS.ProcessEnv), null);
  assert.equal(verificationFile('../etc.html', env), null);
});

test('IndexNow key file is a 32-hex key', () => assert.match(INDEXNOW_KEY, /^[a-f0-9]{32}$/));
