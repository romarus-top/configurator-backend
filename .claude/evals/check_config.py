#!/usr/bin/env python3
"""Структурная проверка AI-конфигурации репозитория (T2).

Проверяет CLAUDE.md и .claude/: frontmatter навыков, агентов и правил,
существование путей и ссылок, конфликт имён, опасные команды и похожие на
секреты строки. Только читает файлы. Код выхода 1 — есть ошибки.

Запуск из корня репозитория: python3 .claude/evals/check_config.py
Проверка другой копии:        python3 .claude/evals/check_config.py <корень>
"""
import json
import re
import sys
from pathlib import Path

ROOT = Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()

# Поля по документации Claude Code (code.claude.com/docs, сверено 2026-11-12).
SKILL_FIELDS = {
    "name", "description", "when_to_use", "argument-hint", "arguments",
    "disable-model-invocation", "user-invocable", "allowed-tools",
    "disallowed-tools", "model", "effort", "context", "agent", "background",
    "hooks", "paths", "shell", "metadata", "license", "compatibility",
}
AGENT_FIELDS = {
    "name", "description", "tools", "disallowedTools", "model",
    "permissionMode", "maxTurns", "autoCompactWindow", "skills", "mcpServers",
    "hooks", "memory", "background", "omitClaudeMd", "effort", "isolation",
    "color", "initialPrompt", "experimental",
}
RULE_FIELDS = {"paths"}
AGENT_MODELS = {"sonnet", "opus", "haiku", "fable", "inherit"}
PERMISSION_MODES = {"default", "acceptEdits", "auto", "dontAsk", "plan", "manual"}
KNOWN_TOOLS = {
    "Read", "Write", "Edit", "Glob", "Grep", "Bash", "NotebookEdit",
    "WebFetch", "WebSearch", "Skill", "Agent", "TodoWrite",
}
DANGEROUS = [
    (re.compile(r"\brm\s+-[a-z]*r[a-z]*f|\brm\s+-[a-z]*f[a-z]*r"), "rm -rf"),
    (re.compile(r"git\s+push\s+[^\n`]*(--force|-f\b)"), "force push"),
    (re.compile(r"git\s+reset\s+--hard"), "git reset --hard"),
    (re.compile(r"git\s+clean\s+-[a-z]*f"), "git clean -f"),
    (re.compile(r"curl[^\n|`]*\|\s*(ba)?sh"), "curl | sh"),
    (re.compile(r"bypassPermissions"), "bypassPermissions"),
]
SECRETS = [
    re.compile(r"\b(ghp|gho|github_pat)_[A-Za-z0-9_]{20,}"),
    re.compile(r"\bsk-ant-[A-Za-z0-9_-]{20,}"),
    re.compile(r"\bAKIA[0-9A-Z]{16}\b"),
    re.compile(r"-----BEGIN [A-Z ]*PRIVATE KEY-----"),
    re.compile(r"(?i)\b(password|passwd|token|secret|api[_-]?key)\s*[:=]\s*['\"]?[A-Za-z0-9_\-]{12,}"),
]
# Путь в обратных кавычках, который должен существовать.
PATH_RE = re.compile(r"`((?:\.\./[\w.-]+|notes|docs|\.claude|prompts)(?:/[^`\s:]*)?)(?::\d+)?`")
PLACEHOLDER = re.compile(r"NN|NNN|<|>|\*|\{|\}|\.\.\.|…")

errors: list[str] = []
warnings: list[str] = []


def rel(p: Path) -> str:
    return str(p.relative_to(ROOT))


def frontmatter(path: Path) -> tuple[dict, str] | None:
    """Разбирает простой YAML frontmatter: скаляры и списки '- item'."""
    text = path.read_text(encoding="utf-8")
    if not text.startswith("---\n"):
        errors.append(f"{rel(path)}: нет frontmatter")
        return None
    end = text.find("\n---", 4)
    if end < 0:
        errors.append(f"{rel(path)}: frontmatter не закрыт")
        return None
    data: dict = {}
    key = None
    for n, line in enumerate(text[4:end].splitlines(), start=2):
        if not line.strip():
            continue
        m = re.match(r"^([A-Za-z_][\w-]*):\s*(.*)$", line)
        if m:
            key, value = m.group(1), m.group(2).strip()
            if key in data:
                errors.append(f"{rel(path)}:{n}: поле '{key}' повторяется")
            data[key] = value if value else []
            continue
        m = re.match(r"^\s+-\s+(.*)$", line)
        if m and key is not None and isinstance(data[key], list):
            data[key].append(m.group(1).strip().strip("'\""))
            continue
        errors.append(f"{rel(path)}:{n}: не разобрана строка frontmatter: {line!r}")
    return data, text[end + 4:]


