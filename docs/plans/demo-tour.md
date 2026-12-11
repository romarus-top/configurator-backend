# Demo Tour Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build an automated, interactive browser tour in `demo/` that prepares the live NGP stand (or fake NGP), runs each demo scenario (2.1–2.13) visibly in Chrome with optional step pauses and video recording, and supports running any single scenario standalone or via a unified CLI.

**Architecture:** A Node.js ESM package in `demo/` using Playwright (`channel: 'chrome'` or Chromium) against the React console at `http://127.0.0.1:8000`. A shared stand/UI layer handles `POST /test/reset`, domain-name restoration (working around ПС-9 on live NGP), free-port selection, and console locators, while each scenario 2.1–2.13 lives in its own runnable module under `demo/scenarios/` and is also registered in `demo/tour.mjs`.

**Tech Stack:** Node.js `>=22.22.1` (ESM, built-in `node:test` + `node:assert/strict`), `playwright`, existing `docs/dev-notes/работа/demo_С_stand.sh` and `scripts/webui-proxy.py`.

**Spec:** `docs/2026-12-10-отчет-состояние-прототипа-конфигуратора.md` (раздел 2 «Сценарий показа», 2.1–2.13 и 2.15 «Показ на настоящем NGP»).

## Global Constraints

- Все файлы реализации демо-сценариев располагаются в каталоге `demo/` (существующие `tests/demo/*.md` и `docs/dev-notes/работа/demo_*` не ломаются).
- Каждый сценарий (2.1–2.13) можно запустить **отдельным скриптом** или через единый раннер из любой рабочей директории — из корня репозитория (`node demo/scenarios/<name>.mjs`, `node demo/tour.mjs --scenario <id>`) или из `demo/` (`node scenarios/<name>.mjs`, `node tour.mjs --scenario <id>`). Корень репозитория (`REPO_ROOT`) вычисляется строго через `import.meta.url`, а не через `process.cwd()`, чтобы пути к `api/PIN`, скриптам стенда и `tests/acceptance/ownset/p31.json` не зависели от текущей директории.
- Node.js `>=22.22.1`; в корень `go.mod` новые зависимости не добавляются; зависимости Playwright живут только в `demo/package.json`, а `demo/node_modules/` и `demo/.artifacts/` игнорируются в `.gitignore`.
- На живом стенде (`--target stand`, по умолчанию) учитываются ограничения раздела 2.15 отчёта:
  - имена и количества объектов соответствуют набору стенда (домен `Центральный`, камеры `Virtual`: `Главный вход`, `Камера 2`, `Камера 3`, `Камера 4`, `Камера 5 (несколько потоков)`, `Камера 6 (TestDevice)`, папки `Папка A`/`B`/`C`);
  - в 2.8 используется свободный порт (`8081..8099`), проверяемый по списку камер в домене через API (`GET /units?kind=camera&limit=1000`);
  - в 2.9 на стенде не выполняются «В корень домена» и «Отменить» у переноса папки;
  - в 2.11 на стенде не нажимается «Остановить поиск» (З3-3), а имя домена после переименования возвращается явно в `finally` (ПС-9);
  - в 2.12 шаги с `actAs` (`guard1`, `chief.guard`) выполняются только при `--target fake` с гарантированным возвратом к `root` в `finally`.
- Обработка `Error` / отказов стенда — явный выход с диагностикой (какой URL/порт недоступен, код выхода скрипта стенда или какой элемент не найден), без скрытого проглатывания ошибок.

## Review Focus

- **Стенд не запущен или порт 8000 занят другим процессом:** без `--manage-stand` скрипт должен сразу сообщить, что `http://127.0.0.1:8000` (или `backendUrl/ready`) не отвечает и подсказать запуск `docs/dev-notes/работа/demo_С_stand.sh` (или `scripts/run2.sh` для `fake`) либо флаг `--manage-stand`. При `--manage-stand` проверяется наличие сборки `.run/webui/<pin>/index.html`, отслеживается раннее падение дочернего скрипта (`Promise.race` с `exit`), и поддерживаются обе цели (`stand` и `fake`).
- **Оставленное изменённое имя домена на стенде (ПС-9):** `POST /test/reset` на живом NGP не сбрасывает имя домена; при повторном запуске тура и в `finally` сценария 2.11 `restoreDomainName()` обязан вернуть имя `Центральный` через `PATCH /units/<uid>` (с `If-Match` и `Idempotency-Key`), иначе следующие сценарии не найдут корень дерева.
- **Занятый адрес/порт камеры в 2.8:** виртуальная камера в NGP не открывает локальный TCP-сокет, поэтому `findFreeCameraAddress(backendUrl, target)` проверяет занятые `properties.port` (для `127.0.0.1`, диапазон `8081..8099` на `stand`) или `properties.ip` (`192.0.2.150..254` на `fake`) через `GET /units?kind=camera&limit=1000`.
- **Виртуализация дерева, дубликаты имён и задержки SSE:** дерево `#tree` виртуализировано (`@tanstack/react-virtual`), а на `fake` камера «Главный вход» присутствует в 12 папках. `openConsole` ждёт `window.appReady === true` и `#tree [role=treeitem]` без `.bk-warn`; навигация по дереву раскрывает путь с прокруткой (`expandTreePath`) либо открывает объект через поиск / `#node=<uid>&tab=<tab>`.
- **Очистка дочернего процесса стенда при Ctrl+C:** если тур запущен с `--manage-stand`, `SIGINT`/`SIGTERM` обязаны завершать всю группу процессов (`-child.pid`) и дожидаться выхода (с фолбэком на `SIGKILL`).

