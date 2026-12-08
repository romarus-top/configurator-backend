#!/usr/bin/env python3
import argparse
import copy
import http.server
import importlib
import json
import re
import shutil
import os
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

try:
    import yaml
except ModuleNotFoundError:
    yaml = None


ACCEPTANCE_DIR = Path(__file__).resolve().parent
ROOT = ACCEPTANCE_DIR.parents[1]
CONSOLEM = ROOT.parent / "consolem"
ACCEPTED_STATES = {"accepted-fake", "confirmed-stand"}
PAGE = "tests/api.html?fixture=one-domain&clock=real"
PAGE_QUERY = PAGE.split("?", 1)[1]
HARNESS_TAG = '<script src="harness.js"></script>'

# З-3 (docs/dev-notes/заглушки.md). Проверка consolem закрывает свой поток вызовом stop() в конце,
# а не в finally (../consolem/tests/api-pages.js:475-492). Проверка, упавшая на неподдержанной
# операции, оставляет EventSource открытым; шесть открытых потоков исчерпывают соединения Chrome
# к одному хосту по HTTP/1.1, и следующий fetch страницы ждёт бесконечно. Обёртка закрывает потоки
# проверки после неё. Сами проверки и их порядок не меняются. Запрос владельцу контракта —
# api/requests/2026-11-14-234408Z-ngp-stream-stop-in-finally-request.md.
# Файлы с ApiTest.prefixLayers (api-devices.js, api-domains.js …) получают test из замыкания
# harness.js (../consolem/tests/harness.js:240-246), мимо ApiTest.test, поэтому обёртка ставится и на
# prefixLayers. Без этого прогон ownset 3.1 висел: проверки поиска api-devices.js падали до stop().
STREAM_GUARD = """<script>
(function () {
  var subscribe = ApiTest.subscribeForTest, test = ApiTest.test, prefixLayers = ApiTest.prefixLayers, current = null;
  ApiTest.subscribeForTest = function () {
    var stop = subscribe.apply(this, arguments);
    if (current) current.push(stop);
    return stop;
  };
  function guarded(fn) {
    return async function () {
      var mine = [];
      current = mine;
      try {
        return await fn.apply(this, arguments);
      } finally {
        current = null;
        mine.forEach(function (stop) { try { stop(); } catch (e) {} });
      }
    };
  }
  ApiTest.test = function (name, fn, opts) {
    return test.call(this, name, guarded(fn), opts);
  };
  ApiTest.prefixLayers = function (table) {
    var inner = prefixLayers.call(this, table);
    return function (name, fn, opts) {
      return inner(name, guarded(fn), opts);
    };
  };
})();
</script>"""


class Refusal(Exception):
    pass


# Слой теста в строке отчёта (consolem с 0.24.0, tests/harness.js: mark): «PASS  [механизм] имя».
# Манифест называет тесты без слоя, поэтому слой снимается.
LAYER_PREFIX = re.compile(r"^\[[^\]]+\] ")


def parse_report(text):
    report = {}
    for line in text.splitlines():
        for status in ("PASS", "FAIL", "SKIP"):
            prefix = status + "  "
            if line.startswith(prefix) and line[len(prefix):]:
                name = LAYER_PREFIX.sub("", line[len(prefix):], count=1)
                if name:
                    report[name] = status
                break
    return report


def status_of(report, name):
    if name in report:
        return report[name]
    prefix = name + " — "
    for report_name, status in report.items():
        if report_name.startswith(prefix):
            return status
    return None


def _matches_name(report_name, name):
    return report_name == name or report_name.startswith(name + " — ")


def _test_name(value):
    if isinstance(value, dict):
        return value["test"]
    return value


def _passed_names(report, manifest):
    known_names = [
        _test_name(value)
        for item in manifest.get("prototypes", [])
        for field in ("required", "allowed_skip", "known_fail", "forbidden_fail")
        for value in item.get(field, [])
    ]
    names = []
    for report_name, status in report.items():
        if status != "PASS":
            continue
        matches = [name for name in known_names if _matches_name(report_name, name)]
        if matches:
            names.append(max(matches, key=len))
        else:
            names.append(report_name)
            print(
                f"Предупреждение: не удалось сопоставить строку PASS с именем из манифеста: "
                f"{report_name}",
                file=sys.stderr,
            )
    return sorted(set(names))


def _prototype_index(manifest, prototype):
    for index, item in enumerate(manifest.get("prototypes", [])):
        if str(item.get("id")) == str(prototype):
            return index
    raise ValueError(f"прототип {prototype} отсутствует в манифесте")


