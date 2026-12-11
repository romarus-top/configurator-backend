import test from 'node:test';
import assert from 'node:assert/strict';
import { buildBrowserLaunchOptions, buildContextOptions } from '../lib/browser.mjs';

test('buildBrowserLaunchOptions sets chrome channel, headless, and slowMo', () => {
  const opts = buildBrowserLaunchOptions({ headless: false, slowMo: 350 });
  assert.equal(opts.headless, false);
  assert.equal(opts.slowMo, 350);
  assert.equal(opts.channel, 'chrome');
});

test('buildContextOptions enables recordVideo only when recordDir is set', () => {
  const noRec = buildContextOptions({}, '2.1');
  assert.equal(noRec.recordVideo, undefined);

  const withRec = buildContextOptions({ recordDir: 'demo/.artifacts/video' }, '2.1');
  assert.deepEqual(withRec.viewport, { width: 1440, height: 900 });
  assert.ok(withRec.recordVideo.dir.endsWith('2.1'));
});
