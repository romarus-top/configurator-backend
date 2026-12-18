"""Дымовая проверка WebUI consolem с бакендом: React-консоль сборки пина (план 0.11.2, Т10).

Консоль — сборка .run/webui/<пин из api/PIN> (make webui-build). Смоук сам поднимает прокси показа
scripts/webui-proxy.py на свободном порту (config.json, /backend → --stand) и открывает его в Chrome без окна;
--webui URL — открыть уже запущенный прокси (make run2, порт 8000). Ссылки ../consolem/webui/src — на 94a5291a.
"""
import argparse
import importlib.util
import json
import os
import re
import select
import shutil
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import threading
from html.parser import HTMLParser
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]


# С 3.2 бакенд объявляет getAccess, и WebUI показывает раздел «Права».
# С 3.3 — операции правил, и WebUI показывает раздел «Автоматизация» (ПП-1 приёмки 3.3).
# С 4 — listJournal, и WebUI показывает раздел «Журнал» (ПП-1 приёмки 4).
REQUIRED_SECTIONS = ("Оборудование", "Права", "Автоматизация", "Журнал")
# ../consolem/webui/src/main.tsx:22 — модули загрузились; дерево — #tree с узлами role=treeitem.
READY_EXPRESSION = "window.appReady === true && document.querySelector('#tree [role=treeitem]') !== null"
DOM_EXPRESSION = "document.documentElement.outerHTML"
VOID_ELEMENTS = {
    "area", "base", "br", "col", "embed", "hr", "img", "input",
    "link", "meta", "param", "source", "track", "wbr",
}


class PageParser(HTMLParser):
    """Узел дерева (#tree [role=treeitem]), текст рельса разделов (.rail-tabs) и плашка .bk-warn."""

    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.stack = []
        self.tree_node = False
        self.bk_warn = False
        self.rail_text = []

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        classes = set((attrs.get("class") or "").split())
        parent = self.stack[-1] if self.stack else ("", False, False)
        in_tree = parent[1] or attrs.get("id") == "tree"
        in_rail = parent[2] or "rail-tabs" in classes
        if parent[1] and attrs.get("role") == "treeitem":
            self.tree_node = True
        if "bk-warn" in classes:
            self.bk_warn = True
        if tag not in VOID_ELEMENTS:
            self.stack.append((tag, in_tree, in_rail))

    def handle_startendtag(self, tag, attrs):
        self.handle_starttag(tag, attrs)
        if tag not in VOID_ELEMENTS:
            self.handle_endtag(tag)

    def handle_endtag(self, tag):
        for index in range(len(self.stack) - 1, -1, -1):
            if self.stack[index][0] == tag:
                del self.stack[index:]
                break

    def handle_data(self, data):
        if self.stack and self.stack[-1][2]:
            self.rail_text.append(data)


def check_dom(dom):
    page = PageParser()
    page.feed(dom)
    page.close()
    problems = []
    if not page.tree_node:
        problems.append("В DOM нет узла #tree [role=treeitem].")
    rail_text = " ".join(page.rail_text)
    for name in REQUIRED_SECTIONS:
        if name not in rail_text:
            problems.append(f"В .rail-tabs нет раздела «{name}».")
    if page.bk_warn:
        problems.append("В DOM есть плашка .bk-warn.")
    return problems


class CardParser(HTMLParser):
    """Открытая карточка React: выбранный узел дерева, путь, разделы, колонки потоков и поле «Кодек»."""

    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.stack = []
        self.selected_ids = []
        self.crumb = False
        self.detector = False
        self.card_count = 0
        self.stream_count = 0
        self.editable_codec = False
        self.field = None

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        classes = set((attrs.get("class") or "").split())
        parent = self.stack[-1] if self.stack else ("", False, False, False)
        in_tree = parent[1] or attrs.get("id") == "tree"
        in_main = parent[2] or attrs.get("id") == "main"
        in_streams = parent[3] or (in_main and tag == "section" and attrs.get("aria-label") == "Параметры потоков")
        if in_tree and attrs.get("role") == "treeitem" and attrs.get("aria-selected") == "true":
            self.selected_ids.append(attrs.get("id") or "")
        if in_main:
            # ../consolem/webui/src/shell — путь к объекту (.cr-last), карточки — .card, у детектора — .dw.
            self.crumb |= "cr-last" in classes
            self.detector |= "dw" in classes
            self.card_count += "card" in classes
            # ../consolem/webui/src/cards/vms.camera/streams/useStreamsSection.tsx — колонка потока .cv-col.
            self.stream_count += in_streams and "cv-col" in classes
            if "cv-f" in classes:
                self.field = {"depth": len(self.stack), "label": "", "editable": False}
            if self.field is not None and tag in ("input", "select", "textarea"):
                if "readonly" not in attrs and "disabled" not in attrs:
                    self.field["editable"] = True
        if tag not in VOID_ELEMENTS:
            self.stack.append((tag, in_tree, in_main, in_streams))

    def handle_startendtag(self, tag, attrs):
        self.handle_starttag(tag, attrs)
        if tag not in VOID_ELEMENTS:
            self.handle_endtag(tag)

    def handle_data(self, data):
        if self.field is not None and self.stack and self.stack[-1][0] == "label":
            self.field["label"] += data

    def handle_endtag(self, tag):
        for index in range(len(self.stack) - 1, -1, -1):
            if self.stack[index][0] == tag:
                del self.stack[index:]
                break
        if self.field is not None and len(self.stack) <= self.field["depth"]:
            if self.field["label"].strip() == "Кодек" and self.field["editable"]:
                self.editable_codec = True
            self.field = None


def check_card_dom(dom, kind, uid, require_streams=True):
    page = CardParser()
    page.feed(dom)
    page.close()
    problems = []
    # Выбранный узел дерева: id строки — путь row/<домен>/…/<uid> (../consolem/webui/src/tree).
    if not any(row.endswith("/" + uid) for row in page.selected_ids) or not page.crumb:
        problems.append(f"Карточка {kind} не открылась: нет выбранного #tree [role=treeitem] с uid объекта и #main .cr-last.")
    elif kind == "det" and not page.detector:
        problems.append("Карточка det открылась без #main .dw.")
    elif kind != "det" and page.card_count == 0:
        problems.append(f"Карточка {kind} открылась без #main .card.")
    # Вкладка «Видео»: колонки потоков в разделе «Параметры потоков».
    if kind == "camera" and require_streams and page.stream_count == 0:
        problems.append("У камеры пустой список потоков (#main «Параметры потоков» .cv-col).")
    # Схема вида: codec — только чтение (internal/kinds/data/kinds.json). Вне правки поле не должно быть вводом.
    if page.editable_codec:
        problems.append("Поле «Кодек» правится вне режима правки.")
    return problems


def select_cards(list_units):
    cards = {}
    for camera in list_units({"kind": "camera"}):
        streams = list_units({"parentId": camera["uid"], "implements": "vms.stream/1"})
        if streams:
            cards["camera"] = camera
            cards["stream"] = streams[0]
            break
    if "camera" not in cards:
        raise RuntimeError("На стенде нет камеры с потоками.")
    for kind in ("det", "server", "archive.local"):
        units = list_units({"kind": kind})
        if not units:
            raise RuntimeError(f"На стенде нет объектов вида {kind}.")
        cards[kind] = units[0]
    return cards


def _is_descendant(candidate, ancestor, parent_of):
    cur = parent_of.get(candidate)
    seen = set()
    while cur and cur not in seen:
        if cur == ancestor:
            return True
        seen.add(cur)
        cur = parent_of.get(cur)
    return False


