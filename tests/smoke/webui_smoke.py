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


FORBIDDEN_SECTIONS = ("Журнал",)
# С 3.2 бакенд объявляет getAccess, и WebUI показывает раздел «Права».
# С 3.3 — операции правил, и WebUI показывает раздел «Автоматизация» (ПП-1 приёмки 3.3).
REQUIRED_SECTIONS = ("Оборудование", "Права", "Автоматизация")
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
    for name in REQUIRED_SECTIONS:
        if name not in rail_text:
            problems.append(f"В .rail нет раздела «{name}».")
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
    # ../consolem/index.html:12028,16590 — открытый объект в пути и содержимое карточки.
    if uid not in page.selected_uids:
        problems.append(f"Карточка {kind} не открылась: нет #main .cr-last[data-id] с uid объекта.")
    elif kind == "det" and uid not in page.detector_uids:
        # ../consolem/index.html:19254-19279 — у детектора своя разметка .dw вместо .card.
        problems.append("Карточка det открылась без #main .dw[data-dw].")
    elif kind != "det" and page.card_count == 0:
        problems.append(f"Карточка {kind} открылась без #main .card.")
    # ../consolem/index.html:24213-24221 — видимый список потоков камеры.
    if kind == "camera" and require_streams and page.stream_count == 0:
        problems.append("У камеры пустой список потоков (.cv-sps .cv-sp).")
    # ../consolem/index.html:5113,5697-5744 — правимость задаёт схема вида и атрибуты поля.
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
    # ../consolem/index.html:10838-10854 — переход к объекту по #node=<uid>.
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


def check_k9(cdp, session_id, camera_uid):
    """К-9 (план 1.2, D2): «Изменить» в карточке камеры → новое имя → «Добавить в план» → сохранить.

    WebUI отправляет правку карточки как POST /operations (../consolem/index.html:10175).
    Ждём 200/202 и новое имя в дереве; NO_ROUTE и любой другой ответ — провал.
    """
    problems = open_card(cdp, session_id, "camera", camera_uid, tab="gen")
    if problems:
        return ["К-9: карточка камеры не открылась: " + " ".join(problems)]
    first_event = len(cdp.events)
    first_dialog = len(cdp.dialogs)
    name_suffix = " К9 " + time.strftime("%H%M%S")
    # Кнопки «Изменить» секций карточки — csEditBtns (../consolem/index.html:16931-16935);
    # поле «Имя» — в секции ident (CS_SEC_FIELDS). Жмём «Изменить», пока поле не станет правимым.
    deadline = time.monotonic() + 10
    edit = None
    while time.monotonic() < deadline:
        edit = evaluate(
            cdp,
            session_id,
            """(() => {
                const sel = '#main input[data-df="Имя"]:not([readonly]):not([disabled])';
                let el = document.querySelector(sel);
                if (!el) {
                    for (const b of document.querySelectorAll('#main .cs-acts button')) {
                        if (b.textContent.trim() !== 'Изменить') continue;
                        b.click();
                        el = document.querySelector(sel);
                        if (el) break;
                    }
                }
                if (!el) return {ok: false};
                const from = el.value;
                el.value = from + """ + json.dumps(name_suffix, ensure_ascii=False) + """;
                el.dispatchEvent(new Event('input', {bubbles: true}));
                const add = el.closest('.card')?.querySelector('.cs-acts button.pri');
                if (!add) return {ok: false, why: 'нет кнопки «Добавить в план»'};
                add.click();
                return {ok: true, from, to: el.value};
            })()""",
        )
        if edit and edit.get("ok"):
            break
        time.sleep(0.2)
    if not edit or not edit.get("ok"):
        return ["К-9: кнопка «Изменить» не открыла поле «Имя» за 10 с" + (": " + edit["why"] if edit and edit.get("why") else "")]
    new_name = edit["to"]
    deadline = time.monotonic() + 10
    while True:
        evaluate(cdp, session_id, "document.querySelector('#cardFoot button.pri')?.click()")
        if evaluate(cdp, session_id, "document.querySelector('#bmodal.open #bmFoot button.pri') !== null") is True:
            break
        if time.monotonic() >= deadline:
            return ["К-9: WebUI не показал план сохранения за 10 с."]
        time.sleep(0.1)
    started = time.monotonic()
    evaluate(cdp, session_id, "document.querySelector('#bmodal.open #bmFoot button.pri').click()")
    response = None
    response_id = None
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline and response is None:
        cdp.drain()
        for event in cdp.events[first_event:]:
            method = event.get("method")
            params = event.get("params", {})
            if method == "Network.requestWillBeSent":
                candidate = params.get("request", {})
                path = urllib.parse.urlparse(candidate.get("url", "")).path
                if candidate.get("method") == "POST" and path.endswith("/operations"):
                    response_id = params.get("requestId")
            elif method == "Network.responseReceived" and response_id and params.get("requestId") == response_id:
                response = params.get("response")
        if response is None:
            time.sleep(0.1)
    if response_id is None:
        return ["К-9: WebUI не отправил POST /operations за 10 с."]
    if response is None:
        return ["К-9: нет ответа на POST /operations за 10 с."]
    status = response.get("status")
    if status not in (200, 202):
        body = ""
        try:
            body = cdp.call("Network.getResponseBody", {"requestId": response_id}, session_id=session_id).get("body", "")
        except (OSError, RuntimeError, TimeoutError) as error:
            body = "тело не прочитано: " + str(error)
        dialogs = " | ".join(d["type"] + ": " + d["text"] for d in cdp.dialogs[first_dialog:])
        return [
            f"К-9: POST /operations → {status}: " + " ".join(body.split())[:500]
            + ("; диалоги: " + dialogs if dialogs else "")
        ]
    expression = "(document.querySelector('#tree')?.textContent || '').includes(" + json.dumps(new_name, ensure_ascii=False) + ")"
    deadline = time.monotonic() + LIVE_DEADLINE
    while time.monotonic() < deadline:
        if evaluate(cdp, session_id, expression) is True:
            print(
                f"K9 pass: «Изменить» → POST /operations → {status}; "
                f"новое имя в дереве через {time.monotonic() - started:.2f} с"
            )
            evaluate(cdp, session_id, "document.querySelector('#bmodal.open') && closeBulkModal()")
            return []
        time.sleep(0.1)
    return [f"К-9: POST /operations → {status}, но имя «{new_name}» не появилось в дереве за {LIVE_DEADLINE} с."]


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


