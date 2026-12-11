import { pathToFileURL } from 'node:url';
import { stepBanner, searchUnits, clearSearch } from '../lib/ui.mjs';
import { runStandaloneScenario } from '../lib/scenario-runner.mjs';

export const meta = {
  id: '2.2',
  title: 'Поиск',
  supportsStand: true,
  supportsFake: true,
  resetBefore: false,
  resetAfter: false,
};

export async function run({ page, opts, profile }) {
  try {
    for (const { query, minResults } of profile.searchQueries) {
      await stepBanner(opts, `2.2 Поиск по запросу «${query}»`);
      await searchUnits(page, query);
      const count = await page.locator('#tree [role=treeitem]').count();
      if (count < minResults) {
        throw new Error(`Поиск «${query}» вернул ${count} узлов, ожидалось >= ${minResults}`);
      }
      console.log(`    Найдено узлов в дереве: ${count}`);
    }
  } finally {
    await stepBanner(opts, '2.2 Очищаем строку поиска');
    await clearSearch(page);
  }
}

if (Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href) {
  runStandaloneScenario(meta, run).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
