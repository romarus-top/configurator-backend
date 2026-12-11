import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { REPO_ROOT, parseCliArgs, getProfile } from '../lib/config.mjs';

test('REPO_ROOT resolves to repository root independent of cwd', () => {
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'api', 'PIN')), true);
});

test('parseCliArgs defaults to stand target and headed mode', () => {
  const opts = parseCliArgs([]);
  assert.equal(opts.target, 'stand');
  assert.equal(opts.baseUrl, 'http://127.0.0.1:8000');
  assert.equal(opts.backendUrl, 'http://127.0.0.1:18081');
  assert.equal(opts.fakeControlUrl, 'http://127.0.0.1:21110');
  assert.equal(opts.headless, false);
  assert.equal(opts.slowMo, 350);
  assert.equal(opts.pause, false);
  assert.equal(opts.scenario, 'all');
});

test('parseCliArgs parses single scenario, urls, record dir, and fake target', () => {
  const opts = parseCliArgs([
    '--scenario', '2.5',
    '--target', 'fake',
    '--base-url', 'http://127.0.0.1:8100',
    '--backend-url', 'http://127.0.0.1:18181',
    '--fake-control-url', 'http://127.0.0.1:21210',
    '--pause',
    '--slow-mo', '100',
    '--record', 'demo/.artifacts/video',
  ]);
  assert.equal(opts.scenario, '2.5');
  assert.equal(opts.target, 'fake');
  assert.equal(opts.baseUrl, 'http://127.0.0.1:8100');
  assert.equal(opts.backendUrl, 'http://127.0.0.1:18181');
  assert.equal(opts.fakeControlUrl, 'http://127.0.0.1:21210');
  assert.equal(opts.pause, true);
  assert.equal(opts.slowMo, 100);
  assert.equal(opts.recordDir, 'demo/.artifacts/video');
});

test('parseCliArgs rejects unknown target', () => {
  assert.throws(() => parseCliArgs(['--target', 'prod']), /target/i);
});

test('getProfile returns stand-specific object names and constraints', () => {
  const stand = getProfile('stand');
  assert.equal(stand.domainName, 'Центральный');
  assert.equal(stand.primaryCamera, 'Главный вход');
  assert.equal(stand.deleteCamera, 'Камера 4');
  assert.equal(stand.ptzCamera, 'Камера 6 (TestDevice)');
  assert.equal(stand.parentFolderForNewSubfolder, 'Папка A');
  assert.equal(stand.wizardVendor, 'Virtual');
  assert.equal(stand.wizardModel, 'TestDevice');
  assert.equal(stand.supportsActAs, false);
  assert.equal(stand.supportsFolderRootMove, false);
  assert.equal(stand.supportsDiscoveryStop, false);

  const fake = getProfile('fake');
  assert.equal(fake.domainName, 'Домен 1');
  assert.equal(fake.deleteCamera, 'Выезд');
  assert.equal(fake.parentFolderForNewSubfolder, 'Офис на Тверской');
  assert.equal(fake.wizardVendor, 'Axis');
  assert.equal(fake.wizardModel, 'P3245-LV');
  assert.equal(fake.supportsActAs, true);
});
