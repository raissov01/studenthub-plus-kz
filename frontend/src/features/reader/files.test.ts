/* The library files are for signed-in accounts only (files.ts, docs/READER.md «Файлдарға кіру»): how an answer from
   /files maps to what the student sees, and how a download goes for a cookie session (a check, then a plain browser
   download) and for the Mini App's Bearer session (the cookie first; only without it fetch with the header, then a blob
   of at most BLOB_MAX). */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { BLOB_MAX, FILES_CHECK, accessOf, checkFiles, downloadFile, fileNameOf, pdfAccess, readCapped, type DownloadDeps } from './files';

test('accessOf: 2xx opens, 401 asks to sign in, 403 is restricted, the rest is an error', () => {
  assert.equal(accessOf(200), 'ok');
  assert.equal(accessOf(204), 'ok');
  assert.equal(accessOf(206), 'ok');
  assert.equal(accessOf(401), 'signin');
  assert.equal(accessOf(403), 'restricted');
  assert.equal(accessOf(404), 'error');
  assert.equal(accessOf(500), 'error');
  assert.equal(accessOf(0), 'error');
});

test('pdfAccess reads the status pdf.js puts on UnexpectedResponseException', () => {
  assert.equal(pdfAccess({ name: 'UnexpectedResponseException', status: 401 }), 'signin');
  assert.equal(pdfAccess({ name: 'UnexpectedResponseException', status: 403 }), 'restricted');
  assert.equal(pdfAccess({ name: 'MissingPDFException' }), 'error');
  assert.equal(pdfAccess(new Error('network')), 'error');
  assert.equal(pdfAccess(null), 'error');
});

test('fileNameOf: the served name, decoded, without a query', () => {
  assert.equal(fileNameOf('/files/swr/147_Writing%20IELTS.pdf'), '147_Writing IELTS.pdf');
  assert.equal(fileNameOf('/files/swr/374_IELTS-Trainer.pdf?x=1'), '374_IELTS-Trainer.pdf');
  assert.equal(fileNameOf('/files/swr/bad%E0%A4%A.pdf'), 'bad%E0%A4%A.pdf');
});

type Call = { url: string; init?: RequestInit };
function deps(headers: Record<string, string>, answer: (url: string) => Response | Error) {
  const calls: Call[] = [];
  const saved: { href: string; name: string }[] = [];
  const d: DownloadDeps = {
    headers,
    fetch: (async (url: string, init?: RequestInit) => {
      calls.push({ url, init });
      const a = answer(url);
      if (a instanceof Error) throw a;
      return a;
    }) as typeof fetch,
    save: (href, name) => saved.push({ href, name }),
    blobUrl: () => 'blob:fixture',
  };
  return { d, calls, saved };
}
const URL_ = '/files/swr/148_IELTS%20Collocations.pdf';

test('cookie session: checks the session, then the browser downloads the file itself (nothing in memory)', async () => {
  const { d, calls, saved } = deps({}, () => new Response(null, { status: 204 }));
  assert.equal(await downloadFile(URL_, d), 'ok');
  assert.deepEqual(calls.map(c => c.url), [FILES_CHECK]);
  assert.equal(calls[0].init?.credentials, 'same-origin');
  assert.deepEqual(saved, [{ href: URL_, name: '148_IELTS Collocations.pdf' }]);
});

test('cookie session that ran out: sign in, no download; restricted: no download', async () => {
  for (const [status, want] of [[401, 'signin'], [403, 'restricted']] as const) {
    const { d, saved } = deps({}, () => new Response('{}', { status }));
    assert.equal(await downloadFile(URL_, d), want);
    assert.deepEqual(saved, []);
  }
});

test('cookie session, the check fails otherwise (offline, an older API): the browser still tries, the server decides', async () => {
  for (const answer of [() => new Error('offline'), () => new Response('', { status: 404 }), () => new Response('', { status: 502 })]) {
    const { d, saved } = deps({}, answer);
    assert.equal(await downloadFile(URL_, d), 'ok');
    assert.equal(saved.length, 1);
  }
});

const BEARER = { authorization: 'Bearer t0k' };
/** the Mini App's WebView without the cookie: the check without the header answers 401, the file answers `file` */
const noCookie = (file: () => Response | Error) => (url: string) => url === FILES_CHECK ? new Response('', { status: 401 }) : file();

test('Bearer session whose cookie works too (a Mini App sign-in sets it): a plain browser download, nothing in memory', async () => {
  const { d, calls, saved } = deps(BEARER, () => new Response(null, { status: 204 }));
  assert.equal(await downloadFile(URL_, d), 'ok');
  assert.deepEqual(calls.map(c => c.url), [FILES_CHECK]);
  assert.deepEqual(calls[0].init?.headers, {}, 'the check goes without the Bearer header');
  assert.deepEqual(saved, [{ href: URL_, name: '148_IELTS Collocations.pdf' }]);
});

