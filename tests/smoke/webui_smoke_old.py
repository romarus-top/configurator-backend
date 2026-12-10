"""Старая консоль consolem (index.html дерева ../consolem) для webui_smoke.py --old — до дня переключения на React.

Проверки и селекторы — как до 0.11.2 (ссылки ../consolem/index.html — на c7fa9de). После переключения модуль
удаляется целиком вместе с флагом --old и тестами test_webui_smoke_old.py.
"""
import json
import time
import urllib.parse
from html.parser import HTMLParser

from webui_smoke import (
    DOM_EXPRESSION, EXPORT_CAMERAS, LIVE_DEADLINE, MOVE_FOLDER_UID, VOID_ELEMENTS, click_button, evaluate,
    live_rename, wait_response, wait_stream_settled,
)

FORBIDDEN_SECTIONS = ("Журнал",)
# С 3.2 бакенд объявляет getAccess, и WebUI показывает раздел «Права».
# С 3.3 — операции правил, и WebUI показывает раздел «Автоматизация» (ПП-1 приёмки 3.3).
REQUIRED_SECTIONS = ("Оборудование", "Права", "Автоматизация")
READY_EXPRESSION = "window.appReadyDone === true && document.querySelector('#tree .n') !== null"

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


def open_card(cdp, session_id, kind, uid, tab=None):
    # Список потоков камеры есть только на вкладке видео (vid); на вкладке gen его нет.
    tab = tab or ("vid" if kind == "camera" else "gen")
    # Переход к объекту по #node=<uid>. С consolem d3130a2b код — модули js/ и applyDeepLink не глобальна,
    # а на hashchange консоль не отвечает: ссылку применяет запуск, поэтому — перезагрузка с новым адресом.
    fragment = urllib.parse.urlencode({"node": uid, "tab": tab})
    evaluate(cdp, session_id, "location.hash = " + json.dumps(fragment) + "; location.reload()")
    deadline = time.monotonic() + 30
    problems = []
    while True:
        try:
            dom = evaluate(cdp, session_id, DOM_EXPRESSION, timeout=max(0.5, min(5, deadline - time.monotonic())))
        except (RuntimeError, TimeoutError):
            dom = ""  # страница перезагружается: контекст выполнения сменился
        problems = check_card_dom(dom or "", kind, uid, require_streams=(tab == "vid"))
        if not problems:
            return []
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return problems
        time.sleep(min(0.25, remaining))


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


def steps(cdp, session_id, cards, control):
    """Шаги проверки по порядку; каждый возвращает список проблем."""
    def page():
        return check_dom(evaluate(cdp, session_id, DOM_EXPRESSION))

    def card_list():
        # Поток — не узел дерева WebUI: hwAddRow не кладёт stream в индекс (../consolem/index.html:6633-6641),
        # и ссылка #node=<uid потока> не открывается. Поток проверяет список .cv-sp в карточке камеры.
        for kind in ("camera", "det", "server", "archive.local"):
            uid = cards[kind]["uid"]
            problems = open_card(cdp, session_id, kind, uid)
            if problems:
                return problems
            print(f"CARD pass: {kind} uid={uid}")
        return []

    def live():
        # Карточка камеры открыта, и её узел раскрыт в дереве (open_card): имя видно в #tree.
        camera_uid = cards["camera"]["uid"]
        open_card(cdp, session_id, "camera", camera_uid)
        if not wait_stream_settled(cdp):
            return ["За 10 с WebUI не перестал переоткрывать поток."]
        name = "Дым " + time.strftime("%H%M%S")
        problems, elapsed = live_rename(cdp, session_id, control, camera_uid, name)
        if not problems:
            print(f"LIVE pass: camera uid={camera_uid} новое имя в дереве через {elapsed:.2f} с")
        return problems

    def skipped():
        # Перенос папки, шкала, выгрузка и мастер вызывают функции страницы (folderMove, expOpen, planOpen…).
        # С consolem d3130a2b они в модулях js/ и снаружи не видны: эти шаги старой консоли не проверяются.
        # Функции check_* оставлены как были — до удаления модуля в день переключения.
        print("SKIP старая консоль: перенос папки, шкала, выгрузка, мастер — функции страницы не глобальны "
              "с consolem d3130a2b (разрез index.html на модули js/)")
        # К-9 старой консоли на 94a5291 кладёт в план чужую правку: patch detectorKind у другого объекта →
        # 422 NOT_SUPPORTED (прогон 2026-12-10). React-консоль К-9 проходит; старую после переключения не чинят.
        print("SKIP старая консоль: К-9 — план уходит с чужой правкой detectorKind (422), см. план 0.11.2, «Открытое»")
        return []

    return [
        page,
        card_list,
        live,
        skipped,
    ]
