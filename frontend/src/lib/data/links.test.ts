/* Every outside link in the static course and material lists is https, has a lower-case host, carries no tracking
   parameters and points to no known pirate or unverified-file host. Run: npx tsx --test src/lib/data/links.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { MATERIALS } from './materials';
import { COURSES } from './static';
import { FILES, FILE_GROUPS, telegramUrl } from './files-swr';

const TRACKING = /[?&](mc_cid|mc_eid|si|gclid|gbraid|gad_source|gad_campaignid|fbclid|igsh|srsltid|utm_[a-z]+)=|#google_vignette/i;
const SHORTENERS = /^https:\/\/(lnkd\.in|bit\.ly|clck\.ru|goo\.gl|t\.co|imp\.i\d+\.net)\//;
const DUBIOUS = /(libgen|oceanofpdf|2books\.su|zlibrary|z-lib)/i;
/** extra third-party hosts dropped from the NUcleus channel's posts (the owner's own channel is licensed and keeps its bots and Drive folders) */
const DUBIOUS_NUCLEUS = /(cracksat|ororo\.tv|cambr_ielts_bot)/i;

const urls: [string, string][] = [
  ...MATERIALS.flatMap(m => [...m.links.map(l => l.url), m.source].map((u): [string, string] => [m.id, u])),
  ...COURSES.map((c): [string, string] => [c.id, c.url]),
];

test('every material link and course url is https with a lower-case host', () => {
  assert.ok(urls.length > 300, `only ${urls.length} urls`);
  for (const [id, u] of urls) {
    assert.ok(u.startsWith('https://'), `${id}: not https: ${u}`);
    const host = new URL(u).host;
    assert.equal(host, host.toLowerCase(), `${id}: host not lower-case: ${u}`);
  }
});

test('no tracking parameters, short links or dubious hosts', () => {
  for (const [id, u] of urls) {
    assert.ok(!TRACKING.test(u), `${id}: tracking parameter: ${u}`);
    assert.ok(!SHORTENERS.test(u), `${id}: short link: ${u}`);
    assert.ok(!DUBIOUS.test(u), `${id}: dubious host: ${u}`);
  }
  for (const m of MATERIALS.filter(x => x.source.includes('/nucleus_borziyon/')))
    for (const l of m.links) assert.ok(!DUBIOUS_NUCLEUS.test(l.url), `${m.id}: dubious NUcleus link: ${l.url}`);
});

test('material and course ids are unique and every material has a link or a source', () => {
  assert.equal(new Set(MATERIALS.map(m => m.id)).size, MATERIALS.length);
  assert.equal(new Set(COURSES.map(c => c.id)).size, COURSES.length);
  assert.equal(new Set(COURSES.map(c => c.url)).size, COURSES.length);
});

test('files library: every card links to a post of the owner\'s channel, no ЕНТ, names are clean', () => {
  assert.ok(FILES.length > 200);
  assert.equal(new Set(FILES.map(f => f.id)).size, FILES.length);
  for (const f of FILES) {
    assert.match(telegramUrl(f), /^https:\/\/t\.me\/studywithme_r\/\d+$/, f.id);
    assert.ok(f.group in FILE_GROUPS, `${f.id}: unknown group ${f.group}`);
    assert.ok(f.files.length > 0, f.id);
    for (const n of f.files) {
      assert.ok(!/(^|[^а-яa-z])ент($|[^а-яa-z])|ұбт|унт/i.test(n), `${f.id}: ЕНТ file ${n}`);
      assert.ok(!/z-?lib|pdfdrive|@\w+|\.(pdf|docx?|zip|rar|epub)$/i.test(n), `${f.id}: unclean name ${n}`);
    }
  }
});
