#!/usr/bin/env node
/* Число тестов API consolem по файлам — так, как их регистрирует tests/harness.js при загрузке страницы.
   Загружает в Node те же скрипты, что tests/api.html (только чтение, ничего не запускает), подменяет
   ApiTest.test до загрузки наборов и собирает имя теста, файл и needs. Тесты, порождённые циклом,
   учитываются: считается каждый вызов test().
   Для профиля (fixture) отмечает тесты, которым не хватает операций или features из capabilities набора
   (needs без kind:/type:/implements:/cap: — их решает GET /kinds во время прогона).

   Запуск из корня репозитория:
     node notes/14-работа/count_tests.mjs [../consolem] [demo|one-domain]
   Пишет notes/14-работа/tests-registry-<fixture>.json и печатает сводку. */
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = path.resolve(process.argv[2] || "../consolem");
const FIXTURE = process.argv[3] || "demo";

const page = fs.readFileSync(path.join(REPO, "tests/api.html"), "utf8");
const scripts = [...page.matchAll(/<script src="([^"]+)"><\/script>/g)].map((m) => m[1]);

const ctx = {
  console,
  setTimeout,
  clearTimeout,
  setInterval: () => 0,
  URLSearchParams,
  location: { search: `?fixture=${FIXTURE}`, protocol: "file:", href: "file:///x/tests/api.html" },
  document: { currentScript: null, scripts: [], documentElement: { dataset: {} }, getElementById: () => ({}) },
  navigator: {},
  fetch: () => Promise.reject(new Error("нет сети")),
};
ctx.window = ctx;
ctx.globalThis = ctx;
vm.createContext(ctx);

const registry = [];
for (const src of scripts) {
  const file = path.resolve(path.join(REPO, "tests"), src);
  const name = path.basename(src);
  if (/^api-.+\.js$/.test(name) && !registry.wrapped) {
    const orig = ctx.ApiTest.test;
    ctx.ApiTest.test = (title, fn, opts) => {
      registry.push({ file: ctx.document.currentScript.getAttribute("src").replace(/\.js$/, ""), name: title, needs: (opts && opts.needs) || [] });
      return orig(title, fn, opts);
    };
    registry.wrapped = true;
  }
  ctx.document.currentScript = { getAttribute: () => name };
  vm.runInContext(fs.readFileSync(file, "utf8"), ctx, { filename: file });
}

const fx = ctx.CONSOLEM_FIXTURES[FIXTURE];
const caps = fx.reference && fx.reference.capabilities;
const runtimeNeed = /^(kind|type|implements|cap|under|class|action):/;
const lacking = (t) => t.needs.filter((n) => {
  if (n === "clock" || runtimeNeed.test(n)) return false;
  if (n.startsWith("feature:")) return !caps.features.includes(n.slice(8));
  return !caps.operations.includes(n);
});

const byFile = {};
for (const t of registry) {
  const f = (byFile[t.file] ||= { tests: 0, skipByCaps: 0, needsClock: 0, needsRuntime: 0 });
  f.tests += 1;
  if (lacking(t).length) f.skipByCaps += 1;
  if (t.needs.includes("clock")) f.needsClock += 1;
  if (t.needs.some((n) => runtimeNeed.test(n))) f.needsRuntime += 1;
}
const out = { repo: REPO, fixture: FIXTURE, capabilities: { operations: caps.operations.length, features: caps.features }, total: registry.length, byFile, tests: registry.map((t) => ({ ...t, lacking: lacking(t) })) };
fs.writeFileSync(path.join(HERE, `tests-registry-${FIXTURE}.json`), JSON.stringify(out, null, 2) + "\n");

console.log(`набор ${FIXTURE}: операций в capabilities ${caps.operations.length}, features ${caps.features.length}`);
console.log("файл | тестов | пропуск по capabilities | needs clock | needs по GET /kinds");
for (const [f, s] of Object.entries(byFile)) console.log(`${f} | ${s.tests} | ${s.skipByCaps} | ${s.needsClock} | ${s.needsRuntime}`);
console.log(`всего тестов ${registry.length}, пропуск по capabilities ${Object.values(byFile).reduce((a, s) => a + s.skipByCaps, 0)}`);
