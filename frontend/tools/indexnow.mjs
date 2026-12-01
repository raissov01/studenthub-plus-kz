// Tells Yandex / Bing (IndexNow) that the public pages changed: `node tools/indexnow.mjs [https://site]`.
// The key file is public/<key>.txt (lib/seo.ts INDEXNOW_KEY); run after a deploy, the site must already serve it.
const site = (process.argv[2] || process.env.SITE_URL || 'https://studenthub.studywithraissov.com').replace(/\/+$/, '');
const key = 'b7d1e2c94a6f4d3a8e5c0f21a9d64b73';
const xml = await (await fetch(`${site}/sitemap.xml`)).text();
const urlList = [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map(m => m[1]);
if (!urlList.length) throw new Error('no URLs in ' + site + '/sitemap.xml');
const res = await fetch('https://api.indexnow.org/indexnow', {
  method: 'POST', headers: { 'content-type': 'application/json; charset=utf-8' },
  body: JSON.stringify({ host: new URL(site).host, key, keyLocation: `${site}/${key}.txt`, urlList }),
});
console.log(res.status, res.statusText, urlList.length + ' URLs');
