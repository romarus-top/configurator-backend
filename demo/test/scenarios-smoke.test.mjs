import test from 'node:test';
import assert from 'node:assert/strict';
import * as s21 from '../scenarios/2.1-start-tree.mjs';
import * as s22 from '../scenarios/2.2-search.mjs';
import * as s23 from '../scenarios/2.3-cards.mjs';
import * as s24 from '../scenarios/2.4-status-filters.mjs';

test('scenarios 2.1-2.4 export valid metadata and run function', () => {
  for (const [mod, id] of [[s21, '2.1'], [s22, '2.2'], [s23, '2.3'], [s24, '2.4']]) {
    assert.equal(mod.meta.id, id);
    assert.equal(typeof mod.meta.title, 'string');
    assert.equal(typeof mod.run, 'function');
  }
});
