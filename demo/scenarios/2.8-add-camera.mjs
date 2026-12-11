import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  openUnitByUid,
  fetchUnitsByKind,
} from '../lib/ui.mjs';
import { findFreeCameraAddress } from '../lib/stand.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.8',
  title: 'Добавление камеры по адресу',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

export async function run({ page, opts, profile }) {
  const addr = await findFreeCameraAddress(opts.backendUrl, opts.target);
  const domains = await fetchUnitsByKind(opts.backendUrl, 'domain', 1);
  const domain = domains[0];
  if (!domain) {
    throw new Error('Домен не найден');
  }
  const beforeCount = (await fetchUnitsByKind(opts.backendUrl, 'camera')).length;

  await stepBanner(opts, `2.8.1 Открываем мастер «Добавить устройства» → «По адресу» (${addr.ip}:${addr.port})`);
  await openUnitByUid(page, opts.baseUrl, domain.uid);
  const addDevicesBtn = page.getByRole('button', { name: /Добавить устройства/i }).first();
  await addDevicesBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await addDevicesBtn.click();

  const byAddrTab = page.getByRole('tab', { name: /По адресу/i }).or(
    page.getByRole('button', { name: /По адресу/i }),
  ).first();
  await byAddrTab.waitFor({ state: 'visible', timeout: 10_000 });
  await byAddrTab.click();

  await stepBanner(opts, `2.8.2 Заполняем параметры: ${profile.wizardVendor} / ${profile.wizardModel}, ${addr.ip}:${addr.port}`);
  const dialog = page.getByRole('dialog').last();

  const ipInput = dialog.getByLabel(/IP-адрес|Адрес/i).or(dialog.getByPlaceholder(/192\.168|IP/i)).first();
  await ipInput.waitFor({ state: 'visible', timeout: 10_000 });
  await ipInput.fill(addr.ip);

  if (addr.port !== 80) {
    const portInput = dialog.getByLabel(/Порт/i).or(dialog.locator('input[name="port"]')).first();
    if ((await portInput.count()) > 0) {
      await portInput.fill(String(addr.port));
    }
  }

  const vendorSelect = dialog.getByLabel(/Производитель/i).first();
  if ((await vendorSelect.count()) > 0) {
    await vendorSelect.selectOption({ label: profile.wizardVendor }).catch(() => {});
  }
  const modelSelect = dialog.getByLabel(/Модель/i).first();
  if ((await modelSelect.count()) > 0) {
    await modelSelect.selectOption({ label: profile.wizardModel }).catch(() => {});
  }

  const loginInput = dialog.getByLabel(/Логин/i).or(dialog.getByPlaceholder(/Логин/i)).first();
  if ((await loginInput.count()) > 0) {
    await loginInput.fill('root');
  }
  const passInput = dialog.locator('input[type="password"]').first();
  if ((await passInput.count()) > 0) {
    await passInput.fill('root');
  }

  const toPlanBtn = dialog.getByRole('button', { name: /В план/i }).first();
  await toPlanBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await toPlanBtn.click();

  await stepBanner(opts, '2.8.3 Подтверждаем план добавления устройства');
  const nextBtn = dialog.getByRole('button', { name: /^Далее$/ }).first();
  if ((await nextBtn.count()) > 0) {
    await nextBtn.click();
  }
  const confirmBtn = dialog.getByRole('button', { name: /Добавить 1 устройство/i }).first();
  await confirmBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await confirmBtn.click();

  // Если показано окно предупреждений плана — подтвердить «Добавить 1»
  const warnConfirm = page.getByRole('button', { name: /^Добавить 1$/ }).first();
  if (await warnConfirm.isVisible({ timeout: 2000 }).catch(() => false)) {
    await warnConfirm.click();
  }

  const doneBtn = page.getByRole('button', { name: /^Готово$/ }).first();
  await doneBtn.waitFor({ state: 'visible', timeout: 30_000 }).catch(() => {});
  if (await doneBtn.isVisible().catch(() => false)) {
    await doneBtn.click();
  }

  await stepBanner(opts, '2.8.4 Проверяем, что камера создана в домене (ошибка правила записи допустима)');
  const afterCount = (await fetchUnitsByKind(opts.backendUrl, 'camera')).length;
  if (afterCount <= beforeCount) {
    throw new Error(`Камера не добавилась: было ${beforeCount}, стало ${afterCount}`);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