## Scenario Contract & Isolation Matrix

Все сценарии экспортируют единый контракт:
- `meta: ScenarioMeta` = `{ id: string, title: string, supportsStand: boolean, supportsFake: boolean, resetBefore: boolean, resetAfter: boolean }`
- `run(ctx: ScenarioContext): Promise<void>`, где `ScenarioContext` = `{ browser, context, page, opts: TourOptions, profile: TargetProfile, repoRoot: string }`

| ID | Название | `resetBefore` | `resetAfter` | Объекты `stand` | Объекты `fake` | Особая очистка |
| --- | --- | --- | --- | --- | --- | --- |
| 2.1 | Старт и дерево | `true` | `false` | Домен `Центральный` | `Домен 1` | `restoreDomainName` перед стартом |
| 2.2 | Поиск | `false` | `false` | `Virtual`, `Камера 5`, `127.0` | `Hik`, `192.168`, `Склад` | Очистить поиск |
| 2.3 | Карточки объектов | `false` | `false` | `Главный вход`, `Node1` | `Главный вход`, сервер, хранилище | — |
| 2.4 | Состояние связи и отборы | `false` | `false` | Домен `Центральный` | `Домен 1` + `Серверы` → `Нет сигнала` | — |
| 2.5 | Живые обновления: две вкладки | `true` | `true` | `Камера 2` | `Главный вход` | 2 вкладки (`bringToFront`) |
| 2.6 | Правка из карточки через план | `true` | `true` | `Главный вход` | `Главный вход` | — |
| 2.7 | Групповая правка | `true` | `true` | `Камера 2`, `Камера 3`, `Папка B` | `Главный вход`, `Ангар — ворота`, `Столовая` | `Отменить` в уведомлении |
| 2.8 | Добавление камеры по адресу | `true` | `true` | `Node1`, `Virtual/TestDevice`, `127.0.0.1:<free>` | `Сервер — Офис`, `Axis/P3245-LV`, `192.0.2.<free>` | — |
| 2.9 | Удаление, папки, перенос папки | `true` | `true` | `Камера 4`, `Папка A`, `Папка C` → `Папка A` | `Выезд`, `Офис на Тверской`, `Главное здание` → `Цех` | Автономный (удаляет существующую камеру) |
| 2.10 | Выгрузка, архив и PTZ | `true` | `false` | `Главный вход`, `Камера 6 (TestDevice)` | 2 камеры + пароль | Ожидание `готово` ≥ 60 с |
| 2.11 | Поиск устройств и домен | `true` | `true` | Домен `Центральный` (без `Остановить поиск`) | `p31.json`, `192.0.2.21`, `Домен 1` | `finally { restoreDomainName }` |
| 2.12 | Права и пользователи | `true` | `true` | Роли без `actAs` | Роли + `actAs` (`guard1`, `chief.guard`) | `finally { resetStand(root) }` |
| 2.13 | Правила | `true` | `true` | `Охрана входа ночью`, `Открыть шлагбаум` | Те же правила | — |

---

### Task 1: Инициализация пакета `demo/`, `.gitignore` и конфига целей (`stand` / `fake`)

**Files:**
- Modify: `.gitignore`
- Create: `demo/package.json`
- Create: `demo/lib/config.mjs`
- Test: `demo/test/config.test.mjs`

**Interfaces:**
- Produces:
  - `REPO_ROOT: string` — абсолютный путь к корню репозитория, вычисленный через `fileURLToPath(new URL('../..', import.meta.url))` (не зависит от `process.cwd()`)
  - `parseCliArgs(argv: string[]) -> TourOptions` (`scenario`, `target`, `baseUrl`, `backendUrl`, `fakeControlUrl`, `pause`, `slowMo`, `headless`, `recordDir`, `manageStand`, `list`)
  - `getProfile(target: 'stand' | 'fake') -> TargetProfile` (имя домена, имена камер/папок/серверов, `deleteCamera`, `parentFolderForNewSubfolder`, `wizardVendor`, `wizardModel`, флаги пропуска `skipOnStand`)

- [ ] **Step 1: Write the failing test**

