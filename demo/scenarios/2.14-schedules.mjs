import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchRailTab,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.14',
  title: 'Расписания и режимы',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

export async function run({ page, opts }) {
  await stepBanner(opts, '2.14.1 Открываем раздел «Автоматизация» → «Расписания»');
  await switchRailTab(page, 'Автоматизация');
  await page.waitForTimeout(400);

  const schedulesTab = page.getByRole('tab', { name: /Расписания/i })
    .or(page.getByRole('button', { name: /Расписания/i }))
    .or(page.getByRole('link', { name: /Расписания/i }))
    .or(page.getByText(/^Расписания$/i))
    .first();
  await schedulesTab.waitFor({ state: 'visible', timeout: 10_000 });
  await schedulesTab.click();
  await page.waitForTimeout(500);

  await stepBanner(opts, '2.14.2 Открываем карточку расписания «Рабочие дни»');
  const workdays = page.getByText('Рабочие дни', { exact: false }).first();
  await workdays.waitFor({ state: 'visible', timeout: 10_000 });
  await workdays.click();
  await page.waitForTimeout(500);

  await stepBanner(opts, '2.14.3 Открываем «Режимы» и включаем «Обслуживание» на 30 минут');
  const modesTab = page.getByRole('tab', { name: /Режимы/i })
    .or(page.getByRole('button', { name: /Режимы/i }))
    .or(page.getByRole('link', { name: /Режимы/i }))
    .or(page.getByText(/^Режимы$/i))
    .first();
  await modesTab.waitFor({ state: 'visible', timeout: 10_000 });
  await modesTab.click();
  await page.waitForTimeout(500);

  const serviceRow = page.locator('tr, [role="row"], .card, .item').filter({ hasText: 'Обслуживание' }).first();
  const enableBtn = serviceRow.getByRole('button', { name: /Включить/i }).or(
    page.getByRole('button', { name: /Включить/i }),
  ).first();
  if (await enableBtn.isVisible({ timeout: 3000 }).catch(() => false)) {
    await enableBtn.click();
    const dlg = page.getByRole('dialog').last();
    if (await dlg.isVisible({ timeout: 3000 }).catch(() => false)) {
      const dur30 = dlg.getByText(/30 мин/i).first();
      if (await dur30.isVisible({ timeout: 1500 }).catch(() => false)) {
        await dur30.click();
      }
      const confirmBtn = dlg.getByRole('button', { name: /^Включить$/i }).first();
      await confirmBtn.waitFor({ state: 'visible', timeout: 5000 });
      await confirmBtn.click();
      await page.waitForTimeout(800);
    }
  }

  await stepBanner(opts, '2.14.4 Возвращаем режим по расписанию');
  const backBtn = page.getByRole('button', { name: /Вернуть по расписанию/i }).first();
  if (await backBtn.isVisible({ timeout: 4000 }).catch(() => false)) {
    await backBtn.click();
    await page.waitForTimeout(600);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
