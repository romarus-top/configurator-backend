#!/usr/bin/env bash
# Пересъёмка базовых отчётов приёмки (manifest.yaml → baseline) на текущем ../consolem.
# Набор операций каждого отчёта — из его прежней шапки (строка «ops=[…]»).
# Аргументы — имена отчётов (p03 p11 …); без аргументов — все семь.
# simulate_caps.py иногда падает при выходе интерпретатора (поток сервера пишет в stderr) уже
# после записи отчёта: успех судим по новой шапке файла, а не по коду возврата.
set -uo pipefail
cd "$(dirname "$0")/../../.."
names=("$@")
[[ ${#names[@]} -eq 0 ]] && names=(p00 p01 p02b p03 p11 p12.no-pause p13-s2)
for name in "${names[@]}"; do
  out="docs/dev-notes/работа/simulate_caps.$name.out.txt"
  ops=$(head -1 "$out" | python3 -c 'import ast,re,sys; print(",".join(ast.literal_eval(re.search(r"ops=(\[.*?\])", sys.stdin.read()).group(1))))')
  before=$(sed -n 2p "$out")
  echo "== $name: $ops"
  python3 docs/dev-notes/работа/simulate_caps.py --ops "$ops" --features "" --fixture one-domain --clock real --out "$out" >/dev/null 2>&1
  code=$?
  after=$(sed -n 2p "$out")
  if [[ "$after" == "$before" ]]; then
    echo "   ОТКАЗ: отчёт не обновлён (код $code)"
  else
    echo "   $after (код $code)"
  fi
done