```js
// demo/test/config.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { REPO_ROOT, parseCliArgs, getProfile } from '../lib/config.mjs';

test('REPO_ROOT resolves to repository root independent of cwd', () => {
  assert.equal(fs.existsSync(path.join(REPO_ROOT, 'api', 'PIN')), true);
});

test('parseCliArgs defaults to stand target and headed mode', () => {
  const opts = parseCliArgs([]);
  assert.equal(opts.target, 'stand');
  assert.equal(opts.baseUrl, 'http://127.0.0.1:8000');
  assert.equal(opts.backendUrl, 'http://127.0.0.1:18081');
  assert.equal(opts.fakeControlUrl, 'http://127.0.0.1:21110');
  assert.equal(opts.headless, false);
  assert.equal(opts.slowMo, 350);
  assert.equal(opts.pause, false);
  assert.equal(opts.scenario, 'all');
});

test('parseCliArgs parses single scenario, urls, record dir, and fake target', () => {
  const opts = parseCliArgs([
    '--scenario', '2.5',
    '--target', 'fake',
    '--base-url', 'http://127.0.0.1:8100',
    '--backend-url', 'http://127.0.0.1:18181',
    '--fake-control-url', 'http://127.0.0.1:21210',
    '--pause',
    '--slow-mo', '100',
    '--record', 'demo/.artifacts/video',
  ]);
  assert.equal(opts.scenario, '2.5');
  assert.equal(opts.target, 'fake');
  assert.equal(opts.baseUrl, 'http://127.0.0.1:8100');
  assert.equal(opts.backendUrl, 'http://127.0.0.1:18181');
  assert.equal(opts.fakeControlUrl, 'http://127.0.0.1:21210');
  assert.equal(opts.pause, true);
  assert.equal(opts.slowMo, 100);
  assert.equal(opts.recordDir, 'demo/.artifacts/video');
});

test('parseCliArgs rejects unknown target', () => {
  assert.throws(() => parseCliArgs(['--target', 'prod']), /target/i);
});

test('getProfile returns stand-specific object names and constraints', () => {
  const stand = getProfile('stand');
  assert.equal(stand.domainName, 'Центральный');
  assert.equal(stand.primaryCamera, 'Главный вход');
  assert.equal(stand.deleteCamera, 'Камера 4');
  assert.equal(stand.ptzCamera, 'Камера 6 (TestDevice)');
  assert.equal(stand.parentFolderForNewSubfolder, 'Папка A');
  assert.equal(stand.wizardVendor, 'Virtual');
  assert.equal(stand.wizardModel, 'TestDevice');
  assert.equal(stand.supportsActAs, false);
  assert.equal(stand.supportsFolderRootMove, false);
  assert.equal(stand.supportsDiscoveryStop, false);

  const fake = getProfile('fake');
  assert.equal(fake.domainName, 'Домен 1');
  assert.equal(fake.deleteCamera, 'Выезд');
  assert.equal(fake.parentFolderForNewSubfolder, 'Офис на Тверской');
  assert.equal(fake.wizardVendor, 'Axis');
  assert.equal(fake.wizardModel, 'P3245-LV');
  assert.equal(fake.supportsActAs, true);
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test demo/test/config.test.mjs`
Expected: FAIL with module not found `demo/lib/config.mjs`

- [ ] **Step 3: Update `.gitignore`, create `demo/package.json`, and implement `demo/lib/config.mjs`**

1. Добавить в `.gitignore`:
```gitignore
demo/node_modules/
demo/.artifacts/
```
2. Создать `demo/package.json` (`"type": "module"`, зависимость `"playwright"`, скрипты `"test": "node --test test/*.test.mjs"`, `"tour": "node tour.mjs"`, `"list": "node tour.mjs --list"`).
3. Реализовать `REPO_ROOT` (через `fileURLToPath(new URL('../..', import.meta.url))`), `parseCliArgs(argv)` и `getProfile(target)` в `demo/lib/config.mjs` со всеми ключами из теста и валидацией `--target` (`stand|fake`).

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test demo/test/config.test.mjs`
Expected: PASS (5/5)

- [ ] **Step 5: Commit**

```bash
git add .gitignore demo/package.json demo/lib/config.mjs demo/test/config.test.mjs
git commit -m "feat(demo): add demo package config and target profiles"
```

---

### Task 2: Слой управления стендом (`demo/lib/stand.mjs`)

**Files:**
- Create: `demo/lib/stand.mjs`
- Test: `demo/test/stand.test.mjs`

**Interfaces:**
- Consumes: `TourOptions`, `TargetProfile` (`demo/lib/config.mjs`)
- Produces:
  - `waitForHttpReady(url: string, timeoutMs?: number) -> Promise<void>`
  - `resetStand(backendUrl: string, options?: { actAs?: string, network?: unknown[] }) -> Promise<void>`
  - `configureFakeControl(controlUrl: string, payload: Record<string, unknown>) -> Promise<void>`
  - `restoreDomainName(backendUrl: string, expectedName: string) -> Promise<boolean>`
  - `findFreeCameraAddress(backendUrl: string, target: 'stand' | 'fake') -> Promise<{ ip: string, port: number }>`
  - `startManagedStand(repoRoot: string, target: 'stand' | 'fake', urls: { baseUrl: string, backendUrl: string }) -> Promise<{ stop: () => Promise<void> }>`

- [ ] **Step 1: Write the failing test**

```js
// demo/test/stand.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import http from 'node:http';
import {
  resetStand,
  restoreDomainName,
  findFreeCameraAddress,
  waitForHttpReady,
} from '../lib/stand.mjs';

test('resetStand sends POST /test/reset with one-domain fixture and optional actAs/network', async () => {
  const received = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (chunk) => { body += chunk; });
    req.on('end', () => {
      received.push({ method: req.method, url: req.url, body: JSON.parse(body) });
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end('{"ok":true}');
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    await resetStand(`http://127.0.0.1:${port}`, { actAs: 'guard1' });
    assert.equal(received.length, 1);
    assert.equal(received[0].method, 'POST');
    assert.equal(received[0].url, '/test/reset');
    assert.deepEqual(received[0].body, {
      fixture: 'one-domain',
      freezeClock: false,
      actAs: 'guard1',
    });
  } finally {
    server.close();
  }
});

