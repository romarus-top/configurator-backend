import { pathToFileURL } from 'node:url';
import { REPO_ROOT, parseCliArgs, getProfile } from './lib/config.mjs';
import { waitForHttpReady, startManagedStand } from './lib/stand.mjs';
import { stepBanner } from './lib/ui.mjs';
import { runScenarioWithLifecycle } from './lib/scenario-runner.mjs';

import * as s21 from './scenarios/2.1-start-tree.mjs';
import * as s22 from './scenarios/2.2-search.mjs';
import * as s23 from './scenarios/2.3-cards.mjs';
import * as s24 from './scenarios/2.4-status-filters.mjs';
import * as s25 from './scenarios/2.5-live-two-tabs.mjs';
import * as s26 from './scenarios/2.6-edit-via-plan.mjs';
import * as s27 from './scenarios/2.7-bulk-edit.mjs';
import * as s28 from './scenarios/2.8-add-camera.mjs';
import * as s29 from './scenarios/2.9-delete-folders.mjs';
import * as s210 from './scenarios/2.10-export-ptz.mjs';
import * as s211 from './scenarios/2.11-discovery-domain.mjs';
import * as s212 from './scenarios/2.12-access.mjs';
import * as s213 from './scenarios/2.13-rules.mjs';
import * as s214 from './scenarios/2.14-schedules.mjs';
import * as s215 from './scenarios/2.15-journal.mjs';
import * as s216 from './scenarios/2.16-visibility.mjs';

export const SCENARIOS = [
  s21,
  s22,
  s23,
  s24,
  s25,
  s26,
  s27,
  s28,
  s29,
  s210,
  s211,
  s212,
  s213,
  s214,
  s215,
  s216,
];

export function resolveScenarios(spec = 'all') {
  if (!spec || spec === 'all') {
    return [...SCENARIOS];
  }
  const byId = new Map(SCENARIOS.map((s) => [s.meta.id, s]));
  const ids = spec
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
  if (ids.length === 0) {
    throw new Error('Empty --scenario specification');
  }
  const selected = [];
  for (const id of ids) {
    const mod = byId.get(id);
    if (!mod) {
      throw new Error(`Unknown scenario id "${id}". Use --list to see available scenarios.`);
    }
    selected.push(mod);
  }
  return selected;
}

export function printScenarioList() {
  console.log('Доступные сценарии показа:');
  for (const { meta } of SCENARIOS) {
    const targets = [
      meta.supportsStand ? 'stand' : null,
      meta.supportsFake ? 'fake' : null,
    ].filter(Boolean).join(', ');
    console.log(`  ${meta.id.padEnd(5)} ${meta.title} [${targets}]`);
  }
}

export async function runTour(argv = process.argv.slice(2)) {
  const opts = parseCliArgs(argv);
  if (opts.list) {
    printScenarioList();
    return;
  }

  const profile = getProfile(opts.target);
  const selected = resolveScenarios(opts.scenario);

  let managed = null;
  const startAbort = new AbortController();
  const cleanupStand = async () => {
    startAbort.abort();
    if (managed) {
      const m = managed;
      managed = null;
      await m.stop();
    }
  };

  const onSignal = async (sig) => {
    console.error(`\nПолучен сигнал ${sig}, останавливаем стенд...`);
    await cleanupStand();
    process.exit(130);
  };

  process.once('SIGINT', onSignal);
  process.once('SIGTERM', onSignal);

  try {
    if (opts.manageStand) {
      managed = await startManagedStand(REPO_ROOT, opts.target, {
        baseUrl: opts.baseUrl,
        backendUrl: opts.backendUrl,
        signal: startAbort.signal,
      });
    } else {
      const readyUrl = `${opts.backendUrl.replace(/\/+$/, '')}/ready`;
      await waitForHttpReady(readyUrl, 5000);
      await waitForHttpReady(opts.baseUrl, 5000);
    }

    for (let i = 0; i < selected.length; i += 1) {
      const scenario = selected[i];
      await runScenarioWithLifecycle(scenario, opts, profile, REPO_ROOT);
      if (i < selected.length - 1 && opts.pause) {
        await stepBanner(opts, `Пауза перед следующим сценарием (${selected[i + 1].meta.id})`);
      }
    }
  } finally {
    process.off('SIGINT', onSignal);
    process.off('SIGTERM', onSignal);
    await cleanupStand();
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runTour(process.argv.slice(2)).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
