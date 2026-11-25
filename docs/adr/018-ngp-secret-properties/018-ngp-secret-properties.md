---
status: accepted
date: 2026-11-14
deciders: владелец проекта, архитектор бакенда
consulted: исследователь NGP (docs/dev-notes/ngp-ответы-0.1.md, Н-8, Н-9)
informed: координатор, разработчики бакенда, ревьюеры
---

# ADR-018: Секретные свойства NGP не покидают адаптер: белый список свойств плюс вырезание по атрибуту secret и по имени

Сокращения: `P` = `../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl`, `NBL` = `../ngp.axxon/BL/NativeBL`.

## Context and Problem Statement

Класс системы: прикладной сервис.

NGP отдаёт пароли в ответе `ListUnits` открытым текстом:

* у камеры в полном описании — `user` и `password` (`NBL/IpintConfigurator_DeviceProperties.cpp:117-118`);
* у сетевого тома — `user` и `password` (`NBL/ArchiveConfigurator.cpp:1923-1927`).

Свойство с именем `password` или `passcode` получает атрибут `secret` (`P/config/PropertyAttribute.proto:22-23`), но значение остаётся в ответе (`NBL/PropertyHelper.h:95-110`, `:189-205`). Комментарий proto обещает обратное — «The returned value is not the actual one» (`P/config/PropertyAttribute.proto:58`). Код `setStringProp` значение не подменяет (`NBL/PropertyHelper.h:193-194`), поэтому полагаться на комментарий нельзя (проверка П1-7). Звёздочками значение заменяется только для пользователя без права правки (`NBL/IpintConfiguratorHelper.cpp:2064-2074`). Атрибут ставится по списку из двух имён, `password` и `passcode` (`NBL/PropertyHelper.h:101-110`, `:196-201`; ещё `NBL/AcfaConfigurator.cpp:222-223`), и по месту — ключу шифрования хранилища (`NBL/ArchiveConfigurator.cpp:2446-2447`). Свойство `user` атрибута не получает. Значит, атрибут — не полный признак секрета.

Индекс домена (ADR-005) держит ответы `ListUnits` в памяти, журнал бакенда пишет uid и ошибки. Контракт описывает секреты отдельно: свойства `password` камеры и тома — только на запись (`writeOnly`), а `Unit.secrets` — отдельное поле (`../consolem/api/openapi.json:18030`). В 0.1 записи нет.

## Decision Drivers

* Пароль камеры или тома не должен попасть в ответ WebUI, в журнал и в память индекса дольше разбора ответа.
* Пароли видит администратор NGP; бакенд не должен расширять круг тех, кто их видит (журналы, дампы памяти, отчёты приёмки).
* Решение не должно зависеть от того, поставил ли NGP атрибут `secret`.

## Considered Options

* А. Белый список свойств по видам (ADR-016) плюс защитный фильтр в адаптере: свойство с атрибутом `secret` или с именем из списка `password`, `passcode`, `user`, `login` отбрасывается при разборе ответа.
* Б. Только фильтр по атрибуту `secret`.
* В. Чёрный список имён в слое HTTP перед отдачей ответа.

## Decision Outcome

Выбран вариант «А», потому что белый список закрывает неизвестные свойства, а фильтр в адаптере не даёт секрету дойти даже до индекса.

**Правила.**

1. Адаптер NGP (`internal/ngp`) при разборе `UnitDescriptor` удаляет свойства и `traits` с атрибутом `secret` и с именами `password`, `passcode`, `user`, `login`. Значение не копируется ни в одну структуру бакенда.
2. Индекс копирует в `Unit.properties` только свойства из белого списка ADR-016.
3. Журнал бакенда не пишет значения свойств NGP — только uid, тип и имена.
4. В 0.1 `Unit.secrets` не выводится. Как показывать «пароль задан» без значения — ADR-006 (0.2).

### Consequences

* Good, because секрет отбрасывается в одном месте, до индекса и журнала.
* Good, because новое секретное свойство NGP без атрибута не утечёт: его нет в белом списке.
* Bad, because список имён `user`, `login` отбрасывает и несекретные логины: WebUI в 0.1 не покажет логин камеры. В 0.2 поле `login` камеры (оно есть в профиле `vms.camera/1`) вернётся отдельным правилом ADR-006.
* Bad, because фильтр не защищает журнал: если код запишет в журнал ответ NGP целиком до разбора, пароль попадёт туда. Мера — правило 3 и ревью вызовов `slog` с ответами NGP.

