#!/usr/bin/env python3
"""Т6 доводки 0.11.1: самопроверка заметки docs/dev-notes/контракт-пин-c7fa9de-fail.md.

Для каждой строки таблицы заметки проверяет:
  * тест consolem: в ../consolem/tests/<файл>:<строка> есть начало названия теста;
  * статус бакенда в отчёте после Р2а (accept-3.3-c7fa9de.r2a.report.txt) и статус базы c7fa9de;
  * каждая ссылка «путь:строка — подстрока» причины: подстрока есть в строке файла (или в окне ±2).
Печатает таблицу, счётчики исходов и число проверенных ссылок. Ненулевой код — если что-то не сошлось.

Запуск из корня репозитория:
  python3 docs/dev-notes/работа/pin_c7fa9de_t6_fail.py
"""
import collections
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, "tests/acceptance")
import run  # noqa: E402

W = Path("docs/dev-notes/работа")
REPORT = W / "accept-3.3-c7fa9de.r2a.report.txt"
BASES = {"3.3": W / "simulate_caps.p33-plan.c7fa9de.out.txt", "0.2": W / "simulate_caps.p02b.c7fa9de.out.txt"}
C = Path("../consolem")
# Ревизия бакенда, на которой снята заметка (раздел 1): ссылки на код бакенда сверяются с ней,
# а не с рабочим деревом — исправления Т10, К2 и др. сдвигают строки.
BACKEND_REV = "40c716e"

