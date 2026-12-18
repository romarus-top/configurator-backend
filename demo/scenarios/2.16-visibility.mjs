import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  openConsole,
  openUnitViaSearch,
  searchUnits,
  clearSearch,
  switchRailTab,
} from '../lib/ui.mjs';
import { waitForHttpReady } from '../lib/stand.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.16',
  title: 'Фильтр видимости (ФВ-1)',
  supportsStand: true,
  supportsFake: false,
  resetBefore: false,
  resetAfter: false,
};

const VISNARROW_URL = process.env.VISNARROW_WEBUI_URL || 'http://127.0.0.1:8001';

export async function run({ page, context, opts }) {
  await stepBanner(opts, '2.16.1 Под root: проверяем, что «Камера 5» и «Камера 3» видны');
  await switchRailTab(page, 'Оборудование');
  await page.waitForTimeout(400);
  await openUnitViaSearch(page, 'Камера 5');
  await page.waitForTimeout(400);
  await clearSearch(page);

  let visnarrowReady = false;
  try {
    await waitForHttpReady(VISNARROW_URL, 1500);
    visnarrowReady = true;
  } catch {
    visnarrowReady = false;
  }

  if (!visnarrowReady) {
    await stepBanner(
      opts,
      `2.16.2 Для сравнения с visnarrow запустите docs/dev-notes/работа/demo_fv1.sh webui (${VISNARROW_URL} не запущен)`,
    );
    return;
  }

  await stepBanner(opts, '2.16.2 Открываем вторую вкладку под visnarrow: «Камера 5» скрыта, «Камера 3» только чтение');
  const page2 = await context.newPage();
  try {
    await openConsole(page2, VISNARROW_URL);
    await page2.waitForTimeout(500);
    const cam2Count = await page2.locator('#tree').getByText('Камера 5', { exact: false }).count();
    if (cam2Count > 0) {
      throw new Error('Ожидалось, что «Камера 5» скрыта у visnarrow');
    }
    await searchUnits(page2, 'Камера 5');
    await page2.waitForTimeout(500);
    await clearSearch(page2);

    await openUnitViaSearch(page2, 'Камера 3');
    await page2.waitForTimeout(600);
    await clearSearch(page2);
  } finally {
    await page2.close();
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