def check_folder_move(cdp, session_id):
    """План 1.3б, раздел 2.1, пп. 1 и 3: перенос папки с подпапками и «Отменить» в тосте.

    Меню «Переместить папку…» вызывает folderMove (../consolem/index.html:18577): POST /operations
    с шагом move, отмена — обратный шаг move из тоста foldmove. Цель — первая папка из foldTargets
    (не сама папка, не подпапка, тот же домен), кроме нынешнего родителя: проверка не зависит от
    того, где папка стоит после показа. Ждём 200/202 на оба POST /operations и родителя в WebUI.
    """
    uid = json.dumps(MOVE_FOLDER_UID)
    picked = evaluate(
        cdp,
        session_id,
        """(() => {
            const id = """ + uid + """;
            const f = folderById(id);
            if (!f) return {ok: false, why: 'папки нет в WebUI'};
            const was = folderParent(id)?.id || null;
            const to = foldTargets(id).find(x => x.id !== was);
            if (!to) return {ok: false, why: 'некуда переносить'};
            return {ok: true, was, to: to.id, name: locName(f), toName: locName(to),
                    subs: (f.folders || []).length};
        })()""",
    )
    if not picked or not picked.get("ok"):
        return ["Перенос папки: " + (picked.get("why") if picked else "WebUI не ответил")]
    parent_is = lambda want: "(folderParent(" + uid + ")?.id || null) === " + json.dumps(want)

    def step(label, action, want):
        first_event = len(cdp.events)
        started = time.monotonic()
        evaluate(cdp, session_id, action)
        request_id, response = wait_response(cdp, first_event, "POST", "/operations")
        if response is None:
            return None, [f"Перенос папки, {label}: нет ответа на POST /operations за 10 с."]
        status = response.get("status")
        if status not in (200, 202):
            body = cdp.call("Network.getResponseBody", {"requestId": request_id}, session_id=session_id).get("body", "")
            return None, [f"Перенос папки, {label}: POST /operations → {status}: " + " ".join(body.split())[:300]]
        deadline = time.monotonic() + LIVE_DEADLINE
        while time.monotonic() < deadline:
            if evaluate(cdp, session_id, parent_is(want)) is True:
                return (status, time.monotonic() - started), []
            time.sleep(0.1)
        return None, [f"Перенос папки, {label}: POST /operations → {status}, но родитель в WebUI не стал {want} за {LIVE_DEADLINE} с."]

    moved, problems = step("перенос", "folderMove(" + uid + ", " + json.dumps(picked["to"]) + ")", picked["to"])
    if problems:
        return problems
    # Тост «Папка перемещена в …» с кнопкой «Отменить» (toastAction, ../consolem/index.html:45930).
    deadline = time.monotonic() + 5
    while evaluate(cdp, session_id, "document.querySelector('#ttu-foldmove .ttu-act') !== null") is not True:
        if time.monotonic() >= deadline:
            toasts = evaluate(cdp, session_id, "[...document.querySelectorAll('[id^=ttu-]')].map(e => e.id + ': ' + e.textContent)")
            return [f"Перенос папки: нет тоста «Отменить» за 5 с; тосты: {toasts}"]
        time.sleep(0.1)
    undo = "document.querySelector('#ttu-foldmove .ttu-act').click()"
    reverted, problems = step("отмена", undo, picked["was"])
    if problems:
        return problems
    print(
        f"MOVE pass: «{picked['name']}» ({picked['subs']} подпапки) → «{picked['toName']}»: "
        f"POST /operations → {moved[0]}, родитель в WebUI через {moved[1]:.2f} с; "
        f"«Отменить» → {reverted[0]}, прежний родитель через {reverted[1]:.2f} с"
    )
    return []


