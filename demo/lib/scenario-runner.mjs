import { REPO_ROOT, parseCliArgs, getProfile } from './config.mjs';
import {
  waitForHttpReady,
  resetStand,
  restoreDomainName,
  startManagedStand,
} from './stand.mjs';
import { launchDemoBrowser } from './browser.mjs';
import { openConsole, setActiveHintPage } from './ui.mjs';

export async function runScenarioWithLifecycle(scenario, opts, profile, repoRoot = REPO_ROOT) {
  const { meta, run } = scenario;
  if (opts.target === 'stand' && !meta.supportsStand) {
    console.log(`[SKIP] ${meta.id} (${meta.title}): not supported on target "stand"`);
    return [];
  }
  if (opts.target === 'fake' && !meta.supportsFake) {
    console.log(`[SKIP] ${meta.id} (${meta.title}): not supported on target "fake"`);
    return [];
  }

  console.log(`\n========================================`);
  console.log(`Сценарий ${meta.id}: ${meta.title} [${opts.target}]`);
  console.log(`========================================`);

  if (meta.resetBefore) {
    await resetStand(opts.backendUrl);
    await restoreDomainName(opts.backendUrl, profile.domainName);
  }

  const { browser, context, page, close } = await launchDemoBrowser(opts, meta.id);
  let videos = [];
  try {
    await openConsole(page, opts.baseUrl);
    await run({ browser, context, page, opts, profile, repoRoot });
  } finally {
    setActiveHintPage(null);
    videos = await close();
    if (meta.resetAfter) {
      await resetStand(opts.backendUrl).catch((err) => {
        console.error(`[WARN] resetAfter failed for ${meta.id}: ${err.message}`);
      });
      await restoreDomainName(opts.backendUrl, profile.domainName).catch((err) => {
        console.error(`[WARN] restoreDomainName failed for ${meta.id}: ${err.message}`);
      });
    }
  }

  for (const vp of videos) {
    console.log(`[VIDEO ${meta.id}] ${vp}`);
  }
  return videos;
}

export async function runStandaloneScenario(meta, runFn) {
  const opts = parseCliArgs(process.argv.slice(2));
  const profile = getProfile(opts.target);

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

    await runScenarioWithLifecycle({ meta, run: runFn }, opts, profile, REPO_ROOT);
  } finally {
    process.off('SIGINT', onSignal);
    process.off('SIGTERM', onSignal);
    await cleanupStand();
  }
}
