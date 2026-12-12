#!/usr/bin/env python3
"""Самопроверка ссылок заметки docs/dev-notes/ngp-ответы-3.4-пп.md (Н-185).

Запуск из корня configurator-backend:
  python3 docs/dev-notes/работа/ngp_answers_p34pp_audit.py
Для каждой ссылки открывает диапазон строк и ищет в нём ожидаемый текст.
"""
import sys
from pathlib import Path

NGP = Path("../ngp.axxon")
CHECKS = [
    (NGP / "BL/NativeBL/SharedKVStorageService.cpp", 272, 283, "changeSet.Created"),
    (NGP / "BL/NativeBL/SharedKVStorageService.cpp", 293, 300, "ChangedPackets"),
    (NGP / "BL/NativeBL/SharedKVStorageService.cpp", 72, 75, "RequestGetRecordsStream"),
    (NGP / "CIS/InfraServer/ConfigSnapshot.cpp", 390, 399, "XCurrentStateChanged"),
    (NGP / "CIS/InfraServer/ConfigSnapshot.cpp", 423, 425, "removedKeys"),
    (NGP / "CIS/InfraServer/ConfigSnapshot.cpp", 488, 493, "joinPartVersions"),
    (NGP / "CIS/InfraServer/SharedDatabaseManager.cpp", 380, 388, "Use Hg config manager by default"),
    (NGP / "CIS/InfraServer/IKeyStorage.h", 31, 31, "NGP_ENABLE_CONSUL_CONFIG_MANAGER"),
    (NGP / "CIS/InfraServer/ConfigBackendConsul.cpp", 61, 79, "CAS-set"),
    (NGP / "CIS/InfraServer/ConfigBackendConsul.cpp", 153, 198, "Prefer indexes from transaction echo"),
    (NGP / "Primitives/ConsulUtils/src/KVStore.cpp", 454, 476, '"cas"'),
    (NGP / "Primitives/ConsulUtils/src/KVStore.cpp", 121, 138, '"Results"'),
    (NGP / "CIS/InfraServer/ConfigBackendHg.cpp", 170, 171, "ContainsChanges"),
    (Path("docs/dev-notes/работа/stand_k1_kv.out.txt"), 32, 36, "34011 → 34012"),
    (Path("docs/dev-notes/проверки-на-стенде.md"), 133, 133, "no-op — ревизия меняется"),
    (Path("tests/fakengp/sharedkv.go"), 202, 204, "bytes.Equal(current.value"),
    (Path("tests/fakengp/sharedkv.go"), 159, 159, "ConfigBackendHg.cpp:169-175"),
    (Path("internal/ngp/sharedkv.go"), 205, 214, "record.Revision == rev"),
    (Path("internal/ngp/sharedkv.go"), 254, 254, "ревизия после Commit не сменилась"),
]

def main() -> int:
    bad = 0
    for path, start, end, needle in CHECKS:
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
        text = "\n".join(lines[start - 1:end])
        ok = needle in text
        bad += not ok
        print(f"{'OK  ' if ok else 'НЕТ '} {path}:{start}-{end} — {needle}")
    print(f"== ссылок {len(CHECKS)}, не совпало {bad}")
    return 1 if bad else 0

if __name__ == "__main__":
    sys.exit(main())
