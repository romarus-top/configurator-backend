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
  await dialog.waitFor({ state: 'visible', timeout: 10_000 });
  const confirm = dialog.getByRole('button', { name: /^Применить/ }).first();
  await confirm.waitFor({ state: 'visible', timeout: 10_000 });
  await confirm.click();
  await page.waitForTimeout(600);
}

async function editAuditorWebLogin(page) {
  const auditor = page.getByText('Аудитор', { exact: false }).first();
  await auditor.waitFor({ state: 'visible', timeout: 10_000 });
  await auditor.click();
  await page.waitForTimeout(400);

  const setBtn = page.getByRole('button', { name: /^Задать$/ }).first();
  if ((await setBtn.count()) > 0) {
    await setBtn.click();
    await page.waitForTimeout(300);
  }
  const webLoginSwitch = page.getByRole('switch', { name: /Вход в веб-интерфейс/i }).first();
  await webLoginSwitch.waitFor({ state: 'visible', timeout: 10_000 });
  await webLoginSwitch.click();
  await applyAccessDraft(page);
}

export async function run({ page, opts, profile }) {
  await stepBanner(opts, '2.12.1 Открываем раздел «Права» и проверяем дерево ролей/пользователей');
  await switchRailTab(page, 'Права');
  await page.waitForTimeout(500);

  await stepBanner(opts, '2.12.2 Правка черновика роли «Аудитор» и применение');
  await editAuditorWebLogin(page);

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

    await editAuditorWebLogin(page);
    await page.getByText(/Нет прав на это действие/i).first().waitFor({ state: 'visible', timeout: 10_000 });

    await stepBanner(opts, '2.12.4 Сброс от имени chief.guard → перезагрузка → попытка отключить root');
    await resetStand(opts.backendUrl, { actAs: 'chief.guard' });
    await page.reload({ waitUntil: 'domcontentloaded' });
    await waitForConsoleReady(page);
    await switchRailTab(page, 'Права');
    await page.waitForTimeout(500);

    const usersNode = page.getByText('Пользователи', { exact: false }).first();
    await usersNode.waitFor({ state: 'visible', timeout: 10_000 });
    await usersNode.click();
    await page.waitForTimeout(400);
    const rootRow = page.getByText(/^root$/).first();
    await rootRow.waitFor({ state: 'visible', timeout: 10_000 });
    await rootRow.click();
    await page.waitForTimeout(400);

    const enabledSwitch = page.locator('#main').getByRole('switch', { name: /Включ[её]н/i }).first();
    await enabledSwitch.waitFor({ state: 'visible', timeout: 10_000 });
    await enabledSwitch.click();
    await applyAccessDraft(page);
    await page.getByText(/Нет прав на это действие/i).first().waitFor({ state: 'visible', timeout: 10_000 });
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
