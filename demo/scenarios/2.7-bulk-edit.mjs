import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  expandTreePath,
  clickCardTab,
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
  const item = await expandTreePath(page, pathNames, { selectLast: false });
  const checkbox = item.locator('.n-chk, input[type="checkbox"]').first();
  await checkbox.waitFor({ state: 'visible', timeout: 10_000 });
  await checkbox.click();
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
  const userInput = page.locator('#main input[type="text"], #main input:not([type])').first();
  await userInput.waitFor({ state: 'visible', timeout: 10_000 });
  await userInput.fill('demo');
  await userInput.blur();
  const passInput = page.locator('#main input[type="password"]').first();
  await passInput.waitFor({ state: 'visible', timeout: 10_000 });
  await passInput.fill('demo123');
  await passInput.blur();
  await applyPlan(page);

  await stepBanner(opts, `2.7.3 Групповое добавление в папку «${profile.bulkFolderTarget}»`);
  const folderSelect = page.locator('#main').getByLabel(/Добавить в папку/i).first();
  await folderSelect.waitFor({ state: 'visible', timeout: 10_000 });
  const optionVal = await folderSelect.evaluate((sel, target) => {
    const opt = [...sel.options].find((o) => o.textContent?.includes(target));
    return opt ? opt.value : null;
  }, profile.bulkFolderTarget);
  if (!optionVal) {
    throw new Error(`Папка «${profile.bulkFolderTarget}» не найдена в списке «Добавить в папку»`);
  }
  await folderSelect.selectOption(optionVal);
  await applyPlan(page);

  await stepBanner(opts, '2.7.4 Групповое добавление детектора «Пересечение линии» и отмена');
  await clickCardTab(page, 'Детекторы');
  const detSelect = page.locator('#main').getByLabel(/Добавить детектор всем/i).first();
  await detSelect.waitFor({ state: 'visible', timeout: 10_000 });
  const detVal = await detSelect.evaluate((sel) => {
    const opt = [...sel.options].find((o) => /Пересечение линии/i.test(o.textContent || ''));
    return opt ? opt.value : null;
  });
  if (!detVal) {
    throw new Error('Детектор «Пересечение линии» не найден в списке «Добавить детектор всем»');
  }
  await detSelect.selectOption(detVal);
  await applyPlan(page);
  await clickToastUndo(page);
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