# (№, список, название — начало, тест consolem, база, исход, кластер, ссылки причины [(путь, строка, подстрока)])
ROWS = [
    ("Р1", "А", "Прогрев: чтения индекса", "tests/api-read.js:75", "3.3", "исправление", "Т10",
     [("internal/httpapi/routes.go", 164, "CodeTestSupportOff"), ("internal/httpapi/testsupport.go", 82, "return map[string]http.Handler")]),
    ("Р2", "А", "Частичный ответ: unavailable", "tests/api-read.js:96", "3.3", "исправление", "Т10",
     [("internal/httpapi/routes.go", 164, "CodeTestSupportOff")]),
    ("Р3", "А", "Стенд: act-as", "tests/api-read.js:122", "3.3", "исправление", "Т13",
     [("internal/httpapi/routes.go", 164, "CodeTestSupportOff")]),
    ("Р4", "А", "Своя стопка отмены:", "tests/api-hardware.js:654", "3.3", "исправление", "Т13", []),
    ("Р5", "А", "Чужая операция: cancel", "tests/api-hardware.js:691", "3.3", "исправление", "Т13", []),
    ("Р6", "А", "Операция: «Отменить» после правки системы (device.lost)", "tests/api-hardware.js:497", "3.3", "исправление", "К2",
     [("internal/httpapi/testsupport.go", 130, "device.signal"), ("../consolem/api/server.js", 6611, "device.lost"),
      ("../consolem/api/server.js", 1389, "recordDetectorIds"), ("internal/unitver/cleanup.go", 20, "recordDetectorIds"),
      ("internal/opstep/deletion.go", 501, "PrepareCleanup"),
      ("../consolem/tests/api-hardware.js", 479, "device.lost")]),
    ("Р7", "А", "Стенд: устройство потеряло и вернуло связь", "tests/api-read.js:363", "0.2", "known_fail", "Т8",
     [("tests/acceptance/manifest.yaml", 332, "В-26"), ("../consolem/tests/api-read.js", 372, "auth")]),
    ("Р8", "А", "Шаги правил (0.57.0)", "tests/api-bulk.js:117", "3.3", "исправление", "К3",
     [("internal/httpapi/operations.go", 132, "DisallowUnknownFields"), ("../consolem/api/openapi.json", 11428, "отказ шага NOT_SUPPORTED")]),
    ("Р9", "А", "Действие системы (0.54.0)", "tests/api-automation.js:174", "3.3", "known_fail", "Р-5",
     [("internal/rulecomp/catalog.go", 118, "сужает"), ("internal/rulecomp/catalog.go", 120, "Добавить")]),
    ("Р10", "А", "Шаг check (0.64.0)", "tests/api-automation.js:879", "3.3", "known_fail", "Р-5",
     [("internal/rulecomp/catalog.go", 121, "П-33-3"), ("../consolem/tests/api-automation.js", 882, "ruleChecks")]),
    ("Р11", "А", "Политика входа (0.59.0): двухфакторная", "tests/api-access.js:655", "3.3", "исправление", "Т5/Р-2",
     [("internal/access/policy.go", 176, "admins"), ("internal/access/policy.go", 204, "notSupportedField(\"twoFactor\")")]),
    ("Р12", "А", "Долгая команда вида (0.72.0)", "tests/api-units.js:1264", "3.3", "known_fail", "Р-5",
     [("internal/httpapi/testsupport.go", 93, "testPutKind"), ("internal/httpapi/units_write.go", 1320, "actionOperation(session, target, action, params, false)"),
      ("internal/httpapi/units_write.go", 1336, "http.StatusOK"), ("../consolem/tests/api-units.js", 1272, "fixturePatch: { kinds")]),
    ("С1", "Т9", "Групповое удаление: устройства, папка, том", "tests/api-bulk.js:16", "3.3", "known_fail", "Р-5",
     [("internal/opstep/deletion.go", 411, "LAST_VOLUME"), ("../consolem/api/openapi.json", 12290, "последний том"),
      ("../consolem/tests/api-bulk.js", 21, "delVolume")]),
    ("С2", "Т9", "Групповое удаление: хранилище", "tests/api-bulk.js:35", "3.3", "исправление", "К4",
     [("../consolem/tests/api-bulk.js", 41, "archiveId, null"), ("internal/index/versions.go", 124, "primary != \"\"")]),
    ("С3", "Т9", "Операция: «Отменить» после чужой правки того же поля", "tests/api-hardware.js:483", "3.3", "исправление", "Т13",
     [("../consolem/tests/api-hardware.js", 488, "actAs")]),
    ("С4", "Т9", "Операция: папку, в которую ещё не выполненный шаг", "tests/api-hardware.js:375", "3.3", "исправление", "К5",
     [("internal/httpapi/operations.go", 209, "item.Request.UID")]),
    ("С5", "Т9", "Операция: план карточки сервера и домена", "tests/api-domains.js:463", "3.3", "known_fail", "Т8",
     [("internal/kinds/kinds.go", 33, "var writable")]),
    ("С6", "Т9", "Операция: план карточки — шаги по одному", "tests/api-hardware.js:198", "3.3", "known_fail", "Т8",
     [("internal/unitpatch/record.go", 121, "default:"), ("docs/plans/2.1-архивы-и-выгрузки.md", 412, "К-43")]),
    ("С7", "Т9", "Операция: пока идёт, её объекты не меняются", "tests/api-hardware.js:354", "3.3", "вопрос", "Р-5",
     [("../consolem/api/server.js", 2584, "stepMs"), ("../consolem/tests/api-hardware.js", 368, "при любых часах"),
      ("internal/unitver/store.go", 58, "3 * time.Second"), ("internal/httpapi/patch.go", 288, "BusyWait")]),
    ("С8", "Т9", "Операция: правка другого поля откату не мешает", "tests/api-hardware.js:508", "3.3", "исправление", "К2",
     [("../consolem/tests/api-hardware.js", 513, "lost(env")]),
    ("С9", "Т9", "Откат: удаление хранилища", "tests/api-storage.js:339", "3.3", "known_fail", "Т8",
     [("internal/httpapi/units_write.go", 1233, "NGP не форматирует object-том")]),
    ("С10", "Т9", "Повтор: чужая правка поля", "tests/api-hardware.js:713", "3.3", "исправление", "К2",
     [("../consolem/tests/api-hardware.js", 718, "lost(env")]),
    ("С11", "Т9", "Серверы: принять в домен и исключить", "tests/api-domains.js:183", "3.3", "known_fail", "Т8",
     [("docs/dev-notes/ngp-ответы-1.3.md", 698, "fingerprint"), ("../consolem/tests/api-domains.js", 194, "FINGERPRINT_MISMATCH")]),
    ("С12", "Т9", "Том: удалить — 204", "tests/api-storage.js:140", "3.3", "known_fail", "Р-5",
     [("internal/opstep/deletion.go", 411, "LAST_VOLUME"), ("../consolem/tests/api-storage.js", 142, "FX.volumes[0]")]),
    ("С13", "Т9", "Устройство: null убирает поле", "tests/api-hardware.js:186", "3.3", "known_fail", "Т8",
     [("docs/dev-notes/компромиссы.md", 356, "Б1-2")]),
    ("С14", "Т9", "Хранилище: удалить — тома удалены", "tests/api-storage.js:148", "3.3", "known_fail", "Т8",
     [("../consolem/tests/api-storage.js", 154, "recordMode: \"motion\""), ("internal/unitpatch/record.go", 121, "default:")]),
]