def select_targets(list_units, cards):
    """Выбирает папку для переноса и камеры для шкалы/выгрузки с бакенда (П0-2).

    На подделке one-domain возвращает прежние MOVE_FOLDER_UID и EXPORT_CAMERAS; на реальном
    стенде берёт подходящие uid из GET /units."""
    folders = list_units({"kind": "folder"})
    folder_uids = {f["uid"] for f in folders}
    move_folder = None
    if MOVE_FOLDER_UID in folder_uids:
        move_folder = MOVE_FOLDER_UID
    elif len(folders) >= 2:
        parent_of = {f["uid"]: f.get("parentId") for f in folders}
        for folder in folders:
            uid = folder["uid"]
            parent = parent_of.get(uid)
            if any(
                other["uid"] != uid
                and other["uid"] != parent
                and not _is_descendant(other["uid"], uid, parent_of)
                for other in folders
            ):
                move_folder = uid
                break

    cameras = list_units({"kind": "camera"})
    camera_uids = {c["uid"] for c in cameras}
    if all(uid in camera_uids for uid in EXPORT_CAMERAS):
        export_cameras = EXPORT_CAMERAS
    else:
        ordered = []
        recorded = [c["uid"] for c in cameras if (c.get("properties") or {}).get("archiveId")]
        for uid in recorded:
            if uid not in ordered:
                ordered.append(uid)
        primary = (cards.get("camera") or {}).get("uid")
        if primary and primary not in ordered:
            ordered.append(primary)
        for cam in cameras:
            if cam["uid"] not in ordered:
                ordered.append(cam["uid"])
        export_cameras = tuple(ordered[:2])

    return {"move_folder": move_folder, "export_cameras": export_cameras}


def control_available(control, timeout=2):
    """Проверяет доступность HTTP-управления поддельного NGP (/control/state)."""
    if not control:
        return False
    url = control.rstrip("/") + "/control/state"
    try:
        with urllib.request.urlopen(url, timeout=timeout) as response:
            return response.status == 200
    except (urllib.error.URLError, OSError, TimeoutError, ValueError):
        return False


class CDPFrameParser:
    def __init__(self):
        self.buffer = bytearray()

    def feed(self, data):
        self.buffer.extend(data)
        messages = []
        while True:
            separator = self.buffer.find(b"\0")
            if separator < 0:
                return messages
            frame = bytes(self.buffer[:separator])
            del self.buffer[:separator + 1]
            if frame:
                messages.append(json.loads(frame))


def api_path(url):
    """Путь запроса API без префикса прокси /backend: React ходит через прокси, старая консоль — прямо."""
    path = urllib.parse.urlparse(url).path
    return path[len("/backend"):] if path.startswith("/backend/") else path


def console_report(events):
    requests = {}
    responses = {}
    for event in events:
        method = event.get("method")
        params = event.get("params", {})
        if method == "Network.requestWillBeSent":
            requests[params.get("requestId")] = params.get("request", {})
        elif method == "Network.responseReceived":
            responses[params.get("requestId")] = params.get("response", {})
    errors = []
    allowed = []
    for event in events:
        method = event.get("method")
        params = event.get("params", {})
        if method == "Runtime.consoleAPICalled" and params.get("type") == "error":
            parts = []
            for arg in params.get("args", []):
                if "value" in arg:
                    parts.append(str(arg["value"]))
                else:
                    parts.append(arg.get("description", arg.get("className", "")))
            errors.append(" ".join(part for part in parts if part))
        elif method == "Runtime.exceptionThrown":
            details = params.get("exceptionDetails", {})
            exception = details.get("exception", {})
            description = exception.get("description", details.get("text", "Неизвестное исключение"))
            errors.append(description.splitlines()[0])
        elif method == "Log.entryAdded":
            entry = params.get("entry", {})
            if entry.get("level") != "error":
                continue
            text = entry.get("text", "Неизвестная ошибка журнала")
            discovery = False
            for request_id, response in responses.items():
                if entry.get("networkRequestId"):
                    if entry["networkRequestId"] != request_id:
                        continue
                elif entry.get("url"):
                    urls = [response.get("url"), requests.get(request_id, {}).get("url")]
                    if entry["url"] not in urls:
                        continue
                else:
                    continue
                request = requests.get(request_id, {})
                path = api_path(request.get("url", ""))
                # ../consolem/index.html:15862-15893,16590-16591 — WebUI запускает поиск без can("startDiscovery").
                # С контракта 0.29.0 (снят в 0.32.0 путь /domains/…) поиск — POST /units/{uid}/discovery.
                if request.get("method") == "POST" and response.get("status") == 404:
                    if re.fullmatch(r"/units/[^/]+/discovery", path):
                        discovery = True
                        allowed.append(
                            f"INFO допуск: POST {path} → 404 "
                            "(запрос api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md)"
                        )
                        break
                # На реальном стенде StartSearch зависает в драйвере HikvisionGeneric (П-С-83,
                # docs/dev-notes/стенд-3.1-пробы.md): повторный POST /discovery из мастера камеры получает 409.
                if request.get("method") == "POST" and response.get("status") == 409:
                    if re.fullmatch(r"/units/[^/]+/discovery", path):
                        discovery = True
                        allowed.append(
                            f"INFO допуск: POST {path} → 409 — поиск на стенде ещё идёт (П-С-83)"
                        )
                        break
                # ../consolem/index.html:38035-38048 — мастер камеры создаёт правило записи по движению
                # с record.afterSec; схему действия (ActionDescriptor.params) WebUI не смотрит, а справочник 3.3
                # объявляет у record только duration: min — 422 NOT_SUPPORTED (ПП-2 приёмки 3.3).
                if request.get("method") == "POST" and response.get("status") == 422 and path == "/rules":
                    discovery = True
                    allowed.append(
                        "INFO допуск: POST /rules → 422 — правило записи по движению из мастера камеры "
                        "(запрос api/requests/2026-12-08-191729Z-ngp-webui-rules-undeclared-request.md)"
                    )
                    break
                # ../consolem/api/BACKEND.md:288 — PUT watch не тому экземпляру — 404, форма переоткрывает
                # поток с ?watch=. За чередователем стенда так уходит около половины PUT (ADR-019).
                if request.get("method") == "PUT" and response.get("status") == 404:
                    if re.fullmatch(r"/stream/[^/]+/watch", path):
                        discovery = True
                        allowed.append(
                            "INFO допуск: PUT /stream/{clientId}/watch → 404 — поток на другом экземпляре "
                            "(../consolem/api/BACKEND.md:288, ADR-019)"
                        )
                        break
                # Значок вкладки браузер просит сам; в сборке консоли его нет (MANIFEST.json) — это не запрос консоли.
                if request.get("method") == "GET" and response.get("status") == 404 and path == "/favicon.ico":
                    discovery = True
                    allowed.append("INFO допуск: GET /favicon.ico → 404 — запрос браузера, значка в сборке консоли нет")
                    break
            if not discovery:
                # Адрес запроса — чтобы по строке отчёта было видно, какой ресурс не загрузился.
                errors.append(text + (f" — {entry['url']}" if entry.get("url") else ""))
    return errors, allowed


def console_errors(events):
    return console_report(events)[0]


def dialog_details(event):
    if event.get("method") != "Page.javascriptDialogOpening":
        return None
    params = event.get("params", {})
    return {"type": params.get("type", "unknown"), "text": params.get("message", "")}


