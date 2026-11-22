#!/usr/bin/env python3
"""Экспорт диалога сессии Claude Code в docs/history/NNN-<этап>-<имя>-<часть>-<имя части>.md.

Читает транскрипт $CLAUDE_CONFIG_DIR/projects/<проект>/<id сессии>.jsonl (без переменной —
~/.claude/projects/…) и пишет раздел
только с репликами пользователя и текстом ответов Claude. Вызовы инструментов,
их вывод, размышления и уведомления в файл не попадают.

Каждая сессия — новый файл со следующим номером NNN. Повторный запуск в той же
сессии перезаписывает её файл (с тем же номером), а не создаёт второй.

    python3 scripts/export-dialog.py --stage 1.1 --name "Одна правка" \
        --part реализация --part-name "волна 2" [--session ID] [--dry-run]

Печатает путь файла и число реплик.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import sys
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
HISTORY = ROOT / "docs" / "history"

# Служебные вставки харнесса — в историю не идут.
STRIP_TAGS = (
    "system-reminder", "local-command-stdout", "local-command-caveat",
    "command-message", "command-args", "tools-used-before-summary",
)


def project_dir() -> Path:
    slug = re.sub(r"[^A-Za-z0-9]", "-", str(ROOT))
    # Каталог настроек Claude Code задаёт CLAUDE_CONFIG_DIR; без неё — ~/.claude.
    config = os.environ.get("CLAUDE_CONFIG_DIR") or Path.home() / ".claude"
    return Path(config).expanduser() / "projects" / slug


def find_transcript(session: str | None) -> Path:
    pdir = project_dir()
    if session:
        p = pdir / f"{session}.jsonl"
        if not p.exists():
            sys.exit(f"нет транскрипта {p}")
        return p
    files = sorted(pdir.glob("*.jsonl"), key=lambda p: p.stat().st_mtime)
    if not files:
        sys.exit(f"нет транскриптов в {pdir}")
    return files[-1]  # текущая сессия пишет последней


def slugify(name: str) -> str:
    s = re.sub(r"[^\w]+", "-", name.strip().lower(), flags=re.UNICODE)
    return s.strip("-")


def target_file(stage: str, name: str, part: str, part_name: str, sid: str) -> tuple[Path, Path | None]:
    """Новый файл на каждую сессию: NNN-<этап>-<имя этапа>-<часть>-<имя части>.md.

    Если эта сессия уже выгружалась, берётся номер её файла, а старый файл
    возвращается вторым значением — его нужно удалить, если имя изменилось.
    """
    HISTORY.mkdir(parents=True, exist_ok=True)
    mark = f"<!-- session: {sid} -->"
    prev = next((p for p in sorted(HISTORY.glob("[0-9][0-9][0-9]-*.md"))
                 if mark in p.read_text(encoding="utf-8")), None)
    if prev:
        n = int(prev.name[:3])
    else:
        nums = [int(p.name[:3]) for p in HISTORY.glob("[0-9][0-9][0-9]-*.md")]
        n = max(nums, default=0) + 1
    tail = "-".join(slugify(x) for x in (name, part, part_name) if x.strip())
    return HISTORY / f"{n:03d}-{stage}-{tail}.md", prev


def clean(text: str) -> str:
    for tag in STRIP_TAGS:
        text = re.sub(rf"<{tag}>.*?</{tag}>", "", text, flags=re.S)
    # «/handoff» и другие команды: <command-name>/x</command-name> → /x
    text = re.sub(r"<command-name>(.*?)</command-name>", r"\1", text, flags=re.S)
    text = re.sub(r"<pasted_content[^>]*>(.*?)</pasted_content[^>]*>",
                  r"\n> (вставка)\n\1\n", text, flags=re.S)
    return text.strip()


def demote(text: str) -> str:
    """Понижает заголовки реплики ниже «#### Claude», не трогая блоки кода."""
    out, fence = [], False
    for ln in text.split("\n"):
        if ln.lstrip().startswith(("```", "~~~")):
            fence = not fence
        elif not fence and (m := re.match(r"(#{1,6}) ", ln)):
            ln = "#" * min(6, len(m.group(1)) + 4) + ln[len(m.group(1)):]
        out.append(ln)
    return "\n".join(out)


def quote(text: str) -> str:
    """Реплика пользователя — цитатой Markdown."""
    return "\n".join(f"> {ln}" if ln.strip() else ">" for ln in text.split("\n"))


