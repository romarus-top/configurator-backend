#!/usr/bin/env bash
# Снимки контракта consolem и публичных proto NGP. Берутся только через git show.
set -euo pipefail

CONSOLEM_COMMIT=c7fa9def
NGP_COMMIT=034b26a545
EXPECTED_PUBLIC=115

cd "$(dirname "$0")/.."
CONSOLEM=../consolem
NGP=../ngp.axxon

# --- контракт и набор ---
mkdir -p api tests/fakengp/data internal/caps
git -C "$CONSOLEM" show "$CONSOLEM_COMMIT:api/openapi.json" > api/openapi.json
git -C "$CONSOLEM" show "$CONSOLEM_COMMIT:api/fixtures/one-domain.json" > tests/fakengp/data/one-domain.json
python3 -c '
import json, sys
d = json.load(open("tests/fakengp/data/one-domain.json", encoding="utf-8"))
sys.stdout.write(json.dumps(d["reference"], ensure_ascii=False, indent=2) + "\n")
' > internal/caps/reference.json
VERSION=$(python3 -c 'import json; print(json.load(open("api/openapi.json", encoding="utf-8"))["info"]["version"])')
{
  echo "commit=$CONSOLEM_COMMIT"
  echo "version=$VERSION"
  echo "openapi_sha256=$(sha256sum api/openapi.json | cut -d' ' -f1)"
  echo "fixture_sha256=$(sha256sum tests/fakengp/data/one-domain.json | cut -d' ' -f1)"
  echo "reference_sha256=$(sha256sum internal/caps/reference.json | cut -d' ' -f1)"
} > api/PIN

# --- proto NGP ---
CMAKE=BL/bl.grpc.proto/CMakeLists.txt
PUBLIC=$(git -C "$NGP" show "$NGP_COMMIT:$CMAKE" \
  | awk '/PUBLIC_SOURCES/{f=1;next} /INTERNAL_SOURCES/{f=0} f && /protos\/.*\.proto/{print $1}')
PUBLIC_COUNT=$(printf '%s\n' "$PUBLIC" | grep -c .)
if [ "$PUBLIC_COUNT" -ne "$EXPECTED_PUBLIC" ]; then
  echo "ошибка: публичных proto $PUBLIC_COUNT, ожидалось $EXPECTED_PUBLIC" >&2
  exit 1
fi

# Удаляем только снимок proto: buf.yaml и buf.gen.yaml в proto/ngp отслеживаются git и нужны scripts/gen.sh.
mkdir -p proto/ngp
find proto/ngp -name '*.proto' -delete
find proto/ngp -mindepth 1 -type d -empty -delete
while IFS= read -r p; do
  rel=${p#protos/}
  mkdir -p "proto/ngp/$(dirname "$rel")"
  git -C "$NGP" show "$NGP_COMMIT:BL/bl.grpc.proto/$p" > "proto/ngp/$rel"
done <<< "$PUBLIC"

GOOGLE="Primitives/googleapis.api.proto/protos/google/api/annotations.proto Primitives/googleapis.api.proto/protos/google/api/http.proto Primitives/googleapis.rpc.proto/protos/google/rpc/status.proto"
for src in $GOOGLE; do
  g=${src#*protos/}
  mkdir -p "proto/ngp/$(dirname "$g")"
  git -C "$NGP" show "$NGP_COMMIT:$src" > "proto/ngp/$g"
done

{
  echo "commit=$NGP_COMMIT"
  (cd proto/ngp && find . -name '*.proto' | sed 's|^\./||' | LC_ALL=C sort | xargs sha256sum)
} > proto/ngp/PIN

echo "публичных proto: $PUBLIC_COUNT, google: $(printf '%s\n' $GOOGLE | wc -w)"