def _accepted_before(manifest, prototype):
    index = _prototype_index(manifest, prototype)
    return [
        item for item in manifest["prototypes"][:index]
        if item.get("state") in ACCEPTED_STATES
    ]


def _baseline_status(baseline, report_name):
    status = status_of(baseline, report_name)
    if status is not None:
        return status
    for baseline_name, baseline_status in baseline.items():
        if _matches_name(report_name, baseline_name):
            return baseline_status
    return None


def evaluate(manifest, prototype, report, baseline, passed_before, summary, target="fake"):
    errors = []
    current = manifest["prototypes"][_prototype_index(manifest, prototype)]
    accepted_before = _accepted_before(manifest, prototype)
    stand_known_fail = current.get("stand_known_fail", []) if target == "stand" else []

    required = []
    for item in accepted_before + [current]:
        required.extend(item.get("required", []))
    allowed_skip = [_test_name(value) for value in current.get("allowed_skip", [])]
    for name in required + list(passed_before):
        status = status_of(report, name)
        is_required = any(_matches_name(name, _test_name(value)) for value in required)
        is_allowed_skip = any(_matches_name(name, allowed) for allowed in allowed_skip)
        is_stand_override = any(
            value.get("overrides_required") is True and _matches_name(name, value["test"])
            for value in stand_known_fail
        )
        if status == "SKIP" and is_allowed_skip and not is_required:
            continue
        if status != "PASS" and not (status == "FAIL" and is_stand_override):
            errors.append(f"обязательный или принятый раньше тест {name!r}: {status or 'нет строки'}")

    for value in current.get("forbidden_fail", []):
        name = _test_name(value)
        if status_of(report, name) == "FAIL":
            errors.append(f"запрещённая строка FAIL: {name}")

    known_fail = [_test_name(value) for value in current.get("known_fail", [])]
    known_fail += [_test_name(value) for value in stand_known_fail]
    for name, status in report.items():
        if status != "FAIL" or any(_matches_name(name, known) for known in known_fail):
            continue
        if _baseline_status(baseline, name) == "PASS":
            errors.append(f"хуже эталона: {name}")

    current_caps = current.get("capabilities", {})
    for item in accepted_before:
        for kind, values in item.get("capabilities", {}).items():
            actual = set(current_caps.get(kind, []))
            for value in values:
                if value not in actual:
                    errors.append(f"capabilities.{kind}: пропало {value}")

    if summary is not None:
        by_instance = summary.get("byInstance", {})
        served = sum(by_instance.values())
        for instance in ("A", "B"):
            count = by_instance.get(instance, 0)
            if served <= 0 or count / served < 0.30:
                share = 100 * count / served if served > 0 else 0
                errors.append(f"чередователь: экземпляр {instance} обслужил {share:.1f}%, нужно не меньше 30%")
        if summary.get("restartAtSeq") is None:
            errors.append("чередователь: restartAtSeq не задан")
        if summary.get("bAfterRestart", 0) <= 0:
            errors.append("чередователь: bAfterRestart должен быть больше 0")
        if summary.get("badGateway") != 0:
            errors.append("чередователь: badGateway должен быть равен 0")
        max_header_ms = summary.get("maxHeaderMs")
        # На стенде предела нет: настоящий драйвер отвечает дольше 5 с (В-1 С-ЧТЕН, 2026-11-24).
        if target != "stand" and (max_header_ms is None or max_header_ms >= 5000):
            errors.append("чередователь: maxHeaderMs должен быть меньше 5000")
        if summary.get("restartFailed"):
            errors.append("чередователь: restartFailed == true")

    return errors


def merge_patch(target, patch):
    """JSON Merge Patch (RFC 7396), как LoadFixture поддельного NGP; исходник не меняется."""
    if not isinstance(patch, dict):
        return copy.deepcopy(patch)
    result = copy.deepcopy(target) if isinstance(target, dict) else {}
    for key, value in patch.items():
        if value is None:
            result.pop(key, None)
        else:
            result[key] = merge_patch(result.get(key), value)
    return result


# Дополнительный прогон (план 3.1, раздел 4.4, В-121): те же тесты consolem на своём наборе.
# Копия: api — с набором one-domain после наложения, tests — побайтово
# (docs/dev-notes/контракт-с-стенд.md, раздел 5). Харнесс берёт набор по имени из
# window.CONSOLEM_FIXTURES (../consolem/tests/harness.js:19-25), поэтому собранный fixture.js
# не правится, а получает в конце строку с заменой one-domain.
EXTRA_FIXTURE = "one-domain"


