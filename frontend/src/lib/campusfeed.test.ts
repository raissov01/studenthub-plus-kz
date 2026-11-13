/* «Кампус сұрақтары» client rules. Run: npx tsx --test src/lib/campusfeed.test.ts */
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  cleanOptions, draftBody, draftIssues, draftProblem, hasContactOrLink, hasProfanity, optionsOk, parseCampusRoute, pollClosed, pollPercent,
  pollShowsResults, TOPIC_LABEL, CAMPUS_TOPICS, type CampusDraft,
} from './campusfeed';

test('route: feed, topic, post, junk', () => {
  assert.deepEqual(parseCampusRoute(''), { kind: 'feed', topic: '' });
  assert.deepEqual(parseCampusRoute(null), { kind: 'feed', topic: '' });
  assert.deepEqual(parseCampusRoute('t:dorm'), { kind: 'feed', topic: 'dorm' });
  assert.deepEqual(parseCampusRoute('42'), { kind: 'post', id: 42 });
  assert.deepEqual(parseCampusRoute('t:nope'), { kind: 'bad' });
  assert.deepEqual(parseCampusRoute('0'), { kind: 'bad' });
  assert.deepEqual(parseCampusRoute('12abc'), { kind: 'bad' });
});

test('topics: eight with kk/ru labels', () => {
  assert.equal(CAMPUS_TOPICS.length, 8);
  for (const t of CAMPUS_TOPICS) assert.ok(TOPIC_LABEL[t][0] && TOPIC_LABEL[t][1]);
});

test('contacts and links are refused, ordinary text passes', () => {
  for (const s of ['звони +7 701 123 45 67', 'пиши @dana_k', 'https://example.com', 'www.site.kz', 'a.b@mail.ru', 't.me/joinchat', 'сайт kaznu.kz']) assert.ok(hasContactOrLink(s), s);
  for (const s of ['4-корпус, 214 аудитория', 'Жатақханада ыстық су қашан болады?', 'Сессия 2026 жылы']) assert.ok(!hasContactOrLink(s), s);
});

test('profanity: kk/ru roots, look-alikes; innocent words pass', () => {
  for (const s of ['какого хуя', 'пиздец', 'ну ты сука', 'бля, опять', 'Ебать', 'қотақ', 'сігейін', 'xуйня', 'cука']) assert.ok(hasProfanity(s), s);
  for (const s of ['Дебаты в 3 корпусе', 'художественный клуб', 'сукно', 'бляха ремня', 'страхуемся', 'есік ашық', 'ребалансировка', 'учебный план', 'Сұрақ: асхана қашан ашылады?']) assert.ok(!hasProfanity(s), s);
  assert.equal(draftProblem('ну сука'), 'profanity');
  assert.equal(draftProblem('пиши @dana_k'), 'has_contact');
  assert.equal(draftProblem('жай сұрақ'), '');
});

test('poll: options, percent, results visibility, closing', () => {
  assert.deepEqual(cleanOptions([' Иә ', '', 'иә', 'Жоқ']), ['Иә', 'Жоқ']);
  assert.ok(optionsOk(['Иә', 'Жоқ']));
  assert.ok(!optionsOk(['Иә']));
  assert.ok(!optionsOk(['Иә', 'иә']), 'a duplicate is not silently dropped');
  assert.ok(!optionsOk(['1', '2', '3', '4', '5', '6', '7']));
  assert.ok(!optionsOk(['Иә', 'x'.repeat(81)]));
  assert.equal(pollPercent(1, 3), 33);
  assert.equal(pollPercent(null, null), 0);
  assert.equal(pollPercent(0, 0), 0);
  const hidden = { options: [{ idx: 0, label: 'a', votes: null }, { idx: 1, label: 'b', votes: null }], total: null, myVote: null, closesAt: '2030-01-01T00:00:00Z', closed: false };
  assert.ok(!pollShowsResults(hidden));
  assert.ok(pollShowsResults({ ...hidden, options: [{ idx: 0, label: 'a', votes: 2 }, { idx: 1, label: 'b', votes: 1 }], total: 3, myVote: 0 }));
  assert.ok(!pollClosed(hidden, Date.parse('2029-12-31T00:00:00Z')));
  assert.ok(pollClosed(hidden, Date.parse('2030-01-02T00:00:00Z')));
  assert.ok(pollClosed({ ...hidden, closed: true }, 0));
});

test('draft: issues and request body', () => {
  const d: CampusDraft = { kind: 'question', topic: 'dorm', title: 'Жатақханада су қашан?', body: '', anonymous: true, options: ['', ''], days: 3, rules: false };
  assert.deepEqual(draftIssues(d, true), []);
  assert.deepEqual(draftIssues(d, false), ['rules'], 'the rule card must be accepted on the first post');
  assert.deepEqual(draftIssues({ ...d, topic: '', title: 'қысқа' }, true), ['topic', 'title']);
  assert.deepEqual(draftIssues({ ...d, body: 'пиши @dana_k' }, true), ['has_contact']);
  assert.deepEqual(draftIssues({ ...d, kind: 'poll', options: ['Иә'] }, true), ['poll']);
  assert.deepEqual(draftBody(d), { kind: 'question', topic: 'dorm', title: 'Жатақханада су қашан?', anonymous: true, rules: false, body: '' });
  assert.deepEqual(draftBody({ ...d, kind: 'poll', options: [' Иә', 'Жоқ ', ''], days: 5 }),
    { kind: 'poll', topic: 'dorm', title: 'Жатақханада су қашан?', anonymous: true, rules: false, body: '', options: ['Иә', 'Жоқ'], days: 5 });
});
