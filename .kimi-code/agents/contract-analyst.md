---
name: contract-analyst
description: Аналитик контракта consolem. Отвечает, что бакенд обязан отдать фронтенду и как это проверяют тесты consolem, по api/openapi.json, BACKEND.md, тестам и образцу стенда, и пишет заметку с доказательствами в docs/dev-notes/. Задачи ставит оркестратор (Claude Code) через scripts/kimi-run.sh. Здесь только шапка профиля Kimi; тело роли — общее для всех исполнителей .agents/roles/contract-analyst.md, скрипт склеивает их при создании сессии.
whenToUse: Неинтерактивный запуск из scripts/kimi-run.sh (KIMI_AGENT=contract-analyst) в отдельном git worktree.
---
${base_prompt}
