import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cardsFromAnswers, ensureMistakeDeck, mistakeDeckId, subjectIdFor, MAX_TEXT, wrongCount } from './mistake-cards';
import type { ReviewedAnswer } from './quiz-api';
import type { Deck } from './types';
import { dueQueue, NEW_PER_DAY } from './srs';

const A = (o: Partial<ReviewedAnswer>): ReviewedAnswer => ({
  position: 1, questionId: 1, type: 'mcq', prompt: 'Q', view: { options: ['a', 'b', 'c'] }, given: 0, correct: 1,
  credit: 0, isCorrect: false, graded: true, timeSpent: 3, ...o,
});

test('acceptance 1: 3 wrong of 5 (2 mcq, 1 matching) -> 2 cards, 1 skipped', () => {
  const answers = [
    A({ position: 1, prompt: 'One' }), A({ position: 2, prompt: 'Two', correct: 2 }),
    A({ position: 3, type: 'matching', prompt: 'M', correct: { x: 'y' } }),
    A({ position: 4, isCorrect: true, credit: 1 }), A({ position: 5, isCorrect: true, credit: 1 }),
  ];
  const r = cardsFromAnswers(answers);
  assert.equal(wrongCount(answers), 3);
  assert.deepEqual(r.cards, [{ q: 'One', a: 'b' }, { q: 'Two', a: 'c' }]);
  assert.equal(r.skipped, 1);
});

test('each supported type', () => {
  const say = (kk: string) => kk;
  const r = cardsFromAnswers([
    A({ type: 'mcq_multi', prompt: 'M', correct: [0, 2] }),
    A({ type: 'true_false', prompt: 'T', correct: true, view: {} }),
    A({ type: 'true_false', prompt: 'F', correct: false, view: {} }),
    A({ type: 'dropdown', prompt: 'D', correct: 2 }),
    A({ type: 'fill_blank', prompt: 'B', correct: ['alpha', 'beta'], view: {} }),
    A({ type: 'fill_blank', prompt: 'B2', correct: 'gamma', view: {} }),
  ], say);
  assert.deepEqual(r.cards.map(c => c.a), ['a, c', 'Дұрыс', 'Бұрыс', 'c', 'alpha, beta', 'gamma']);
  assert.equal(r.skipped, 0);
});

test('unsupported types, polls and ungraded answers', () => {
  const types = ['matching', 'categorization', 'reorder', 'hotspot', 'labeling', 'comprehension'] as const;
  const r = cardsFromAnswers([
    ...types.map(t => A({ type: t, correct: 'z' })),
    A({ type: 'poll', graded: false, correct: null }),
    A({ graded: false }),
  ]);
  assert.deepEqual(r, { cards: [], skipped: 6 });
});

test('null or broken key is skipped, not thrown', () => {
  const r = cardsFromAnswers([
    A({ correct: null }), A({ correct: 9 }), A({ type: 'mcq_multi', correct: [] }), A({ type: 'true_false', correct: 'x' as never }),
    A({ type: 'fill_blank', correct: [] }), A({ prompt: '   ' }), A({ view: {} }),
  ]);
  assert.equal(r.cards.length, 0);
  assert.equal(r.skipped, 7);
});

test('explanation goes on its own line; empty explanation adds nothing', () => {
  const r = cardsFromAnswers([A({ prompt: 'E', explanation: 'because' }), A({ prompt: 'N', explanation: '  ' })]);
  assert.equal(r.cards[0].a, 'b\nbecause');
  assert.equal(r.cards[1].a, 'b');
});

test('long text is cut to 300', () => {
  const long = 'я'.repeat(500);
  const r = cardsFromAnswers([A({ prompt: long, explanation: long })]);
  assert.ok(r.cards[0].q.length <= MAX_TEXT);
  assert.ok(r.cards[0].a.split('\n').every(p => p.length <= MAX_TEXT));
});

test('duplicates inside one attempt appear once', () => {
  const r = cardsFromAnswers([A({ prompt: 'same' }), A({ prompt: 'same', position: 2 })]);
  assert.equal(r.cards.length, 1);
});

test('acceptance 2: pressing twice leaves 2 cards; later wrong answers append', () => {
  const decks: Deck[] = [];
  const { cards } = cardsFromAnswers([A({ prompt: 'One' }), A({ prompt: 'Two' })]);
  const first = ensureMistakeDeck(decks, 7, 'Quiz 7', cards);
  const second = ensureMistakeDeck(decks, 7, 'Quiz 7', cards);
  assert.equal(first.added, 2);
  assert.equal(second.added, 0);
  assert.equal(decks.length, 1);
  assert.equal(decks[0].id, mistakeDeckId(7));
  assert.equal(decks[0].id, 'dk-qz7');
  assert.equal(decks[0].cards.length, 2);
  const more = ensureMistakeDeck(decks, 7, 'Quiz 7', cardsFromAnswers([A({ prompt: 'One' }), A({ prompt: 'Three' })]).cards);
  assert.equal(more.added, 1);
  assert.equal(decks[0].cards.length, 3);
});

test('deck subject only on an exact subject name', () => {
  const list = [{ id: 's1', names: ['Математика', 'Math'] }, { id: 's2', names: ['Физика'] }];
  assert.equal(subjectIdFor(list, ' математика '), 's1');
  assert.equal(subjectIdFor(list, 'Химия'), undefined);
  assert.equal(subjectIdFor(list, ''), undefined);
  assert.equal(subjectIdFor(list, undefined), undefined);
  const decks: Deck[] = [];
  ensureMistakeDeck(decks, 1, 't', [{ q: 'a', a: 'b' }], 's1');
  assert.equal(decks[0].subject, 's1');
  const d2: Deck[] = [];
  ensureMistakeDeck(d2, 1, 't', [{ q: 'a', a: 'b' }]);
  assert.equal('subject' in d2[0], false);
});

test('acceptance 3: made cards are new in the FSRS queue and obey the daily new-card limit', () => {
  const decks: Deck[] = [];
  const many = Array.from({ length: 30 }, (_, i) => A({ position: i + 1, prompt: `Q${i}` }));
  ensureMistakeDeck(decks, 9, 'Big', cardsFromAnswers(many).cards);
  assert.equal(decks[0].cards.length, 30);
  const q = dueQueue(decks, {}, '2026-12-02');
  assert.equal(q.length, NEW_PER_DAY);
  assert.ok(q.every(c => c.isNew && c.deckId === 'dk-qz9'));
});
