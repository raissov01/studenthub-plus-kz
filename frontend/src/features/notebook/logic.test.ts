import { test } from 'node:test';
import assert from 'node:assert/strict';
import { addCards, clampRange, cleanSegments, deckId, isRef, pageFromHash, progress, readerHref } from './logic';
import type { Deck } from '@/lib/types';

test('book refs: a library id or an own upload, nothing else', () => {
  for (const ok of ['147', '1', 'u12', '999999999999']) assert.equal(isRef(ok), true, ok);
  for (const bad of ['', 'u', 'U12', '../147', '147/', 'u12x', '1234567890123', 'javascript:1']) assert.equal(isRef(bad), false, bad);
});

test('segments: citations need a ref and a page; junk is dropped', () => {
  const segs = cleanSegments([
    { text: 'Plants make sugar ' }, { cite: { book: '147', page: 3 } }, { text: '' }, { cite: { book: '../x', page: 2 } },
    { cite: { book: '147', page: 0 } }, { cite: { book: 'u5', page: 2.5 } }, null, { text: 7 }, { cite: { book: 'u5', page: 12 } },
  ]);
  assert.deepEqual(segs, [{ text: 'Plants make sugar ' }, { cite: { book: '147', page: 3 } }, { cite: { book: 'u5', page: 12 } }]);
  assert.deepEqual(cleanSegments('nope'), []);
});

test('the reader anchor #page=N', () => {
  assert.equal(pageFromHash('#page=12'), 12);
  assert.equal(pageFromHash('#zoom=2&page=7'), 7);
  assert.equal(pageFromHash('#page=0'), null);
  assert.equal(pageFromHash('#page=abc'), null);
  assert.equal(pageFromHash(''), null);
  assert.equal(pageFromHash('#pages=3'), null);
  assert.equal(readerHref('147', 9), '/read/147#page=9');
});

test('page range for study outputs: inside the book, at most 30 pages', () => {
  assert.deepEqual(clampRange(5, 14, 100), [5, 14]);
  assert.deepEqual(clampRange(95, 120, 100), [95, 100]);
  assert.deepEqual(clampRange(1, 80, 100), [1, 30]);
  assert.deepEqual(clampRange(10, 3, 100), [10, 10]);
  assert.deepEqual(clampRange(0, NaN, 0), [1, 1]);
});

test('indexing progress never claims done before ready', () => {
  assert.equal(progress({ status: 'indexing', pages: 100, donePages: 100 }), 0.95);
  assert.equal(progress({ status: 'ready', pages: 100, donePages: 3 }), 1);
  assert.equal(progress({ status: 'pending', pages: 0, donePages: 0 }), 0);
});

test('cards go to the book deck (the reader’s for a library book), without duplicates', () => {
  const decks: Deck[] = [{ id: 'book-147', name: 'Writing IELTS', cards: [{ q: 'What is task 1?', a: 'A report.', src: 'x' }] }];
  const cards = [
    { q: 'What is task 1?', a: 'A report.', page: 3, quote: '' },
    { q: 'How long is task 2?', a: '250 words.', page: 9, quote: '' },
    { q: '  ', a: 'empty question', page: 1, quote: '' },
  ];
  assert.equal(addCards(decks, '147', 'Writing IELTS', cards, p => `Writing IELTS, ${p}-бет`), 1);
  assert.equal(decks[0].cards.length, 2);
  assert.equal(decks[0].cards[1].src, 'Writing IELTS, 9-бет');
  assert.equal(addCards(decks, 'u7', 'My notes', cards, p => `p. ${p}`), 2);
  assert.equal(decks[1].id, 'nb-u7');
  assert.equal(deckId('147'), 'book-147');
});
