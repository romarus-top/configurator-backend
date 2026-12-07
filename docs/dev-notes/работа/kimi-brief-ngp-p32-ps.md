# Ответы исследователя NGP: застревание SecurityManager после записи глобальных прав (Н-149…Н-152)

**Вопросы:**

- **Н-149.** Почему после `SetGlobalPermissions` SecurityManager может остаться на старой ревизии пакета глобальных прав? Нужен путь кода от коммита «Global Permissions update.» до «[LoadManyACL] Schedule ACL update after clear» и «Loading SecurityManager config revision: A.B.0.0.A». В каком случае второе «Schedule ACL update» не приводит к «Loading …», или чтение берёт снимок до применения коммита? Что такое числа ревизии A и B: какие пакеты, откуда берутся?
- **Н-150.** Откуда `CSecurityManagerImpl::SetConfig` берёт версии пакетов, которые шлёт в коммит (`../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:607-627`)? Почему при устаревшей версии `ConfigSnapshot::BuildCommitRequest` бросает `XCurrentStateChanged` (`../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:377-398`)? Повторяет ли кто-нибудь запись — NativeBL, как в `ConfigurationService.cpp:2017-2058` у устройств, — или ошибка сразу уходит наружу как gRPC `Internal`?
- **Н-151.** Какие публичные RPC NativeBL заставляют SecurityManager перечитать конфигурацию и обновить версии пакетов: `SetGlobalPermissions` без изменений, `SetGroupsPermissions`, `SetObjectPermissions`, `ChangeConfig` безопасности, чтение (`ListRoles`, `GetPolicies`) или иное? Какой из них дешевле и безопаснее как «толчок» перед повтором `ChangeConfig`? Применится ли пустая или неизменная запись (не отбросит ли её NGP как «ничего не изменилось», ср. `ConfigSnapshot.cpp:381-382`)?
- **Н-152.** Есть ли у SecurityManager сам по себе путь выхода из этого состояния без перезапуска узла: таймер, повторная подписка, следующее событие репозитория? Через сколько?

**Для кого:** приёмка 3.2, находка ПС-1 (Г-11). По ответу Claude ставит пробу на стенде и планирует волну исправлений бакенда: при `Internal` от `ChangeConfig` безопасности толкнуть SecurityManager и повторить; поддельному NGP — режим «`ChangeConfig` безопасности конфликтует до записи прав». Ответ касается и `applyAccess` (ADR-030: снимок, затем права; `internal/access/apply_execute.go:40-75`).

**Заметка:** новый раздел `## 17. Н-149…Н-152. Застревание SecurityManager после записи глобальных прав` в `docs/dev-notes/ngp-ответы-3.2.md` (перед «Самопроверкой» и «Источниками» или после них — по навыку `ngp-research`; номера разделов поправить); скрипт — дополнить `docs/dev-notes/работа/ngp_answers_p32_audit.py`, вывод — `ngp_answers_p32_audit.out.txt`.

**Отправные точки:**

