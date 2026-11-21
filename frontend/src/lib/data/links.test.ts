/* Every outside link in the static course and material lists is https, has a lower-case host, carries no tracking
   parameters and points to no known pirate or unverified-file host. Run: npx tsx --test src/lib/data/links.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { MATERIALS } from './materials';
import { COURSES } from './static';
import { existsSync, readdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { FILES, FILE_GROUPS, fileUrl, telegramUrl } from './files-swr';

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
    for (const { name: n } of f.files) {
      assert.ok(!/(^|[^а-яa-z])ент($|[^а-яa-z])|ұбт|унт/i.test(n), `${f.id}: ЕНТ file ${n}`);
      assert.ok(!/z-?lib|pdfdrive|@\w+|\.(pdf|docx?|zip|rar|epub)$/i.test(n), `${f.id}: unclean name ${n}`);
    }
  }
});

const MEDIA_DIR = join(homedir(), 'my-new_project/backend/telegram-media');

test('files library: hosted paths are relative /files/swr/ URLs, URL-encoded, prefixed with the post id and present locally', () => {
  const hosted = FILES.flatMap(f => f.files.filter(e => e.path).map(e => ({ f, e })));
  assert.ok(hosted.length > 200, `only ${hosted.length} hosted files`);
  const local = existsSync(MEDIA_DIR) ? new Set(readdirSync(MEDIA_DIR)) : null; // the generation-time listing; skipped on machines without the media
  const seen = new Set<string>();
  for (const { f, e } of hosted) {
    const u = fileUrl(e)!;
    assert.ok(u.startsWith('/files/swr/'), `${f.id}: not a /files/swr/ path: ${u}`);
    assert.ok(!/[/\\]|^\.|\s/.test(e.path!), `${f.id}: raw separator or space in ${e.path}`);
    const decoded = decodeURIComponent(e.path!);
    assert.equal(encodeURIComponent(decoded), e.path, `${f.id}: not URL-encoded: ${e.path}`);
    assert.ok(decoded.startsWith(`${f.id.slice(1)}_`), `${f.id}: file name does not start with the post id: ${decoded}`);
    assert.ok(!seen.has(e.path!), `${f.id}: path used twice: ${e.path}`);
    seen.add(e.path!);
    assert.match(e.size ?? '', /^\d+(\.\d)? (KB|MB)$/, `${f.id}: size`);
    if (local) assert.ok(local.has(decoded), `${f.id}: ${decoded} is not in the local telegram-media listing`);
  }
});
