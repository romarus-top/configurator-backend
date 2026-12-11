import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchGrouping,
  openUnitByUid,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.4',
  title: 'Состояние связи и отборы',
  supportsStand: true,
  supportsFake: true,
  resetBefore: false,
  resetAfter: false,
};

export async function run({ page, opts, profile }) {
  const domains = await fetchUnitsByKind(opts.backendUrl, 'domain', 1);
  const domain = domains[0];
  if (!domain) {
    throw new Error('Домен не найден через GET /units?kind=domain&limit=1');
  }

  await stepBanner(opts, `2.4.1 Сводка домена «${domain.name}» (вкладка «Общие»)`);
  await openUnitByUid(page, opts.baseUrl, domain.uid);

  await stepBanner(opts, '2.4.2 Вкладка «Устройства» домена и отборы по состоянию/расположению');
  const devicesTab = page.getByRole('tab', { name: /Устройства/i }).first();
  if ((await devicesTab.count()) > 0) {
    await devicesTab.click();
    await page.waitForTimeout(500);
  }

  if (profile.supportsOfflineServerFilter) {
    await stepBanner(opts, '2.4.3 Срез «Серверы» → фильтр статуса «Нет сигнала»');
    await switchGrouping(page, 'Серверы');
    const statusFilter = page.getByRole('combobox').or(page.getByRole('button', { name: /Все статусы/i })).first();
    if ((await statusFilter.count()) > 0) {
      await statusFilter.click().catch(() => {});
      const noSignal = page.getByText('Нет сигнала', { exact: false }).first();
      if ((await noSignal.count()) > 0) {
        await noSignal.click().catch(() => {});
        await page.waitForTimeout(400);
      }
    }
  } else {
    console.log('    [stand] Все узлы на связи — отбор «Нет сигнала» пропущен (раздел 2.15).');
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
