import { test, expect } from '@playwright/test';

// Search visibility of the built site: robots.txt, sitemap.xml, the landing's metadata, headline and structured data,
// noindex on private and unknown pages. Static checks: one project is enough.
test.beforeEach(({}, info) => { test.skip(info.project.name !== 'kk-390', 'SEO checks run once'); });

const meta = (html: string, re: RegExp) => html.match(re)?.[1];

test('robots.txt allows the site, blocks the API and points at the sitemap', async ({ request }) => {
  const r = await request.get('/robots.txt');
  expect(r.status()).toBe(200);
  expect(r.headers()['content-type']).toContain('text/plain');
  const t = await r.text();
  expect(t).toMatch(/User-Agent: \*/i);
  expect(t).toMatch(/Disallow: \/api\//);
  expect(t).toMatch(/Disallow: \/files\//); // the licensed library: signed-in only (docs/READER.md)
  expect(t).toMatch(/Sitemap: https?:\/\/[^\s]+\/sitemap\.xml/);
  expect(t).not.toMatch(/Disallow: \/\s*$/m);
});

test('sitemap.xml lists the public pages with hreflang and no private page', async ({ request }) => {
  const r = await request.get('/sitemap.xml');
  expect(r.status()).toBe(200);
  const x = await r.text();
  for (const p of ['/welcome', '/quiz', '/useful', '/grants', '/masters']) expect(x).toContain(`${p}</loc>`);
  expect(x).toContain('hreflang="x-default"');
  for (const p of ['/profile', '/admin', '/employer', '/calendar', '/notifications']) expect(x).not.toContain(`${p}</loc>`);
});

test('the landing is readable without JavaScript: title, description, canonical, one h1 with SIVA (Сива), about text, FAQ', async ({ request }) => {
  const html = await (await request.get('/welcome')).text();
  expect(meta(html, /<title>([^<]*)<\/title>/)).toMatch(/SIVA \(Сива\)/);
  expect(meta(html, /<meta name="description" content="([^"]*)"/)).toMatch(/ресми емес/);
  expect(meta(html, /<link rel="canonical" href="([^"]*)"/)).toMatch(/\/welcome$/);
  expect(html).toMatch(/<link rel="alternate" hrefLang="x-default"/i);
  expect(meta(html, /<meta property="og:image" content="([^"]*)"/)).toMatch(/og\.png$/);
  expect(html).toContain('twitter:card');
  expect((html.match(/<h1[\s>]/g) || []).length).toBe(1);
  expect(html).toMatch(/<h1[^>]*>[\s\S]*SIVA \(Сива\)/);
  expect(html).toContain('Сива дегеніміз не?');
  expect(html).toContain('WhatsApp-тағы Сива');
  expect(html).toContain('Бұл университеттің ресми қосымшасы ма?');
  expect(html).not.toMatch(/<meta name="robots" content="[^"]*noindex/i);
});

test('the landing carries valid JSON-LD: Organization, WebSite, WebApplication, FAQPage', async ({ request }) => {
  const html = await (await request.get('/welcome')).text();
  const blocks = [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].map(m => JSON.parse(m[1]));
  const types = blocks.flatMap(b => (b['@graph'] ? b['@graph'] : [b]).map((n: { '@type': string }) => n['@type']));
  for (const t of ['Organization', 'WebSite', 'WebApplication', 'FAQPage']) expect(types).toContain(t);
  const org = blocks.flatMap(b => b['@graph'] ?? []).find((n: { '@type': string }) => n['@type'] === 'Organization');
  expect(org.alternateName).toEqual(expect.arrayContaining(['Сива', 'Siva']));
});

// an unknown path is a real HTTP 404 (src/proxy.ts) and the not-found page says noindex
test('an unknown path answers 404 with noindex and its own title', async ({ request }) => {
  for (const p of ['/no-such-page-xyz', '/grants/nope', '/a/b/c']) {
    const r = await request.get(p);
    expect(r.status(), p).toBe(404);
    const html = await r.text();
    expect(html, p).toMatch(/<meta name="robots" content="[^"]*noindex/i);
    expect(html, p).toContain('Бет табылмады');
  }
  // the real pages are untouched
  for (const p of ['/', '/grants', '/welcome', '/quiz']) expect((await request.get(p)).status(), p).not.toBe(404);
});

test('private and share pages are noindex; public pages are not', async ({ request }) => {
  const noindex = async (path: string) => /<meta name="robots" content="[^"]*noindex/i.test(await (await request.get(path)).text());
  for (const p of ['/profile', '/calendar', '/admin', '/employer', '/wa-link']) expect(await noindex(p), p).toBe(true);
  for (const p of ['/welcome', '/quiz', '/grants', '/useful', '/masters']) expect(await noindex(p), p).toBe(false);
});

test('canonical of a public section is its clean URL', async ({ request }) => {
  const html = await (await request.get('/grants?t=mobility')).text();
  expect(meta(html, /<link rel="canonical" href="([^"]*)"/)).toMatch(/\/grants$/);
});

test('verification files are answered only when configured, the IndexNow key file is served', async ({ request }) => {
  expect((await request.get('/google0123456789abcdef.html')).status()).toBe(404);
  expect((await request.get('/yandex_0123456789abcdef.html')).status()).toBe(404);
  const key = 'b7d1e2c94a6f4d3a8e5c0f21a9d64b73';
  const r = await request.get(`/${key}.txt`);
  expect(r.status()).toBe(200);
  expect((await r.text()).trim()).toBe(key);
});
