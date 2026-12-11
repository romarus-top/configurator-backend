import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchGrouping,
  expandTreePath,
  applyPlan,
  clickToastUndo,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.7',
  title: 'Групповая правка',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

async function checkTreeCamera(page, pathNames) {
  const item = await expandTreePath(page, pathNames);
  const checkbox = item.locator('.n-chk, input[type="checkbox"]').first();
  if ((await checkbox.count()) > 0) {
    await checkbox.click();
  } else {
    await item.click({ modifiers: ['Control'] });
  }
  await page.waitForTimeout(250);
}

export async function run({ page, opts, profile }) {
  await stepBanner(opts, `2.7.1 Выбираем две камеры: ${profile.bulkCameras.join(', ')}`);
  if (opts.target === 'stand') {
    const [cameras, folders] = await Promise.all([
      fetchUnitsByKind(opts.backendUrl, 'camera'),
      fetchUnitsByKind(opts.backendUrl, 'folder'),
    ]);
    const folderByUid = new Map(folders.map((f) => [f.uid, f.name]));
    for (const camName of profile.bulkCameras) {
      const cam = cameras.find((c) => c.name === camName);
      const rawFolder = Array.isArray(cam?.folders) ? cam.folders[0] : null;
      const firstFolderUid = typeof rawFolder === 'string' ? rawFolder : rawFolder?.uid;
      const folderName = firstFolderUid ? folderByUid.get(firstFolderUid) : 'Без папки';
      const pathNames = folderName
        ? [profile.domainName, folderName, camName]
        : [profile.domainName, camName];
      await checkTreeCamera(page, pathNames);
    }
  } else {
    await expandTreePath(page, profile.bulkFolderPath);
    for (const camName of profile.bulkCameras) {
      await checkTreeCamera(page, [camName]);
    }
  }

  await stepBanner(opts, '2.7.2 Групповая правка учётных данных');
  const connTab = page.locator('#main').getByRole('tab', { name: /Подключение/i }).first();
  if ((await connTab.count()) > 0) {
    await connTab.click();
  }
  const credsBtn = page.locator('#main').getByRole('button', { name: /Уч[её]тные данные/i }).first();
  if ((await credsBtn.count()) > 0) {
    await credsBtn.click();
    const userInput = page.getByPlaceholder(/Логин|Имя/i).or(page.locator('#main input[type="text"]')).first();
    const passInput = page.locator('input[type="password"]').first();
    if ((await userInput.count()) > 0) await userInput.fill('demo');
    if ((await passInput.count()) > 0) await passInput.fill('demo123');
    await applyPlan(page);
  }

  await stepBanner(opts, `2.7.3 Групповое добавление в папку «${profile.bulkFolderTarget}»`);
  const locBtn = page.locator('#main').getByRole('button', { name: /Добавить в папку/i }).first();
  if ((await locBtn.count()) > 0) {
    await locBtn.click();
    const targetOption = page.getByText(profile.bulkFolderTarget, { exact: false }).first();
    await targetOption.waitFor({ state: 'visible', timeout: 10_000 });
    await targetOption.click();
    await applyPlan(page);
  }

  await stepBanner(opts, '2.7.4 Групповое добавление детектора «Пересечение линии» и отмена');
  const detTab = page.locator('#main').getByRole('tab', { name: /Детекторы/i }).first();
  if ((await detTab.count()) > 0) {
    await detTab.click();
    const addDetBtn = page.locator('#main').getByRole('button', { name: /Добавить детектор/i }).first();
    if ((await addDetBtn.count()) > 0) {
      await addDetBtn.click();
      const lineCross = page.getByText(/Пересечение линии/i).first();
      await lineCross.waitFor({ state: 'visible', timeout: 10_000 });
      await lineCross.click();
      await applyPlan(page);
      await clickToastUndo(page).catch((err) => {
        console.log(`    [INFO] Уведомление с «Отменить» уже закрылось: ${err.message}`);
      });
    }
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
