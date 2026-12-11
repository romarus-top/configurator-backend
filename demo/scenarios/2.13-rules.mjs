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
  if ((await nightRule.count()) > 0) {
    await nightRule.click();
    await page.waitForTimeout(500);
  }

  await stepBanner(opts, '2.13.3 Создаём новое правило «Вручную» (без шаблона «Движение — запись»)');
  const addRuleBtn = page.getByRole('button', { name: /\+ Правило|Новое правило/i }).first();
  if ((await addRuleBtn.count()) > 0) {
    await addRuleBtn.click();
    await page.waitForTimeout(400);
    const manualOption = page.getByText(/^Вручную$/i).or(page.getByRole('button', { name: /Вручную/i })).first();
    if ((await manualOption.count()) > 0) {
      await manualOption.click();
      await page.waitForTimeout(300);
    }
    const nameInput = page.locator('#main input[type="text"], [role=dialog] input[type="text"]').first();
    if ((await nameInput.count()) > 0) {
      await nameInput.fill('Правило показа');
    }
    await applyPlan(page).catch(() => {});
  }

  await stepBanner(opts, '2.13.4 Запускаем «Открыть шлагбаум» → «Запустить сейчас»');
  const barrierRule = page.getByText('Открыть шлагбаум', { exact: false }).first();
  if ((await barrierRule.count()) > 0) {
    await barrierRule.click();
    await page.waitForTimeout(400);
    const runNowBtn = page.getByRole('button', { name: /Запустить сейчас/i }).first();
    if ((await runNowBtn.count()) > 0) {
      await runNowBtn.click();
      const confirmRun = page.getByRole('dialog').last().getByRole('button', { name: /^Запустить$/ }).first();
      if (await confirmRun.isVisible({ timeout: 3000 }).catch(() => false)) {
        await confirmRun.click();
      }
      await page.waitForTimeout(500);
    }
  }

  await stepBanner(opts, '2.13.5 Нажимаем «Проверить все правила»');
  const checkAllBtn = page.getByRole('button', { name: /Проверить все правила/i }).first();
  if ((await checkAllBtn.count()) > 0) {
    await checkAllBtn.click();
    await page.waitForTimeout(600);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