- Наблюдение на стенде (раздел «ПС-1» файла находок ещё не в git, выдержки — здесь). Сброс стенда пишет `ChangeConfig` безопасности (в журнале — `SetConfig`), затем `SetGlobalPermissions`; первые 17 сбросов проходят, затем каждый `SetConfig` отвергается до перезапуска узла. Журнал InfraServer узла (время, поток, текст; строки Vault, Subscribe и коммиты SharedKV убраны):

  Удачный цикл:
  ```text
  21:18:05.370 [3594384] [ConfigCommit] Begin. Number of changes. A:1 M:0 R:0. SetConfig
  21:18:05.387 [3594384] Commit operation with comment SetConfig successfully finished
  21:18:05.388 [3594384] WARN /SecurityManager/App: No users or auth backend is null
  21:18:05.390 [3594386] [LoadManyACL] Schedule ACL update after clear
  21:18:05.391 [3600403] Loading SecurityManager config revision: 165064.165065.0.0.165064
  21:18:05.402 [3594385] [LoadManyACL] Schedule ACL update after clear
  21:18:05.403 [3600403] Loading SecurityManager config revision: 165074.165065.0.0.165074
  21:18:05.438 [3594343] [ConfigCommit] Begin. Number of changes. A:0 M:1 R:0. Global Permissions update.
  21:18:05.440 [3594343] Commit operation with comment Global Permissions update. successfully finished
  21:18:05.441 [3594343] [LoadManyACL] Schedule ACL update after clear
  21:18:05.442 [3600403] Loading SecurityManager config revision: 165074.165065.0.0.165074
  21:18:05.460 [3594343] [LoadManyACL] Schedule ACL update after clear
  21:18:05.461 [3600403] Loading SecurityManager config revision: 165074.165075.0.0.165074
  ```
  Застревание (следующий сброс):
  ```text
  21:18:05.693 [3594385] [ConfigCommit] Begin. ... SetConfig
  21:18:05.713 [3594385] Commit operation with comment SetConfig successfully finished
  21:18:05.715 [3594343] [LoadManyACL] Schedule ACL update after clear
  21:18:05.715 [3600403] Loading SecurityManager config revision: 165074.165075.0.0.165074
  21:18:05.735 [3594385] [LoadManyACL] Schedule ACL update after clear
  21:18:05.736 [3600403] Loading SecurityManager config revision: 165084.165075.0.0.165084
  21:18:05.758 [3594385] [ConfigCommit] Begin. ... Global Permissions update.
  21:18:05.761 [3594385] Commit operation with comment Global Permissions update. successfully finished
  21:18:05.773 [3594385] [LoadManyACL] Schedule ACL update after clear
  21:18:05.773 [3600403] Loading SecurityManager config revision: 165084.165075.0.0.165084
  21:18:05.776 [3594389] [LoadManyACL] Schedule ACL update after clear
       (последнего «Loading …» нет)
  21:18:06.084 [3594389] [ConfigCommit] Begin. ... SetConfig
  21:18:06.089 [3594389] ERROR /SecurityManager/App: CSecurityManagerImpl::SetConfig failed! message: XCurrentStateChanged
       (и так каждый SetConfig до конца прогона; NativeBL: «Can't exec operation SetConfig Security Config», CORBA UNKNOWN → gRPC Internal)
  ```
  Первый прогон — та же картина: «Global Permissions update» в 21:12:43.184, чтение в 21:12:43.196 — `164725.164716`, «Schedule» в 21:12:43.208 без «Loading», `SetConfig` в 21:12:43.699 — `XCurrentStateChanged`. Строк «index is stale» и «Commit conflict» нет. Журналы стенда Kimi не читает; опирайся на выдержки.
- Похожая гонка в локальной конфигурации узла (Г-8) — `docs/dev-notes/приёмка-С-находки.md:30-46`; Г-6, Г-7 — `docs/dev-notes/С-ЧТЕН-находки.md:196-245`; «ключ уже в снимке» — `../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:480-493`.
- Прошлые ответы: CAS `ChangeConfig` и гонка с `SetGlobalPermissions` (П-С-102) — `docs/dev-notes/ngp-ответы-3.2.md`, раздел 14 (`:392-587`), и `docs/dev-notes/стенд-3.2-пробы.md:59-75`; общая ревизия `main`/`meta` и кэш auth backend — там же, «Раунд 2» самопроверки (`ngp-ответы-3.2.md:594`).
- Код бакенда: сброс прав — `internal/standreset/access_ngp.go:70-175` (удаление, `ChangeConfig`, `SetGlobalPermissions` строго по шагам).
- NGP: `../ngp.axxon/CIS/InfraServer/SecurityManager.cpp` (`SetConfig` — `:607-627`), `../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp`, `../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:670-690`; реализация SecurityManager — `../ngp.axxon/CIS/SecurityManager/` (строки «Schedule ACL update after clear», «Loading SecurityManager config revision» найди поиском); NativeBL — `../ngp.axxon/BL/NativeBL/SecurityService.cpp`.

**Ограничения:** только путь записи и перечитывания конфигурации безопасности; LDAP, облако, пароли, сессии не исследовать. Пробы на стенде не запускать — Claude поставит их сам; опиши, что пробе проверить и по каким строкам журнала судить.

**Приёмка:**
- на каждый вопрос — ответ «да / нет / частично / не найдено» со ссылками `путь:строка`;
- самопроверка скриптом: расхождений 0;
- таблица «RPC → перечитывает ли SecurityManager версии → чем подтверждено» для Н-151;
- раздел «Итог для планировщика»: что пробе проверить на стенде (шаги и признаки в журнале) и что меняется в бакенде и поддельном NGP;
- гипотезы отделены от подтверждённого кодом.
