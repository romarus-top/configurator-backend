import readline from 'node:readline/promises';
import { stdin as input, stdout as output } from 'node:process';

let activeHintPage = null;
let lastHintTitle = null;

export function setActiveHintPage(page) {
  activeHintPage = page || null;
  if (!page) {
    lastHintTitle = null;
  }
}

export async function showStepHint(page, title) {
  if (!page || (typeof page.isClosed === 'function' && page.isClosed())) {
    return;
  }
  try {
    await page.evaluate((text) => {
      const id = 'demo-tour-step-hint';
      let el = document.getElementById(id);
      if (!el) {
        el = document.createElement('div');
        el.id = id;
        el.setAttribute('aria-hidden', 'true');
        el.style.cssText = [
          'position: fixed',
          'bottom: 20px',
          'left: 50%',
          'transform: translateX(-50%)',
          'z-index: 2147483647',
          'pointer-events: none',
          'background: rgba(17, 24, 39, 0.92)',
          'color: #f9fafb',
          'padding: 10px 18px',
          'border-radius: 10px',
          'font: 600 14px/1.35 system-ui, -apple-system, sans-serif',
          'box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35)',
          'border: 1px solid rgba(255, 255, 255, 0.14)',
          'max-width: 80vw',
          'text-align: center',
          'transition: opacity 0.2s ease',
        ].join(';');
        document.body?.appendChild(el);
      }
      el.textContent = text;
      el.style.opacity = '1';
    }, title);
  } catch {
    // page may be navigating or closing
  }
}

export async function stepBanner(opts, title) {
  console.log(`\n==> ${title}`);
  lastHintTitle = title;
  if (activeHintPage) {
    await showStepHint(activeHintPage, title);
  }
  if (opts?.pause) {
    const rl = readline.createInterface({ input, output });
    try {
      await rl.question('    [Enter для продолжения] ');
    } finally {
      rl.close();
    }
  }
}

export async function openConsole(page, baseUrl) {
  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await page.waitForFunction(
    () => window.appReady === true && document.querySelector('#tree [role=treeitem]') !== null,
    { timeout: 30_000 },
  );
  const warnCount = await page.locator('.bk-warn').count();
  if (warnCount > 0) {
    const text = (await page.locator('.bk-warn').first().textContent())?.trim() || '';
    throw new Error(`Console rendered .bk-warn banner: ${text}`);
  }
  setActiveHintPage(page);
}

export async function waitForConsoleReady(page) {
  await page.waitForFunction(
    () => window.appReady === true && document.querySelector('#tree [role=treeitem]') !== null,
    { timeout: 30_000 },
  );
}

export async function switchRailTab(page, label) {
  const tab = page.locator('.rail-tabs [role=tab]').filter({ hasText: label }).first();
  await tab.waitFor({ state: 'visible', timeout: 10_000 });
  await tab.click();
}

export async function clickCardTab(page, label) {
  const tab = page.locator('#main .tabs button.tab').filter({ hasText: label }).first();
  await tab.waitFor({ state: 'visible', timeout: 10_000 });
  await tab.click();
  await page.waitForTimeout(350);
}

export async function switchGrouping(page, label) {
  const exactBtn = page.getByRole('tab', { name: label, exact: true }).or(
    page.getByRole('button', { name: label, exact: true }),
  );
  if ((await exactBtn.count()) > 0) {
    await exactBtn.first().click();
  } else {
    const loose = page.getByRole('tab', { name: new RegExp(escapeRegExp(label)) }).or(
      page.getByRole('button', { name: new RegExp(escapeRegExp(label)) }),
    );
    await loose.first().click();
  }
  await page.waitForTimeout(300);
}

export async function searchUnits(page, query) {
  const search = page.getByPlaceholder(/Имя, IP/i).first();
  await search.waitFor({ state: 'visible', timeout: 10_000 });
  await search.click();
  await search.fill(query);
  await page.waitForTimeout(500);
}

export async function clearSearch(page) {
  const search = page.getByPlaceholder(/Имя, IP/i).first();
  if ((await search.count()) === 0) {
    return;
  }
  await search.fill('');
  await search.press('Escape').catch(() => {});
  await page.waitForTimeout(400);
}