# Камера «Запасной вход» (always) и «Главный вход» набора one-domain, те же uid, что в tests/scenarios/archive_test.go.
EXPORT_CAMERAS = ("30000041-0000-4000-8000-000000000000", "30000013-0000-4000-8000-000000000000")


def check_timeline(cdp, session_id):
    """План 2.1, раздел 2.1, п. 3: шкала и календарь дней с записью.

    Вкладку «Просмотр» со шкалой WebUI показывает только при startUnitLive (../consolem/index.html:15212) —
    это этап 2.2. Поэтому шкалу читает клиент страницы (API.get, ../consolem/index.html:22613), а календарь
    открывает сама форма выгрузки (expCal, ../consolem/index.html:22983): дни без записи в нём выключены.
    """
    uid = json.dumps(EXPORT_CAMERAS[0])
    evaluate(
        cdp,
        session_id,
        "window.smokeTl = null; API.get('/units/' + " + uid + " + '/timeline', "
        "{from: new Date(Date.now() - 864e5).toISOString(), to: new Date().toISOString(), limit: 500})"
        ".then(r => { smokeTl = {spans: r.items.length, gone: r.unavailable.length}; })"
        ".catch(e => { smokeTl = {error: problemText(e)}; })",
    )
    deadline = time.monotonic() + 10
    while (page := evaluate(cdp, session_id, "smokeTl")) is None:
        if time.monotonic() >= deadline:
            return ["Шкала: нет ответа GET /units/{uid}/timeline за 10 с."]
        time.sleep(0.1)
    if page.get("error") or not page.get("spans") or page.get("gone"):
        return ["Шкала: " + json.dumps(page, ensure_ascii=False)]
    evaluate(cdp, session_id, "expFromCam(" + uid + ", 'video')")
    deadline = time.monotonic() + 10
    while evaluate(cdp, session_id, "!!expD && expD.cams.length === 1 && expRefDone && app === 'exp'") is not True:
        if time.monotonic() >= deadline:
            return ["Календарь: форма выгрузки не открылась за 10 с."]
        time.sleep(0.1)
    evaluate(cdp, session_id, "expCal(0, 'from')")
    # Дни, которые сервер назвал пустыми, должны быть выключены; будущие выключены всегда.
    expression = """(() => {
        const month = Object.entries(expDays).find(([k, x]) => k.startsWith(""" + uid + """ + '|') && x && !x.busy);
        const days = [...document.querySelectorAll('[data-exp-cal] .exp-cal-d')];
        if (!month || !days.length) return null;
        const off = Object.entries(month[1].days).filter(([, rec]) => !rec).map(([d]) => +d.slice(-2));
        return {answered: Object.keys(month[1].days).length, on: days.filter(d => !d.disabled).length, days: days.length,
                open: off.filter(n => !days[n - 1].disabled)};
    })()"""
    deadline = time.monotonic() + 10
    while (days := evaluate(cdp, session_id, expression)) is None:
        if time.monotonic() >= deadline:
            return ["Календарь: дни с записью не показаны за 10 с."]
        time.sleep(0.1)
    if not days["answered"] or days["open"]:
        return ["Календарь: " + json.dumps(days, ensure_ascii=False)]
    evaluate(cdp, session_id, "expCal(0, 'from')")
    print(f"TIMELINE pass: спанов за сутки {page['spans']}; календарь формы выгрузки: доступны {days['on']} дней из {days['days']}")
    return []