### Confirmation

1. `TestAdapterStripsSecretProperties` (задача 0.1-B1a): поддельный NGP отдаёт том и камеру с `password` (с атрибутом `secret`) и с `user` без атрибута; в результате адаптера этих свойств нет.
2. `TestNoSecretInResponses` (задача 0.1-B10, сквозной на поддельном NGP): обход `/units`, `/units/{uid}`, `/tree/children` по всем раскладкам; в теле ни одного ответа нет значения пароля из набора поддельного NGP.
3. Ревью: поиск `slog` рядом с `GetProperties()` и `UnitDescriptor` — значения свойств в журнал не пишутся.
4. Стенд: П1-7.

## Pros and Cons of the Options

### А. Белый список и фильтр в адаптере

* Good, because две независимые преграды.
* Bad, because отбрасывает и несекретные логины до 0.2.

### Б. Только атрибут `secret`

* Good, because просто и опирается на NGP.
* Bad, because атрибут ставится по списку имён и по месту (`NBL/PropertyHelper.h:101-110`, `NBL/ArchiveConfigurator.cpp:2446-2447`); `user` его не получает вовсе.

### В. Чёрный список в слое HTTP

* Good, because одно место перед отдачей.
* Bad, because секрет лежит в индексе и может уйти в журнал до слоя HTTP.

## More Information

* Исследователь NGP сформулировал вырезание как решение владельца (`docs/dev-notes/ngp-ответы-0.1.md:17`, п. 3); здесь оно вынесено на подтверждение.
* Связанные: ADR-005, ADR-016. Секреты в SharedKV не кладутся (`notes/11-единый-openapi-сначала-бакенд.md:257`).
* **Правка 1.1 (2026-11-15, план 1.1, задача K1).** Свойство `user` объекта `DeviceIpint` больше не отсеивается: это логин камеры, WebUI его читает и правит (`../consolem/tests/api-hardware.js:72-80`), а NGP пишет и отдаёт его как обычную строку без атрибута `secret` (`NBL/IpintConfigurator_DeviceProperties.cpp:43`, `:117`). Адаптер открывает имя только для этого типа (`internal/ngp/secret.go`, `publicNames`); `user` сетевого тома и `password` любого объекта отсеиваются по-прежнему. Поле `login` камеры читается из `DeviceIpint.user` (`internal/kinds/source.go`).
* **Правка Т1и (2026-11-26, проверки на стенде, решение владельца).** Свойство `user` объекта `ArchiveVolume` больше не отсеивается: это логин NAS, поле `login` профиля `vms.volume/1`, WebUI его читает (`../consolem/tests/api-storage.js:302`). NGP отдаёт его строкой без атрибута `secret`: у block-тома на верхнем уровне (`NBL/ArchiveConfigurator.cpp:1962-1966`), у object-тома SMB — в группе `connection_params` (там же, `:1991-2016`; стенд, том `hosts/Node1/MultimediaStorage.AntiqueWhite`, `docs/dev-notes/работа/stand_t1i2_smb.out.txt:3`). Атрибут `secret` NGP ставит только `password` и `passcode` (`NBL/PropertyHelper.h:101-110`). Адаптер открывает `user` для `ArchiveVolume` (`internal/ngp/secret.go`, `publicNames`) и применяет правило 1 и внутри группы `connection_params`: пароль из группы отсеивается, его наличие отмечается в `secrets`. Ключ шифрования тома `aes_key_hex` добавлен к именам правила 1: это секрет, хоть NGP его атрибутом и не помечает (`NBL/ArchiveConfigurator.cpp:83`, `:1474`). Поле `login` тома читается из `user` или `connection_params.user` (`internal/kinds/source.go`, `internal/index/volume_layout.go`, `volumeLogin`); правки тома NAS на NGP нет, поэтому оно только для чтения. Проверка — `TestAdapterStripsSecretProperties` (группа тома: `user` есть, `password` нет, `SecretsSet.password`), `TestSecretsInsideConnectionParams`, `TestNetworkObjectVolumeDiskAndSecret` (`login` block- и object-тома NAS), `TestNoSecretInResponses` (логин тома NAS в ответе есть, `fake-user` больше не считается секретом; пароля нет); стенд — `go run ./tests/stand/probe -vol-read`: у тома AntiqueWhite логин задан, в `secrets` — `password`. Основание — находка Т1и-2 (`docs/dev-notes/стенд-проверки-находки.md`, раздел «Волна Т1и»).
