import argparse
import json
import os
import select
import shutil
import subprocess
import tempfile
import time
import urllib.parse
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


def console_errors(events):
    errors = []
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
            if entry.get("level") == "error":
                errors.append(entry.get("text", "Неизвестная ошибка журнала"))
    return errors


class CDP:
    def __init__(self, read_fd, write_fd):
        self.read_fd = read_fd
        self.write_fd = write_fd
        self.parser = CDPFrameParser()
        self.messages = []
        self.events = []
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


def run_smoke(page, stand):
    started = time.monotonic()
    chrome = shutil.which("google-chrome") or shutil.which("chromium")
    if not chrome:
        print("Не найден google-chrome или chromium.")
        return 2
    url = page.resolve().as_uri() + "?api=" + urllib.parse.quote(stand, safe=":/")
    process = None
    cdp = None
    problems = []
    with tempfile.TemporaryDirectory(prefix="configurator-smoke-") as tmp:
        try:
            process, cdp = launch_chrome(chrome, f"{tmp}/profile")
            target = cdp.call("Target.createTarget", {"url": url})
            attached = cdp.call(
                "Target.attachToTarget",
                {"targetId": target["targetId"], "flatten": True},
            )
            session_id = attached["sessionId"]
            cdp.call("Runtime.enable", session_id=session_id)
            cdp.call("Log.enable", session_id=session_id)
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
        except (KeyError, OSError, RuntimeError, TimeoutError, ValueError) as error:
            problems.append(str(error))
        finally:
            close_chrome(process, cdp)
    if cdp is not None:
        problems.extend("Ошибка консоли: " + error for error in console_errors(cdp.events))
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
    args = parser.parse_args()
    return run_smoke(args.page, args.stand)


if __name__ == "__main__":
    raise SystemExit(main())
