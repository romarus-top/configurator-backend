# Интерактивный показ конфигуратора (`demo/`)

Автоматизированный браузерный тур по сценариям 2.1–2.16 React-консоли (`consolem`) поверх живого стенда NGP (`--target stand`, по умолчанию) или поддельного NGP (`--target fake`).

## Требования и установка

- Node.js `>= 22.22.1`
- Google Chrome (`/usr/bin/google-chrome`)
- Собранная React-консоль: `make webui-build` в корне репозитория

Установка зависимостей (только внутри `demo/`):

```bash
cd demo && npm install
# Для записи видео (--record) дополнительно:
npx playwright install ffmpeg
```

## Запуск

Все команды работают как из корня репозитория, так и из каталога `demo/`.

### Список сценариев

```bash
node demo/tour.mjs --list
# или из demo/:
npm run list
```

### Запуск всех сценариев или выбранных

```bash
# На уже запущенном стенде NGP (docs/dev-notes/работа/demo_С_stand.sh):
node demo/tour.mjs --scenario all

# Выборочные сценарии:
node demo/tour.mjs --scenario 2.1,2.5

# С автоматическим подъёмом и остановкой стенда:
node demo/tour.mjs --scenario 2.1 --manage-stand

# С записью видео (.webm) и паузами по Enter:
node demo/tour.mjs --scenario 2.1 --manage-stand --pause --record demo/.artifacts/video

# На поддельном NGP (scripts/run2.sh):
node demo/tour.mjs --scenario all --target fake --manage-stand
```

### Запуск отдельного сценария напрямую

```bash
# Из корня репозитория:
node demo/scenarios/2.1-start-tree.mjs
node demo/scenarios/2.5-live-two-tabs.mjs --pause

# Из каталога demo/:
cd demo
node scenarios/2.1-start-tree.mjs --manage-stand
npm run tour -- --scenario 2.1
```

## Флаги CLI

| Флаг                         | По умолчанию             | Описание                                            |
| ---------------------------- | ------------------------ | --------------------------------------------------- |
| `--list`                     | `false`                  | Показать список сценариев 2.1–2.16 и выйти          |
| `--scenario <id[,id2]\|all>` | `all`                    | Какие сценарии выполнить                            |
| `--target stand\|fake`       | `stand`                  | Целевой стенд (живой NGP или поддельный NGP)        |
| `--base-url <url>`           | `http://127.0.0.1:8000`  | URL React-консоли                                   |
| `--backend-url <url>`        | `http://127.0.0.1:18081` | URL бакенда (для `/ready`, `/test/reset`, `/units`) |
| `--fake-control-url <url>`   | `http://127.0.0.1:21110` | URL управления поддельным NGP (`/control`)          |
| `--pause`                    | `false`                  | Ждать нажатия Enter перед каждым шагом              |
| `--slow-mo <ms>`             | `350`                    | Задержка между действиями Playwright                |
| `--headless`                 | `false`                  | Запуск браузера без окна                            |
| `--record <dir>`             | —                        | Записывать видео `.webm` в `<dir>/<scenarioId>/`    |
| `--manage-stand`             | `false`                  | Самостоятельно поднять и остановить стенд           |

## Тесты

```bash
npm --prefix demo test
```