function escapeRegExp(str) {
  return str.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

async function findVisibleTreeItem(page, name) {
  const tree = page.locator('#tree');
  await tree.waitFor({ state: 'visible', timeout: 10_000 });

  const findNow = async () => {
    const items = page.locator('#tree [role=treeitem]');
    const count = await items.count();
    for (let i = 0; i < count; i += 1) {
      const item = items.nth(i);
      const text = (await item.textContent()) || '';
      if (text.includes(name)) {
        return item;
      }
    }
    return null;
  };

  let found = await findNow();
  if (found) {
    return found;
  }

  // Scroll virtualized #tree from top to bottom looking for the item
  await tree.evaluate((el) => { el.scrollTop = 0; });
  await page.waitForTimeout(150);

  for (let step = 0; step < 30; step += 1) {
    found = await findNow();
    if (found) {
      return found;
    }
    const atBottom = await tree.evaluate((el) => {
      const prev = el.scrollTop;
      el.scrollTop = prev + Math.max(200, Math.floor(el.clientHeight * 0.7));
      return el.scrollTop === prev;
    });
    await page.waitForTimeout(150);
    if (atBottom) {
      break;
    }
  }

  throw new Error(`Tree item "${name}" not found in #tree`);
}

export async function expandTreePath(page, pathNames, { selectLast = true } = {}) {
  let lastItem = null;
  for (let i = 0; i < pathNames.length; i += 1) {
    const name = pathNames[i];
    const item = await findVisibleTreeItem(page, name);
    await item.scrollIntoViewIfNeeded();
    const isLast = i === pathNames.length - 1;
    const expanded = await item.getAttribute('aria-expanded');
    if (!isLast && expanded === 'false') {
      const toggle = item.locator('.tw, .twisty, .exp, button[aria-label*="Развернуть"]').first();
      if ((await toggle.count()) > 0) {
        await toggle.click();
      } else {
        await item.click();
        await page.keyboard.press('ArrowRight');
      }
      await page.waitForTimeout(350);
    } else if (isLast && selectLast) {
      await item.click();
      await page.waitForTimeout(300);
    }
    lastItem = item;
  }
  return lastItem;
}

export async function openUnitByUid(page, baseUrl, uid, tab) {
  const base = baseUrl.replace(/\/+$/, '');
  const hash = tab
    ? `#node=${encodeURIComponent(uid)}&tab=${encodeURIComponent(tab)}`
    : `#node=${encodeURIComponent(uid)}`;
  await page.goto(`${base}/${hash}`, { waitUntil: 'domcontentloaded' });
  await waitForConsoleReady(page);
  await page.waitForTimeout(400);
  if (lastHintTitle && page === activeHintPage) {
    await showStepHint(page, lastHintTitle);
  }
}

export async function openUnitViaSearch(page, query, expectedName = query) {
  await searchUnits(page, query);
  const item = await findVisibleTreeItem(page, expectedName);
  await item.click();
  await page.waitForTimeout(400);
  await clearSearch(page);
}

export async function fillLateInput(locator, value) {
  await locator.waitFor({ state: 'visible', timeout: 10_000 });
  await locator.click();
  await locator.fill(String(value));
  await locator.press('Enter');
  await locator.blur();
}

export async function applyPlan(page) {
  const showPlanBtn = page.getByRole('button', { name: /^Показать план/ }).first();
  await showPlanBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await showPlanBtn.click();

  const dialog = page.getByRole('dialog').last();
  await dialog.waitFor({ state: 'visible', timeout: 10_000 });
  const applyBtn = dialog.getByRole('button', { name: /^Применить/ }).first();
  await applyBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await applyBtn.click();

  await dialog.waitFor({ state: 'hidden', timeout: 30_000 }).catch(() => {});
  await page.waitForTimeout(500);
}

export async function clickToastUndo(page) {
  const undoBtn = page.getByRole('button', { name: /^Отменить$/ }).first();
  await undoBtn.waitFor({ state: 'visible', timeout: 10_000 });
  await undoBtn.click();
  await page.waitForTimeout(500);
}

export async function fetchUnitsByKind(backendUrl, kind, limit = 1000) {
  const base = backendUrl.replace(/\/+$/, '');
  const res = await fetch(`${base}/units?kind=${encodeURIComponent(kind)}&limit=${limit}`);
  if (!res.ok) {
    throw new Error(`GET ${base}/units?kind=${kind} failed with HTTP ${res.status}`);
  }
  const data = await res.json();
  return Array.isArray(data?.items) ? data.items : [];
}
