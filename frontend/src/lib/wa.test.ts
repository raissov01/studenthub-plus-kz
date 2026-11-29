/* WhatsApp link helpers (lib/wa.ts). Run: npx tsx --test src/lib/wa.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { digitsOf, formatCountdown, maskPhone, parseCode, parseStatus, secondsLeft, spellCode, waLink, askLink, ASK_PREFILL, resolveBotNumber } from './wa';

test('countdown never goes below zero and rounds up', () => {
  assert.equal(secondsLeft(10_500, 10_000), 1);
  assert.equal(secondsLeft(10_000, 10_000), 0);
  assert.equal(secondsLeft(5_000, 10_000), 0);
  assert.equal(formatCountdown(600), '10:00');
  assert.equal(formatCountdown(65), '1:05');
  assert.equal(formatCountdown(-3), '0:00');
});

test('link-code reply: snake or camel case, ISO or epoch, junk rejected', () => {
  assert.deepEqual(parseCode({ code: ' AB12CD ', expires_at: '2026-12-05T10:00:00Z' }), { code: 'AB12CD', expiresAt: Date.parse('2026-12-05T10:00:00Z'), botNumber: '' });
  assert.equal(parseCode({ code: 'X', expiresAt: 1_800_000_000 })?.expiresAt, 1_800_000_000_000);
  assert.equal(parseCode({ code: 'X', expires_at: 'bad' }, 1000)?.expiresAt, 1000 + 600_000);
  assert.equal(parseCode({ code: 'X', bot_number: '+7 700 000 00 00' })?.botNumber, '+7 700 000 00 00');
  assert.equal(parseCode({}), null);
  assert.equal(parseCode(null), null);
});

test('status reply reads as not linked unless it says so', () => {
  assert.deepEqual(parseStatus({ enabled: true, linked: true, linkedAt: '2026-12-05T10:00:00Z', remindLessons: true, botNumber: '+7 700 000 00 00' }),
    { enabled: true, linked: true, linkedAt: '2026-12-05T10:00:00Z', maskedPhone: '', reminders: true, botNumber: '+7 700 000 00 00' });
  assert.equal(parseStatus({ linked: true, masked_phone: '+7701•••67' }).maskedPhone, '+7701•••67');
  assert.deepEqual(parseStatus('x'), { enabled: true, linked: false, linkedAt: '', maskedPhone: '', reminders: false, botNumber: '' });
  assert.equal(parseStatus({ enabled: false }).enabled, false);
});

test('wa.me link needs a plausible number and encodes the code', () => {
  assert.equal(waLink('+7 701 234 56 78', 'AB 1'), 'https://wa.me/77012345678?text=AB%201');
  assert.equal(waLink('', 'AB'), '');
  assert.equal(waLink('12', 'AB'), '');
  assert.equal(digitsOf('+7 (701) 234-56-78'), '77012345678');
});

test('masking keeps only the first four and last two digits', () => {
  assert.equal(maskPhone('+77012345678'), '+7701•••••78');
  assert.equal(maskPhone('123'), '123');
  assert.equal(spellCode('AB12'), 'A B 1 2');
});

test('ask-SIVA link: digits only, prefill «Сива, » encoded, nothing without a number', () => {
  assert.equal(ASK_PREFILL, 'Сива, ');
  assert.equal(askLink('+7 (700) 123-45-67'), 'https://wa.me/77001234567?text=%D0%A1%D0%B8%D0%B2%D0%B0%2C%20');
  assert.equal(decodeURIComponent(askLink('77001234567').split('?text=')[1]), 'Сива, ');
  assert.equal(askLink(''), '');
  assert.equal(askLink('12'), '');
});

test('ask-SIVA component strings have English entries', async () => {
  const { EN } = await import('./i18n/en');
  for (const k of ['WhatsApp-та сұра', 'QR жасыру', 'SIVA-дан WhatsApp-та сұра', 'Сканерле → Сивамен WhatsApp-та сөйлес']) assert.ok(EN[k], k);
});

test('bot number order: public config first, then env, then the signed-in status', () => {
  assert.equal(resolveBotNumber('77001234567', '77009999999', '77008888888'), '77001234567');
  assert.equal(resolveBotNumber('', '77009999999', '77008888888'), '77009999999');
  assert.equal(resolveBotNumber(undefined, '', '77008888888'), '77008888888');
  assert.equal(resolveBotNumber('12', ''), '');
  assert.equal(askLink(resolveBotNumber('77001234567', '77009999999')), 'https://wa.me/77001234567?text=%D0%A1%D0%B8%D0%B2%D0%B0%2C%20');
});
