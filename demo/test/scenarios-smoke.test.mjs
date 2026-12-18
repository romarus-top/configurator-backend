import test from 'node:test';
import assert from 'node:assert/strict';
import * as s21 from '../scenarios/2.1-start-tree.mjs';
import * as s22 from '../scenarios/2.2-search.mjs';
import * as s23 from '../scenarios/2.3-cards.mjs';
import * as s24 from '../scenarios/2.4-status-filters.mjs';
import * as s25 from '../scenarios/2.5-live-two-tabs.mjs';
import * as s26 from '../scenarios/2.6-edit-via-plan.mjs';
import * as s27 from '../scenarios/2.7-bulk-edit.mjs';
import * as s28 from '../scenarios/2.8-add-camera.mjs';
import * as s29 from '../scenarios/2.9-delete-folders.mjs';
import * as s210 from '../scenarios/2.10-export-ptz.mjs';
import * as s211 from '../scenarios/2.11-discovery-domain.mjs';
import * as s212 from '../scenarios/2.12-access.mjs';
import * as s213 from '../scenarios/2.13-rules.mjs';
import * as s214 from '../scenarios/2.14-schedules.mjs';
import * as s215 from '../scenarios/2.15-journal.mjs';
import * as s216 from '../scenarios/2.16-visibility.mjs';

test('scenarios 2.1-2.16 export valid metadata and run function', () => {
  const mods = [
    [s21, '2.1'],
    [s22, '2.2'],
    [s23, '2.3'],
    [s24, '2.4'],
    [s25, '2.5'],
    [s26, '2.6'],
    [s27, '2.7'],
    [s28, '2.8'],
    [s29, '2.9'],
    [s210, '2.10'],
    [s211, '2.11'],
    [s212, '2.12'],
    [s213, '2.13'],
    [s214, '2.14'],
    [s215, '2.15'],
    [s216, '2.16'],
  ];
  for (const [mod, id] of mods) {
    assert.equal(mod.meta.id, id);
    assert.equal(typeof mod.meta.title, 'string');
    assert.equal(typeof mod.run, 'function');
  }
});
