#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
./scripts/gen.sh
git diff --exit-code gen/
