#!/usr/bin/env bash
# Сборка React-консоли consolem на пине бакенда (план docs/plans/пин-94a5291a.md, Т8; решение Р-6 — сборка с пина).
#
#   scripts/webui-build.sh [--force] [коммит]
#
# Коммит по умолчанию — пин контракта из api/PIN. Дерево ../consolem не меняется: исходники пина достаются
# git archive во временный каталог, там pnpm install --frozen-lockfile и pnpm build (pnpm — из packageManager). Готовая сборка
# (dist/console) кладётся в .run/webui/<коммит>/ и сверяется с её описью MANIFEST.json: каждый файл описи есть
# и его SHA-256 совпадает, лишних файлов нет. Сборка на месте и сверка прошла — ничего не пересобирается;
# --force — собрать заново. Нужны Node >= 22.22.1 (../consolem/webui/package.json, engines) и сеть для pnpm.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$PWD
CONSOLEM=${CONSOLEM:-$ROOT/../consolem}

force=0
if [[ ${1:-} == --force ]]; then
  force=1
  shift
fi
pin=${1:-$(sed -n 's/^commit=//p' api/PIN)}
[[ -n $pin ]] || { echo "нет коммита: в api/PIN нет строки commit=" >&2; exit 2; }
pin=$(git -C "$CONSOLEM" rev-parse --short=7 "$pin^{commit}")

out=$ROOT/.run/webui/$pin

# Сверка папки сборки с её описью. Код возврата 0 — цела; иначе — причина в stderr.
verify() {
  python3 - "$1" <<'PY'
import hashlib, json, sys
from pathlib import Path

root = Path(sys.argv[1])
manifest = root / "MANIFEST.json"
if not manifest.is_file():
    sys.exit("нет %s" % manifest)
entries = json.loads(manifest.read_text(encoding="utf-8"))
listed = {e["name"] for e in entries}
bad = [e["name"] for e in entries
       if not (root / e["name"]).is_file()
       or hashlib.sha256((root / e["name"]).read_bytes()).hexdigest() != e["sha256"]]
extra = sorted(p.relative_to(root).as_posix() for p in root.rglob("*")
               if p.is_file() and p.relative_to(root).as_posix() not in listed | {"MANIFEST.json"})
if bad or extra:
    sys.exit("сборка %s не совпадает с описью: изменены или нет %s; лишние %s" % (root, bad, extra))
if "index.html" not in listed:
    sys.exit("в описи %s нет index.html" % manifest)
print("опись: %d файлов, хеши совпадают" % len(entries))
PY
}

if [[ $force == 0 && -d $out ]] && verify "$out" >/dev/null; then
  echo "WebUI $pin уже собран: $out"
  exit 0
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/webui-build.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

echo "== исходники consolem $pin → $tmp"
# Сборка берёт стили, значки и клиент API выше webui/ (../consolem/webui/vite.config.ts: repo), поэтому — всё дерево.
git -C "$CONSOLEM" archive "$pin" | tar -x -C "$tmp"

cd "$tmp/webui"
# Переменные сборки сайта и прототипов (vite.config.ts) меняют состав dist: собираем консоль как есть.
unset CONSOLEM_PROTO CONSOLEM_SITE CONSOLEM_ZIP CONSOLEM_WITHOUT_LEARN
# pnpm — версии из packageManager пина. Не corepack: corepack 0.24 (Node 22.23) ищет у pnpm 12 bin/pnpm.cjs,
# а там bin/pnpm.mjs. PNPM — своя команда pnpm.
pm=$(python3 -c 'import json; print(json.load(open("package.json"))["packageManager"])')
[[ $pm == pnpm@* ]] || { echo "packageManager пина — $pm, а не pnpm" >&2; exit 2; }
read -r -a PNPM <<<"${PNPM:-npx --yes $pm}"
echo "== pnpm install ($pm)"
# --ignore-scripts: скрипт prepare ставит хуки husky в git, а у архива git нет.
"${PNPM[@]}" install --frozen-lockfile --ignore-scripts
echo "== pnpm build"
"${PNPM[@]}" build

dist=$tmp/webui/dist/console
verify "$dist"
mkdir -p "$ROOT/.run/webui"
rm -rf "$out.new"
cp -a "$dist" "$out.new"
rm -rf "$out"
mv "$out.new" "$out"
echo "WebUI $pin собран: $out"
