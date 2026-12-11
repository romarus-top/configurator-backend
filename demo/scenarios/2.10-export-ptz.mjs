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

function formatDateTime(ms) {
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, '0');
  return `${p(d.getUTCDate())}.${p(d.getUTCMonth() + 1)}.${d.getUTCFullYear()} ` +
    `${p(d.getUTCHours())}:${p(d.getUTCMinutes())}:${p(d.getUTCSeconds())}`;
}

export async function run({ page, opts, profile }) {
  await stepBanner(opts, '2.10.1 Переходим в раздел «Экспорт» и выбираем камеры');
  await switchRailTab(page, 'Экспорт');
  await page.waitForTimeout(500);

  const addCamsBtn = page.locator('#main').getByRole('button', { name: /Добавить камеры/i }).first();
  await addCamsBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await addCamsBtn.click();

  const pop = page.locator('.exp-pop.open').first();
  await pop.waitFor({ state: 'visible', timeout: 10_000 });
  for (const camName of profile.exportCameras) {
    const item = pop.locator('.exp-ti').filter({ hasText: camName }).first();
    await item.waitFor({ state: 'visible', timeout: 10_000 });
    const chk = item.locator('input[type="checkbox"]').first();
    if (!(await chk.isChecked())) {
      await chk.click();
    }
  }
  await page.keyboard.press('Escape');
  await page.waitForTimeout(300);

  await stepBanner(opts, '2.10.2 Заполняем период выгрузки через LateInput (Enter + blur)');
  const endInput = page.locator('#main').getByLabel(/^Конец$/).first();
  const startInput = page.locator('#main').getByLabel(/^Начало$/).first();
  if ((await endInput.count()) > 0 && (await startInput.count()) > 0) {
    const endVal = await endInput.inputValue();
    const m = endVal.match(/(\d+)\.(\d+)\.(\d+) (\d+):(\d+):(\d+)/);
    if (m) {
      const endUtc = Date.UTC(+m[3], +m[2] - 1, +m[1], +m[4], +m[5], +m[6]);
      const shift = Math.round((endUtc - Date.now()) / 9e5) * 9e5;
      let fromMs;
      let toMs;
      if (opts.target === 'stand') {
        toMs = Date.now() - 60_000 + shift;
        fromMs = toMs - 5 * 60_000;
      } else {
        const block = Math.floor(Date.now() / 144e5) * 144e5 - 144e5 + 18e5;
        fromMs = block + shift;
        toMs = block + 36e5 + shift;
      }
      await fillLateInput(startInput, formatDateTime(fromMs));
      await page.waitForTimeout(300);
      await fillLateInput(endInput, formatDateTime(toMs));
      await page.waitForTimeout(300);
    }
  }

  if (opts.target === 'fake') {
    const passInput = page.locator('#main').getByLabel(/Пароль/i).or(page.locator('#main input[type="password"]')).first();
    if ((await passInput.count()) > 0) {
      await fillLateInput(passInput, 'demo-zip-pass');
      await page.waitForTimeout(300);
    }
  }

  const startExportBtn = page.locator('#main .main-actions').getByRole('button', { name: /^Экспорт$/ }).first();
  await startExportBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await startExportBtn.click();

  await stepBanner(opts, '2.10.3 Ждём завершения выгрузки («готово», таймаут 60 с)');
  await page.locator('#main').getByText(/готово/i).first().waitFor({ state: 'visible', timeout: 60_000 });

  if (opts.target === 'stand') {
    await stepBanner(opts, `2.10.4 Открываем вкладки «Архив» и «PTZ» у «${profile.ptzCamera}»`);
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
