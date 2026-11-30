import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Question } from '@/lib/quiz-api';
import { hasAnswerSelection, isCorrectOption, removeOption, removeZone } from './answer-key';

const options = ['A', 'B', 'C', 'D'];
const zones = ['left', 'center', 'right'].map(id => ({ id, x: 0, y: 0, w: 10, h: 10 }));

for (const type of ['mcq', 'dropdown'] as const) {
  test(`${type} deletion preserves each surviving answer and clears a deleted key`, () => {
    for (const [correctIndex, answer] of options.entries()) {
      const q: Question = { type, id: 27, prompt: 'Pick', options, correctIndex };
      for (const [i, removed] of options.entries()) {
        const edited = removeOption(q, i);
        assert.deepEqual(edited.options, options.filter(option => option !== removed));
        assert.equal(edited.id, q.id);
        assert.equal(edited.correctIndex, i === correctIndex ? undefined : edited.options!.indexOf(answer));
        assert.equal(hasAnswerSelection(edited), i !== correctIndex);
        assert.equal(q.options?.[q.correctIndex!], answer);
      }
    }
  });
}

test('multiple choice preserves every surviving marked option, including an unordered key', () => {
  for (const correctIndexes of [[3, 1], [0, 2, 3], [2], [], undefined]) {
    const q: Question = { type: 'mcq_multi', prompt: 'Pick', options, correctIndexes };
    for (const [i, removed] of options.entries()) {
      const edited = removeOption(q, i);
      const expected = (correctIndexes ?? []).map(j => options[j]).filter(answer => answer !== removed);
      assert.deepEqual(edited.correctIndexes?.map(j => edited.options![j]) ?? [], expected);
      assert.equal(hasAnswerSelection(edited), expected.length > 0);
    }
  }
});

test('deleting distractors cannot fill a missing key, including after the last correct option was removed', () => {
  const q = removeOption({ type: 'mcq', prompt: 'Pick', options, correctIndex: 2 }, 2);
  const edited = removeOption(q, 0);
  assert.deepEqual(edited.options, ['B', 'D']);
  assert.equal(hasAnswerSelection(edited), false);
  assert.equal(hasAnswerSelection({ ...edited, correctIndex: 0 }), true);
  assert.equal(hasAnswerSelection(removeOption({ type: 'mcq', prompt: 'Imported', options }, 1)), false);
});

test('hotspot deletion uses the zone ID and leaves a removed key pending until the author selects another', () => {
  for (const correct of zones) {
    for (const removed of zones) {
      const edited = removeZone({ type: 'hotspot', prompt: 'Pick', zones, correctZone: correct.id }, removed.id);
      assert.deepEqual(edited.zones, zones.filter(zone => zone.id !== removed.id));
      assert.equal(edited.correctZone, correct === removed ? undefined : correct.id);
      assert.equal(hasAnswerSelection(edited), correct !== removed);
      assert.equal(hasAnswerSelection({ ...edited, correctZone: edited.zones![0].id }), true);
    }
  }
});

test('polls and labeling keep their remaining data without creating a grading selection', () => {
  const poll = removeOption({ type: 'poll', prompt: 'Vote', options }, 2);
  assert.equal(poll.correctIndex, undefined);
  assert.equal(poll.correctIndexes, undefined);
  assert.equal(hasAnswerSelection(poll), true);
  const labeled = zones.map(zone => ({ ...zone, label: zone.id.toUpperCase() }));
  const labeling = removeZone({ type: 'labeling', prompt: 'Label', zones: labeled }, 'center');
  assert.deepEqual(labeling.zones, [labeled[0], labeled[2]]);
  assert.equal(labeling.correctZone, undefined);
  assert.equal(hasAnswerSelection(labeling), true);
});

test('validation finds a missing nested MCQ even when another subquestion has a valid key', () => {
  const sub = { id: 'b', type: 'mcq' as const, prompt: 'Pick', options };
  const q: Question = { type: 'comprehension', prompt: 'Read', subQuestions: [
    { ...sub, id: 'a', correctIndex: 0 }, sub,
  ] };
  assert.equal(hasAnswerSelection(q), false);
  assert.equal(hasAnswerSelection({ ...q, subQuestions: [{ ...sub, correctIndex: 1 }] }), true);
});

test('off-list or stale indices and zone IDs cannot pass as a replacement', () => {
  assert.equal(hasAnswerSelection({ type: 'dropdown', prompt: '?', options, correctIndex: options.length }), false);
  assert.equal(hasAnswerSelection({ type: 'mcq', prompt: '?', options, correctIndex: -1, correctIndexes: [0] }), false);
  assert.equal(hasAnswerSelection({ type: 'mcq_multi', prompt: '?', options, correctIndex: 0, correctIndexes: [] }), false);
  assert.equal(hasAnswerSelection({ type: 'mcq_multi', prompt: '?', options, correctIndexes: [0, 2.5] }), false);
  assert.equal(hasAnswerSelection({ type: 'hotspot', prompt: '?', zones, correctZone: 'absent' }), false);
});

test('editor controls and import previews read only the key for the active question type', () => {
  const fields = { prompt: 'Imported', options, correctIndex: 0, correctIndexes: [2] };
  for (const type of ['mcq', 'dropdown', 'mcq_multi', 'poll'] as const) {
    const marked = options.filter((_, i) => isCorrectOption({ ...fields, type }, i));
    const expected = { mcq: ['A'], dropdown: ['A'], mcq_multi: ['C'], poll: [] };
    assert.deepEqual(marked, expected[type]);
  }
});
