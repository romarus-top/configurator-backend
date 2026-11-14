// Порядок FX.devices и hiddenIds теста «Объекты: один член…» (../consolem/tests/api-pages.js:180-196).
// Читает ../consolem только на чтение, пишет в stdout. Запуск из корня репозитория:
//   node docs/dev-notes/работа/plan_p01_fx_order.js
const path = require("path");
const C = path.resolve(__dirname, "../../../../consolem");
global.window = global; global.self = global; global.location = { search: "" };
for (const f of ["api/kinds.js", "api/units.js", "api/profiles.js", "api/rule-engine.js", "api/server.js"]) require(path.join(C, f));
const FX = window.ConsolemServer.legacyFixture(require(path.join(C, "api/fixtures/one-domain.json")));
const hid = FX.folders.find((f) => f.deviceIds.length > 2);
const hidden = hid.deviceIds.slice(0, 2);
const first3 = FX.devices.slice(0, 3).map((d) => d.id);
console.log("FX.devices[0..2]:", first3.join(", "));
console.log("hiddenIds (папка «" + hid.name + "»):", hidden.join(", "));
console.log("пересечение ids теста и hiddenIds:", first3.filter((x) => hidden.includes(x)).length);
console.log("serverId теста:", FX.devices.find((d) => d.serverId && !d.parentId).serverId);
