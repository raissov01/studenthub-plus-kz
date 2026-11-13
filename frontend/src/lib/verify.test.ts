import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cardLive, cardUrlFor, domainAllowed, secondsLeft, tokenFromSearch, validCode } from './verify';

const KAZATU = ['kazatu.edu.kz', 'kazatu.kz'];

test('domainAllowed matches the domain and its subdomains by labels only', () => {
  assert.equal(domainAllowed('25b78922@kazatu.edu.kz', KAZATU), true);
  assert.equal(domainAllowed('a@Stud.KazATU.edu.kz', KAZATU), true);
  assert.equal(domainAllowed('a@kazatu.kz', KAZATU), true);
  assert.equal(domainAllowed('a@evilkazatu.kz', KAZATU), false);
  assert.equal(domainAllowed('a@kazatu.edu.kz.evil.com', KAZATU), false);
  assert.equal(domainAllowed('a@gmail.com', KAZATU), false);
  assert.equal(domainAllowed('@kazatu.kz', KAZATU), false);
  assert.equal(domainAllowed('kazatu.kz', KAZATU), false);
  assert.equal(domainAllowed('a@kazatu.kz', []), false);
});

test('validCode is exactly six digits', () => {
  assert.equal(validCode('123456'), true);
  assert.equal(validCode(' 123456 '), true);
  for (const s of ['12345', '1234567', '12345a', '', '１２３４５６']) assert.equal(validCode(s), false, s);
});

test('the card shows a token only inside its window', () => {
  const t = { validUntil: '2026-11-14T10:00:30Z' };
  const end = Date.parse(t.validUntil);
  assert.equal(cardLive(t, end - 1000), true);
  assert.equal(cardLive(t, end), false);
  assert.equal(cardLive(null, end), false);
  assert.equal(cardLive({ validUntil: 'nonsense' }, end), false);
  assert.equal(secondsLeft(t, end - 29_500), 30);
  assert.equal(secondsLeft(t, end + 5000), 0);
  assert.equal(secondsLeft(null, end), 0);
});

test('check page links carry the discount; scanned links are validated before any request', () => {
  const tok = 'sc' + 'A'.repeat(32);
  assert.equal(cardUrlFor({ url: `https://x/v?t=${tok}` }, 'd 1'), `https://x/v?t=${tok}&d=d%201`);
  assert.equal(cardUrlFor({ url: `https://x/v?t=${tok}` }), `https://x/v?t=${tok}`);
  assert.deepEqual(tokenFromSearch(`?t=${tok}&d=kofe-10`), { token: tok, discount: 'kofe-10' });
  assert.deepEqual(tokenFromSearch(`?t=${tok}&d=<script>`), { token: tok });
  assert.equal(tokenFromSearch('?t=sc123'), null);
  assert.equal(tokenFromSearch(''), null);
  assert.equal(tokenFromSearch(`?t=xx${'A'.repeat(32)}`), null);
});
