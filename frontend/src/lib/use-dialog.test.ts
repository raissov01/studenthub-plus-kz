import { test } from 'node:test';
import assert from 'node:assert/strict';
import { dialogKeyAction } from './use-dialog';

test('Escape closes from anywhere', () => assert.equal(dialogKeyAction('Escape', false, 3, 1), 'close'));
test('Tab on the last control wraps to the first', () => assert.equal(dialogKeyAction('Tab', false, 3, 2), 'first'));
test('Shift+Tab on the first control (or on the dialog itself) wraps to the last', () => {
  assert.equal(dialogKeyAction('Tab', true, 3, 0), 'last');
  assert.equal(dialogKeyAction('Tab', true, 3, -1), 'last');
});
test('Tab in the middle is left to the browser; no controls: nothing', () => {
  assert.equal(dialogKeyAction('Tab', false, 3, 0), null);
  assert.equal(dialogKeyAction('Tab', true, 3, 2), null);
  assert.equal(dialogKeyAction('Tab', false, 0, -1), null);
  assert.equal(dialogKeyAction('a', false, 3, 0), null);
});
