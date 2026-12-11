import { pathToFileURL } from 'node:url';
import {
  stepBanner,
  switchRailTab,
  applyPlan,
} from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.13',
  title: 'Правила',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: true,
};

export async function run({ page, opts }) {
  await stepBanner(opts, '2.13.1 Открываем раздел «Автоматизация» и проверяем фильтры правил');
  await switchRailTab(page, 'Автоматизация');
  await page.waitForTimeout(600);

  await stepBanner(opts, '2.13.2 Открываем карточку правила «Охрана входа ночью»');
  const nightRule = page.getByText('Охрана входа ночью', { exact: false }).first();
  await nightRule.waitFor({ state: 'visible', timeout: 10_000 });
  await nightRule.click();
  await page.waitForTimeout(500);

  await stepBanner(opts, '2.13.3 Создаём новое правило «Вручную» (без шаблона «Движение — запись»)');
  const addRuleBtn = page.getByRole('button', { name: /^Правило$/ }).first();
  await addRuleBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await addRuleBtn.click();

  const wizard = page.getByRole('dialog').last();
  await wizard.waitFor({ state: 'visible', timeout: 10_000 });
  const manualOption = wizard.getByText(/^Вручную$/i).or(wizard.getByRole('button', { name: /Вручную/i })).first();
  await manualOption.waitFor({ state: 'visible', timeout: 10_000 });
  await manualOption.click();

  const step1Next = wizard.locator('button.pri').last();
  await step1Next.waitFor({ state: 'visible', timeout: 10_000 });
  await step1Next.click();
  await page.waitForTimeout(300);

  const step2Create = wizard.locator('button.pri').last();
  await step2Create.waitFor({ state: 'visible', timeout: 10_000 });
  await step2Create.click();
  await page.waitForTimeout(500);

  const addActionBtn = page.locator('#main').getByRole('button', { name: /Действие/i }).first();
  if ((await addActionBtn.count()) > 0) {
    await addActionBtn.click();
    await page.waitForTimeout(300);
    const logAction = page.getByRole('menuitem', { name: /Запись в журнал|Пауза|Уведомление/i }).or(
      page.getByRole('button', { name: /Запись в журнал|Пауза|Уведомление/i }),
    ).first();
    if ((await logAction.count()) > 0) {
      await logAction.click();
      await page.waitForTimeout(300);
    }
  }

  const applyTrigger = page.locator('#main').getByRole('button', { name: /Применить/i }).first();
  if ((await applyTrigger.count()) > 0 && (await applyTrigger.isEnabled())) {
    await applyTrigger.click();
    const dlg = page.getByRole('dialog').last();
    await dlg.waitFor({ state: 'visible', timeout: 10_000 });
    await dlg.getByRole('button', { name: /^Применить/ }).first().click();
    await page.waitForTimeout(600);
  } else {
    const dropBtn = page.locator('#main').getByRole('button', { name: /Сбросить|Отменить|Удалить черновик/i }).first();
    if ((await dropBtn.count()) > 0) {
      await dropBtn.click();
      await page.waitForTimeout(400);
    }
  }

  await stepBanner(opts, '2.13.4 Запускаем «Открыть шлагбаум» → «Запустить сейчас»');
  const barrierRule = page.getByText('Открыть шлагбаум', { exact: false }).first();
  await barrierRule.waitFor({ state: 'visible', timeout: 10_000 });
  await barrierRule.click();
  await page.waitForTimeout(400);
  // Если осталось окно подтверждения выхода из черновика — подтверждаем переход.
  const leaveBtn = page.getByRole('dialog').last().getByRole('button', { name: /Выйти|Сбросить|Уйти|Не сохранять/i }).first();
  if (await leaveBtn.isVisible({ timeout: 1000 }).catch(() => false)) {
    await leaveBtn.click();
    await page.waitForTimeout(400);
  }
  const runNowBtn = page.getByRole('button', { name: /Запустить сейчас/i }).first();
  await runNowBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await runNowBtn.click();
  const confirmRun = page.getByRole('dialog').last().getByRole('button', { name: /^Запустить$/ }).first();
  if (await confirmRun.isVisible({ timeout: 3000 }).catch(() => false)) {
    await confirmRun.click();
  }
  await page.waitForTimeout(500);

  await stepBanner(opts, '2.13.5 Нажимаем «Проверить все правила»');
  const checkAllBtn = page.getByRole('button', { name: /Проверить все правила/i }).first();
  await checkAllBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await checkAllBtn.click();
  await page.waitForTimeout(600);
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
