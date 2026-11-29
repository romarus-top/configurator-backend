# Дефект NGP: object-хранилище с двумя томами и `erase_volume_data` не удаляется

Решение владельца (2026-11-29): Р3-4 оформить карточкой дефекта NGP. В Jira дефект уже был заведён: [ACR-85002](https://support.axxonsoft.dev/jira/browse/ACR-85002) «После удаления архива через grpc запрос из клиента не всегда пропадает архив» (2026-03-03, открыта, компоненты «1 - VMS functionality team» и «1 Archive Common»; причина не найдена, автор заметил, что воспроизводится только на архиве с несколькими томами). По решению владельца новую задачу не заводили, а 2026-11-29 добавили в ACR-85002 комментарий с причиной в коде, журналом, шагами и обходом. В ACR-85002 упомянут и block-архив. Для него разработчик NGP ответил в задаче 2026-03-05: `erase_volume_data` для блочного архива не работает, нужен `remove_file`. Код это подтверждает: ветка стирания проверяет `storageType == ST_ObjectStorage` (`../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1205-1206`), файлы block-томов удаляет только `remove_file` (`:1194-1196`, у отдельного тома — `:2890-2893`). Дефект Р3-4 относится к object-архиву. Бакенд передаёт оба свойства (`ngp.RemoveErasingData`), поэтому покрыты оба типа. Это карточка для команды NGP. В ней собраны факты стенда (разбор строки Р-П0-3, находка Р3-4 в `docs/dev-notes/стенд-проверки-находки.md`) и разбор кода.

## Кратко

`ConfigurationService.ChangeConfig` с удалением `MultimediaStorage`, у которого свойство `erase_volume_data=true`, падает, если у object-хранилища два тома или больше. Ошибка: `Can't remove object storage volume:  from archive:<хранилище>`, причём идентификатор тома в ней пустой. Запрос откатывается целиком: хранилище, тома и их данные на диске остаются.

Причина — удаление элементов вектора внутри цикла `for-range` по тому же вектору. С одним томом цикл завершается без ошибки, поэтому дефект виден только при двух томах и больше.

## Окружение

- Стенд: кластер NGP из трёх узлов на одном сервере, хранилище на Node1. Сборка `5.8.0.129-e10b8d3028` (`tests/stand/PIN`).
- Тома — object-тома на локальных дисках `/mnt/diskd` и `/mnt/diske` (по 2 ГБ), по 1 ГиБ каждый.
- Код для разбора: `../ngp.axxon`, ветка `task/PMD-6407_configurator_backend`, коммит `64aaee1c65`. В журнале стенда те же строки, что печатает этот код (`ArchiveConfigurator.cpp:2910`).

## Шаги воспроизведения

1. На узле создать хранилище `MultimediaStorage` с `storage_type=object`.
2. Добавить в него два object-тома, например `/mnt/diskd/A` и `/mnt/diske/B`, по 1 ГиБ, с `format=true`. Убедиться, что на дисках появились каталоги томов с `volume.info`.
3. Вызвать `ChangeConfig` с одним объектом в `removed`: это хранилище, тип `MultimediaStorage`, свойство `erase_volume_data=true`; можно также `remove_file=true`.
4. Результат: хранилище в `failed` ответа (`CONFIG_ERROR_UNKNOWN`, `fanout request has failed`). Хранилище и оба тома остаются в конфигурации, каталоги томов остаются на диске (`docs/dev-notes/работа/rp03_storage_path_stand.out.txt:91-99`).

Для сравнения: если сначала удалить тома `ArchiveVolume` с `erase_volume_data=true`, а затем хранилище, всё удаляется, и каталоги томов исчезают (`rp03_storage_path_stand.out.txt:106-112`).

На стенде шаги выполнял бакенд конфигуратора: `POST /units` создал хранилище с двумя томами, `POST /test/reset` удалил его. Проба — `STAND_CMD="python3 docs/dev-notes/работа/rp03_storage_path_stand.py reset" scripts/accept-stand.sh` (ЗАПИСЬ).

## Журнал NativeBL Node1

```text
14:24:35.865 Request{IZFm46XVRfe}: ChangeConfig request. Added: 0 Changed: 0 Removed:1
14:24:35.869 Removing ObjectStorage volume, erase volume data: 1
14:24:35.869 ERROR Request{IZFm46XVRfe}: Can't change config. std exception: Can't remove object storage volume:  from archive:hosts/Node1/MultimediaStorage.archive-46b99d29-ffa9-4a15-858c-fd983d6165de-0
```

Выписка — `rp03_storage_path_stand.out.txt:101-104`. Строка `Removing ObjectStorage volume` есть один раз: первый том удалён из настроек, на втором NGP падает с пустым `volumeId`.

## Причина в коде

`RemoveUnit` для самого хранилища при `erase_volume_data` обходит его тома циклом `for-range` (`../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1205-1210`):

```cpp
auto& volumes = mainConf.objectStorageVolumes;
for (auto& it : volumes)
    RemoveObjectStorageVolume(it.volumeId, removed, current, yield, loader, parsedId.ServiceName());
```

`RemoveObjectStorageVolume` ищет том по `volumeId` в том же векторе `settings.MainConf().objectStorageVolumes` и удаляет найденный элемент через `volumes.erase(it)` (`ArchiveConfigurator.cpp:2896-2906`). Вектор имеет тип `std::vector<SObjectStorageVolumeSettings>` (`../ngp.axxon/mmss/StorageSettings/StorageSettings.h:257`, `:281`).

`erase` сдвигает элементы и делает итераторы цикла недействительными, а конец цикла `for-range` вычислен заранее. С двумя томами вторая итерация читает элемент за новым концом вектора — это неопределённое поведение. На стенде там оказался пустой `volumeId`. Поиск его не находит, и `RemoveObjectStorageVolume` бросает `std::runtime_error` (`ArchiveConfigurator.cpp:2901-2903`). `ChangeConfig` ловит исключение и отвечает `INTERNAL` (`../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2044-2048`). Стирание данных идёт задачей после коммита (`ArchiveConfigurator.cpp:2911-2916`), поэтому при отказе на диске ничего не стирается.

С одним томом `erase` удаляет единственный элемент, итератор цикла доходит до заранее вычисленного конца, и цикл завершается. С тремя томами и больше поведение также не определено.

## Ожидаемое поведение

Предложено, не проверено. Хранилище удаляется вместе со всеми томами и, при `erase_volume_data`, их данными — при любом числе томов. Варианты исправления:

- в цикле обходить копию списка `volumeId`, а не сам вектор;
- либо удалять тома циклом `while (!volumes.empty())` по первому элементу.

## Обход

Клиент сначала удаляет тома хранилища (`ArchiveVolume` с `erase_volume_data=true`) отдельным вызовом `ChangeConfig`, затем само хранилище. Так делает бакенд конфигуратора в сбросе стенда (`internal/standreset/objects.go`) и при откате созданного хранилища (`execRemoveRoot`, `internal/opstep/creation.go`).

## Что значит для бакенда конфигуратора

- Сброс стенда и откат созданного хранилища используют обход выше. Поддельный NGP повторяет отказ: `eraseBreaksStorageRemovalLocked` (`tests/fakengp/create.go`). Тесты — `TestObjectsResetErasesRemovedVolumeData` и `TestCreateObjectStorageWithTwoVolumesCompensates`.
- `DELETE` пользователя данных тома не стирает (решение владельца 2026-11-29), поэтому дефект его не задевает. Если `DELETE` начнёт стирать данные, нужен тот же обход.

## Открытое

- Block-хранилище с двумя томами и `remove_file` не проверяли. Там цикл не удаляет элементы вектора, а только ставит задачи удаления файлов (`ArchiveConfigurator.cpp:1194-1202`), поэтому дефекта не ждём.
- Поведение с тремя томами и больше на стенде не проверяли.

## Источники и ревизии

- `../ngp.axxon`: ветка `task/PMD-6407_configurator_backend`, коммит `64aaee1c65`.
- Стенд: сборка `5.8.0.129-e10b8d3028` (`tests/stand/PIN`), проба 2026-11-29 14:24 и 14:30 (+05).
