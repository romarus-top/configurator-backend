import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  openUnitByUid,
  applyPlan,
  clickToastUndo,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.9',
  title: 'Удаление, папки, перенос папки',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

async function openDeleteDialog(page) {
  const moreBtn = page.locator('#main').getByRole('button', { name: /Ещ[её]/i }).first();
  await moreBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await moreBtn.click();
  const deleteItem = page.getByRole('menuitem', { name: /Удалить/i }).or(
    page.getByRole('button', { name: /Удалить/i }),
  ).first();
  await deleteItem.waitFor({ state: 'visible', timeout: 10_000 });
  await deleteItem.click();
  const dialog = page.getByRole('dialog').last();
  await dialog.waitFor({ state: 'visible', timeout: 10_000 });
  return dialog;
}

export async function run({ page, opts, profile }) {
  const cameras = await fetchUnitsByKind(opts.backendUrl, 'camera');
  const targetCam = cameras.find((u) => u.name === profile.deleteCamera) || cameras[0];
  if (!targetCam) {
    throw new Error(`Камера для удаления «${profile.deleteCamera}» не найдена`);
  }

  await stepBanner(opts, `2.9.1 Удаление камеры «${targetCam.name}» с отменой во время отсчёта 10 с`);
  await openUnitByUid(page, opts.baseUrl, targetCam.uid);

  const dialog1 = await openDeleteDialog(page);
  await dialog1.locator('input').first().fill('1');
  await dialog1.getByRole('button', { name: /^Удалить/ }).first().click();

  const cancelDelBtn = page.getByRole('button', { name: /Отменить удаление|Отменить/i }).first();
  await cancelDelBtn.waitFor({ state: 'visible', timeout: 5000 });
  await cancelDelBtn.click();
  await page.waitForTimeout(500);

  await stepBanner(opts, `2.9.2 Повторное удаление камеры «${targetCam.name}» без отмены (~11 с)`);
  const dialog2 = await openDeleteDialog(page);
  await dialog2.locator('input').first().fill('1');
  await dialog2.getByRole('button', { name: /^Удалить/ }).first().click();
  await page.waitForTimeout(11_500);

  const afterDelCams = await fetchUnitsByKind(opts.backendUrl, 'camera');
  if (afterDelCams.some((c) => c.uid === targetCam.uid)) {
    throw new Error(`Камера «${targetCam.name}» не удалилась после 10 с отсчёта`);
  }

  await stepBanner(opts, `2.9.3 Создание подпапки «Папка показа» в «${profile.parentFolderForNewSubfolder}»`);
  const folders = await fetchUnitsByKind(opts.backendUrl, 'folder');
  const parentFolder = folders.find((f) => f.name === profile.parentFolderForNewSubfolder);
  if (!parentFolder) {
    throw new Error(`Родительская папка «${profile.parentFolderForNewSubfolder}» не найдена`);
  }
  await openUnitByUid(page, opts.baseUrl, parentFolder.uid);
  const addSubBtn = page.locator('#main').getByRole('button', { name: /^Подпапка$/i }).first();
  await addSubBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await addSubBtn.click();

  const subInput = page.locator('#flCard tbody input, #flCard tr input:not([type="checkbox"])').first();
  await subInput.waitFor({ state: 'visible', timeout: 10_000 });
  await subInput.fill('Папка показа');
  await subInput.press('Enter');
  await page.waitForTimeout(1200);

  const updatedFolders = await fetchUnitsByKind(opts.backendUrl, 'folder');
  const createdFolder = updatedFolders.find((f) => f.name === 'Папка показа');
  if (!createdFolder) {
    throw new Error('Подпапка «Папка показа» не создана');
  }

  await stepBanner(opts, `2.9.4 Добавление камеры «${profile.primaryCamera}» в «Папка показа»`);
  const mainCam = afterDelCams.find((c) => c.name === profile.primaryCamera);
  if (!mainCam) {
    throw new Error(`Камера «${profile.primaryCamera}» не найдена`);
  }
  await openUnitByUid(page, opts.baseUrl, mainCam.uid);
  const addFolderSelect = page.locator('#main').getByLabel(/Добавить в папку/i).first();
  if ((await addFolderSelect.count()) > 0) {
    await addFolderSelect.selectOption(createdFolder.uid);
  } else {
    const moreCamBtn = page.locator('#main').getByRole('button', { name: /Ещ[её]/i }).first();
    await moreCamBtn.waitFor({ state: 'visible', timeout: 10_000 });
    await moreCamBtn.click();
    const toFolderItem = page.getByRole('menuitem', { name: /Добавить в папку/i }).first();
    await toFolderItem.waitFor({ state: 'visible', timeout: 10_000 });
    await toFolderItem.click();
    const dlg = page.getByRole('dialog').last();
    await dlg.getByText('Папка показа', { exact: false }).first().click();
    const okBtn = dlg.getByRole('button', { name: /Добавить|Выбрать|Применить/i }).first();
    if ((await okBtn.count()) > 0) {
      await okBtn.click();
    }
  }
  await applyPlan(page);

  await stepBanner(opts, '2.9.5 Удаление подпапки «Папка показа» (камера остаётся)');
  await openUnitByUid(page, opts.baseUrl, createdFolder.uid);
  const delFolderDialog = await openDeleteDialog(page);
  await delFolderDialog.locator('input').first().fill('1');
  await delFolderDialog.getByRole('button', { name: /^Удалить/ }).first().click();
  await page.waitForTimeout(11_500);

  const foldersAfterDel = await fetchUnitsByKind(opts.backendUrl, 'folder');
  if (foldersAfterDel.some((f) => f.uid === createdFolder.uid)) {
    throw new Error('Подпапка «Папка показа» не удалилась');
  }
  const camsAfterFolderDel = await fetchUnitsByKind(opts.backendUrl, 'camera');
  if (!camsAfterFolderDel.some((c) => c.uid === mainCam.uid)) {
    throw new Error(`Камера «${profile.primaryCamera}» пропала после удаления папки`);
  }

  await stepBanner(opts, `2.9.6 Перенос папки «${profile.moveFolderSource}» → «${profile.moveFolderTarget}»`);
  const srcFolder = foldersAfterDel.find((f) => f.name === profile.moveFolderSource);
  if (!srcFolder) {
    throw new Error(`Папка для переноса «${profile.moveFolderSource}» не найдена`);
  }
  await openUnitByUid(page, opts.baseUrl, srcFolder.uid);
  const moreBtn = page.locator('#main').getByRole('button', { name: /Ещ[её]/i }).first();
  await moreBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await moreBtn.click();
  const moveItem = page.getByRole('menuitem', { name: /Переместить папку/i }).or(
    page.getByRole('button', { name: /Переместить папку/i }),
  ).first();
  await moveItem.waitFor({ state: 'visible', timeout: 10_000 });
  await moveItem.click();
  const moveDlg = page.getByRole('dialog').last();
  const targetChoice = moveDlg.getByText(profile.moveFolderTarget, { exact: false }).first();
  await targetChoice.waitFor({ state: 'visible', timeout: 10_000 });
  await targetChoice.click();
  const moveConfirm = moveDlg.getByRole('button', { name: /Переместить|Применить/i }).first();
  if ((await moveConfirm.count()) > 0) {
    await moveConfirm.click();
  }
  await page.waitForTimeout(600);

  if (profile.supportsFolderMoveUndo) {
    await stepBanner(opts, '2.9.7 Отмена переноса папки (только fake)');
    await clickToastUndo(page);
  } else {
    console.log('    [stand] «В корень домена» и «Отменить» у переноса папки пропущены (раздел 2.15).');
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
