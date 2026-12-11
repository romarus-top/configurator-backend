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
  const confirmInput1 = dialog1.locator('input').first();
  if ((await confirmInput1.count()) > 0) {
    await confirmInput1.fill('1');
  }
  await dialog1.getByRole('button', { name: /^Удалить/ }).first().click();

  const cancelDelBtn = page.getByRole('button', { name: /Отменить удаление|Отменить/i }).first();
  await cancelDelBtn.waitFor({ state: 'visible', timeout: 5000 });
  await cancelDelBtn.click();
  await page.waitForTimeout(500);

  await stepBanner(opts, `2.9.2 Повторное удаление камеры «${targetCam.name}» без отмены (~11 с)`);
  const dialog2 = await openDeleteDialog(page);
  const confirmInput2 = dialog2.locator('input').first();
  if ((await confirmInput2.count()) > 0) {
    await confirmInput2.fill('1');
  }
  await dialog2.getByRole('button', { name: /^Удалить/ }).first().click();
  await page.waitForTimeout(11_500);

  await stepBanner(opts, `2.9.3 Создание подпапки «Папка показа» в «${profile.parentFolderForNewSubfolder}»`);
  const folders = await fetchUnitsByKind(opts.backendUrl, 'folder');
  const parentFolder = folders.find((f) => f.name === profile.parentFolderForNewSubfolder) || folders[0];
  if (parentFolder) {
    await openUnitByUid(page, opts.baseUrl, parentFolder.uid);
    const addSubBtn = page.locator('#main').getByRole('button', { name: /\+ Подпапка/i }).first();
    if ((await addSubBtn.count()) > 0) {
      await addSubBtn.click();
      const subInput = page.locator('#main input[type="text"], dialog input, [role=dialog] input').first();
      await subInput.waitFor({ state: 'visible', timeout: 10_000 });
      await subInput.fill('Папка показа');
      await subInput.press('Enter');
      await page.waitForTimeout(800);
    }

    const updatedFolders = await fetchUnitsByKind(opts.backendUrl, 'folder');
    const createdFolder = updatedFolders.find((f) => f.name === 'Папка показа');
    if (createdFolder) {
      await stepBanner(opts, '2.9.4 Удаление подпапки «Папка показа»');
      await openUnitByUid(page, opts.baseUrl, createdFolder.uid);
      const delFolderDialog = await openDeleteDialog(page);
      const delFolderInput = delFolderDialog.locator('input').first();
      if ((await delFolderInput.count()) > 0) {
        await delFolderInput.fill('1');
      }
      await delFolderDialog.getByRole('button', { name: /^Удалить/ }).first().click();
      await page.waitForTimeout(11_500);
    }
  }

  await stepBanner(opts, `2.9.5 Перенос папки «${profile.moveFolderSource}» → «${profile.moveFolderTarget}»`);
  const allFolders = await fetchUnitsByKind(opts.backendUrl, 'folder');
  const srcFolder = allFolders.find((f) => f.name === profile.moveFolderSource);
  if (srcFolder) {
    await openUnitByUid(page, opts.baseUrl, srcFolder.uid);
    const moreBtn = page.locator('#main').getByRole('button', { name: /Ещ[её]/i }).first();
    if ((await moreBtn.count()) > 0) {
      await moreBtn.click();
      const moveItem = page.getByRole('menuitem', { name: /Переместить папку/i }).or(
        page.getByRole('button', { name: /Переместить папку/i }),
      ).first();
      if ((await moveItem.count()) > 0) {
        await moveItem.click();
        const targetChoice = page.getByRole('dialog').last().getByText(profile.moveFolderTarget, { exact: false }).first();
        await targetChoice.waitFor({ state: 'visible', timeout: 10_000 });
        await targetChoice.click();
        const moveConfirm = page.getByRole('dialog').last().getByRole('button', { name: /Переместить|Применить/i }).first();
        if ((await moveConfirm.count()) > 0) {
          await moveConfirm.click();
        }
        await page.waitForTimeout(600);

        if (profile.supportsFolderMoveUndo) {
          await stepBanner(opts, '2.9.6 Отмена переноса папки (только fake)');
          await clickToastUndo(page).catch(() => {});
        } else {
          console.log('    [stand] «В корень домена» и «Отменить» у переноса папки пропущены (раздел 2.15).');
        }
      }
    }
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