class CDP:
    def __init__(self, read_fd, write_fd):
        self.read_fd = read_fd
        self.write_fd = write_fd
        self.parser = CDPFrameParser()
        self.messages = []
        self.events = []
        self.dialogs = []
        self.next_id = 1

    def close(self):
        for fd in (self.read_fd, self.write_fd):
            try:
                os.close(fd)
            except OSError:
                pass

    def drain(self):
        while select.select([self.read_fd], [], [], 0)[0]:
            data = os.read(self.read_fd, 65536)
            if not data:
                return
            self.messages.extend(self.parser.feed(data))
        pending = self.messages
        self.messages = []
        self.events.extend(message for message in pending if "method" in message)
        self.messages.extend(message for message in pending if "method" not in message)

    def read_message(self, timeout):
        if self.messages:
            return self.messages.pop(0)
        deadline = time.monotonic() + timeout
        while True:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError("Chrome не ответил по протоколу отладки.")
            if not select.select([self.read_fd], [], [], remaining)[0]:
                raise TimeoutError("Chrome не ответил по протоколу отладки.")
            data = os.read(self.read_fd, 65536)
            if not data:
                raise RuntimeError("Chrome закрыл отладочный канал.")
            self.messages.extend(self.parser.feed(data))
            if self.messages:
                return self.messages.pop(0)

    def call(self, method, params=None, session_id=None, timeout=5):
        command_id = self.next_id
        self.next_id += 1
        command = {"id": command_id, "method": method}
        if params is not None:
            command["params"] = params
        if session_id is not None:
            command["sessionId"] = session_id
        data = json.dumps(command, separators=(",", ":")).encode("utf-8") + b"\0"
        view = memoryview(data)
        while view:
            written = os.write(self.write_fd, view)
            view = view[written:]
        deadline = time.monotonic() + timeout
        while True:
            message = self.read_message(max(0.001, deadline - time.monotonic()))
            if "method" in message:
                self.events.append(message)
                dialog = dialog_details(message)
                if dialog:
                    self.dialogs.append(dialog)
                    self.call(
                        "Page.handleJavaScriptDialog",
                        {"accept": True},
                        session_id=message.get("sessionId") or session_id,
                    )
            if message.get("id") == command_id:
                if "error" in message:
                    text = message["error"].get("message", "неизвестная ошибка")
                    raise RuntimeError(f"CDP {method}: {text}")
                return message.get("result", {})


def launch_chrome(chrome, profile):
    command_read, command_write = os.pipe()
    response_read, response_write = os.pipe()

    def redirect_debugging_pipe():
        os.dup2(command_read, 3)
        os.dup2(response_write, 4)

    try:
        process = subprocess.Popen(
            [
                chrome,
                "--headless=new",
                "--disable-gpu",
                "--no-sandbox",
                "--no-first-run",
                "--allow-file-access-from-files",
                f"--user-data-dir={profile}",
                "--window-size=1600,1000",
                "--remote-debugging-pipe",
                "about:blank",
            ],
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            pass_fds=(command_read, response_write, 3, 4),
            preexec_fn=redirect_debugging_pipe,
        )
    except Exception:
        for fd in (command_read, command_write, response_read, response_write):
            os.close(fd)
        raise
    os.close(command_read)
    os.close(response_write)
    return process, CDP(response_read, command_write)


def close_chrome(process, cdp):
    if cdp is not None:
        try:
            cdp.call("Browser.close", timeout=2)
        except (OSError, RuntimeError, TimeoutError):
            pass
    if process is not None:
        try:
            process.wait(timeout=2)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()
    if cdp is not None:
        cdp.close()


def evaluate(cdp, session_id, expression, timeout=5, wait=False):
    """Выражение в странице; wait=True — дождаться Promise (async-выражения)."""
    result = cdp.call(
        "Runtime.evaluate",
        {"expression": expression, "returnByValue": True, "awaitPromise": wait},
        session_id=session_id,
        timeout=timeout,
    )
    return result.get("result", {}).get("value")


def load_units(stand, query):
    items = []
    cursor = None
    seen = set()
    while True:
        params = dict(query, limit="1000")
        if cursor:
            params["cursor"] = cursor
        url = stand.rstrip("/") + "/units?" + urllib.parse.urlencode(params)
        with urllib.request.urlopen(url, timeout=10) as response:
            page = json.load(response)
        items.extend(page.get("items", []))
        cursor = page.get("nextCursor") or None
        if not cursor:
            return items
        if cursor in seen:
            raise RuntimeError("Список /units вернул повторный nextCursor.")
        seen.add(cursor)


def open_card(cdp, session_id, kind, uid, tab=None):
    """Открыть объект ссылкой #node=<uid>&tab=<вкладка> и ждать карточку (вкладка vid — «Видео» камеры)."""
    tab = tab or ("vid" if kind == "camera" else "gen")
    fragment = urllib.parse.urlencode({"node": uid, "tab": tab})
    # Та же ссылка второй раз события hashchange не даёт: консоль уже на ней.
    evaluate(cdp, session_id, "if (location.hash.slice(1) !== " + json.dumps(fragment) + ") location.hash = "
             + json.dumps(fragment))
    deadline = time.monotonic() + 30
    while True:
        dom = evaluate(cdp, session_id, DOM_EXPRESSION, timeout=max(0.001, deadline - time.monotonic()))
        problems = check_card_dom(dom or "", kind, uid, require_streams=(tab == "vid"))
        if not problems:
            return []
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return problems
        time.sleep(min(0.25, remaining))


# Порог A4 и T-09: правка NGP видна в WebUI за 3 с (план 0.3, В-30).
LIVE_DEADLINE = 3