test('restoreDomainName patches domain name with If-Match only when name differs', async () => {
  const calls = [];
  let currentName = 'Новое имя';
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      calls.push({ method: req.method, url: req.url, headers: req.headers, body });
      if (req.method === 'GET' && req.url === '/units?kind=domain&limit=1') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ items: [{ uid: 'dom-1', name: currentName, version: 'v1' }] }));
        return;
      }
      if (req.method === 'PATCH' && req.url === '/units/dom-1') {
        currentName = JSON.parse(body).name;
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ uid: 'dom-1', name: currentName, version: 'v2' }));
        return;
      }
      res.writeHead(404).end();
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    const changed = await restoreDomainName(`http://127.0.0.1:${port}`, 'Центральный');
    assert.equal(changed, true);
    const patchCall = calls.find((c) => c.method === 'PATCH' && c.url === '/units/dom-1');
    assert.ok(patchCall);
    assert.equal(patchCall.headers['if-match'], '"v1"');
    assert.ok(patchCall.headers['idempotency-key']);
    assert.deepEqual(JSON.parse(patchCall.body), { name: 'Центральный' });

    const noop = await restoreDomainName(`http://127.0.0.1:${port}`, 'Центральный');
    assert.equal(noop, false);
    assert.equal(calls.filter((c) => c.method === 'PATCH').length, 1);
  } finally {
    server.close();
  }
});

