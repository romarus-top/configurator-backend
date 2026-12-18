import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { resolveScenarios } from '../tour.mjs';

const tourScript = fileURLToPath(new URL('../tour.mjs', import.meta.url));

test('resolveScenarios returns all 16 scenarios for "all"', () => {
  const list = resolveScenarios('all');
  assert.equal(list.length, 16);
  assert.equal(list[0].meta.id, '2.1');
  assert.equal(list[15].meta.id, '2.16');
});

test('resolveScenarios filters comma-separated ids and rejects unknown id', () => {
  const list = resolveScenarios('2.1,2.5');
  assert.deepEqual(list.map((s) => s.meta.id), ['2.1', '2.5']);
  assert.throws(() => resolveScenarios('2.99'), /2\.99/);
});

test('tour.mjs --list prints scenarios and exits 0', () => {
  const out = execFileSync('node', [tourScript, '--list'], { encoding: 'utf8' });
  assert.match(out, /2\.1\b/);
  assert.match(out, /2\.16\b/);
});