def short(value, limit: int = 120) -> str:
    s = " ".join(str(value).split())
    return s if len(s) <= limit else s[: limit - 1] + "…"


def hhmm(ts: str | None) -> str:
    if not ts:
        return ""
    try:
        t = datetime.fromisoformat(ts.replace("Z", "+00:00")).astimezone()
        return t.strftime("%Y-%m-%d %H:%M")
    except ValueError:
        return ""


def render(path: Path) -> tuple[list[str], int, str, str]:
    out: list[str] = []
    who = None  # чей блок открыт: user / claude
    turns = 0
    first_ts = last_ts = ""

    def head(role: str, ts: str) -> None:
        nonlocal who
        if who != role:
            if who == "user":
                out.append("\n---\n")  # конец блока реплики пользователя
            if role == "user":
                out.append("\n---\n")  # начало блока реплики пользователя
            label = {"user": "Пользователь", "claude": "Claude"}[role]
            out.append(f"\n#### {label}" + (f" · {hhmm(ts)}" if role == "user" and ts else "") + "\n")
            who = role

    for line in path.open(encoding="utf-8"):
        try:
            d = json.loads(line)
        except json.JSONDecodeError:
            continue
        if d.get("isSidechain") or d.get("type") not in ("user", "assistant"):
            continue
        ts = d.get("timestamp", "")
        first_ts = first_ts or ts
        last_ts = ts or last_ts
        content = (d.get("message") or {}).get("content")
        if d["type"] == "user":
            if d.get("isCompactSummary"):
                head("user", ts)
                out.append("*Сжатие контекста: дальше сессия идёт по сводке.*\n")
                continue
            if d.get("isMeta"):
                continue
            texts = [content] if isinstance(content, str) else [
                b.get("text", "") for b in content or [] if b.get("type") == "text"]
            for t in texts:
                if t.lstrip().startswith("<task-notification>"):
                    continue
                t = clean(t)
                if re.fullmatch(r"/handoff\b.*", t, flags=re.S):
                    continue  # сам вызов /handoff в историю не идёт
                if t:
                    head("user", ts)
                    out.append(quote(demote(t)) + "\n")
                    turns += 1
            continue
        for b in content or []:
            if b.get("type") == "text" and b.get("text", "").strip():
                head("claude", ts)
                out.append("\n" + demote(clean(b["text"])) + "\n")
    if who == "user":
        out.append("\n---\n")
    return out, turns, first_ts, last_ts


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--stage", required=True, help="номер этапа: 1.1")
    ap.add_argument("--name", required=True, help="краткое имя этапа: «Одна правка»")
    ap.add_argument("--part", required=True,
                    help="часть: исследование, планирование, реализация, приёмка")
    ap.add_argument("--part-name", default="", help="имя части: «волна 2»; можно пустым")
    ap.add_argument("--session", default=os.environ.get("CLAUDE_SESSION_ID"),
                    help="id сессии; по умолчанию — последний изменённый транскрипт")
    ap.add_argument("--dry-run", action="store_true", help="напечатать раздел, файл не трогать")
    a = ap.parse_args()

    if a.session and ("$" in a.session or "{" in a.session):
        a.session = None  # подстановка ${CLAUDE_SESSION_ID} не сработала
    tr = find_transcript(a.session)
    sid = tr.stem
    body, turns, t0, t1 = render(tr)
    end = hhmm(t1)[-5:] if hhmm(t1)[:10] == hhmm(t0)[:10] else hhmm(t1)
    part = a.part + (f", {a.part_name}" if a.part_name else "")
    title = f"# Этап {a.stage} «{a.name}» — {part}\n\nСессия {hhmm(t0)} — {end}"
    section = "\n".join([
        title, "", f"<!-- session: {sid} -->",
        *body, f"\n<!-- /session: {sid} -->\n"])
    section = re.sub(r"\n{3,}", "\n\n", section)

    if a.dry_run:
        print(section)
        return
    dst, prev = target_file(a.stage, a.name, a.part, a.part_name, sid)
    dst.write_text(section, encoding="utf-8")
    if prev and prev != dst:
        prev.unlink()
    action = "перезаписан" if prev else "создан"
    print(f"{action}: {dst.relative_to(ROOT)}; сессия {sid}; реплик пользователя {turns}")


if __name__ == "__main__":
    main()
