#!/usr/bin/env bash
# Проверка тулчейна бакенда: Go, buf и плагины генерации.
# Установку делает человек (решение В-1), скрипт её только проверяет.
set -euo pipefail

BUF_VERSION=1.75.0

cd "$(dirname "$0")/.."

if [[ "${1:-}" != "--check" ]]; then
  echo "Использование: scripts/toolchain.sh --check" >&2
  echo "Скрипт только проверяет тулчейн. Go и buf $BUF_VERSION ставит человек." >&2
  exit 2
fi

rc=0
ok() { echo "ok $*"; }
fail() { echo "FAIL $*"; rc=1; }

# 1. go.mod и директива toolchain
want_go=""
if [[ -f go.mod ]]; then
  want_go=$(sed -n 's/^toolchain \(go[0-9][0-9.]*\)$/\1/p' go.mod | head -n1)
fi
if [[ -n "$want_go" ]]; then
  ok "go.mod: toolchain $want_go"
else
  fail "go.mod: нет директивы toolchain"
fi

# 2. версия Go
if [[ -n "$want_go" ]]; then
  have_go=$(go env GOVERSION 2>/dev/null || true)
  if [[ "$have_go" == "$want_go" ]]; then
    ok "go: $have_go"
  else
    fail "go: ожидался $want_go, получен ${have_go:-ничего}"
  fi
else
  fail "go: версия не проверена, нет toolchain в go.mod"
fi

# 3. buf
have_buf=$(buf --version 2>/dev/null || true)
if [[ "$have_buf" == "$BUF_VERSION" ]]; then
  ok "buf: $have_buf"
else
  fail "buf: ожидался $BUF_VERSION, получен ${have_buf:-ничего}"
fi

# 4. плагины генерации
for p in protoc-gen-go protoc-gen-go-grpc; do
  if go tool -n "$p" >/dev/null 2>&1; then
    ok "plugin: $p"
  else
    fail "plugin: $p не доступен через go tool"
  fi
done

exit "$rc"
