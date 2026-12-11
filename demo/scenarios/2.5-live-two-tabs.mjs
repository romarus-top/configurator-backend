import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  openConsole,
  openUnitByUid,
  applyPlan,
  fetchUnitsByKind,
  setActiveHintPage,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.5',
  title: 'Живые обновления: две вкладки',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

export async function run({ context, page, opts, profile }) {
  const cameras = await fetchUnitsByKind(opts.backendUrl, 'camera');
  const cam = cameras.find((u) => u.name === profile.liveCamera) || cameras[0];
  if (!cam) {
    throw new Error(`Камера «${profile.liveCamera}» не найдена`);
  }

  const newName = `${cam.name} (показ)`;

  await stepBanner(opts, `2.5.1 Открываем вторую вкладку и карточку камеры «${cam.name}»`);
  const page2 = await context.newPage();
  await openConsole(page2, opts.baseUrl);
  await openUnitByUid(page2, opts.baseUrl, cam.uid);

  setActiveHintPage(page);
  await page.bringToFront();
  await stepBanner(opts, `2.5.2 Возвращаемся в первую вкладку и переименовываем «${cam.name}» → «${newName}»`);
  await openUnitByUid(page, opts.baseUrl, cam.uid);

  const editNameBtn = page.locator('#main').getByRole('button', { name: /^Изменить$/ }).first();
  await editNameBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await editNameBtn.click();

  const nameInput = page.locator('#main input[type="text"], #main input:not([type])').first();
  await nameInput.waitFor({ state: 'visible', timeout: 10_000 });
  await nameInput.fill(newName);

  const addToPlan = page.getByRole('button', { name: /Добавить в план|Показать план/i }).first();
  if ((await addToPlan.textContent())?.includes('Добавить в план')) {
    await addToPlan.click();
  }
  await applyPlan(page);

  setActiveHintPage(page2);
  await page2.bringToFront();
  await stepBanner(opts, '2.5.3 Переключаемся на вторую вкладку и ждём живого обновления без перезагрузки');
  await page2.waitForFunction(
    (expected) => {
      const mainText = document.querySelector('#main')?.textContent || '';
      const treeText = document.querySelector('#tree')?.textContent || '';
      return mainText.includes(expected) || treeText.includes(expected);
    },
    newName,
    { timeout: 15_000 },
  );
  await page2.waitForTimeout(800);
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