def check_export(cdp, session_id):
    """План 2.1, раздел 2.1, п. 5: форма «Новая выгрузка» — две камеры с паролем, ход, итог, файлы.

    Кнопка «Экспорт» формы — POST /exports (expGo, ../consolem/index.html:23258); итог консоль узнаёт из
    export.finished (expOnEvent) без перезагрузки. Отрезок — час внутри сетки истории подделки
    (3 часа записи, час дыры: tests/scenarios/export_test.go, exportBody).
    """
    first_event = len(cdp.events)
    started = time.monotonic()
    secret = "smoke-not-a-secret"
    evaluate(
        cdp,
        session_id,
        """(() => {
            const from = Math.floor(Date.now() / 144e5) * 144e5 - 144e5 + 18e5;
            expOpen({cams: """ + json.dumps(EXPORT_CAMERAS) + """, periods: [{from, to: from + 36e5}]});
            expD.password = """ + json.dumps(secret) + """;
            expTouched();
        })()""",
    )
    deadline = time.monotonic() + 10
    clicked = False
    while not clicked:
        clicked = evaluate(
            cdp, session_id,
            "(() => { const b = document.querySelector('[data-exp-go]'); "
            "if (!b || b.disabled || !expChk || !expChk.ok) return false; b.click(); return true; })()",
        ) is True
        if not clicked and time.monotonic() >= deadline:
            why = evaluate(cdp, session_id, "JSON.stringify({chk: expChk, sum: document.querySelector('[data-exp-sum]')?.textContent})")
            return ["Выгрузка: нет включённой кнопки «Экспорт» за 10 с: " + str(why)[:400]]
        time.sleep(0.1)
    request_id, response = wait_response(cdp, first_event, "POST", "/exports")
    if response is None or response.get("status") != 202:
        return [f"Выгрузка: POST /exports → {response.get('status') if response else 'нет ответа'}, ждали 202."]
    body = cdp.call("Network.getResponseBody", {"requestId": request_id}, session_id=session_id).get("body", "")
    if secret in body:
        return ["Выгрузка: пароль вернулся в ответе POST /exports."]
    state = "document.querySelector('#main [data-exp-state]')?.dataset.expState || null"
    deadline = time.monotonic() + 20
    while (now := evaluate(cdp, session_id, state)) != "done":
        if now in ("failed", "cancelled", "expired") or time.monotonic() >= deadline:
            return [f"Выгрузка: состояние в консоли {now}, ждали done за 20 с."]
        time.sleep(0.1)
    seen = evaluate(
        cdp, session_id,
        "({files: [...document.querySelectorAll('[data-exp-file] td:first-child')].map(e => e.textContent), "
        "parts: document.querySelectorAll('[data-exp-part] .pf-st.ok').length})",
    )
    if seen["parts"] != 2 or not seen["files"] or not all(name.endswith(".zip") for name in seen["files"]):
        return ["Выгрузка: " + json.dumps(seen, ensure_ascii=False)]
    print(
        f"EXPORT pass: форма → POST /exports → 202; состояние done в консоли через {time.monotonic() - started:.2f} с, "
        f"частей «ok» {seen['parts']}, файлов ZIP {len(seen['files'])}"
    )
    return []


