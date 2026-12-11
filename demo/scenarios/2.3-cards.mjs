import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchGrouping,
  openUnitByUid,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.3',
  title: 'Карточки объектов',
  supportsStand: true,
  supportsFake: true,
  resetBefore: false,
  resetAfter: false,
};

export async function run({ page, opts, profile }) {
  const cameras = await fetchUnitsByKind(opts.backendUrl, 'camera');
  const cam = cameras.find((u) => u.name === profile.primaryCamera) || cameras[0];
  if (!cam) {
    throw new Error(`Камера «${profile.primaryCamera}» не найдена через GET /units?kind=camera`);
  }

  await stepBanner(opts, `2.3.1 Карточка камеры «${cam.name}» (видео-потоки и свойства)`);
  await switchGrouping(page, 'Серверы');
  await openUnitByUid(page, opts.baseUrl, cam.uid);
  const videoTab = page.getByRole('tab', { name: /Видео/i }).first();
  if ((await videoTab.count()) > 0) {
    await videoTab.click();
    await page.waitForTimeout(400);
  }

  await stepBanner(opts, '2.3.2 Детектор движения под камерой');
  const detectors = await fetchUnitsByKind(opts.backendUrl, 'detector');
  const det = detectors.find((d) => d.parentUid === cam.uid) || detectors[0];
  if (det) {
    await openUnitByUid(page, opts.baseUrl, det.uid);
  }

  await stepBanner(opts, `2.3.3 Карточка хранилища «${profile.primaryStorage}»`);
  const storages = await fetchUnitsByKind(opts.backendUrl, 'storage');
  const storage = storages.find((s) => s.name === profile.primaryStorage) || storages[0];
  if (storage) {
    await openUnitByUid(page, opts.baseUrl, storage.uid);
  }

  await stepBanner(opts, `2.3.4 Карточка сервера «${profile.primaryServer}»`);
  const servers = await fetchUnitsByKind(opts.backendUrl, 'server');
  const srv = servers.find((s) => s.name === profile.primaryServer) || servers[0];
  if (srv) {
    await openUnitByUid(page, opts.baseUrl, srv.uid);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
