import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchRailTab,
  openUnitByUid,
  fillLateInput,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.10',
  title: 'Выгрузка, архив и PTZ',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: false,
};

function formatTimeHHMM(date) {
  const hh = String(date.getHours()).padStart(2, '0');
  const mm = String(date.getMinutes()).padStart(2, '0');
  return `${hh}:${mm}`;
}

export async function run({ page, opts, profile }) {
  await stepBanner(opts, '2.10.1 Переходим в раздел «Экспорт» и запускаем новую выгрузку');
  await switchRailTab(page, 'Экспорт');
  await page.waitForTimeout(400);

  const newExportBtn = page.getByRole('button', { name: /Новая выгрузка|Экспорт|\+ Выгрузка/i }).first();
  if ((await newExportBtn.count()) > 0) {
    await newExportBtn.click();
    await page.waitForTimeout(400);
  }

  for (const camName of profile.exportCameras) {
    const camChoice = page.getByText(camName, { exact: false }).first();
    if ((await camChoice.count()) > 0) {
      await camChoice.click().catch(() => {});
    }
  }

  const now = new Date();
  const fromDate = new Date(now.getTime() - 5 * 60 * 1000);
  const timeInputs = page.locator('input[type="time"], input[placeholder*="ЧЧ:ММ"], input[aria-label*="время" i]');
  if ((await timeInputs.count()) >= 2) {
    await fillLateInput(timeInputs.nth(0), formatTimeHHMM(fromDate));
    await fillLateInput(timeInputs.nth(1), formatTimeHHMM(now));
  }

  if (opts.target === 'fake') {
    const passInput = page.locator('input[type="password"]').first();
    if ((await passInput.count()) > 0) {
      await passInput.fill('demo-zip-pass');
    }
  }

  const startExportBtn = page.getByRole('button', { name: /^Экспорт$|Начать выгрузку|Создать/i }).last();
  if ((await startExportBtn.count()) > 0) {
    await startExportBtn.click();
    await stepBanner(opts, '2.10.2 Ждём завершения выгрузки («готово», таймаут 60 с)');
    await page.getByText(/готово/i).first().waitFor({ state: 'visible', timeout: 60_000 }).catch(() => {
      console.log('    [WARN] Статус «готово» не появился в течение 60 с');
    });
  }

  if (opts.target === 'stand') {
    await stepBanner(opts, `2.10.3 Открываем вкладки «Архив» и «PTZ» у «${profile.ptzCamera}»`);
    await switchRailTab(page, 'Оборудование');
    const cameras = await fetchUnitsByKind(opts.backendUrl, 'camera');
    const ptzCam = cameras.find((u) => u.name === profile.ptzCamera);
    if (ptzCam) {
      await openUnitByUid(page, opts.baseUrl, ptzCam.uid);
      const archTab = page.locator('#main').getByRole('tab', { name: /Архив/i }).first();
      if ((await archTab.count()) > 0) {
        await archTab.click();
        await page.waitForTimeout(500);
      }

      const ptzTab = page.locator('#main').getByRole('tab', { name: /PTZ/i }).first();
      if ((await ptzTab.count()) > 0) {
        await ptzTab.click();
        await page.waitForTimeout(500);

        const moveBtn = page.locator('#main').getByRole('button', { name: /Вправо|Влево|→|←/i }).first();
        if ((await moveBtn.count()) > 0) {
          await moveBtn.click().catch(() => {});
          await page.waitForTimeout(400);
        }

        const addPresetBtn = page.locator('#main').getByRole('button', { name: /Добавить пресет|Сохранить пресет|\+ Пресет/i }).first();
        if ((await addPresetBtn.count()) > 0) {
          await addPresetBtn.click().catch(() => {});
          const presetInput = page.locator('#main input[type="text"], [role=dialog] input').first();
          if ((await presetInput.count()) > 0) {
            await presetInput.fill('Пресет показа');
            await presetInput.press('Enter');
            await page.waitForTimeout(600);
          }
          const delPresetBtn = page.locator('#main').getByRole('button', { name: /Удалить/i }).first();
          if ((await delPresetBtn.count()) > 0) {
            await delPresetBtn.click().catch(() => {});
            await page.waitForTimeout(400);
          }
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