def build_extra_copy(api, tests, patch_path, out_dir):
    """Собирает out_dir/api и out_dir/tests; возвращает (api, tests) копии."""
    api, tests, out_dir = Path(api), Path(tests), Path(out_dir)
    patch = json.loads(Path(patch_path).read_text(encoding="utf-8"))
    if out_dir.exists():
        shutil.rmtree(out_dir)
    out_api, out_tests = out_dir / "api", out_dir / "tests"
    shutil.copytree(tests, out_tests)
    shutil.copytree(api, out_api)
    source = api / "fixtures" / f"{EXTRA_FIXTURE}.json"
    fixture = merge_patch(json.loads(source.read_text(encoding="utf-8")), patch)
    text = json.dumps(fixture, ensure_ascii=False)
    (out_api / "fixtures" / f"{EXTRA_FIXTURE}.json").write_text(text + "\n", encoding="utf-8")
    script = (api / "fixture.js").read_text(encoding="utf-8")
    if not script.endswith("\n"):
        script += "\n"
    script += f'window.CONSOLEM_FIXTURES["{EXTRA_FIXTURE}"]={text};\n'
    (out_api / "fixture.js").write_text(script, encoding="utf-8")
    return out_api, out_tests


def extra_runs(manifest, prototype):
    current = manifest["prototypes"][_prototype_index(manifest, prototype)]
    return list(current.get("extra_runs", []))


def extra_run(manifest, prototype, name):
    for item in extra_runs(manifest, prototype):
        if item.get("name") == name:
            return item
    raise Refusal(f"у прототипа {prototype} нет дополнительного прогона {name!r}")


def extra_errors(extra, report):
    """Дополнительный прогон проверяет только свои required: набор другой, эталон и храповик к нему не применимы."""
    errors = []
    for value in extra.get("required", []):
        name = _test_name(value)
        status = status_of(report, name)
        if status != "PASS":
            errors.append(f"{extra['name']}: обязательный тест {name!r}: {status or 'нет строки'}")
    return errors


def required_scenarios(manifest, prototype):
    """Пакеты сценариев (make scenarios) текущего прототипа и принятых раньше, без повторов."""
    current = manifest["prototypes"][_prototype_index(manifest, prototype)]
    out = []
    for item in _accepted_before(manifest, prototype) + [current]:
        for path in item.get("scenarios", []):
            if path not in out:
                out.append(path)
    return out


def scenario_errors(manifest, prototype, result, target="fake"):
    """Ошибки приёмки по итогу сценариев: result — pass, fail или None (не запускались)."""
    if target == "stand":
        return []
    paths = required_scenarios(manifest, prototype)
    if not paths or result == "pass":
        return []
    status = "FAIL" if result == "fail" else "не запускались (--scenarios)"
    return [f"сценарии {', '.join(paths)}: {status}"]


def missing_capabilities(declared, stand):
    """Возможности прототипа из манифеста, которых стенд не объявил в /reference."""
    errors = []
    for kind, values in (declared or {}).items():
        actual = set((stand or {}).get(kind, []))
        missing = [value for value in values if value not in actual]
        if missing:
            errors.append(f"стенд не объявил capabilities.{kind}: {', '.join(missing)}")
    return errors


# Длина 7 закреплена: пин манифеста — 7 знаков, а git удлиняет --short по числу объектов репозитория.
def consolem_commit():
    try:
        result = subprocess.run(
            ["git", "-C", str(CONSOLEM), "rev-parse", "--short=7", "HEAD"],
            check=True,
            capture_output=True,
            text=True,
        )
    except (OSError, subprocess.CalledProcessError) as error:
        raise Refusal(f"не удалось прочитать коммит consolem: {error}") from error
    return result.stdout.strip()


def _pin_commit(path):
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.startswith("commit="):
            return line.partition("=")[2].strip()
    raise Refusal(f"в {path} нет commit")


def _load_manifest(path):
    text = path.read_text(encoding="utf-8")
    if yaml is not None:
        return yaml.safe_load(text)
    return json.loads(text)


def _baseline_path(manifest, current, manifest_path):
    if "baseline" in current:
        baseline = current["baseline"]
    elif "baseline" in manifest:
        baseline = manifest["baseline"]
    else:
        raise Refusal(
            f"в {manifest_path} нет ключа baseline ни у прототипа "
            f"{current.get('id')}, ни на верхнем уровне"
        )
    return ROOT / baseline


