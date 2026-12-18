import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchRailTab,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.15',
  title: 'Журнал событий',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: false,
};

export async function run({ page, opts }) {
  await stepBanner(opts, '2.15.1 Открываем раздел «Журнал»');
  await switchRailTab(page, 'Журнал');
  await page.waitForTimeout(700);

  await stepBanner(opts, '2.15.2 Переключаем фильтры категорий («Тревоги» → «Информация» → «Все события»)');
  for (const label of ['Тревоги', 'Информация', 'Все события']) {
    const btn = page.getByRole('button', { name: label }).or(
      page.getByRole('tab', { name: label }),
    ).first();
    if (await btn.isVisible({ timeout: 2500 }).catch(() => false)) {
      await btn.click();
      await page.waitForTimeout(450);
    }
  }

  await stepBanner(opts, '2.15.3 Открываем первую запись журнала для просмотра карточки');
  const firstRow = page.locator('#main tbody tr, #main [role="row"]').nth(1);
  if (await firstRow.isVisible({ timeout: 4000 }).catch(() => false)) {
    await firstRow.click();
    await page.waitForTimeout(500);
  }

  await stepBanner(opts, '2.15.4 Выгружаем журнал в CSV');
  const exportBtn = page.getByRole('button', { name: /Экспорт CSV/i }).first();
  if (await exportBtn.isVisible({ timeout: 3000 }).catch(() => false)) {
    const [download] = await Promise.all([
      page.waitForEvent('download', { timeout: 10_000 }).catch(() => null),
      exportBtn.click(),
    ]);
    if (download) {
      await download.path().catch(() => null);
    }
    await page.waitForTimeout(500);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
