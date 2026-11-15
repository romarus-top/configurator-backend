#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
buf generate proto/ngp --template proto/ngp/buf.gen.yaml --exclude-path proto/ngp/google
