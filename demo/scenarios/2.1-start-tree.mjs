import { pathToFileURL } from 'node:url';
import { stepBanner, switchGrouping } from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.1',
  title: 'Старт и дерево',
  supportsStand: true,
  supportsFake: true,
  resetBefore: true,
  resetAfter: false,
};

export async function run({ page, opts, profile }) {
  await stepBanner(opts, '2.1.1 Проверяем разделы левого меню (.rail-tabs) и отсутствие «Журнал»');
  const railTabs = await page.locator('.rail-tabs [role=tab]').allTextContents();
  const normalized = railTabs.map((t) => t.trim());
  for (const required of ['Оборудование', 'Права', 'Автоматизация', 'Экспорт']) {
    if (!normalized.some((t) => t.includes(required))) {
      throw new Error(`В .rail-tabs не найден раздел «${required}» (есть: ${normalized.join(', ')})`);
    }
  }
  if (normalized.some((t) => t.includes('Журнал'))) {
    throw new Error(`В .rail-tabs неожиданно присутствует раздел «Журнал»: ${normalized.join(', ')}`);
  }

  await stepBanner(opts, `2.1.2 Проверяем дерево по папкам (домен «${profile.domainName}»)`);
  const treeText = (await page.locator('#tree').textContent()) || '';
  if (!treeText.includes(profile.domainName)) {
    throw new Error(`В дереве #tree не найден домен «${profile.domainName}»`);
  }

  for (const grouping of ['Серверы', 'Хранилища', 'Детекторы', 'Папки']) {
    await stepBanner(opts, `2.1.3 Переключаем группировку дерева: «${grouping}»`);
    await switchGrouping(page, grouping);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
