import argparse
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
from html.parser import HTMLParser
from pathlib import Path


FORBIDDEN_SECTIONS = ("Автоматизация", "Права", "Журнал")
READY_EXPRESSION = "window.appReadyDone === true && document.querySelector('#tree .n') !== null"
DOM_EXPRESSION = "document.documentElement.outerHTML"
VOID_ELEMENTS = {
    "area", "base", "br", "col", "embed", "hr", "img", "input",
    "link", "meta", "param", "source", "track", "wbr",
}


class PageParser(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.stack = []
        self.tree_node = False
        self.bk_warn = False
        self.rail_text = []

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        classes = set(attrs.get("class", "").split())
        parent = self.stack[-1] if self.stack else ("", False, False)
        in_tree = parent[1] or attrs.get("id") == "tree"
        in_rail = parent[2] or "rail" in classes
        if parent[1] and "n" in classes:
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
        problems.append("В DOM нет узла #tree .n.")
    rail_text = " ".join(page.rail_text)
    if "Оборудование" not in rail_text:
        problems.append("В .rail нет раздела «Оборудование».")
    forbidden = [name for name in FORBIDDEN_SECTIONS if name in rail_text]
    if forbidden:
        problems.append("В .rail есть скрытые разделы: " + ", ".join(forbidden) + ".")
    if page.bk_warn:
        problems.append("В DOM есть плашка .bk-warn.")
    return problems


class CardParser(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.stack = []
        self.selected_uids = set()
        self.detector_uids = set()
        self.card_count = 0
        self.stream_count = 0
        self.editable_codec = False

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        classes = set(attrs.get("class", "").split())
        in_main = bool(self.stack and self.stack[-1][1]) or attrs.get("id") == "main"
        if in_main and "cr-last" in classes and attrs.get("data-id"):
            self.selected_uids.add(attrs["data-id"])
        if in_main and attrs.get("data-dw"):
            self.detector_uids.add(attrs["data-dw"])
        if in_main and "card" in classes:
            self.card_count += 1
        if in_main and "cv-sp" in classes:
            self.stream_count += 1
        codec = (
            attrs.get("data-df") in ("codec", "Кодек")
            or attrs.get("data-sf") == "codec"
            or attrs.get("data-xf") == "codec"
        )
        if tag in ("input", "select", "textarea") and codec:
            if "readonly" not in attrs and "disabled" not in attrs:
                self.editable_codec = True
        if tag not in VOID_ELEMENTS:
            self.stack.append((tag, in_main))

    def handle_startendtag(self, tag, attrs):
        self.handle_starttag(tag, attrs)
        if tag not in VOID_ELEMENTS:
            self.handle_endtag(tag)

    def handle_endtag(self, tag):
        for index in range(len(self.stack) - 1, -1, -1):
            if self.stack[index][0] == tag:
                del self.stack[index:]
                break


def check_card_dom(dom, kind, uid, require_streams=True):
    page = CardParser()
    page.feed(dom)
    page.close()
    problems = []
    # ../consolem/index.html:9183,12262 — открытый объект в пути и содержимое карточки.
    if uid not in page.selected_uids:
        problems.append(f"Карточка {kind} не открылась: нет #main .cr-last[data-id] с uid объекта.")
    elif kind == "det" and uid not in page.detector_uids:
        # ../consolem/index.html:15321-15346 — у детектора своя разметка .dw вместо .card.
        problems.append("Карточка det открылась без #main .dw[data-dw].")
    elif kind != "det" and page.card_count == 0:
        problems.append(f"Карточка {kind} открылась без #main .card.")
    # ../consolem/index.html:19077-19084 — видимый список потоков камеры.
    if kind == "camera" and require_streams and page.stream_count == 0:
        problems.append("У камеры пустой список потоков (.cv-sps .cv-sp).")
    # ../consolem/index.html:4213,4739-4779 — правимость задаёт схема вида и атрибуты поля.
    if page.editable_codec:
        problems.append("Поле codec правится.")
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
                path = urllib.parse.urlparse(request.get("url", "")).path
                # ../consolem/index.html:12824-12847,13273-13274 — WebUI запускает поиск без can("startDiscovery").
                if request.get("method") == "POST" and response.get("status") == 404:
                    if re.fullmatch(r"/domains/[^/]+/discovery", path):
                        discovery = True
                        allowed.append(
                            f"INFO допуск: POST {path} → 404 "
                            "(запрос api/requests/2026-11-15-072855Z-ngp-discovery-without-can-request.md)"
                        )
                        break
                # ../consolem/api/BACKEND.md:236 — PUT watch не тому экземпляру — 404, форма переоткрывает
                # поток с ?watch=. За чередователем стенда так уходит около половины PUT (ADR-019).
                if request.get("method") == "PUT" and response.get("status") == 404:
                    if re.fullmatch(r"/stream/[^/]+/watch", path):
                        discovery = True
                        allowed.append(
                            "INFO допуск: PUT /stream/{clientId}/watch → 404 — поток на другом экземпляре "
                            "(../consolem/api/BACKEND.md:236, ADR-019)"
                        )
                        break
            if not discovery:
                errors.append(text)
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


def evaluate(cdp, session_id, expression, timeout=5):
    result = cdp.call(
        "Runtime.evaluate",
        {"expression": expression, "returnByValue": True},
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
    # Список потоков камеры есть только на вкладке видео (vid); на вкладке gen его нет.
    tab = tab or ("vid" if kind == "camera" else "gen")
    # ../consolem/index.html:8055-8069 — переход к объекту по #node=<uid>.
    fragment = urllib.parse.urlencode({"node": uid, "tab": tab})
    evaluate(
        cdp,
        session_id,
        "location.hash = " + json.dumps(fragment) + "; applyDeepLink()",
    )
    deadline = time.monotonic() + 30
    problems = []
    while True:
        dom = evaluate(
            cdp,
            session_id,
            DOM_EXPRESSION,
            timeout=max(0.001, deadline - time.monotonic()),
        )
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


def wait_stream_settled(cdp, quiet=1.0, timeout=10):
    """Ждать, пока WebUI quiet секунд не открывает поток и не шлёт PUT watch.

    После открытия карточки форма меняет список наблюдаемых; PUT на чужой экземпляр получает 404,
    и форма переоткрывает поток и перечитывает кэш (../consolem/api/BACKEND.md:236). Правка в это окно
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
            if re.fullmatch(r"/stream(/[^/]+/watch)?", urllib.parse.urlparse(url).path):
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


def report_k9(cdp, session_id, camera_uid):
    first_dialog = len(cdp.dialogs)
    try:
        problems = open_card(cdp, session_id, "camera", camera_uid, tab="gen")
        if problems:
            print("INFO К-9: карточка камеры не открылась: " + " ".join(problems))
            return
        first_event = len(cdp.events)
        edit = evaluate(
            cdp,
            session_id,
            """(() => {
                const el = document.querySelector('#main input[data-df="Имя"]:not([readonly]):not([disabled])');
                if (!el) return {ok: false};
                const from = el.value;
                el.value = from + ' · К-9';
                el.dispatchEvent(new Event('input', {bubbles: true}));
                return {ok: true, field: el.dataset.df, from, to: el.value};
            })()""",
        )
        if not edit or not edit.get("ok"):
            print("INFO К-9: правимого поля «Имя» в карточке камеры нет; запрос не отправлялся.")
            return
        deadline = time.monotonic() + 10
        while True:
            clicked = evaluate(
                cdp,
                session_id,
                """(() => {
                    const button = document.querySelector('#cardFoot button.pri');
                    if (!button) return false;
                    button.click();
                    return true;
                })()""",
            )
            if clicked:
                modal = evaluate(
                    cdp,
                    session_id,
                    "document.querySelector('#bmodal.open #bmFoot button.pri') !== null",
                )
                if modal is True:
                    break
            if time.monotonic() >= deadline:
                print("INFO К-9: WebUI не показал план сохранения за 10 с; запрос не отправлялся.")
                return
            time.sleep(0.1)
        evaluate(
            cdp,
            session_id,
            "document.querySelector('#bmodal.open #bmFoot button.pri').click()",
        )
        request = None
        response = None
        response_id = None
        finished = False
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline and not (response and finished):
            cdp.drain()
            for event in cdp.events[first_event:]:
                method = event.get("method")
                params = event.get("params", {})
                if method == "Network.requestWillBeSent":
                    candidate = params.get("request", {})
                    path = urllib.parse.urlparse(candidate.get("url", "")).path
                    if candidate.get("method") == "POST" and path == "/operations":
                        request = candidate
                        response_id = params.get("requestId")
                elif method == "Network.responseReceived" and params.get("requestId") == response_id:
                    response = params.get("response")
                elif method == "Network.loadingFinished" and params.get("requestId") == response_id:
                    finished = True
            if not (response and finished):
                time.sleep(0.1)
        body = None
        if response_id and response and finished:
            try:
                result = cdp.call(
                    "Network.getResponseBody",
                    {"requestId": response_id},
                    session_id=session_id,
                )
                body = result.get("body", "")
            except (OSError, RuntimeError, TimeoutError) as error:
                body = "тело не прочитано: " + str(error)
        ui = evaluate(
            cdp,
            session_id,
            """({
                toast: document.querySelector('#tt')?.textContent || '',
                title: document.querySelector('#bmTitle')?.textContent || '',
                report: document.querySelector('#bmBody')?.innerText || ''
            })""",
        ) or {}
        ui_text = " | ".join(
            part for part in (ui.get("toast"), ui.get("title"), ui.get("report")) if part
        )
        request_text = "запрос не обнаружен"
        if request:
            request_text = request.get("method", "") + " " + request.get("url", "")
            if request.get("postData") is not None:
                request_text += " · " + request["postData"]
        response_text = "ответ не обнаружен"
        if response:
            response_text = "HTTP " + str(response.get("status", "?"))
            if response.get("statusText"):
                response_text += " " + response["statusText"]
            if body is not None:
                response_text += " · " + body
        clean = lambda value: " ".join(str(value or "").split())[:4000]
        dialog_text = " | ".join(
            dialog["type"] + ": " + dialog["text"] for dialog in cdp.dialogs[first_dialog:]
        )
        print(
            "INFO К-9: поле "
            + str(edit.get("field"))
            + "; WebUI: "
            + clean(ui_text or "сообщения нет")
            + ("; диалоги: " + clean(dialog_text) if dialog_text else "")
            + "; запрос: "
            + clean(request_text)
            + "; ответ: "
            + clean(response_text)
        )
    except (KeyError, OSError, RuntimeError, TimeoutError, ValueError) as error:
        dialog_text = " | ".join(
            dialog["type"] + ": " + dialog["text"] for dialog in cdp.dialogs[first_dialog:]
        )
        print(
            "INFO К-9: сценарий остановился: "
            + str(error)
            + ("; диалоги: " + dialog_text if dialog_text else "")
        )


def run_smoke(page, stand, control):
    started = time.monotonic()
    chrome = shutil.which("google-chrome") or shutil.which("chromium")
    if not chrome:
        print("Не найден google-chrome или chromium.")
        return 2
    url = page.resolve().as_uri() + "?api=" + urllib.parse.quote(stand, safe=":/")
    process = None
    cdp = None
    problems = []
    checked_event_count = None
    with tempfile.TemporaryDirectory(prefix="configurator-smoke-") as tmp:
        try:
            cards = select_cards(lambda query: load_units(stand, query))
            process, cdp = launch_chrome(chrome, f"{tmp}/profile")
            target = cdp.call("Target.createTarget", {"url": url})
            attached = cdp.call(
                "Target.attachToTarget",
                {"targetId": target["targetId"], "flatten": True},
            )
            session_id = attached["sessionId"]
            cdp.call("Runtime.enable", session_id=session_id)
            cdp.call("Log.enable", session_id=session_id)
            cdp.call("Network.enable", session_id=session_id)
            cdp.call("Page.enable", session_id=session_id)
            deadline = time.monotonic() + 30
            while True:
                ready = evaluate(
                    cdp,
                    session_id,
                    READY_EXPRESSION,
                    timeout=max(0.001, deadline - time.monotonic()),
                )
                if ready is True:
                    break
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    problems.append("За 30 с дерево не построено.")
                    break
                time.sleep(min(0.25, remaining))
            if not problems:
                problems.extend(check_dom(evaluate(cdp, session_id, DOM_EXPRESSION)))
            cdp.drain()
            if not problems:
                # Поток — не узел дерева WebUI: hwAddRow не кладёт stream в индекс (../consolem/index.html:5336-5344),
                # и ссылка #node=<uid потока> не открывается. Поток проверяет список .cv-sp в карточке камеры.
                for kind in ("camera", "det", "server", "archive.local"):
                    uid = cards[kind]["uid"]
                    card_problems = open_card(cdp, session_id, kind, uid)
                    if card_problems:
                        problems.extend(card_problems)
                        break
                    print(f"CARD pass: {kind} uid={uid}")
                cdp.drain()
                checked_event_count = len(cdp.events)
            if not problems:
                report_k9(cdp, session_id, cards["camera"]["uid"])
            if not problems:
                # Карточка камеры открыта, и её узел раскрыт в дереве (open_card): имя видно в #tree.
                camera_uid = cards["camera"]["uid"]
                open_card(cdp, session_id, "camera", camera_uid)
                if not wait_stream_settled(cdp):
                    problems.append("За 10 с WebUI не перестал переоткрывать поток.")
                else:
                    name = "Дым " + time.strftime("%H%M%S")
                    live_problems, elapsed = live_rename(cdp, session_id, control, camera_uid, name)
                    problems.extend(live_problems)
                    if not live_problems:
                        print(f"LIVE pass: camera uid={camera_uid} новое имя в дереве через {elapsed:.2f} с")
                cdp.drain()
                checked_event_count = len(cdp.events)
        except (KeyError, OSError, RuntimeError, TimeoutError, ValueError, urllib.error.URLError) as error:
            problems.append(str(error))
        finally:
            close_chrome(process, cdp)
    if cdp is not None:
        events = cdp.events if checked_event_count is None else cdp.events[:checked_event_count]
        errors, allowed = console_report(events)
        problems.extend("Ошибка консоли: " + error for error in errors)
        for info in allowed:
            print(info)
    elapsed = time.monotonic() - started
    if problems:
        for problem in problems:
            print(problem)
        print(f"SMOKE fail ({elapsed:.1f} с)")
        return 1
    print(f"SMOKE pass: WebUI запустился, дерево построено, ошибок консоли нет. ({elapsed:.1f} с)")
    return 0


def main():
    root = Path(__file__).resolve().parents[2]
    parser = argparse.ArgumentParser(description="Дымовая проверка запуска WebUI consolem.")
    parser.add_argument("--page", type=Path, default=root.parent / "consolem" / "index.html")
    parser.add_argument("--stand", default="http://127.0.0.1:18080")
    parser.add_argument("--control", default="http://127.0.0.1:21110",
                        help="управление поддельного NGP (make run2)")
    args = parser.parse_args()
    return run_smoke(args.page, args.stand, args.control)


if __name__ == "__main__":
    raise SystemExit(main())