test('Bearer session, restricted by the cookie check: no download', async () => {
  const { d, calls, saved } = deps(BEARER, () => new Response('{}', { status: 403 }));
  assert.equal(await downloadFile(URL_, d), 'restricted');
  assert.equal(calls.length, 1);
  assert.deepEqual(saved, []);
});

test('Bearer session without the cookie: the file is fetched with the header and saved from a blob', async () => {
  const { d, calls, saved } = deps(BEARER, noCookie(() => new Response(new Uint8Array([37, 80, 68, 70]), { status: 200 })));
  assert.equal(await downloadFile(URL_, d), 'ok');
  assert.deepEqual(calls.map(c => c.url), [FILES_CHECK, URL_]);
  assert.deepEqual(calls[1].init?.headers, BEARER);
  assert.deepEqual(saved, [{ href: 'blob:fixture', name: '148_IELTS Collocations.pdf' }]);
});

test('Bearer session, the cookie check gives no clear answer (offline, 502): the Bearer path decides', async () => {
  for (const check of [() => new Error('offline'), () => new Response('', { status: 502 })]) {
    const { d, calls, saved } = deps(BEARER, url => url === FILES_CHECK ? check() : new Response('%PDF', { status: 200 }));
    assert.equal(await downloadFile(URL_, d), 'ok');
    assert.deepEqual(calls.map(c => c.url), [FILES_CHECK, URL_]);
    assert.equal(saved[0].href, 'blob:fixture');
  }
});

test('Bearer session without the cookie: a file over BLOB_MAX is not read into memory', async () => {
  let pulled = 0;
  const big = () => new Response(new ReadableStream({ pull(c) { pulled++; c.enqueue(new Uint8Array(1024)); } }), { status: 200, headers: { 'content-length': String(BLOB_MAX + 1) } });
  const { d, saved } = deps(BEARER, noCookie(big));
  assert.equal(await downloadFile(URL_, d), 'too-big');
  assert.deepEqual(saved, []);
  assert.ok(pulled <= 2, `read ${pulled} chunks of a file it should have refused by its length`);
});

test('readCapped: by Content-Length, by the bytes read without one, and a small file whole', async () => {
  assert.equal(await readCapped(new Response('x'.repeat(10), { headers: { 'content-length': '10' } }), 9), null);
  const chunks = (n: number) => new Response(new ReadableStream({ start(c) { for (let i = 0; i < n; i++) c.enqueue(new Uint8Array(4)); c.close(); } }));
  assert.equal(await readCapped(chunks(3), 11), null);
  const ok = await readCapped(chunks(3), 12);
  assert.equal(ok?.size, 12);
});

test('Bearer session: 401 asks to sign in, 403 is restricted, a network error is an error; nothing is saved', async () => {
  for (const [answer, want] of [[() => new Response('', { status: 401 }), 'signin'], [() => new Response('', { status: 403 }), 'restricted'], [() => new Error('net'), 'error'], [() => new Response('', { status: 404 }), 'error']] as const) {
    const { d, saved } = deps(BEARER, noCookie(answer));
    assert.equal(await downloadFile(URL_, d), want);
    assert.deepEqual(saved, []);
  }
});

test('checkFiles: only 401 and 403 stop the reader; no answer or an older API lets the file decide', async () => {
  const seen: RequestInit[] = [];
  const f = (answer: () => Response | Error) => (async (_u: string, init?: RequestInit) => {
    seen.push(init!);
    const a = answer();
    if (a instanceof Error) throw a;
    return a;
  }) as typeof fetch;
  assert.equal(await checkFiles(f(() => new Response(null, { status: 204 })), {}), 'ok');
  assert.equal(await checkFiles(f(() => new Response('', { status: 401 })), {}), 'signin');
  assert.equal(await checkFiles(f(() => new Response('', { status: 403 })), {}), 'restricted');
  assert.equal(await checkFiles(f(() => new Response('', { status: 404 })), {}), 'ok');
  assert.equal(await checkFiles(f(() => new Error('offline')), {}), 'ok');
  // the Mini App's token goes with the check, never cached
  await checkFiles(f(() => new Response(null, { status: 204 })), { authorization: 'Bearer t0k' });
  assert.deepEqual(seen.at(-1), { credentials: 'same-origin', cache: 'no-store', headers: { authorization: 'Bearer t0k' } });
});
