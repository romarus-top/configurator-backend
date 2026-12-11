import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  openConsole,
  openUnitByUid,
  applyPlan,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import {
  resetStand,
  configureFakeControl,
  restoreDomainName,
} from '../lib/stand.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.11',
  title: 'Поиск устройств в сети и домен',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

async function renameDomainInUi(page, opts, domainUid, targetName) {
  await openUnitByUid(page, opts.baseUrl, domainUid);
  const editBtn = page.locator('#main').getByRole('button', { name: /^Изменить$/ }).first();
  if ((await editBtn.count()) > 0) {
    await editBtn.click();
  }
  const nameInput = page.locator('#main input[type="text"], #main input:not([type])').first();
  await nameInput.waitFor({ state: 'visible', timeout: 10_000 });
  await nameInput.fill(targetName);
  const addToPlan = page.getByRole('button', { name: /Добавить в план/i }).first();
  if ((await addToPlan.count()) > 0) {
    await addToPlan.click();
  }
  await applyPlan(page);
}

export async function run({ page, opts, profile, repoRoot }) {
  try {
    if (opts.target === 'fake') {
      await stepBanner(opts, '2.11.0 Сбрасываем fake-стенд с сетью из ownset/p31.json и toolMs=4000');
      const p31Path = path.join(repoRoot, 'tests', 'acceptance', 'ownset', 'p31.json');
      const p31 = JSON.parse(fs.readFileSync(p31Path, 'utf8'));
      const network = Array.isArray(p31?.network) ? p31.network : p31;
      await resetStand(opts.backendUrl, { network });
      await configureFakeControl(opts.fakeControlUrl, { toolMs: 4000 });
      await openConsole(page, opts.baseUrl);
    }

    const domains = await fetchUnitsByKind(opts.backendUrl, 'domain', 1);
    const domain = domains[0];
    if (!domain) {
      throw new Error('Домен не найден');
    }

    const tempName = `${profile.domainName} (тест)`;
    await stepBanner(opts, `2.11.1 Переименовываем домен «${profile.domainName}» → «${tempName}»`);
    await renameDomainInUi(page, opts, domain.uid, tempName);

    if (opts.target === 'stand') {
      await stepBanner(opts, `2.11.2 Возвращаем исходное имя домена «${profile.domainName}» (ПС-9)`);
      await renameDomainInUi(page, opts, domain.uid, profile.domainName);
      console.log('    [stand] «Остановить поиск» пропущен из-за З3-3 (раздел 2.15).');
      return;
    }

    await stepBanner(opts, '2.11.2 Вкладка «В сети» — поиск устройств и добавление 192.0.2.21');
    await openUnitByUid(page, opts.baseUrl, domain.uid);
    const addDevicesBtn = page.getByRole('button', { name: /Добавить устройства/i }).first();
    await addDevicesBtn.waitFor({ state: 'visible', timeout: 10_000 });
    await addDevicesBtn.click();

    const inNetTab = page.getByRole('tab', { name: /В сети/i }).or(
      page.getByRole('button', { name: /В сети/i }),
    ).first();
    if ((await inNetTab.count()) > 0) {
      await inNetTab.click();
    }

    const dialog = page.getByRole('dialog').filter({ hasText: /Добавить устройства/i }).first();
    const foundCheckbox = dialog.getByRole('checkbox', { name: /192\.0\.2\.21/ }).first();
    await foundCheckbox.waitFor({ state: 'visible', timeout: 20_000 });
    await foundCheckbox.check();

    const toPlanBtn = dialog.getByRole('button', { name: /В план/i }).first();
    await toPlanBtn.click();
    const nextBtn = dialog.getByRole('button', { name: /^Далее$/ }).first();
    if ((await nextBtn.count()) > 0) {
      await nextBtn.click();
    }
    const addOneBtn = dialog.getByRole('button', { name: /Добавить 1 устройство/i }).first();
    await addOneBtn.click();

    const warnConfirm = page.getByRole('button', { name: /^Добавить 1$/ }).first();
    if (await warnConfirm.isVisible({ timeout: 2000 }).catch(() => false)) {
      await warnConfirm.click();
    }

    await stepBanner(opts, '2.11.3 Проверяем «Обновить список» → «Остановить поиск» (только fake)');
    const backBtn = dialog.getByRole('button', { name: /^Назад$/ }).first();
    if ((await backBtn.count()) > 0) {
      await backBtn.click();
    }
    const refreshBtn = dialog.getByRole('button', { name: /Обновить список/i }).first();
    if ((await refreshBtn.count()) > 0) {
      await refreshBtn.click();
      const stopBtn = dialog.getByRole('button', { name: /Остановить поиск/i }).first();
      if (await stopBtn.isVisible({ timeout: 5000 }).catch(() => false)) {
        await stopBtn.click();
      }
    }
  } finally {
    await restoreDomainName(opts.backendUrl, profile.domainName);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