test('findFreeCameraAddress skips ports/IPs already used by cameras in domain', async () => {
  const server = http.createServer((req, res) => {
    if (req.method === 'GET' && req.url.startsWith('/units?kind=camera')) {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({
        items: [
          { uid: 'c1', properties: { ip: '127.0.0.1', port: 8081 } },
          { uid: 'c2', properties: { ip: '192.0.2.150', port: 80 } },
        ],
      }));
      return;
    }
    res.writeHead(404).end();
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;

  try {
    const standAddr = await findFreeCameraAddress(`http://127.0.0.1:${port}`, 'stand');
    assert.deepEqual(standAddr, { ip: '127.0.0.1', port: 8082 });

    const fakeAddr = await findFreeCameraAddress(`http://127.0.0.1:${port}`, 'fake');
    assert.deepEqual(fakeAddr, { ip: '192.0.2.151', port: 80 });
  } finally {
    server.close();
  }
});

test('waitForHttpReady throws clear error when endpoint is unreachable', async () => {
  await assert.rejects(
    () => waitForHttpReady('http://127.0.0.1:19999/ready', 200),
    /19999/,
  );
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test demo/test/stand.test.mjs`
Expected: FAIL with module not found `demo/lib/stand.mjs`

- [ ] **Step 3: Implement `demo/lib/stand.mjs`**

Реализовать:
- `waitForHttpReady(url, timeoutMs)`: опрашивает `fetch(url)` с шагом 250 мс до `200 OK`; при таймауте кидает ошибку с URL и подсказкой про `demo_С_stand.sh` / `scripts/run2.sh` / `--manage-stand`.
- `resetStand(backendUrl, { actAs, network } = {})`: `POST /test/reset` с `{"fixture":"one-domain","freezeClock":false}` (и `actAs` / `network`, если переданы).
- `configureFakeControl(controlUrl, payload)`: `POST ${controlUrl}/control` с JSON-телом (используется в 2.11 на `fake` для `toolMs: 4000` без жёсткой привязки к `demo_3.1.py`).
- `restoreDomainName(backendUrl, expectedName)`: запрашивает `GET /units?kind=domain&limit=1`; если `items[0].name !== expectedName`, отправляет `PATCH /units/<uid>` с заголовками `Idempotency-Key` и `If-Match: "${version}"` (обязателен по `internal/httpapi/patch.go`) и телом `{"name": expectedName}`.
- `findFreeCameraAddress(backendUrl, target)`: запрашивает `GET /units?kind=camera&limit=1000`; для `stand` собирает занятые `properties.port` при `ip === '127.0.0.1'` и возвращает первый свободный порт в `8081..8099`; для `fake` собирает занятые `properties.ip` и возвращает первый свободный адрес в `192.0.2.150..254` (`port: 80`).
- `startManagedStand(repoRoot, target, { baseUrl, backendUrl })`:
  - предварительно проверяет наличие сборки `.run/webui/<commit из api/PIN>/index.html` (при отсутствии — явная ошибка с подсказкой `make webui-build`);
  - выбирает скрипт по `target`: `docs/dev-notes/работа/demo_С_stand.sh` (`stand`) или `scripts/run2.sh` (`fake`);
  - запускает `bash <script>` в отдельной группе процессов (`detached: true`) и запускает ожидание `waitForHttpReady(backendUrl + '/ready')` и `waitForHttpReady(baseUrl)` (таймаут ≥ 300 с для `stand`, ≥ 60 с для `fake`) в `Promise.race` с событием `exit` дочернего процесса (ранний выход скрипта сразу пробрасывает ошибку с кодом и хвостом stderr);
  - `stop()` посылает `SIGTERM` группе `-child.pid`, ждёт фактического завершения процесса (до 5 с) и при необходимости добивает через `SIGKILL`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test demo/test/stand.test.mjs`
Expected: PASS (4/4)

- [ ] **Step 5: Commit**

```bash
git add demo/lib/stand.mjs demo/test/stand.test.mjs
git commit -m "feat(demo): add stand reset, domain restore, and port helpers"
```

---

### Task 3: UI-хелперы и раннер браузера (`demo/lib/browser.mjs`, `demo/lib/ui.mjs`)

**Files:**
- Create: `demo/lib/browser.mjs`
- Create: `demo/lib/ui.mjs`
- Test: `demo/test/ui.test.mjs`

**Interfaces:**
- Consumes: `TourOptions` (`demo/lib/config.mjs`)
- Produces:
  - `launchDemoBrowser(opts: TourOptions, scenarioId: string) -> Promise<{ browser, context, page, close: () => Promise<string[]> }>`
  - `openConsole(page, baseUrl: string) -> Promise<void>`
  - `stepBanner(opts: TourOptions, title: string) -> Promise<void>` (печать шага + пауза по Enter при `opts.pause`)
  - `expandTreePath(page, pathNames: string[]) -> Promise<void>` (раскрытие свёрнутых узлов и прокрутка виртуализированного `#tree`)
  - `openUnitByUid(page, baseUrl: string, uid: string, tab?: string) -> Promise<void>` (прямой переход `#node=<uid>&tab=<tab>` для однозначного выбора при дубликатах имён)
  - `openUnitViaSearch(page, query: string, expectedName: string) -> Promise<void>`
  - `switchGrouping(page, label: string) -> Promise<void>`
  - `searchUnits(page, query: string) -> Promise<void>`
  - `clearSearch(page) -> Promise<void>`
  - `fillLateInput(locator, value: string) -> Promise<void>` (ввод + `Enter` + `blur` для `LateInput`-полей)
  - `applyPlan(page) -> Promise<void>`
  - `clickToastUndo(page) -> Promise<void>`

- [ ] **Step 1: Write the failing test**

```js
// demo/test/ui.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { buildBrowserLaunchOptions, buildContextOptions } from '../lib/browser.mjs';

test('buildBrowserLaunchOptions sets chrome channel, headless, and slowMo', () => {
  const opts = buildBrowserLaunchOptions({ headless: false, slowMo: 350 });
  assert.equal(opts.headless, false);
  assert.equal(opts.slowMo, 350);
  assert.equal(opts.channel, 'chrome');
});

test('buildContextOptions enables recordVideo only when recordDir is set', () => {
  const noRec = buildContextOptions({}, '2.1');
  assert.equal(noRec.recordVideo, undefined);

  const withRec = buildContextOptions({ recordDir: 'demo/.artifacts/video' }, '2.1');
  assert.deepEqual(withRec.viewport, { width: 1440, height: 900 });
  assert.ok(withRec.recordVideo.dir.endsWith('2.1'));
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test demo/test/ui.test.mjs`
Expected: FAIL with module not found `demo/lib/browser.mjs`

- [ ] **Step 3: Implement `demo/lib/browser.mjs` and `demo/lib/ui.mjs`**

- `demo/lib/browser.mjs`:
  - `buildBrowserLaunchOptions(opts)` — использует `channel: 'chrome'` (системный `/usr/bin/google-chrome`), `headless`, `slowMo`.
  - `buildContextOptions(opts, scenarioId)` — `viewport: { width: 1440, height: 900 }`, при `opts.recordDir` задаёт `recordVideo: { dir: path.join(opts.recordDir, scenarioId), size: { width: 1440, height: 900 } }`.
  - `launchDemoBrowser(opts, scenarioId)` — открывает `browser`, `context`, `page`; `close()` собирает `page.video()` со всех страниц `context.pages()` (включая вторую вкладку в 2.5), закрывает `context` (чтобы Playwright дописал `.webm`) и возвращает массив путей `string[]`.
- `demo/lib/ui.mjs`:
  - `openConsole(page, baseUrl)`: `page.goto(baseUrl, { waitUntil: 'domcontentloaded' })`, ждёт `window.appReady === true` и `#tree [role=treeitem]`, проверяет отсутствие `.bk-warn`.
  - `stepBanner(opts, title)`: печатает шаг в stdout; при `opts.pause` ждёт нажатия Enter через `node:readline/promises`.
  - Навигация по виртуализированному `#tree` (`@tanstack/react-virtual`): `expandTreePath(page, pathNames)` прокручивает контейнер `#tree` до появления каждого узла пути, раскрывает его при `aria-expanded="false"` и выбирает конечный узел; для однозначного открытия карточки при дубликатах имён (например «Главный вход» в 12 папках на `fake`) используются `openUnitViaSearch` или `openUnitByUid` (`#node=<uid>&tab=<tab>`).
  - `fillLateInput(locator, value)`: заполняет поле, нажимает `Enter` и вызывает `blur()` (для полей времени и свойств с компонентом `LateInput`).
  - Локаторы React-консоли (`consolem` `94a5291a`) через роли/тексты (`getByRole('treeitem')`, `getByPlaceholder(/Имя, IP/i)`, кнопки плана `Показать план` / `Применить`).

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test demo/test/ui.test.mjs`
Expected: PASS (2/2)

- [ ] **Step 5: Commit**

```bash
git add demo/lib/browser.mjs demo/lib/ui.mjs demo/test/ui.test.mjs
git commit -m "feat(demo): add browser launcher and React console UI helpers"
```

---

### Task 4: Базовые сценарии обзора (2.1, 2.2, 2.3, 2.4)

**Files:**
- Create: `demo/lib/scenario-runner.mjs` (общий хелпер `runStandaloneScenario(meta, runFn)` для запуска любого файла сценария напрямую)
- Create: `demo/scenarios/2.1-start-tree.mjs`
- Create: `demo/scenarios/2.2-search.mjs`
- Create: `demo/scenarios/2.3-cards.mjs`
- Create: `demo/scenarios/2.4-status-filters.mjs`
- Test: `demo/test/scenarios-smoke.test.mjs`

**Interfaces:**
- Consumes: `demo/lib/config.mjs`, `demo/lib/stand.mjs`, `demo/lib/browser.mjs`, `demo/lib/ui.mjs`
- Produces: каждый файл сценария экспортирует `{ meta: { id, title, supportsStand, supportsFake, resetBefore, resetAfter }, run(ctx) }` и при прямом запуске (`Boolean(process.argv[1]) && import.meta.url === pathToFileURL(process.argv[1]).href`) вызывает `runStandaloneScenario(meta, run)`. `runStandaloneScenario` формирует тот же `ScenarioContext`, выполняет `resetStand` + `restoreDomainName` по `meta.resetBefore`/`meta.resetAfter` и печатает все пути к сохранённым видеофайлам.

- [ ] **Step 1: Write the failing test**

```js
// demo/test/scenarios-smoke.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import * as s21 from '../scenarios/2.1-start-tree.mjs';
import * as s22 from '../scenarios/2.2-search.mjs';
import * as s23 from '../scenarios/2.3-cards.mjs';
import * as s24 from '../scenarios/2.4-status-filters.mjs';

test('scenarios 2.1-2.4 export valid metadata and run function', () => {
  for (const [mod, id] of [[s21, '2.1'], [s22, '2.2'], [s23, '2.3'], [s24, '2.4']]) {
    assert.equal(mod.meta.id, id);
    assert.equal(typeof mod.meta.title, 'string');
    assert.equal(typeof mod.run, 'function');
  }
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test demo/test/scenarios-smoke.test.mjs`
Expected: FAIL with module not found

- [ ] **Step 3: Implement `demo/lib/scenario-runner.mjs` and scenarios 2.1–2.4**

- **2.1 (`Старт и дерево`):** открыть консоль, проверить разделы `.rail-tabs` (`Оборудование`, `Права`, `Автоматизация`, `Экспорт`; нет `Журнал`), показать дерево по папкам и переключение группировок `Серверы`, `Хранилища`, `Детекторы`.
- **2.2 (`Поиск`):** для `stand` — ввести и проверить запросы `Virtual`, `Камера 5`, `127.0`; для `fake` — `Hik`, `192.168`, `Склад`; очистить поиск.
- **2.3 (`Карточки объектов`):** открыть камеру `Главный вход` (видео-потоки и свойства), её детектор движения, хранилище и сервер (не открывая правку параметров потока).
- **2.4 (`Состояние связи и отборы`):** карточка домена (`Общие` + `Устройства` с отборами по состоянию и расположению); для `fake` дополнительно срез `Серверы` → `Нет сигнала`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test demo/test/scenarios-smoke.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add demo/lib/scenario-runner.mjs demo/scenarios/2.1-start-tree.mjs demo/scenarios/2.2-search.mjs demo/scenarios/2.3-cards.mjs demo/scenarios/2.4-status-filters.mjs demo/test/scenarios-smoke.test.mjs
git commit -m "feat(demo): implement standalone scenarios 2.1 through 2.4"
```

---

### Task 5: Сценарии правки и операций (2.5, 2.6, 2.7, 2.8, 2.9)

**Files:**
- Create: `demo/scenarios/2.5-live-two-tabs.mjs`
- Create: `demo/scenarios/2.6-edit-via-plan.mjs`
- Create: `demo/scenarios/2.7-bulk-edit.mjs`
- Create: `demo/scenarios/2.8-add-camera.mjs`
- Create: `demo/scenarios/2.9-delete-folders.mjs`
- Modify: `demo/test/scenarios-smoke.test.mjs`

**Interfaces:**
- Consumes: `demo/lib/scenario-runner.mjs`, `demo/lib/ui.mjs`, `demo/lib/stand.mjs` (`findFreeCameraAddress`, `resetStand`)
- Produces: `{ meta, run }` для 2.5–2.9, с поддержкой прямого запуска каждого файла.

- [ ] **Step 1: Extend `demo/test/scenarios-smoke.test.mjs` with 2.5–2.9**

Добавить импорты `2.5`–`2.9` и проверку `meta.id`, `meta.title`, `typeof mod.run === 'function'`.

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test demo/test/scenarios-smoke.test.mjs`
Expected: FAIL with module not found

- [ ] **Step 3: Implement scenarios 2.5–2.9**

- **2.5 (`Живые обновления: две вкладки`, `resetBefore: true`, `resetAfter: true`):** открыть вторую вкладку `context.newPage()`, открыть в ней карточку камеры (`Камера 2` на `stand` / `Главный вход` на `fake`), вернуть фокус на первую вкладку (`page.bringToFront()`), переименовать камеру через меню дерева → план → `Применить`, затем явно переключиться на вторую вкладку (`page2.bringToFront()`) с паузой и убедиться в обновлении заголовка/дерева без перезагрузки.
- **2.6 (`Правка из карточки через план`, `resetBefore: true`, `resetAfter: true`):** открыть карточку камеры (`Главный вход` через `openUnitViaSearch` / `expandTreePath`), изменить имя через кнопку `Изменить`, `Добавить в план`, применить план, проверить появление нового имени и кнопки `Отменить` в истории операций.
- **2.7 (`Групповая правка`, `resetBefore: true`, `resetAfter: true`):** отметить 2 камеры (`Камера 2` и `Камера 3` на `stand`; `Главный вход` и `Ангар — ворота` на `fake`), применить учётные данные, добавление в папку (`Папка B` / `Столовая`), добавление детектора `Пересечение линии` и нажать `Отменить` в уведомлении.
- **2.8 (`Добавление камеры по адресу`, `resetBefore: true`, `resetAfter: true`):** получить свободный адрес через `findFreeCameraAddress(opts.backendUrl, opts.target)` (`127.0.0.1:8081..8099` на `stand`, `192.0.2.150..254` на `fake`); мастер `Добавить устройства` → `По адресу` → сервер (`Node1` / `Сервер — Офис`), вендор/модель из `profile` (`Virtual`/`TestDevice` на `stand`, `Axis`/`P3245-LV` на `fake`), адрес/порт, логин/пароль, запись `По движению`, `В план` → `Далее` → `Добавить 1 устройство` (с подтверждением `Добавить 1`, если показано окно предупреждений плана); допустить известную ошибку создания правила записи по движению (отчёт, стр. 214), проверяя, что сама камера успешно создана.
- **2.9 (`Удаление, папки, перенос папки`, `resetBefore: true`, `resetAfter: true`):** полностью автономный сценарий (не зависит от 2.8):
  - удаление существующей камеры (`profile.deleteCamera`: `Камера 4` на `stand` / `Выезд` на `fake`): открыть диалог удаления → ввести подтверждение `1` → нажать `Удалить` → нажать `Отменить` во время 10 с отсчёта → повторно открыть удаление, ввести `1`, подтвердить без отмены и дождаться исчезновения (~11 с);
  - создание подпапки `Папка показа` внутри `profile.parentFolderForNewSubfolder` (`Папка A` на `stand` / `Офис на Тверской` на `fake`), добавление камеры `Главный вход`, удаление папки с вводом подтверждения `1` (камера остаётся);
  - перенос папки в другую папку (`Папка C` → `Папка A` на `stand`; `Главное здание` → `Цех` на `fake`); на `stand` пропускает «В корень домена» и «Отменить» у переноса (согласно разделу 2.15 отчёта).

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test demo/test/scenarios-smoke.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add demo/scenarios/2.5-*.mjs demo/scenarios/2.6-*.mjs demo/scenarios/2.7-*.mjs demo/scenarios/2.8-*.mjs demo/scenarios/2.9-*.mjs demo/test/scenarios-smoke.test.mjs
git commit -m "feat(demo): implement scenarios 2.5 through 2.9"
```

---

### Task 6: Сценарии подсистем (2.10, 2.11, 2.12, 2.13)

**Files:**
- Create: `demo/scenarios/2.10-export-ptz.mjs`
- Create: `demo/scenarios/2.11-discovery-domain.mjs`
- Create: `demo/scenarios/2.12-access.mjs`
- Create: `demo/scenarios/2.13-rules.mjs`
- Modify: `demo/test/scenarios-smoke.test.mjs`

**Interfaces:**
- Consumes: `demo/lib/scenario-runner.mjs`, `demo/lib/ui.mjs`, `demo/lib/stand.mjs` (`resetStand`, `configureFakeControl`, `restoreDomainName`)
- Produces: `{ meta, run }` для 2.10–2.13 с прямым запуском каждого файла.

- [ ] **Step 1: Extend `demo/test/scenarios-smoke.test.mjs` with 2.10–2.13**

Добавить импорты `2.10`–`2.13` и проверку `meta.id`, `meta.title`, `typeof mod.run === 'function'`.

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test demo/test/scenarios-smoke.test.mjs`
Expected: FAIL with module not found

- [ ] **Step 3: Implement scenarios 2.10–2.13**

- **2.10 (`Выгрузка, архив и PTZ`, `resetBefore: true`, `resetAfter: false`):** раздел `Экспорт` → новая выгрузка (поля времени заполнять через `fillLateInput` по одному с `Enter` + `blur`; на `stand`: `Главный вход` за 5 мин с явным таймаутом ожидания `готово` ≥ 60 с; на `fake`: две камеры + пароль + `готово`); на `stand` также открыть вкладку `Архив` и `PTZ` у `Камера 6 (TestDevice)` (поворот, пресет, удаление пресета).
- **2.11 (`Поиск устройств в сети и домен`, `resetBefore: true`, `resetAfter: true`):**
  - на `fake`: прочитать `network` из `tests/acceptance/ownset/p31.json`, вызвать `resetStand(opts.backendUrl, { network })` и `configureFakeControl(opts.fakeControlUrl, { toolMs: 4000 })`, перезагрузить консоль; выполнить переименование домена (шаг 4 отчёта), затем вкладка `В сети`, добавление `192.0.2.21` (с подтверждением предупреждения `Добавить 1`) и тест `Остановить поиск`;
  - на `stand`: переименование домена в карточке домена и немедленный возврат имени `Центральный`; «Остановить поиск» на стенде не нажимается (З3-3);
  - на обеих целях: обёрнуто в `try ... finally { await restoreDomainName(opts.backendUrl, profile.domainName); }`, чтобы ПС-9 не оставлял домен переименованным при падении сценария.
- **2.12 (`Права и пользователи`, `resetBefore: true`, `resetAfter: true`):** раздел `Права`, проверка дерева ролей/пользователей, создание или правка черновика роли и применение; при `target === 'fake'` шаги `actAs: 'guard1'` и `actAs: 'chief.guard'` обёрнуты в `try ... finally { await resetStand(opts.backendUrl); }`, после каждого `resetStand(..., { actAs })` обязательно выполняется `await page.reload()` и ожидание готовности консоли (`window.appReady`), чтобы WebUI перечитал `/me` и показал `Нет прав на это действие`.
- **2.13 (`Правила`, `resetBefore: true`, `resetAfter: true`):** раздел `Автоматизация`, показ фильтров (`Все 7`, `Работают 5`, `Выключены 2`), карточка `Охрана входа ночью`, создание нового правила `Вручную` (шаблон `Движение — запись` не брать), `Запустить сейчас` у `Открыть шлагбаум`, кнопка `Проверить все правила`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node --test demo/test/scenarios-smoke.test.mjs`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add demo/scenarios/2.10-*.mjs demo/scenarios/2.11-*.mjs demo/scenarios/2.12-*.mjs demo/scenarios/2.13-*.mjs demo/test/scenarios-smoke.test.mjs
git commit -m "feat(demo): implement scenarios 2.10 through 2.13"
```

---

### Task 7: Единый тур `demo/tour.mjs`, документация `demo/README.md` и установка Playwright

**Files:**
- Create: `demo/tour.mjs`
- Create: `demo/README.md`
- Test: `demo/test/tour.test.mjs`

**Interfaces:**
- Consumes: `demo/lib/config.mjs`, `demo/lib/stand.mjs`, `demo/lib/browser.mjs`, все модули `demo/scenarios/*.mjs`
- Produces: CLI `node demo/tour.mjs` с флагами `--list`, `--scenario <id[,id2...]|all>`, `--target stand|fake`, `--base-url <url>`, `--backend-url <url>`, `--fake-control-url <url>`, `--pause`, `--slow-mo <ms>`, `--headless`, `--record <dir>`, `--manage-stand`.

- [ ] **Step 1: Write the failing test**

```js
// demo/test/tour.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { resolveScenarios } from '../tour.mjs';

const tourScript = fileURLToPath(new URL('../tour.mjs', import.meta.url));

test('resolveScenarios returns all 13 scenarios for "all"', () => {
  const list = resolveScenarios('all');
  assert.equal(list.length, 13);
  assert.equal(list[0].meta.id, '2.1');
  assert.equal(list[12].meta.id, '2.13');
});

test('resolveScenarios filters comma-separated ids and rejects unknown id', () => {
  const list = resolveScenarios('2.1,2.5');
  assert.deepEqual(list.map((s) => s.meta.id), ['2.1', '2.5']);
  assert.throws(() => resolveScenarios('2.99'), /2\.99/);
});

test('tour.mjs --list prints scenarios and exits 0', () => {
  const out = execFileSync('node', [tourScript, '--list'], { encoding: 'utf8' });
  assert.match(out, /2\.1\b/);
  assert.match(out, /2\.13\b/);
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node --test demo/test/tour.test.mjs`
Expected: FAIL with module not found `demo/tour.mjs`

- [ ] **Step 3: Implement `demo/tour.mjs`, `demo/README.md`, and install Playwright**

1. Реализовать `demo/tour.mjs`:
   - реестр всех 13 сценариев в порядке `2.1`…`2.13`;
   - `--list` выводит таблицу ID, названия и пометки совместимости (`stand` / `fake`);
   - перед запуском: если `--manage-stand`, поднимает `startManagedStand(repoRoot, opts.target, opts)` (`demo_С_stand.sh` для `stand`, `scripts/run2.sh` для `fake`) и гарантирует `stop()` по `SIGINT`/`SIGTERM`/завершению; иначе проверяет `waitForHttpReady(opts.baseUrl)` и `waitForHttpReady(opts.backendUrl + '/ready')`;
   - для каждого выбранного сценария: по флагам `meta.resetBefore` / `meta.resetAfter` выполняет `resetStand` + `restoreDomainName`, открывает браузер (с `recordVideo` при `--record`), выполняет `scenario.run(ctx)`, закрывает контекст и печатает все пути к сохранённым видеофайлам `string[]` (если записывалось); между сценариями при `--pause` ждёт Enter.
2. Написать `demo/README.md` с командами установки (`cd demo && npm install`), примерами запуска всех и отдельных сценариев как из корня репозитория (`node demo/tour.mjs --scenario 2.1`, `node demo/scenarios/2.1-start-tree.mjs`), так и из папки `demo/` (`node tour.mjs --scenario 2.1`, `node scenarios/2.1-start-tree.mjs`, `npm run tour`), и описанием флагов `--pause`, `--record`, `--target`, `--manage-stand`.
3. Установить зависимость в `demo/`: `npm --prefix demo install`.

- [ ] **Step 4: Run all unit tests in `demo/`**

Run: `npm --prefix demo test`
Expected: PASS (все тесты `config.test.mjs`, `stand.test.mjs`, `ui.test.mjs`, `scenarios-smoke.test.mjs`, `tour.test.mjs` проходят; `git status` не содержит `demo/node_modules`).

- [ ] **Step 5: Commit**

```bash
git add demo/tour.mjs demo/README.md demo/test/tour.test.mjs demo/package-lock.json
git commit -m "feat(demo): add unified interactive tour runner and documentation"
```

---

### Task 8: Живая проверка тура на стенде NGP (2.1–2.13)

**Files:**
- No code changes expected unless selectors need adjustment after live run.

- [ ] **Step 1: Проверить доступность стенда или запустить через `--manage-stand`**

Run: `node demo/tour.mjs --scenario 2.1 --manage-stand --record demo/.artifacts/video`
Expected: `demo_С_stand.sh` поднимается, Chrome открывает `http://127.0.0.1:8000`, сценарий 2.1 проходит без ошибок, в `demo/.artifacts/video/2.1/` появляется `.webm`-файл.

- [ ] **Step 2: Прогнать ключевые сценарии на живом стенде (`2.1`…`2.13`) и сбросить стенд**

Run: `node demo/tour.mjs --scenario all --manage-stand`
Expected: все 13 сценариев проходят с учётом ограничений стенда (раздел 2.15), после прогона имя домена возвращено в `Центральный`, стенд сброшен.

- [ ] **Step 3: Зафиксировать правки локаторов (если потребовались в живом прогоне)**

Run: `npm --prefix demo test`
Expected: PASS