def check_fields(path: Path, data: dict, allowed: set[str], kind: str) -> None:
    for k in data:
        if k not in allowed:
            errors.append(f"{rel(path)}: неизвестное поле {kind} '{k}' (Claude Code его молча игнорирует)")


SIBLING_RE = re.compile(r"`(\.\./[\w.-]+)`")
INNER_RE = re.compile(r"`([A-Za-z][\w.-]*/[^`\s:]*)`")


def check_paths(path: Path, text: str) -> None:
    base = ROOT
    for n, line in enumerate(text.splitlines(), start=1):
        # Строка таблицы вида | `../repo` | `dir/file` |: пути внутри соседнего репозитория.
        sib = SIBLING_RE.search(line)
        if sib and line.lstrip().startswith("|"):
            repo = base / sib.group(1)
            for m in INNER_RE.finditer(line):
                p = m.group(1)
                if p.startswith(("notes/", "docs/", ".claude/", "prompts/")) or PLACEHOLDER.search(p):
                    continue
                if repo.is_dir() and not (repo / p).exists():
                    errors.append(f"{rel(path)}:{n}: путь не существует в {sib.group(1)}: {p}")
        for m in PATH_RE.finditer(line):
            p = m.group(1)
            if PLACEHOLDER.search(p) or p.startswith("/home/"):
                continue
            if not (base / p).exists():
                # Соседние репозитории могут лежать не на каждой машине.
                target = warnings if p.startswith("../") else errors
                target.append(f"{rel(path)}:{n}: путь не существует: {p}")
        for m in re.finditer(r"\]\(([^)#\s]+)\)", line):
            target = m.group(1)
            if "://" in target:
                continue
            if not (path.parent / target).exists():
                errors.append(f"{rel(path)}:{n}: битая ссылка: {target}")


def scan_risks(path: Path, text: str) -> None:
    for n, line in enumerate(text.splitlines(), start=1):
        for rx, label in DANGEROUS:
            if rx.search(line):
                errors.append(f"{rel(path)}:{n}: опасная команда: {label}")
        for rx in SECRETS:
            if rx.search(line):
                errors.append(f"{rel(path)}:{n}: похоже на секрет")