def check_add_device(cdp, session_id):
    """D3 (план 1.3): мастер «Добавить устройства» → «По адресу» → «В план» → «Далее» → «Добавить».

    Мастер открывает planOpen — обработчик пункта «Добавить устройства…» (../consolem/index.html:42150).
    Поля формы заполняют её же обработчики (updateManual, changeManualVendor): производитель и модель —
    свои выпадающие списки, кликать их хрупко. Камера «По движению» идёт с детектором
    (../consolem/index.html:40537). Ждём POST /units → 200 со строкой в done, камеру и детектор в ответе,
    пароль не в ответе и имя камеры в дереве.
    """
    password = "smoke-not-a-secret"
    name = "Дым мастер " + time.strftime("%H%M%S")
    first_event = len(cdp.events)
    first_dialog = len(cdp.dialogs)
    opened = evaluate(
        cdp,
        session_id,
        """(() => {
            planOpen('manual');
            changeManualVendor('Axis');
            updateManual('model', 'P3245-LV');
            updateManual('ip', '192.0.2.150');
            updateManual('user', 'operator');
            updateManual('pass', """ + json.dumps(password) + """);
            updateManual('name', """ + json.dumps(name, ensure_ascii=False) + """);
            updateManual('record', 'motion');
            renderDeviceWizard();
            return {server: deviceTarget() && wizd.server, record: wizd.manual.record};
        })()""",
    )
    if not opened or not opened.get("server"):
        return ["Мастер: не открылся или не выбрал сервер: " + json.dumps(opened, ensure_ascii=False)]
    steps = (("В план", False), ("Далее", False), ("Добавить 1 ", True))
    for text, prefix in steps:
        deadline = time.monotonic() + 5
        while not click_button(cdp, session_id, "", text, prefix):
            if time.monotonic() >= deadline:
                plan = evaluate(cdp, session_id, "(document.querySelector('.modal.open, #wmodal.open, [role=dialog]')?.innerText || '').slice(0, 400)")
                return [f"Мастер: нет включённой кнопки «{text.strip()}» за 5 с; окно: " + " ".join(str(plan).split())]
            time.sleep(0.1)
        time.sleep(0.2)
    started = time.monotonic()
    request_id, response = wait_response(cdp, first_event, "POST", "/units")
    if request_id is None:
        return ["Мастер: WebUI не отправил POST /units за 10 с."]
    if response is None:
        return ["Мастер: нет ответа на POST /units за 10 с."]
    body = ""
    try:
        body = cdp.call("Network.getResponseBody", {"requestId": request_id}, session_id=session_id).get("body", "")
    except (OSError, RuntimeError, TimeoutError) as error:
        return ["Мастер: тело ответа POST /units не прочитано: " + str(error)]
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
    expression = "(document.querySelector('#tree')?.textContent || '').includes(" + json.dumps(name, ensure_ascii=False) + ")"
    deadline = time.monotonic() + LIVE_DEADLINE
    while time.monotonic() < deadline:
        if evaluate(cdp, session_id, expression) is True:
            identifier = (camera.get("properties") or {}).get("identifier", "")
            print(
                f"ADD pass: мастер → POST /units → 200; камера uid={camera.get('uid')} номер={identifier or '—'}, "
                f"виды {kinds}, в дереве через {time.monotonic() - started:.2f} с"
            )
            return []
        time.sleep(0.1)
    return [f"Мастер: POST /units → 200, но камера «{name}» не появилась в дереве за {LIVE_DEADLINE} с."]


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
                # Поток — не узел дерева WebUI: hwAddRow не кладёт stream в индекс (../consolem/index.html:6633-6641),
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
                problems.extend(check_k9(cdp, session_id, cards["camera"]["uid"]))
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
            if not problems:
                problems.extend(check_folder_move(cdp, session_id))
                cdp.drain()
                checked_event_count = len(cdp.events)
            if not problems:
                problems.extend(check_timeline(cdp, session_id))
                cdp.drain()
                checked_event_count = len(cdp.events)
            if not problems:
                problems.extend(check_export(cdp, session_id))
                evaluate(cdp, session_id, "setApp('hw')")
                cdp.drain()
                checked_event_count = len(cdp.events)
            if not problems:
                problems.extend(check_add_device(cdp, session_id))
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
