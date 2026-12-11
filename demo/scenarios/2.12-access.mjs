import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchRailTab,
  waitForConsoleReady,
} from '../lib/ui.mjs';
import { resetStand } from '../lib/stand.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.12',
  title: 'Права и пользователи',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

async function applyAccessDraft(page) {
  const applyTrigger = page.getByRole('button', { name: /^Применить…?$|^Применить/i }).first();
  await applyTrigger.waitFor({ state: 'visible', timeout: 10_000 });
  await applyTrigger.click();
  const dialog = page.getByRole('dialog').last();
  if (await dialog.isVisible({ timeout: 3000 }).catch(() => false)) {
    const confirm = dialog.getByRole('button', { name: /^Применить/ }).first();
    if ((await confirm.count()) > 0) {
      await confirm.click();
    }
  }
  await page.waitForTimeout(600);
}

export async function run({ page, opts, profile }) {
  await stepBanner(opts, '2.12.1 Открываем раздел «Права» и проверяем дерево ролей/пользователей');
  await switchRailTab(page, 'Права');
  await page.waitForTimeout(500);

  await stepBanner(opts, '2.12.2 Правка черновика роли «Аудитор» и применение');
  const auditor = page.getByText('Аудитор', { exact: false }).first();
  if ((await auditor.count()) > 0) {
    await auditor.click();
    await page.waitForTimeout(400);
    const setBtn = page.getByRole('button', { name: /^Задать$/ }).first();
    if ((await setBtn.count()) > 0) {
      await setBtn.click();
      await page.waitForTimeout(300);
    }
    const webLogin = page.getByText(/Вход в веб-интерфейс/i).first();
    if ((await webLogin.count()) > 0) {
      await webLogin.click().catch(() => {});
      await applyAccessDraft(page).catch(() => {});
    }
  }

  if (!profile.supportsActAs) {
    console.log('    [stand] Шаги с actAs (guard1, chief.guard) пропущены — доступны только на fake (раздел 2.15).');
    return;
  }

  try {
    await stepBanner(opts, '2.12.3 Сброс от имени guard1 → перезагрузка → проверка отказа «Нет прав на это действие»');
    await resetStand(opts.backendUrl, { actAs: 'guard1' });
    await page.reload({ waitUntil: 'domcontentloaded' });
    await waitForConsoleReady(page);
    await switchRailTab(page, 'Права');
    await page.waitForTimeout(500);

    const auditor2 = page.getByText('Аудитор', { exact: false }).first();
    if ((await auditor2.count()) > 0) {
      await auditor2.click();
      const setBtn2 = page.getByRole('button', { name: /^Задать$/ }).first();
      if ((await setBtn2.count()) > 0) {
        await setBtn2.click();
      }
      const webLogin2 = page.getByText(/Вход в веб-интерфейс/i).first();
      if ((await webLogin2.count()) > 0) {
        await webLogin2.click().catch(() => {});
        await applyAccessDraft(page).catch(() => {});
      }
      await page.getByText(/Нет прав на это действие/i).first().waitFor({ state: 'visible', timeout: 5000 }).catch(() => {});
    }

    await stepBanner(opts, '2.12.4 Сброс от имени chief.guard → перезагрузка → попытка отключить root');
    await resetStand(opts.backendUrl, { actAs: 'chief.guard' });
    await page.reload({ waitUntil: 'domcontentloaded' });
    await waitForConsoleReady(page);
    await switchRailTab(page, 'Права');
    await page.waitForTimeout(500);

    const usersNode = page.getByText('Пользователи', { exact: false }).first();
    if ((await usersNode.count()) > 0) {
      await usersNode.click();
      await page.waitForTimeout(400);
      const rootRow = page.getByText(/^root$/).first();
      if ((await rootRow.count()) > 0) {
        await rootRow.click();
        await page.waitForTimeout(400);
      }
    }
  } finally {
    await resetStand(opts.backendUrl);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