def _load_check_stand(api, tests):
    tools = str(CONSOLEM / "tools")
    if tools not in sys.path:
        sys.path.insert(0, tools)
    argv = sys.argv
    sys.argv = [argv[0], "--api", str(api), "--tests", str(tests)]
    try:
        return importlib.import_module("check_stand")
    finally:
        sys.argv = argv


def stream_guard_html(tests, base):
    """Копия tests/api.html consolem с обёрткой З-3 и <base href> на каталог тестов по адресу base."""
    source = Path(tests) / "api.html"
    html = source.read_text(encoding="utf-8")
    if html.count(HARNESS_TAG) != 1 or html.count("<head>") != 1:
        raise Refusal(f"{source}: не найдены <head> и {HARNESS_TAG} — страница consolem изменилась, обёртку З-3 надо сверить")
    html = html.replace("<head>", '<head>\n<base href="' + base + '">', 1)
    return html.replace(HARNESS_TAG, HARNESS_TAG + "\n" + STREAM_GUARD, 1)


# С-К4 (К-4, вариант в): страница тестов открывается с HTTP-адреса на loopback, а не с диска.
# Тогда её Origin — http://127.0.0.1:<порт>, и бакенд с настоящим NGP не отражает Origin: null.
# check_stand.run_page открывает только file:// (../consolem/tools/check_stand.py:90), поэтому
# браузер запускается здесь с теми же ключами, кроме --allow-file-access-from-files.
PAGE_NAME = "__acceptance-api.html"


def serve_page(tests):
    """HTTP-сервер на 127.0.0.1: отдаёт каталог над tests и страницу PAGE_NAME; возвращает (сервер, адрес страницы)."""
    tests = Path(tests).resolve()
    root = tests.parent
    holder = {}

    class Handler(http.server.SimpleHTTPRequestHandler):
        def __init__(self, *args, **kwargs):
            super().__init__(*args, directory=str(root), **kwargs)

        def do_GET(self):
            if urllib.parse.urlsplit(self.path).path == "/" + PAGE_NAME:
                body = holder["html"].encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "text/html; charset=utf-8")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            super().do_GET()

        def log_message(self, *_args):
            pass

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    origin = f"http://127.0.0.1:{server.server_address[1]}"
    holder["html"] = stream_guard_html(tests, f"{origin}/{urllib.parse.quote(tests.name)}/")
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server, f"{origin}/{PAGE_NAME}"


