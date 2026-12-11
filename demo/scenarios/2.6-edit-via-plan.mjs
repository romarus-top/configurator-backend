import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  openUnitByUid,
  applyPlan,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.6',
  title: 'Правка из карточки через план',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

export async function run({ page, opts, profile }) {
  const cameras = await fetchUnitsByKind(opts.backendUrl, 'camera');
  const cam = cameras.find((u) => u.name === profile.primaryCamera) || cameras[0];
  if (!cam) {
    throw new Error(`Камера «${profile.primaryCamera}» не найдена`);
  }

  const newName = `${cam.name} — правка`;

  await stepBanner(opts, `2.6.1 Открываем карточку камеры «${cam.name}»`);
  await openUnitByUid(page, opts.baseUrl, cam.uid);

  await stepBanner(opts, `2.6.2 Меняем имя на «${newName}» через «Изменить» → «Добавить в план» → «Применить»`);
  const editBtn = page.locator('#main').getByRole('button', { name: /^Изменить$/ }).first();
  await editBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await editBtn.click();

  const input = page.locator('#main input[type="text"], #main input:not([type])').first();
  await input.waitFor({ state: 'visible', timeout: 10_000 });
  await input.fill(newName);

  const addToPlan = page.getByRole('button', { name: /Добавить в план/i }).first();
  if ((await addToPlan.count()) > 0) {
    await addToPlan.click();
  }
  await applyPlan(page);

  await stepBanner(opts, '2.6.3 Проверяем появление нового имени в дереве и карточке');
  await page.waitForFunction(
    (expected) => (document.querySelector('#tree')?.textContent || '').includes(expected),
    newName,
    { timeout: 15_000 },
  );
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