def post_json(url, body):
    request = urllib.request.Request(
        url,
        data=json.dumps(body).encode("utf-8"),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(request, timeout=10) as response:
        response.read()


def wait_stream_settled(cdp, quiet=1.0, timeout=10, pattern=r"/stream(/[^/]+/watch)?"):
    """Ждать, пока WebUI quiet секунд не шлёт запросов к API с путём pattern (по умолчанию — поток и PUT watch).

    После открытия карточки форма меняет список наблюдаемых; PUT на чужой экземпляр получает 404,
    и форма переоткрывает поток и перечитывает кэш (../consolem/api/BACKEND.md:288). Правка в это окно
    проверяет перечитывание, а не событие потока."""
    started = time.monotonic()
    last = started
    seen = len(cdp.events)
    while True:
        cdp.drain()
        for event in cdp.events[seen:]:
            if event.get("method") != "Network.requestWillBeSent":
                continue
            url = event.get("params", {}).get("request", {}).get("url", "")
            if re.fullmatch(pattern, api_path(url)):
                last = time.monotonic()
        seen = len(cdp.events)
        now = time.monotonic()
        if now - last >= quiet:
            return True
        if now - started >= timeout:
            return False
        time.sleep(0.1)


def live_rename(cdp, session_id, control, uid, name):
    """Переименовать камеру в поддельном NGP и ждать новое имя в дереве без перезагрузки.

    Метка window.__smokeLive переживает только живое обновление: перезагрузка страницы её стирает.
    Возвращает (проблемы, секунды до появления имени)."""
    evaluate(cdp, session_id, "window.__smokeLive=true")
    started = time.monotonic()
    post_json(control.rstrip("/") + "/control/edit", {"op": "rename", "uid": uid, "name": name})
    expression = (
        "({shown: [...document.querySelectorAll('#tree .n')].some(n => n.textContent.includes("
        + json.dumps(name, ensure_ascii=False)
        + ")), live: window.__smokeLive === true})"
    )
    deadline = started + LIVE_DEADLINE
    while True:
        state = evaluate(cdp, session_id, expression) or {}
        elapsed = time.monotonic() - started
        if not state.get("live", True):
            return ["WebUI перезагрузил страницу, а не применил событие потока."], elapsed
        if state.get("shown"):
            return [], elapsed
        if time.monotonic() >= deadline:
            return [f"За {LIVE_DEADLINE} с новое имя «{name}» не появилось в дереве WebUI."
                    + late_name(cdp, session_id, name, started)], elapsed
        time.sleep(0.1)


def late_name(cdp, session_id, name, started, wait=10):
    """Диагностика отказа A4: где и когда имя всё же появилось за следующие wait секунд."""
    expression = (
        "({tree: (document.querySelector('#tree')?.textContent || '').includes(" + json.dumps(name, ensure_ascii=False)
        + "), page: document.body.textContent.includes(" + json.dumps(name, ensure_ascii=False) + ")})"
    )
    deadline = time.monotonic() + wait
    while time.monotonic() < deadline:
        state = evaluate(cdp, session_id, expression) or {}
        if state.get("tree") or state.get("page"):
            where = "в дереве" if state.get("tree") else "на странице, но не в #tree"
            return f" Появилось {where} через {time.monotonic() - started:.1f} с."
        time.sleep(0.2)
    return f" Не появилось и за {LIVE_DEADLINE + wait} с."


def click_button(cdp, session_id, scope, text, prefix=False):
    """Нажать видимую включённую кнопку с текстом text внутри scope; True — кнопка нажата."""
    match = "t.startsWith(want)" if prefix else "t === want"
    return evaluate(
        cdp,
        session_id,
        """(() => {
            const want = """ + json.dumps(text, ensure_ascii=False) + """;
            for (const b of document.querySelectorAll(""" + json.dumps(scope + " button") + """)) {
                const t = b.textContent.trim();
                if (""" + match + """ && !b.disabled && b.offsetParent !== null) { b.click(); return true; }
            }
            return false;
        })()""",
    ) is True


def wait_response(cdp, first_event, method, path_suffix, timeout=10):
    """Первый запрос method …path_suffix после first_event: (requestId, response) или (requestId|None, None)."""
    request_id = None
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        cdp.drain()
        for event in cdp.events[first_event:]:
            params = event.get("params", {})
            if event.get("method") == "Network.requestWillBeSent" and request_id is None:
                request = params.get("request", {})
                path = urllib.parse.urlparse(request.get("url", "")).path
                if request.get("method") == method and path.endswith(path_suffix):
                    request_id = params.get("requestId")
            elif event.get("method") == "Network.responseReceived" and request_id and params.get("requestId") == request_id:
                return request_id, params.get("response")
        time.sleep(0.1)
    return request_id, None


# «Главное здание» набора one-domain (tests/fakengp/data/one-domain.json): папка с тремя подпапками.
MOVE_FOLDER_UID = "40000002-0000-4000-8000-000000000000"
# Камера «Запасной вход» (always) и «Главный вход» набора one-domain, те же uid, что в tests/scenarios/archive_test.go.
EXPORT_CAMERAS = ("30000041-0000-4000-8000-000000000000", "30000013-0000-4000-8000-000000000000")




# Общие функции страницы для шагов React. Поля React — управляемые: значение ставит родной сеттер и событие input
# (как fill у Playwright в ../consolem/webui/e2e/react/).
JS_HELPERS = r"""
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const txt = (e) => (e?.textContent || '').trim();
const seen = (e) => !!e && e.offsetParent !== null;
const btn = (scope, want) => $$('button', scope || document).find((b) =>
    (want instanceof RegExp ? want.test(txt(b)) : txt(b) === want) && !b.disabled && seen(b));
const byLabel = (scope, label) => $$('input,select,textarea', scope).find((e) =>
    txt(e.labels?.[0]) === label || e.getAttribute('aria-label') === label);
const fill = (e, v) => {
    const proto = e instanceof HTMLSelectElement ? HTMLSelectElement.prototype
        : e instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    e.focus();
    Object.getOwnPropertyDescriptor(proto, 'value').set.call(e, v);
    e.dispatchEvent(new Event('input', {bubbles: true}));
    e.dispatchEvent(new Event('change', {bubbles: true}));
};
const enter = (e) => e.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}));
const dialog = (text) => $$('[role=dialog]').find((d) => d.textContent.includes(text));
"""


def js(body, cdp, session_id, wait=False, timeout=5):
    """Выполнить body (тело функции, с return) с функциями JS_HELPERS."""
    expression = "(" + ("async " if wait else "") + "() => {" + JS_HELPERS + body + "})()"
    return evaluate(cdp, session_id, expression, timeout=timeout, wait=wait)


def wait_js(cdp, session_id, body, timeout=10):
    """Ждать истинного значения body; None — не дождались."""
    deadline = time.monotonic() + timeout
    while True:
        value = js(body, cdp, session_id)
        if value:
            return value
        if time.monotonic() >= deadline:
            return None
        time.sleep(0.1)


def mouse_click(cdp, session_id, body, button="left"):
    """Настоящий клик мышью (CDP Input) по элементу, который возвращает body; True — элемент найден.

    Список целей «Переместить папку» (../consolem/webui/src/tree/TargetList.tsx:68) на element.click() из JS
    не отвечает (проверено на сборке 94a5291), а на клик мышью — да."""
    point = js("const e = (() => {" + body + "})(); if (!e) return null; e.scrollIntoView({block: 'center'});"
               "const r = e.getBoundingClientRect(); return {x: r.x + Math.min(40, r.width / 2), y: r.y + r.height / 2};",
               cdp, session_id)
    if not point:
        return False
    base = {"x": point["x"], "y": point["y"], "button": button, "clickCount": 1}
    cdp.call("Input.dispatchMouseEvent", {"type": "mouseMoved", "x": point["x"], "y": point["y"]}, session_id=session_id)
    cdp.call("Input.dispatchMouseEvent", dict(base, type="mousePressed"), session_id=session_id)
    cdp.call("Input.dispatchMouseEvent", dict(base, type="mouseReleased"), session_id=session_id)
    return True


def response_body(cdp, session_id, request_id):
    try:
        return cdp.call("Network.getResponseBody", {"requestId": request_id}, session_id=session_id).get("body", "")
    except (OSError, RuntimeError, TimeoutError) as error:
        return "тело не прочитано: " + str(error)


def tree_has(name):
    return "(document.querySelector('#tree')?.textContent || '').includes(" + json.dumps(name, ensure_ascii=False) + ")"


def check_k9(cdp, session_id, camera_uid):
    """К-9 (план 1.2, D2): новое имя в разделе «Идентификация объекта» → «В плане» → «Показать план» → «Применить».
    С consolem 09149fb4 поля карточки открыты сразу: правка без «Изменить» попадает в план, у блока — «В плане»
    (../consolem/webui/e2e/react/camera.spec.ts:6-21). План уходит POST /operations.
    Ждём 200/202 и новое имя в дереве; любой другой ответ — провал."""
    problems = open_card(cdp, session_id, "camera", camera_uid, tab="gen")
    if problems:
        return ["К-9: карточка камеры не открылась: " + " ".join(problems)]
    first_event = len(cdp.events)
    first_dialog = len(cdp.dialogs)
    suffix = " К9 " + time.strftime("%H%M%S")
    edit = wait_js(cdp, session_id, """
        const sec = document.querySelector('#main section[aria-label="Идентификация объекта"]');
        if (!sec) return null;
        const el = byLabel(sec, 'Имя');
        if (!el) return null;
        const to = """ + json.dumps(suffix, ensure_ascii=False) + """;
        if (!el.value.endsWith(to)) { window.__k9from = el.value; fill(el, el.value + to); }
        if (!/В плане/.test(sec.innerText)) return null;
        return {from: window.__k9from, to: window.__k9from + to};
    """)
    if not edit:
        return ["К-9: нет поля «Имя» или правка не попала в план («В плане») за 10 с."]
    if not wait_js(cdp, session_id, "const b = btn(null, /^Показать план/); b?.click(); return !!b;"):
        return ["К-9: нет кнопки «Показать план» за 10 с."]
    started = time.monotonic()
    if not wait_js(cdp, session_id, "const b = btn(dialog('Применить'), /^Применить/); b?.click(); return !!b;"):
        return ["К-9: WebUI не показал план с «Применить» за 10 с."]
    request_id, response = wait_response(cdp, first_event, "POST", "/operations")
    if request_id is None:
        return ["К-9: WebUI не отправил POST /operations за 10 с."]
    if response is None:
        return ["К-9: нет ответа на POST /operations за 10 с."]
    status = response.get("status")
    if status not in (200, 202):
        dialogs = " | ".join(d["type"] + ": " + d["text"] for d in cdp.dialogs[first_dialog:])
        return [f"К-9: POST /operations → {status}: " + " ".join(response_body(cdp, session_id, request_id).split())[:500]
                + ("; диалоги: " + dialogs if dialogs else "")]
    deadline = time.monotonic() + LIVE_DEADLINE
    while time.monotonic() < deadline:
        if evaluate(cdp, session_id, tree_has(edit["to"])) is True:
            print(f"K9 pass: имя → план → POST /operations → {status}; "
                  f"новое имя в дереве через {time.monotonic() - started:.2f} с")
            return []
        time.sleep(0.1)
    return [f"К-9: POST /operations → {status}, но имя «{edit['to']}» не появилось в дереве за {LIVE_DEADLINE} с."]


def folder_parent(cdp, session_id, folder_uid=MOVE_FOLDER_UID):
    """Родитель папки folder_uid в дереве WebUI — предпоследний uid в id выбранной строки
    (row/<домен>/…/<родитель>/<uid>); None — папка не выбрана."""
    return js("""
        const row = document.querySelector('#tree [role=treeitem][aria-selected=true]');
        const path = (row?.id || '').split('/');
        return path.at(-1) === """ + json.dumps(folder_uid) + """ ? path.at(-2) : null;
    """, cdp, session_id)


def check_folder_move(cdp, session_id, folder_uid=MOVE_FOLDER_UID):
    """План 1.3б, раздел 2.1, пп. 1 и 3: перенос папки с подпапками и «Отменить» в уведомлении.

    Меню строки дерева «Переместить папку…» → список целей → POST /operations с шагом move сразу, без плана;
    отмена — обратный шаг из уведомления «Папка перемещена…» (../consolem/webui/src/tree/useMoveFolder.ts:29-62).
    Цель — первая доступная папка списка (нынешний родитель выключен, «уже здесь»), как в старом смоуке.
    «В корень домена» не берём: консоль шлёт move: <uid домена> (useMoveFolder.ts:45), а бакенд ждёт папку
    (internal/opstep/move.go:337-338, VALIDATION_FAILED) — вопрос открыт, план 0.11.2, раздел «Открытое».
    Ждём 200/202 на оба POST /operations и родителя в дереве WebUI."""
    if not folder_uid:
        print("MOVE skip: на стенде нет пары папок для переноса")
        return []
    evaluate(cdp, session_id, "location.hash = " + json.dumps("node=" + folder_uid + "&tab=gen"))
    deadline = time.monotonic() + 10
    while (was := folder_parent(cdp, session_id, folder_uid)) is None:
        if time.monotonic() >= deadline:
            return ["Перенос папки: папка не выбрана в дереве по ссылке #node за 10 с."]
        time.sleep(0.1)
    row = "return document.querySelector('#tree [role=treeitem][aria-selected=true]');"
    if not mouse_click(cdp, session_id, row, button="right"):
        return ["Перенос папки: нет строки папки в дереве."]
    item = "return $$('[role=menuitem]').find((m) => txt(m).startsWith('Переместить папку') && seen(m));"
    if not wait_js(cdp, session_id, "return !!(() => {" + item + "})();", timeout=5) or not mouse_click(cdp, session_id, item):
        return ["Перенос папки: в меню строки нет «Переместить папку…» за 5 с."]
    target = """return $$('[role=dialog]').find((d) => txt(d.querySelector('.tctx-head')).startsWith('Переместить папку'))
        ?.querySelectorAll('.tf-list [role=menuitem]:not([disabled])').values().find((m) => !txt(m).startsWith('В корень'));"""
    to_name = wait_js(cdp, session_id, "return txt((() => {" + target + "})());", timeout=5)
    if not to_name:
        return ["Перенос папки: нет доступной цели в списке «Переместить папку» за 5 с."]

    def step(label, action, want_moved):
        first_event = len(cdp.events)
        started = time.monotonic()
        action()
        request_id, response = wait_response(cdp, first_event, "POST", "/operations")
        if response is None:
            return None, [f"Перенос папки, {label}: нет ответа на POST /operations за 10 с."]
        status = response.get("status")
        if status not in (200, 202):
            return None, [f"Перенос папки, {label}: POST /operations → {status}: "
                          + " ".join(response_body(cdp, session_id, request_id).split())[:300]]
        deadline = time.monotonic() + LIVE_DEADLINE
        while time.monotonic() < deadline:
            parent = folder_parent(cdp, session_id, folder_uid)
            if parent is not None and (parent != was) == want_moved:
                return (status, time.monotonic() - started, parent), []
            time.sleep(0.1)
        where = js("return {row: document.querySelector('#tree [role=treeitem][aria-selected=true]')?.id,"
                   " toasts: $$('.ttu').map(txt)};", cdp, session_id)
        return None, [f"Перенос папки, {label}: POST /operations → {status}, но родитель в дереве WebUI "
                      f"{'не сменился' if want_moved else 'не вернулся к ' + was} за {LIVE_DEADLINE} с: "
                      + json.dumps(where, ensure_ascii=False)]

    moved, problems = step("перенос", lambda: mouse_click(cdp, session_id, target), True)
    if problems:
        return problems
    undo = "const t = $$('.ttu').find((e) => txt(e).startsWith('Папка перемещена')); const b = t && btn(t, 'Отменить');" \
           " b?.click(); return !!b;"
    if not wait_js(cdp, session_id, "return !!$$('.ttu').find((e) => txt(e).startsWith('Папка перемещена'));", timeout=5):
        toasts = js("return $$('.ttu').map(txt);", cdp, session_id)
        return [f"Перенос папки: нет уведомления «Папка перемещена… Отменить» за 5 с; уведомления: {toasts}"]
    reverted, problems = step("отмена", lambda: js(undo, cdp, session_id), False)
    if problems:
        return problems
    # Дерево показывает родителя по событию потока раньше, чем консоль дождётся операции: track опрашивает
    # GET /operations/{id} (../consolem/webui/src/core/ops/queue.ts:75), затем go() к папке. Ждём конца опроса,
    # иначе go() уведёт следующий шаг из его раздела.
    if not wait_stream_settled(cdp, pattern=r"/operations/[^/]+"):
        return ["Перенос папки: консоль не перестала опрашивать GET /operations/{id} за 10 с."]
    print(f"MOVE pass: папка → «{to_name}»: POST /operations → {moved[0]}, родитель в дереве WebUI через {moved[1]:.2f} с; "
          f"«Отменить» → {reverted[0]}, прежний родитель через {reverted[1]:.2f} с")
    return []


def open_section(cdp, session_id, name, marker):
    """Раздел рельса name выбран и в #main есть текст marker. Клик повторяется: переход консоли, начатый
    раньше (go() после отмены переноса папки, ../consolem/webui/src/tree/useMoveFolder.ts:40-41), может
    вернуть прежний раздел уже после клика."""
    return wait_js(cdp, session_id, """
        const tab = $$('.rail-tabs [role=tab]').find((b) => txt(b) === """ + json.dumps(name, ensure_ascii=False) + """);
        if (!tab) return false;
        if (tab.getAttribute('aria-selected') !== 'true') { tab.click(); return false; }
        return txt(document.querySelector('#main')).includes(""" + json.dumps(marker, ensure_ascii=False) + """);
    """)


def pick_cameras(cdp, session_id, uids):
    """Форма «Новая выгрузка»: «Добавить камеры» → галочки по именам → Esc (../consolem/webui/e2e/react/export.spec.ts:16-22)."""
    names = js("return Promise.all(" + json.dumps(list(uids)) + ".map((u) => fetch('backend/units/' + u)"
               ".then((r) => r.json()).then((x) => x.name)));", cdp, session_id, wait=True)
    if not wait_js(cdp, session_id, "const b = btn(document.querySelector('#main'), 'Добавить камеры'); b?.click(); return !!b;"):
        return names, ["нет кнопки «Добавить камеры» за 10 с"]
    picked = wait_js(cdp, session_id, """
        const want = """ + json.dumps(names, ensure_ascii=False) + """;
        const items = $$('.exp-pop.open .exp-ti');
        if (!items.length) return null;
        const hit = items.filter((l) => want.includes(txt(l)));
        for (const l of hit) if (!l.querySelector('input').checked) l.querySelector('input').click();
        document.activeElement.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true}));
        return hit.map(txt);
    """)
    if not picked or len(picked) != len(uids):
        state = js("return {pops: $$('.exp-pop.open').length, items: $$('.exp-ti').length,"
                   " main: txt(document.querySelector('#main')).slice(0, 200)};", cdp, session_id)
        return names, [f"в списке камер нет {names}: отмечены {picked}; " + json.dumps(state, ensure_ascii=False)]
    return names, []


# Группа «Архив камеры» консоли: без getUnitTimeline консоль снимает и getUnitRecordingDays
# (../consolem/webui/src/core/kinds/declared.ts:36, :47-48). getUnitPlayback с da642c33 (ответ на 120547Z) —
# по желанию: дни с записью консоль спрашивает и без него.
ARCHIVE_GROUP = ("getUnitTimeline",)


def recording_days_declared(operations):
    """Спрашивает ли календарь выгрузки дни с записью: can("getUnitRecordingDays") после снятия неполных групп
    (../consolem/webui/src/form/export/Calendar.tsx:39)."""
    ops = set(operations)
    return "getUnitRecordingDays" in ops and all(op in ops for op in ARCHIVE_GROUP)


def check_timeline(cdp, session_id, camera_uid=EXPORT_CAMERAS[0]):
    """План 2.1, раздел 2.1, п. 3: шкала и календарь дней с записью.

    Шкалу читает страница (fetch через прокси, как клиент API консоли), календарь открывает форма выгрузки
    (кнопка «Выбрать дату», ../consolem/webui/src/form/export/Periods.tsx:42-50): дни, которые сервер назвал
    пустыми (GET /units/{uid}/recording-days), в нём выключены (Calendar.tsx:82-89). Форма остаётся открытой
    для check_export."""
    uid = camera_uid
    page = js("""
        const q = new URLSearchParams({from: new Date(Date.now() - 864e5).toISOString(), to: new Date().toISOString(),
                                       limit: '500'});
        const r = await fetch('backend/units/' + """ + json.dumps(uid) + """ + '/timeline?' + q);
        if (!r.ok) return {error: r.status + ' ' + (await r.text()).slice(0, 200)};
        const x = await r.json();
        return {spans: x.items.length, gone: x.unavailable.length};
    """, cdp, session_id, wait=True, timeout=10)
    if not page or page.get("error") or not page.get("spans") or page.get("gone"):
        return ["Шкала: " + json.dumps(page, ensure_ascii=False)]
    if not open_section(cdp, session_id, "Экспорт", "Новая выгрузка"):
        return ["Календарь: раздел «Экспорт» с формой «Новая выгрузка» не открылся за 10 с."]
    _, problems = pick_cameras(cdp, session_id, [uid])
    if problems:
        return ["Календарь: " + p for p in problems]
    if not wait_js(cdp, session_id, "const b = document.querySelector('#main button[aria-label=\"Выбрать дату\"]');"
                                    " b?.click(); return !!b;"):
        return ["Календарь: нет кнопки «Выбрать дату» за 10 с."]
    operations = js("const r = await fetch('backend/reference'); return (await r.json()).capabilities?.operations || [];",
                    cdp, session_id, wait=True, timeout=10) or []
    if not recording_days_declared(operations):
        # ПП-2 пина 0df3d9d: группа архива неполная (РВ-6 (а)) — консоль не спрашивает дни, выключение пустых дней
        # не проверить. Проверяем только, что календарь открылся. Вернуть проверку после ответа на 120547Z.
        shown = None
        deadline = time.monotonic() + 10
        while not shown and time.monotonic() < deadline:
            shown = js("return $$('.exp-cal-d').length;", cdp, session_id)
            time.sleep(0.2)
        if not shown:
            return ["Календарь: не показан за 10 с."]
        missing = [op for op in ("getUnitRecordingDays", *ARCHIVE_GROUP) if op not in operations]
        js("document.querySelector('#main button[aria-label=\"Выбрать дату\"]')?.click(); return true;", cdp, session_id)
        print(f"TIMELINE pass: спанов за сутки {page['spans']}; календарь формы выгрузки показан, дней {shown}; "
              f"выключение пустых дней не проверено: консоль не спрашивает дни без {missing} (группа архива)")
        return []
    expression = """
        const start = byLabel(document.querySelector('#main'), 'Начало')?.value.match(/^\\d+\\.(\\d+)\\.(\\d+)/);
        const days = $$('.exp-cal-d');
        if (!start || !days.length) return null;
        const month = start[2] + '-' + start[1];
        const last = new Date(+start[2], +start[1], 0).getDate();
        const r = await fetch('backend/units/' + """ + json.dumps(uid) + """ + '/recording-days?from=' + month + '-01&to='
                              + month + '-' + String(last).padStart(2, '0'));
        const answer = (await r.json()).days || [];
        const off = answer.filter((d) => d.recorded === false).map((d) => +d.date.slice(-2));
        const open = off.filter((n) => days[n - 1] && !days[n - 1].disabled);
        return open.length ? null : {answered: answer.length, on: days.filter((d) => !d.disabled).length, days: days.length};
    """
    deadline = time.monotonic() + 10
    while not (days := js(expression, cdp, session_id, wait=True)):
        if time.monotonic() >= deadline:
            return ["Календарь: пустые дни сервера не выключены за 10 с или календарь не показан."]
        time.sleep(0.2)
    if not days["answered"]:
        return ["Календарь: " + json.dumps(days, ensure_ascii=False)]
    js("document.querySelector('#main button[aria-label=\"Выбрать дату\"]')?.click(); return true;", cdp, session_id)
    print(f"TIMELINE pass: спанов за сутки {page['spans']}; календарь формы выгрузки: доступны {days['on']} дней из {days['days']}")
    return []


def check_export(cdp, session_id, cameras=EXPORT_CAMERAS):
    """План 2.1, раздел 2.1, п. 5: форма «Новая выгрузка» — камеры с паролем, ход, итог, файлы.

    Кнопка «Экспорт» формы (.main-actions) — POST /exports; итог консоль показывает без перезагрузки: части
    «готово» и файлы (../consolem/webui/e2e/react/export.spec.ts:25-46). Отрезок — час внутри сетки истории
    подделки (3 часа записи, час дыры: tests/scenarios/export_test.go, exportBody). Поля времени консоль
    показывает в поясе домена: сдвиг берём из поля «Конец» (по умолчанию — сейчас)."""
    first_event = len(cdp.events)
    started = time.monotonic()
    secret = "smoke-not-a-secret"
    count = js("return $$('#main .exp-cam').length;", cdp, session_id)
    if count != 1:
        return [f"Выгрузка: в форме {count} камер, ждали одну после проверки календаря."]
    _, problems = pick_cameras(cdp, session_id, cameras)
    if problems:
        return ["Выгрузка: " + p for p in problems]
    if cameras == EXPORT_CAMERAS:
        want = js("""
            const end = byLabel(document.querySelector('#main'), 'Конец');
            const m = end?.value.match(/(\\d+)\\.(\\d+)\\.(\\d+) (\\d+):(\\d+):(\\d+)/);
            if (!m) return null;
            const shift = Math.round((Date.UTC(+m[3], +m[2] - 1, +m[1], +m[4], +m[5], +m[6]) - Date.now()) / 9e5) * 9e5;
            const text = (ms) => { const d = new Date(ms + shift), p = (n) => String(n).padStart(2, '0');
                return `${p(d.getUTCDate())}.${p(d.getUTCMonth() + 1)}.${d.getUTCFullYear()} `
                    + `${p(d.getUTCHours())}:${p(d.getUTCMinutes())}:${p(d.getUTCSeconds())}`; };
            const from = Math.floor(Date.now() / 144e5) * 144e5 - 144e5 + 18e5;
            return {'Начало': text(from), 'Конец': text(from + 36e5), 'Пароль': """ + json.dumps(secret) + """};
        """, cdp, session_id)
        if not want:
            return ["Выгрузка: нет поля «Конец» со временем."]
    else:
        want = {"Пароль": secret}
    # По одному полю за вызов: поле времени принимает значение по Enter (LateInput, fields.tsx:108), и правка
    # двух полей в одном вызове теряет вторую при перерисовке формы.
    for label, value in want.items():
        js("const e = byLabel(document.querySelector('#main'), " + json.dumps(label) + "); fill(e, "
           + json.dumps(value) + "); enter(e); e.blur(); return true;", cdp, session_id)
        time.sleep(0.3)
    filled = js("return Object.fromEntries(" + json.dumps(list(want)) + ".map((l) => "
                "[l, byLabel(document.querySelector('#main'), l)?.value]));", cdp, session_id)
    if filled != want:
        return ["Выгрузка: поля формы не приняли значения: " + json.dumps({"ждали": {**want, "Пароль": "…"},
                "стало": {**(filled or {}), "Пароль": "…"}}, ensure_ascii=False)]
    go = "const b = btn(document.querySelector('#main .main-actions'), 'Экспорт'); b?.click(); return !!b;"
    if not wait_js(cdp, session_id, go):
        why = js("return txt(document.querySelector('#main')).slice(0, 400);", cdp, session_id)
        return ["Выгрузка: нет включённой кнопки «Экспорт» за 10 с: " + str(why)]
    request_id, response = wait_response(cdp, first_event, "POST", "/exports")
    if response is None or response.get("status") != 202:
        return [f"Выгрузка: POST /exports → {response.get('status') if response else 'нет ответа'}, ждали 202."]
    if secret in response_body(cdp, session_id, request_id):
        return ["Выгрузка: пароль вернулся в ответе POST /exports."]
    state = """
        const tables = $$('#main table');
        const parts = tables.find((t) => $$('th', t).some((h) => txt(h) === 'Состояние'));
        if (!parts || !btn(document.querySelector('#main'), 'Скачать')) return null;
        const col = $$('th', parts).findIndex((h) => txt(h) === 'Состояние');
        // Ячейка: состояние части, затем пояснения .sub — код и «с пропусками» (Job.tsx:75-81).
        const cells = $$('tbody tr', parts).map((r) => r.children[col]);
        const rows = cells.map((c) => txt(c?.querySelector('span')));
        const partial = cells.filter((c) => txt(c).includes('с пропусками')).length;
        const files = tables.filter((t) => t !== parts).flatMap((t) => $$('tr td:first-child', t).map(txt));
        return {parts: rows.filter((s) => s === 'готово').length, rows, partial, files};
    """
    seen = wait_js(cdp, session_id, state, timeout=20)
    if not seen:
        now = js("return txt(document.querySelector('#main')).slice(0, 300);", cdp, session_id)
        return [f"Выгрузка: за 20 с нет итога с «Скачать»: {now}"]
    if seen["parts"] != len(cameras) or not seen["files"] or not all(name.endswith(".zip") for name in seen["files"]):
        return ["Выгрузка: " + json.dumps(seen, ensure_ascii=False)]
    print(f"EXPORT pass: форма → POST /exports → 202; итог в консоли через {time.monotonic() - started:.2f} с, "
          f"частей «готово» {seen['parts']} (с пропусками {seen['partial']}), файлов ZIP {len(seen['files'])}")
    return []


def check_add_device(cdp, session_id):
    """D3 (план 1.3): мастер «Добавить устройства» → «По адресу» → «В план» → «Далее» → «Добавить 1 устройство».

    Поля — по подписям (../consolem/webui/e2e/react/add.spec.ts:21-37). Камера с записью «По движению» идёт
    с детектором (подсказка мастера). Ждём POST /units → 200 со строкой в done, камеру и детектор в ответе,
    пароль не в ответе; новая камера — без папки, её показывает «Перейти» итога мастера: имя — в дереве."""
    password = "smoke-not-a-secret"
    name = "Дым мастер " + time.strftime("%H%M%S")
    first_event = len(cdp.events)
    first_dialog = len(cdp.dialogs)
    # Мастер — с карточки домена (../consolem/webui/e2e/react/add.spec.ts:40): у карточки папки вместо
    # «Добавить устройства» — «Добавить в папку».
    domain = js("return fetch('backend/units?implements=core.domain%2F1').then((r) => r.json())"
                ".then((x) => x.items[0]?.uid);", cdp, session_id, wait=True)
    if not domain:
        return ["Мастер: нет домена в GET /units?implements=core.domain/1."]
    # Мастер сразу отказывает адресу, который уже есть в домене («Устройство с таким адресом уже есть»), а набор
    # подделки живёт между прогонами: адрес — свободный из 192.0.2.0/24 (поиск как у мастера: q и fields=ip).
    ip = js("""
        const x = await fetch('backend/units?q=192.0.2.&fields=ip&limit=1000').then((r) => r.json());
        const used = new Set(x.items.map((u) => u.properties?.ip));
        for (let n = 150; n < 400; n++) { const ip = '192.0.2.' + (n % 254 + 1); if (!used.has(ip)) return ip; }
        return null;
    """, cdp, session_id, wait=True, timeout=10)
    if not ip:
        return ["Мастер: нет свободного адреса в 192.0.2.0/24."]
    if not open_section(cdp, session_id, "Оборудование", ""):
        return ["Мастер: раздел «Оборудование» не открылся за 10 с."]
    evaluate(cdp, session_id, "location.hash = " + json.dumps("node=" + domain + "&tab=gen"))
    if not wait_js(cdp, session_id, "const b = btn(document.querySelector('#main'), 'Добавить устройства'); b?.click(); return !!b;"):
        return ["Мастер: нет кнопки «Добавить устройства» за 10 с."]
    if not wait_js(cdp, session_id, "const t = $$('[role=tab]', dialog('Что добавить')).find((x) => txt(x) === 'По адресу');"
                                    " t?.click(); return !!t && !!byLabel(dialog('Что добавить'), 'IP-адрес');"):
        return ["Мастер: нет вкладки «По адресу» с полем «IP-адрес» за 10 с."]
    # Производитель меняет список моделей и саму модель: модель — после того, как список сменился.
    js("fill(byLabel(dialog('Что добавить'), 'Производитель'), 'Axis'); return true;", cdp, session_id)
    time.sleep(0.8)
    # Список моделей производителя приходит позже и ставит первую модель: повторяем, пока значение не удержится.
    model = "byLabel(dialog('Что добавить'), 'Модель')"
    deadline = time.monotonic() + 10
    while True:
        if js("return " + model + ".value;", cdp, session_id) != "P3245-LV":
            js("fill(" + model + ", 'P3245-LV'); " + model + ".blur(); return true;", cdp, session_id)
        time.sleep(0.8)
        if js("return " + model + ".value;", cdp, session_id) == "P3245-LV" or time.monotonic() >= deadline:
            break
    opened = js("""
        const w = dialog('Что добавить');
        const set = (label, v) => { const e = byLabel(w, label); fill(e, v); e.blur(); };
        set('IP-адрес', """ + json.dumps(ip) + """);
        set('Имя пользователя', 'operator');
        set('Пароль', """ + json.dumps(password) + """);
        set('Название', """ + json.dumps(name, ensure_ascii=False) + """);
        if (byLabel(w, 'Запись').value !== 'motion') set('Запись', 'motion');
        return {server: byLabel(w, 'Сервер:')?.value || '', model: byLabel(w, 'Модель').value,
                record: byLabel(w, 'Запись').value};
    """, cdp, session_id)
    if not opened or not opened.get("server") or opened.get("model") != "P3245-LV" or opened.get("record") != "motion":
        return ["Мастер: поля не заполнены или нет сервера: " + json.dumps(opened, ensure_ascii=False)]
    for want in ("'В план'", "'Далее'", "/^Добавить \\d+ устройств/"):
        if not wait_js(cdp, session_id, "const b = btn(dialog('Добавить устройства'), " + want + "); b?.click(); return !!b;",
                       timeout=5):
            plan = js("return txt(dialog('Добавить устройства')).slice(0, 400);", cdp, session_id)
            return [f"Мастер: нет включённой кнопки {want} за 5 с; окно: " + " ".join(str(plan).split())]
        time.sleep(0.2)
    # Вопрос о предупреждениях плана (../consolem/webui/e2e/react/add.spec.ts:28-29) — если есть.
    wait_js(cdp, session_id, "const b = btn(null, /^Добавить \\d+$/); b?.click(); return !!b;", timeout=1)
    started = time.monotonic()
    request_id, response = wait_response(cdp, first_event, "POST", "/units")
    if request_id is None:
        return ["Мастер: WebUI не отправил POST /units за 10 с."]
    if response is None:
        return ["Мастер: нет ответа на POST /units за 10 с."]
    body = response_body(cdp, session_id, request_id)
    status = response.get("status")
    if status != 200:
        dialogs = " | ".join(d["type"] + ": " + d["text"] for d in cdp.dialogs[first_dialog:])
        return [f"Мастер: POST /units → {status}: " + " ".join(body.split())[:500] + ("; диалоги: " + dialogs if dialogs else "")]
    result = json.loads(body)
    if len(result.get("done", [])) != 1 or result.get("failed"):
        return ["Мастер: строка не создана: " + " ".join(body.split())[:500]]
    units = result["done"][0].get("units", [])
    kinds = sorted(unit.get("kind", "") for unit in units)
    if "camera" not in kinds or "det" not in kinds:
        return [f"Мастер: в ответе нет камеры с детектором: виды {kinds}"]
    if password in body:
        return ["Мастер: пароль камеры вернулся в ответе POST /units."]
    camera = next(unit for unit in units if unit.get("kind") == "camera")
    if not wait_js(cdp, session_id, "const b = btn(dialog('Добавить устройства'), 'Перейти'); b?.click(); return !!b;", timeout=5):
        return ["Мастер: POST /units → 200, но в итоге мастера нет «Перейти»."]
    deadline = time.monotonic() + LIVE_DEADLINE
    while time.monotonic() < deadline:
        if evaluate(cdp, session_id, tree_has(name)) is True:
            identifier = (camera.get("properties") or {}).get("identifier", "")
            print(f"ADD pass: мастер → POST /units → 200; камера uid={camera.get('uid')} номер={identifier or '—'}, "
                  f"виды {kinds}, в дереве через {time.monotonic() - started:.2f} с")
            return []
        time.sleep(0.1)
    return [f"Мастер: POST /units → 200, но камера «{name}» не появилась в дереве за {LIVE_DEADLINE} с."]


def steps(cdp, session_id, cards, control, targets=None):
    """Шаги проверки React-консоли по порядку; каждый возвращает список проблем."""
    targets = targets or {"move_folder": MOVE_FOLDER_UID, "export_cameras": EXPORT_CAMERAS}
    move_folder = targets.get("move_folder")
    export_cameras = targets.get("export_cameras") or EXPORT_CAMERAS

    def page():
        return check_dom(evaluate(cdp, session_id, DOM_EXPRESSION))

    def card_list():
        # Поток — не узел дерева: его проверяют колонки «Параметры потоков» на вкладке «Видео» камеры.
        for kind in ("camera", "det", "server", "archive.local"):
            uid = cards[kind]["uid"]
            problems = open_card(cdp, session_id, kind, uid)
            if problems:
                return problems
            print(f"CARD pass: {kind} uid={uid}")
        return []

    def live():
        if not control_available(control):
            print(f"LIVE skip: /control недоступен ({control or 'не задан'})")
            return []
        camera_uid = cards["camera"]["uid"]
        open_card(cdp, session_id, "camera", camera_uid)
        if not wait_stream_settled(cdp):
            return ["За 10 с WebUI не перестал переоткрывать поток."]
        name = "Дым " + time.strftime("%H%M%S")
        problems, elapsed = live_rename(cdp, session_id, control, camera_uid, name)
        if not problems:
            print(f"LIVE pass: camera uid={camera_uid} новое имя в дереве через {elapsed:.2f} с")
        return problems

    return [
        page,
        card_list,
        lambda: check_k9(cdp, session_id, cards["camera"]["uid"]),
        live,
        lambda: check_folder_move(cdp, session_id, move_folder),
        lambda: check_timeline(cdp, session_id, export_cameras[0]),
        lambda: check_export(cdp, session_id, export_cameras),
        lambda: check_add_device(cdp, session_id),
    ]


def default_build():
    """Папка сборки пина контракта: .run/webui/<commit из api/PIN> (scripts/webui-build.sh)."""
    for line in (REPO / "api" / "PIN").read_text(encoding="utf-8").splitlines():
        if line.startswith("commit="):
            return REPO / ".run" / "webui" / line.split("=", 1)[1].strip()
    raise RuntimeError("нет строки commit= в api/PIN")


def start_proxy(root, stand):
    """Прокси показа (scripts/webui-proxy.py) в этом процессе на свободном порту: сборка, config.json, /backend → stand."""
    spec = importlib.util.spec_from_file_location("webui_proxy", REPO / "scripts" / "webui-proxy.py")
    proxy = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(proxy)
    target = urllib.parse.urlsplit(stand)
    server = proxy.Server(("127.0.0.1", 0), proxy.make_handler(root, (target.hostname, target.port or 80)))
    server.RequestHandlerClass.log_message = lambda *args: None
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server, f"http://127.0.0.1:{server.server_port}/"


def run_smoke(stand, control, build=None, webui=None):
    started = time.monotonic()
    chrome = shutil.which("google-chrome") or shutil.which("chromium")
    if not chrome:
        print("Не найден google-chrome или chromium.")
        return 2
    proxy = None
    if webui:
        url = webui
    else:
        build = Path(build) if build else default_build()
        if not (build / "index.html").is_file():
            print(f"Нет сборки консоли {build}: соберите её командой make webui-build.")
            return 2
        proxy, url = start_proxy(build, stand)
    ready_expression = READY_EXPRESSION
    process = None
    cdp = None
    problems = []
    checked_event_count = None
    with tempfile.TemporaryDirectory(prefix="configurator-smoke-") as tmp:
        try:
            list_units = lambda query: load_units(stand, query)
            cards = select_cards(list_units)
            targets = select_targets(list_units, cards)
            process, cdp = launch_chrome(chrome, f"{tmp}/profile")
            target = cdp.call("Target.createTarget", {"url": url})
            attached = cdp.call("Target.attachToTarget", {"targetId": target["targetId"], "flatten": True})
            session_id = attached["sessionId"]
            for domain in ("Runtime", "Log", "Network", "Page"):
                cdp.call(domain + ".enable", session_id=session_id)
            deadline = time.monotonic() + 30
            while True:
                ready = evaluate(cdp, session_id, ready_expression, timeout=max(0.001, deadline - time.monotonic()))
                if ready is True:
                    break
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    problems.append("За 30 с дерево не построено.")
                    break
                time.sleep(min(0.25, remaining))
            cdp.drain()
            step_list = [] if problems else steps(cdp, session_id, cards, control, targets)
            for step in step_list:
                problems.extend(step())
                cdp.drain()
                checked_event_count = len(cdp.events)
                if problems:
                    break
        except (KeyError, OSError, RuntimeError, TimeoutError, ValueError, urllib.error.URLError) as error:
            problems.append(str(error))
        finally:
            close_chrome(process, cdp)
            if proxy is not None:
                proxy.shutdown()
                proxy.server_close()
    if cdp is not None:
        events = cdp.events if checked_event_count is None else cdp.events[:checked_event_count]
        errors, allowed = console_report(events)
        problems.extend("Ошибка консоли: " + error for error in errors)
        for info in allowed:
            print(info)
    elapsed = time.monotonic() - started
    what = "React-консоль"
    if problems:
        for problem in problems:
            print(problem)
        print(f"SMOKE fail ({what}, {elapsed:.1f} с)")
        return 1
    print(f"SMOKE pass: WebUI ({what}) запустился, дерево построено, ошибок консоли нет. ({elapsed:.1f} с)")
    return 0


def main():
    parser = argparse.ArgumentParser(description="Дымовая проверка запуска WebUI consolem.")
    parser.add_argument("--stand", default="http://127.0.0.1:18080")
    parser.add_argument("--control", default="http://127.0.0.1:21110", help="управление поддельного NGP (make run2)")
    parser.add_argument("--build", help="сборка React-консоли (по умолчанию .run/webui/<пин из api/PIN>)")
    parser.add_argument("--webui", help="адрес уже запущенного прокси показа вместо своего, например http://127.0.0.1:8000/")
    args = parser.parse_args()
    return run_smoke(args.stand, args.control, build=args.build, webui=args.webui)


if __name__ == "__main__":
    raise SystemExit(main())