def run_page(check_stand, page_url, stand, report):
    """Как check_stand.run_page, но страница — по адресу page_url, а не с диска."""
    srv, got, done = report
    got.clear()
    done.clear()
    to = f"http://127.0.0.1:{srv.server_address[1]}/report"
    params = {"api": stand, "report": to}
    # ACCEPT_ONLY — один тест по имени или файлу (?only=, ../consolem/tests/harness.js:378-395):
    # отладка строки без полного прогона; итог манифеста при этом не годится для приёмки.
    if os.environ.get("ACCEPT_ONLY"):
        params["only"] = os.environ["ACCEPT_ONLY"]
    query = urllib.parse.urlencode(params, safe=":/")
    url = f"{page_url}?{PAGE_QUERY}&{query}"
    profile = tempfile.mkdtemp(prefix="configurator-accept-")
    chrome = shutil.which("google-chrome") or shutil.which("chromium") or "google-chrome"
    browser = subprocess.Popen(
        [chrome, "--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run",
         f"--user-data-dir={profile}", "--window-size=1600,1000", "--remote-debugging-port=0", url],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    started = time.time()
    try:
        done.wait(check_stand.WAIT_SEC)
    finally:
        browser.kill()
        browser.wait()
        shutil.rmtree(profile, ignore_errors=True)
    if not got:
        return False, f"отчёт не пришёл за {check_stand.WAIT_SEC} с"
    text = got[-1].rstrip()
    lines = [line for line in text.splitlines() if not line.startswith("PASS")]
    fails = [line for line in lines[:-12] if line.startswith(("FAIL", "LAYER"))]
    return text.endswith("RESULT pass"), "\n".join(fails + lines[-12:]) + f"\n({time.time() - started:.0f} с)"


def _fetch_capabilities(stand):
    with urllib.request.urlopen(stand.rstrip("/") + "/reference", timeout=10) as response:
        body = json.load(response)
    capabilities = body.get("capabilities")
    if not isinstance(capabilities, dict):
        raise ValueError("GET /reference не вернул объект capabilities")
    return capabilities


def _report_path(prototype, explicit, target="fake", extra=None):
    if explicit:
        return Path(explicit)
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    folder = ACCEPTANCE_DIR / "reports"
    if target == "stand":
        folder = folder / "stand"
    name = f"{prototype}-{extra}" if extra else prototype
    return folder / f"{name}-{stamp}.txt"


def _read_stable_summary(path):
    deadline = time.monotonic() + 3
    previous_total = object()
    while True:
        summary = json.loads(path.read_text(encoding="utf-8"))
        total = summary.get("total")
        if total == previous_total:
            return summary
        previous_total = total
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return summary
        time.sleep(min(0.2, remaining))


def _print_summary(summary):
    if summary is None:
        return
    by_instance = summary.get("byInstance", {})
    served = sum(by_instance.values())
    for instance in ("A", "B"):
        count = by_instance.get(instance, 0)
        share = 100 * count / served if served else 0
        print(f"Чередователь: {instance} обслужил {count} запросов ({share:.1f}%)")
    print(f"Чередователь: restartAtSeq={summary.get('restartAtSeq')}")


def _parser():
    parser = argparse.ArgumentParser(description="Приёмка прототипа по манифесту ADR-004")
    parser.add_argument("--stand")
    parser.add_argument("--target", choices=["fake", "stand"], default="fake")
    parser.add_argument("--api", default=str(CONSOLEM / "api"))
    parser.add_argument("--tests", default=str(CONSOLEM / "tests"))
    parser.add_argument("--manifest", required=True)
    parser.add_argument("--prototype", required=True)
    parser.add_argument("--alternator-summary")
    parser.add_argument("--report-out")
    parser.add_argument("--write-passed", action="store_true")
    parser.add_argument("--scenarios", choices=["pass", "fail"],
                        help="итог make scenarios, прогнанных accept.sh на этом стенде")
    parser.add_argument("--print-scenarios", action="store_true",
                        help="напечатать пакеты сценариев прототипа и выйти")
    parser.add_argument("--print-extra-runs", action="store_true",
                        help="напечатать дополнительные прогоны прототипа (имя и наложение через TAB) и выйти")
    parser.add_argument("--extra-run",
                        help="дополнительный прогон прототипа на своём наборе (extra_runs манифеста)")
    return parser


def main(argv=None):
    parser = _parser()
    args = parser.parse_args(argv)
    if args.target == "stand" and args.scenarios:
        print("Отказ запуска: --scenarios недоступен с --target stand", file=sys.stderr)
        return 2
    if args.target == "stand" and args.write_passed:
        print("Отказ запуска: --write-passed недоступен с --target stand", file=sys.stderr)
        return 2
    if args.print_scenarios:
        try:
            manifest = _load_manifest(Path(args.manifest))
            for path in required_scenarios(manifest, args.prototype):
                print(path)
        except (OSError, ValueError, KeyError) as error:
            print(f"Отказ запуска: {error}", file=sys.stderr)
            return 2
        return 0
    if args.print_extra_runs:
        try:
            manifest = _load_manifest(Path(args.manifest))
            for item in extra_runs(manifest, args.prototype):
                print(f"{item['name']}\t{item['patch']}")
        except (OSError, ValueError, KeyError) as error:
            print(f"Отказ запуска: {error}", file=sys.stderr)
            return 2
        return 0
    if args.extra_run and (args.target == "stand" or args.write_passed or args.scenarios):
        # В-121: свой набор — только на поддельном NGP; храповик и сценарии — у основного прогона.
        print("Отказ запуска: --extra-run только с --target fake, без --write-passed и --scenarios",
              file=sys.stderr)
        return 2
    if not args.stand:
        parser.error("нужен --stand")
    tests = Path(args.tests).resolve()
    api = Path(args.api).resolve()
    if api != (tests.parent / "api").resolve():
        print(
            "Отказ запуска: --api должен быть каталогом ../api относительно --tests "
            f"(получено {api}, ожидается {tests.parent / 'api'})",
            file=sys.stderr,
        )
        return 2
    try:
        manifest = _load_manifest(Path(args.manifest))
        current = manifest["prototypes"][_prototype_index(manifest, args.prototype)]
        pins = manifest.get("pins", {})
        actual_commit = consolem_commit()
        if actual_commit != pins.get("consolem"):
            raise Refusal(f"consolem: коммит {actual_commit}, манифест требует {pins.get('consolem')}")
        if _pin_commit(ROOT / "api" / "PIN") != pins.get("consolem"):
            raise Refusal("api/PIN не совпадает с pins.consolem")
        if _pin_commit(ROOT / "proto" / "ngp" / "PIN") != pins.get("ngp"):
            raise Refusal("proto/ngp/PIN не совпадает с pins.ngp")
        if not (shutil.which("google-chrome") or shutil.which("chromium")):
            raise Refusal("не найден google-chrome или chromium")

        extra = None
        if args.extra_run:
            extra = extra_run(manifest, args.prototype, args.extra_run)
            api, tests = build_extra_copy(
                api, tests, ROOT / extra["patch"], ROOT / ".run" / "extra" / extra["name"])
        baseline_path = _baseline_path(manifest, current, args.manifest)
        baseline = parse_report(baseline_path.read_text(encoding="utf-8"))
        accepted_before = [] if extra else _accepted_before(manifest, args.prototype)
        passed_before = []
        for item in accepted_before:
            passed_path = ACCEPTANCE_DIR / f"passed-{item['id']}.txt"
            passed_before.extend(
                line for line in passed_path.read_text(encoding="utf-8").splitlines() if line
            )
        summary = None
        check_stand = _load_check_stand(api, tests)
        try:
            capabilities = _fetch_capabilities(args.stand)
        except (OSError, ValueError, json.JSONDecodeError) as error:
            raise Refusal(f"GET /reference: {error}") from error
        page_server, page = serve_page(tests)
    except KeyError as error:
        print(f"Отказ запуска: в {args.manifest} нет ключа {error.args[0]}", file=sys.stderr)
        return 2
    except (OSError, ValueError, Refusal, json.JSONDecodeError) as error:
        print(f"Отказ запуска: {error}", file=sys.stderr)
        return 2

    receiver = check_stand.receiver()
    try:
        _, short_report = run_page(check_stand, page, args.stand, receiver)
        full_report = receiver[1][-1].rstrip() if receiver[1] else short_report
    finally:
        receiver[0].shutdown()
        receiver[0].server_close()
        page_server.shutdown()
        page_server.server_close()

    report_path = _report_path(args.prototype, args.report_out, args.target, args.extra_run)
    report_path.parent.mkdir(parents=True, exist_ok=True)
    report_path.write_text(full_report + "\n", encoding="utf-8")
    print(full_report)
    print(f"Полный отчёт: {report_path}")

    try:
        if args.alternator_summary:
            summary_path = Path(args.alternator_summary)
            summary = _read_stable_summary(summary_path)
    except (OSError, ValueError, json.JSONDecodeError) as error:
        print(
            f"FAIL приёмки: не удалось прочитать {summary_path}: {error}",
            file=sys.stderr,
        )
        return 1

    report = parse_report(full_report)
    if extra is not None:
        errors = [] if receiver[1] else ["страница не прислала полный отчёт"]
        errors.extend(extra_errors(extra, report))
        for error in errors:
            print(f"FAIL приёмки: {error}")
        if errors:
            return 1
        print(f"Прототип {args.prototype}, прогон {extra['name']}: принят")
        return 0
    evaluation_manifest = copy.deepcopy(manifest)
    errors = []
    if not receiver[1]:
        errors.append("страница не прислала полный отчёт")
    evaluated_current = evaluation_manifest["prototypes"][
        _prototype_index(evaluation_manifest, args.prototype)
    ]
    errors.extend(missing_capabilities(evaluated_current.get("capabilities"), capabilities))
    evaluated_current["capabilities"] = capabilities

    errors.extend(evaluate(
        evaluation_manifest, args.prototype, report, baseline, passed_before, summary,
        target=args.target,
    ))
    errors.extend(scenario_errors(manifest, args.prototype, args.scenarios, target=args.target))
    if args.target == "stand":
        print("Сценарии — на поддельном NGP (make scenarios), на стенде не запускаются")
    _print_summary(summary)
    if errors:
        for error in errors:
            print(f"FAIL приёмки: {error}")
        return 1

    if args.write_passed:
        passed_path = ACCEPTANCE_DIR / f"passed-{args.prototype}.txt"
        names = _passed_names(report, manifest)
        passed_path.write_text("".join(name + "\n" for name in names), encoding="utf-8")
    print(f"Прототип {args.prototype} принят")
    return 0


if __name__ == "__main__":
    sys.exit(main())
