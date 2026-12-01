/* Run: npx tsx --test src/lib/wa-signup.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { botChatLink, cleanCode, DEFAULT_REDIRECT, linkTokenFromHash, phoneOk, safeRedirect } from './wa-signup';

const TOKEN = 'A'.repeat(43);

test('the link token comes only from a well-formed fragment', () => {
  assert.equal(linkTokenFromHash('#t=' + TOKEN), TOKEN);
  assert.equal(linkTokenFromHash('t=' + TOKEN), TOKEN);
  for (const bad of ['', '#', '#t=', '#t=short', '#t=' + TOKEN + 'A', '#t=' + 'A'.repeat(42) + '!', '#x=' + TOKEN, '?t=' + TOKEN, '#t=' + TOKEN + '&u=1']) {
    assert.equal(linkTokenFromHash(bad), '', bad);
  }
});

test('the redirect stays on this site', () => {
  assert.equal(safeRedirect('/grades?t=platonus'), '/grades?t=platonus');
  assert.equal(safeRedirect('/settings'), '/settings');
  for (const bad of ['//evil.example', 'https://evil.example', '/\\evil.example', 'javascript:alert(1)', '', undefined, null, 5, '/a b']) {
    assert.equal(safeRedirect(bad), DEFAULT_REDIRECT, String(bad));
  }
});

test('phone numbers as typed', () => {
  for (const ok of ['+7 701 123 45 67', '8 (701) 123-45-67', '7011234567', '77011234567']) assert.ok(phoneOk(ok), ok);
  for (const bad of ['', '123', 'abc', '+7 701 123 45 6a', '1'.repeat(16), '7701123456;drop']) assert.ok(!phoneOk(bad), bad);
});

test('the code is exactly six digits', () => {
  assert.equal(cleanCode('12345678'), '12345678');
  assert.equal(cleanCode(' 1234 5678 '), '12345678');
  assert.equal(cleanCode('1234-5678'), '12345678');
  for (const bad of ['', '12345', '123456', '1234567', '123456789', 'abcdefgh', '12 34 56 7a']) assert.equal(cleanCode(bad), '', bad);
});

test('the bot chat link needs a plausible number', () => {
  assert.equal(botChatLink('+7 701 234 56 78'), 'https://wa.me/77012345678');
  assert.equal(botChatLink(''), '');
  assert.equal(botChatLink('12'), '');
});