def status(report, prefix):
    for name, value in report.items():
        if name.startswith(prefix) or prefix in name:
            return value
    return None


def read_lines(path):
    if str(path).startswith("../"):
        return Path(path).read_text(encoding="utf-8").splitlines()
    out = subprocess.run(["git", "show", f"{BACKEND_REV}:{path}"], capture_output=True, text=True, check=True)
    return out.stdout.splitlines()


def has_line(path, line, needle):
    lines = read_lines(path)
    window = lines[max(0, line - 3):line + 2]
    return any(needle in text for text in window), needle in lines[line - 1] if line <= len(lines) else False


def main():
    rev = subprocess.run(["git", "-C", str(C), "rev-parse", "--short=8", "HEAD"], capture_output=True, text=True).stdout.strip()
    print(f"consolem {rev}; отчёт {REPORT.name}")
    report = run.parse_report(REPORT.read_text(encoding="utf-8"))
    bases = {k: run.parse_report(v.read_text(encoding="utf-8")) for k, v in BASES.items()}
    bad, refs, exact, near_ok = 0, 0, 0, 0
    outcomes = collections.Counter()
    for no, lst, name, test, base_id, outcome, cluster, cites in ROWS:
        path, line = test.rsplit(":", 1)
        ok_test, _ = has_line(C / path, int(line), name[:40])
        got, ref = status(report, name), status(bases[base_id], name)
        cite_ok = []
        for cpath, cline, needle in cites:
            near, at = has_line(cpath, cline, needle)
            refs += 1
            exact += at
            near_ok += near
            cite_ok.append(near)
        fine = ok_test and got == "FAIL" and all(cite_ok)
        bad += not fine
        outcomes[outcome] += 1
        print(f"{'ok ' if fine else 'ОШИБКА'} {no:4} {lst:3} бакенд {got} база[{base_id}] {ref}  тест {'ok' if ok_test else 'НЕТ'}"
              f"  ссылки {sum(cite_ok)}/{len(cite_ok)}  {outcome} ({cluster})  {name}")
    lists = collections.Counter(r[1] for r in ROWS)
    print(f"\nстрок: {len(ROWS)} (А — {lists['А']}, Т9 — {lists['Т9']}); исходы: " +
          ", ".join(f"{k} {v}" for k, v in sorted(outcomes.items())))
    clusters = collections.Counter(r[6] for r in ROWS)
    print("по задачам и кластерам: " + ", ".join(f"{k} {v}" for k, v in sorted(clusters.items())))
    print(f"ссылок причин: {refs}, найдены в окне ±2: {near_ok}, точно на строке: {exact}")
    print(f"несошедшихся строк: {bad}")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