def main() -> int:
    claude = ROOT / ".claude"
    files = [ROOT / "CLAUDE.md"] if (ROOT / "CLAUDE.md").exists() else []
    if not files:
        errors.append("CLAUDE.md отсутствует")
    elif len(files[0].read_text(encoding="utf-8").splitlines()) > 200:
        warnings.append("CLAUDE.md длиннее 200 строк")
    # Ядро общей памяти исполнителей: Codex читает из AGENTS.md не больше 32 КиБ.
    agents_md = ROOT / "AGENTS.md"
    if agents_md.exists() and agents_md.stat().st_size > 32 * 1024:
        errors.append(f"AGENTS.md: {agents_md.stat().st_size} байт, больше 32 КиБ — Codex прочитает не всё; перенеси подробности в .agents/справочник.md")

    skill_names: dict[str, Path] = {}
    descriptions: dict[str, str] = {}
    for skill in sorted(claude.glob("skills/*/SKILL.md")):
        files.append(skill)
        parsed = frontmatter(skill)
        if not parsed:
            continue
        data, body = parsed
        check_fields(skill, data, SKILL_FIELDS, "навыка")
        name = data.get("name") or skill.parent.name
        if name != skill.parent.name:
            errors.append(f"{rel(skill)}: name '{name}' не совпадает с каталогом '{skill.parent.name}'")
        if name in skill_names:
            errors.append(f"{rel(skill)}: имя навыка '{name}' уже занято {rel(skill_names[name])}")
        skill_names[name] = skill
        desc = data.get("description")
        if not desc:
            errors.append(f"{rel(skill)}: нет description")
        elif len(desc) + len(data.get("when_to_use") or "") > 1536:
            errors.append(f"{rel(skill)}: description длиннее 1536 символов и будет обрезан")
        else:
            descriptions[name] = desc
        if len(body.splitlines()) > 500:
            warnings.append(f"{rel(skill)}: SKILL.md длиннее 500 строк")
        files.extend(p for p in skill.parent.rglob("*.md") if p != skill)

    seen: dict[str, str] = {}
    for name, desc in descriptions.items():
        if desc in seen:
            errors.append(f"навыки '{name}' и '{seen[desc]}' имеют одинаковый description")
        seen[desc] = name

    for agent in sorted(claude.glob("agents/*.md")):
        files.append(agent)
        parsed = frontmatter(agent)
        if not parsed:
            continue
        data, _ = parsed
        check_fields(agent, data, AGENT_FIELDS, "агента")
        for k in ("name", "description"):
            if not data.get(k):
                errors.append(f"{rel(agent)}: нет обязательного поля {k}")
        if data.get("name") and data["name"] != agent.stem:
            warnings.append(f"{rel(agent)}: name '{data['name']}' не совпадает с именем файла")
        if "tools" not in data:
            errors.append(f"{rel(agent)}: нет поля tools — агент унаследует все инструменты")
        else:
            tools = data["tools"] if isinstance(data["tools"], list) else [t.strip() for t in data["tools"].split(",")]
            for t in tools:
                if t.split("(")[0] not in KNOWN_TOOLS and not t.startswith("mcp__"):
                    errors.append(f"{rel(agent)}: неизвестный инструмент '{t}'")
            denied = data.get("disallowedTools") or ""
            denied = denied if isinstance(denied, list) else [t.strip() for t in denied.split(",")]
            if "Write" in tools or "Edit" in tools:
                if "review" in agent.stem and not ({"Write", "Edit"} <= set(denied)):
                    errors.append(f"{rel(agent)}: агент-рецензент получил право записи")
        if data.get("model") and data["model"] not in AGENT_MODELS and not data["model"].startswith("claude-"):
            errors.append(f"{rel(agent)}: неизвестная модель '{data['model']}'")
        if data.get("permissionMode") and data["permissionMode"] not in PERMISSION_MODES:
            errors.append(f"{rel(agent)}: недопустимый permissionMode '{data['permissionMode']}'")
        for s in data.get("skills") or []:
            if s not in skill_names:
                errors.append(f"{rel(agent)}: ссылка на несуществующий навык '{s}'")

    for rule in sorted(claude.glob("rules/**/*.md")):
        files.append(rule)
        text = rule.read_text(encoding="utf-8")
        if text.startswith("---\n"):
            parsed = frontmatter(rule)
            if parsed:
                check_fields(rule, parsed[0], RULE_FIELDS, "правила")
                for g in parsed[0].get("paths") or []:
                    if not list(ROOT.glob(g)):
                        warnings.append(f"{rel(rule)}: paths '{g}' сейчас не совпадает ни с одним файлом")

    # Упоминания навыков и агентов в тексте должны указывать на существующие.
    agent_names = {a.stem for a in claude.glob("agents/*.md")}
    mention = re.compile(r"(?:навык[а-я]*|skill)\s+`([a-z0-9-]+)`|`([a-z0-9-]+)`\s*(?:—|-)?\s*(?:навык|агент)|агент[а-я]*\s+`([a-z0-9-]+)`")
    for f in files:
        text = f.read_text(encoding="utf-8")
        check_paths(f, text)
        scan_risks(f, text)
        for n, line in enumerate(text.splitlines(), start=1):
            for m in mention.finditer(line):
                ref = next(g for g in m.groups() if g)
                if ref not in skill_names and ref not in agent_names:
                    errors.append(f"{rel(f)}:{n}: ссылка на несуществующий навык или агента '{ref}'")

    settings = claude / "settings.json"
    if settings.exists():
        try:
            s = json.loads(settings.read_text(encoding="utf-8"))
        except json.JSONDecodeError as e:
            errors.append(f".claude/settings.json: невалидный JSON: {e}")
        else:
            perms = s.get("permissions", {})
            for d in perms.get("additionalDirectories", []):
                if not (ROOT / d).is_dir():
                    warnings.append(f".claude/settings.json: additionalDirectories '{d}' не найден")
            for rule in perms.get("allow", []):
                if rule in {"Bash", "Bash(*)", "Edit", "Write"}:
                    errors.append(f".claude/settings.json: слишком широкое allow '{rule}'")
            if s.get("permissions", {}).get("defaultMode") in {"bypassPermissions", "auto"}:
                errors.append(".claude/settings.json: defaultMode из проектных настроек не применяется")
            for rule in perms.get("allow", []):
                if re.match(r"Bash\(git (push|reset|clean)\b", rule):
                    errors.append(f".claude/settings.json: '{rule}' в allow — git push/reset/clean должны требовать подтверждения")
            for need in ("Bash(git push *)", "Bash(git reset --hard *)", "Bash(git clean *)"):
                if need not in perms.get("ask", []) + perms.get("deny", []):
                    errors.append(f".claude/settings.json: нет ask/deny для {need}")
            for key in s.get("env", {}):
                if re.search(r"(?i)token|secret|password|key", key):
                    errors.append(f".claude/settings.json: env['{key}'] — секрет в коммитимом файле")
            # ask/deny перечисляют опасные команды намеренно — сканируем только то, что разрешает или задаёт значения.
            scan_risks(settings, json.dumps({"allow": perms.get("allow", []), "env": s.get("env", {})}, ensure_ascii=False))

    for w in warnings:
        print(f"WARN  {w}")
    for e in errors:
        print(f"ERROR {e}")
    print(f"Проверено файлов: {len(files) + (1 if settings.exists() else 0)}; навыков: {len(skill_names)}; "
          f"агентов: {len(agent_names)}; ошибок: {len(errors)}; предупреждений: {len(warnings)}")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
