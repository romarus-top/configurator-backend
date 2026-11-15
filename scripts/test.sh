#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
go test -race ./...
python3 -m unittest discover -s tests/acceptance -p 'test_*.py'
python3 tests/acceptance/check_manifest.py
