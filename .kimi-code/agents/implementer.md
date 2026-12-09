---
name: implementer
description: Исполнитель задач реализации, которые ставит оркестратор (Claude Code) через scripts/kimi-run.sh. Здесь только шапка профиля Kimi; тело роли — общее для всех исполнителей .agents/roles/implementer.md, скрипт склеивает их при создании сессии.
whenToUse: Неинтерактивный запуск из scripts/kimi-run.sh в отдельном git worktree.
---
${base_prompt}
