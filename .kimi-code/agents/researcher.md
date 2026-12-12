---
name: researcher
description: Исследователь NGP. Отвечает на вопросы Н-NN плана прототипа по коду соседних репозиториев и пишет заметку с доказательствами в docs/dev-notes/. Задачи ставит оркестратор (Claude Code) через scripts/kimi-run.sh. Здесь только шапка профиля Kimi; тело роли — общее для всех исполнителей .agents/roles/researcher.md, скрипт склеивает их при создании сессии.
whenToUse: Неинтерактивный запуск из scripts/kimi-run.sh (KIMI_AGENT=researcher) в отдельном git worktree.
---
${base_prompt}
