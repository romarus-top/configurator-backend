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

async function setField(dialog, labelRegex, value) {
  const field = dialog.getByLabel(labelRegex).first();
  if ((await field.count()) === 0) {
    return false;
  }
  const tag = await field.evaluate((el) => el.tagName.toLowerCase());
  if (tag === 'select') {
    await field.selectOption({ label: value }).catch(async () => {
      await field.selectOption(value).catch(() => {});
    });
  } else {
    await field.fill(String(value));
  }
  await field.blur().catch(() => {});
  return true;
}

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

  const dialog = page.getByRole('dialog').filter({ hasText: /Добавить устройства/i }).first();
  await dialog.waitFor({ state: 'visible', timeout: 10_000 });

  const byAddrTab = dialog.getByRole('tab', { name: /По адресу/i }).or(
    dialog.getByRole('button', { name: /По адресу/i }),
  ).first();
  await byAddrTab.waitFor({ state: 'visible', timeout: 10_000 });
  await byAddrTab.click();
  await page.waitForTimeout(400);

  await stepBanner(opts, `2.8.2 Заполняем параметры: ${profile.wizardVendor} / ${profile.wizardModel}, ${addr.ip}:${addr.port}`);
  await setField(dialog, /Производитель/i, profile.wizardVendor);
  await page.waitForTimeout(800);
  await setField(dialog, /Модель/i, profile.wizardModel);
  await page.waitForTimeout(500);
  // Список моделей производителя может перерисоваться с задержкой — повторяем при необходимости.
  await setField(dialog, /Модель/i, profile.wizardModel);

  await setField(dialog, /IP-адрес/i, addr.ip);
  if (addr.port !== 80) {
    await setField(dialog, /Порт/i, String(addr.port));
  }
  await setField(dialog, /Имя пользователя|Логин/i, 'root');
  await setField(dialog, /Пароль/i, 'root');
  await setField(dialog, /Название/i, 'Камера показа');
  await setField(dialog, /Запись/i, 'motion');

  const toPlanBtn = dialog.locator('.manual-to-plan').or(
    dialog.getByRole('button', { name: /В план/i }),
  ).first();
  await toPlanBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await toPlanBtn.click();
  await page.waitForTimeout(400);

  await stepBanner(opts, '2.8.3 Подтверждаем план добавления устройства');
  const nextBtn = dialog.getByRole('button', { name: /^Далее$/ }).first();
  await nextBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await nextBtn.click();

  const confirmBtn = dialog.getByRole('button', { name: /^Добавить \d+ устройств/i }).first();
  await confirmBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await confirmBtn.click();

  const warnConfirm = page.getByRole('button', { name: /^Добавить \d+$/ }).first();
  if (await warnConfirm.isVisible({ timeout: 2000 }).catch(() => false)) {
    await warnConfirm.click();
  }

  const doneBtn = page.getByRole('button', { name: /^Готово$|^Перейти$/ }).first();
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
