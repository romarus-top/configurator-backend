import test from 'node:test';
import assert from 'node:assert/strict';
import { buildBrowserLaunchOptions, buildContextOptions } from '../lib/browser.mjs';
import { showStepHint, setActiveHintPage, stepBanner } from '../lib/ui.mjs';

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

test('showStepHint evaluates overlay injection with step title and ignores closed page', async () => {
  const calls = [];
  const fakePage = {
    isClosed: () => false,
    evaluate: async (fn, arg) => {
      calls.push({ fnSource: fn.toString(), arg });
    },
  };
  await showStepHint(fakePage, '2.1.1 Проверка меню');
  assert.equal(calls.length, 1);
  assert.equal(calls[0].arg, '2.1.1 Проверка меню');
  assert.match(calls[0].fnSource, /demo-tour-step-hint/);
  assert.match(calls[0].fnSource, /pointer-events:\s*none/i);

  const closedPage = {
    isClosed: () => true,
    evaluate: async () => {
      throw new Error('should not evaluate on closed page');
    },
  };
  await showStepHint(closedPage, 'ignored');
});

test('stepBanner updates active hint page when registered', async () => {
  const seen = [];
  const fakePage = {
    isClosed: () => false,
    evaluate: async (_fn, text) => { seen.push(text); },
  };
  setActiveHintPage(fakePage);
  try {
    await stepBanner({ pause: false }, '2.5.1 Вторая вкладка');
    assert.deepEqual(seen, ['2.5.1 Вторая вкладка']);
  } finally {
    setActiveHintPage(null);
  }
});
