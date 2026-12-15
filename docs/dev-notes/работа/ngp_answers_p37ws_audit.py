#!/usr/bin/env python3
"""Сверяет заметку о /ws с исходниками NGP и веб-клиента."""

from collections import Counter
from datetime import datetime
from functools import cache
from pathlib import Path
import re
import struct


ROOT = Path(__file__).resolve().parents[3]
NGP = ROOT.parent / "ngp.axxon"
WEB = Path("/home/roman/Shared/axxonnext.webclient")
NOTE = ROOT / "docs/dev-notes/ngp-ответы-3.7-ws.md"
PREVIOUS = "docs/dev-notes/ngp-ответы-3.7.md"
ALIASES = {
    "HP": NGP / "mmss/HttpPlugin",
    "HS": NGP / "CIS/HttpServer",
    "NBL": NGP / "BL/NativeBL",
    "P": NGP / "BL/bl.grpc.proto/protos/axxonsoft/bl",
}
# Ссылки стоят в кодовых вставках. Строки в диапазоне проверяются с обеих сторон.
REFERENCE = re.compile(r"`((?:[\w./-]+/)[\w.-]+):(\d+)(?:-(\d+))?`")
PLAYER = WEB / "src/features/player/model/lib"
WORKER = WEB / "src/entities/media/model/MediaConn.wrk.ts"

ANCHORS = [
    ("HP/Service.cpp", 470, 'InstallRaw("/ws", ERawHttpMode::WebSocket'),
    ("HP/Service.cpp", 479, 'Install("/grpc", CreateGrpcServlet'),
    ("HP/Service.cpp", 510, "CreateTokenAuthInterceptor"),
    ("HS/src/HttpServer.cpp", 527, 'HasToken(head.Headers, "Upgrade", "websocket")'),
    ("HS/src/HttpServer.cpp", 364, '"Access-Control-Allow-Origin", *origin'),
    ("HS/src/RawExchange.cpp", 42, "m_channel->Close()"),
    ("HP/WebSocket.cpp", 3013, '"Sec-WebSocket-Key"'),
    ("HP/WebSocket.cpp", 3033, "SwitchingProtocols"),
    ("HP/WebSocket.cpp", 95, '"auth_token"'),
    ("HP/WebSocket.cpp", 797, "playMode = EARCHIVE"),
    ("HP/WebSocket.cpp", 1111, "m_streams.erase"),
    ("HP/WebSocket.cpp", 1726, 'IsCameraAllowed("hosts/" + ep'),
    ("HP/WebSocket.cpp", 1738, "CAMERA_ACCESS_MONITORING_ON_PROTECTION"),
    ("HP/WebSocket.cpp", 1775, 'CreateClientContext("hosts/" + ep, width, height, vc'),
    ("HP/WebSocket.cpp", 2699, "bodySize + nameLen"),
    ("HP/WebSocket.cpp", 2725, "static_cast<std::uint8_t>(dataType)"),
    ("HP/WebSocket.cpp", 2727, "htons(nameLen)"),
    ("HP/WebSocket.cpp", 2731, "streamId.begin()"),
    ("HP/WebSocket.cpp", 2734, "hton64(dataTime)"),
    ("HP/WebSocket.cpp", 2843, 'error["error_code"]'),
    ("HP/WebSocket.cpp", 2859, "session->SendError()"),
    ("HP/WebSocket.cpp", 2878, "m_streams.insert"),
    ("HP/WebSocket.cpp", 3005, "24 * 7"),
    ("HP/WebSocket.cpp", 3009, "handleHttpToken"),
    ("HP/WebSocketSession.cpp", 33, "MAX_OUT_QUEUE_SIZE = 200"),
    ("HP/WebSocketSession.cpp", 111, "//SetPingTimer()"),
    ("HP/WebSocketSession.cpp", 421, "SendPongMessage()"),
    ("HP/WebSocketSession.cpp", 516, "m_fragmentedMessage.begin()"),
    ("HP/BearerAuthInterceptor.cpp", 95, 'params.find("auth_token")'),
    ("HP/RightsInterceptor.cpp", 77, "FEATURE_ACCESS_WEB_UI_LOGIN"),
    ("HP/RightsChecker.cpp", 46, "ARCHIVE_ACCESS_FULL"),
    ("HP/UrlBuilder.cpp", 196, 'json["path"] = url'),
    ("HP/UrlBuilder.cpp", 237, "TOKEN_AUTH_SESSION_ID"),
    ("HP/CommonUtility.cpp", 229, "CreateSystemSession"),
    ("HP/MetaCredentialsStorage.cpp", 87, "m_metaCredentials = newCreds"),
    ("NBL/AuthMetadataProcessor.cpp", 170, "expired auth token"),
    ("../ngp.axxon/Vendor/RuntimeConfig/src/Envar.cpp", 1440, "DEFAULT_AUTH_TOKEN_TTL = 300"),
    ("HP/GstreamerMuxer.cpp", 557, '"voaacenc"'),
    ("HP/GstreamerMuxer.cpp", 567, '"fragment-duration", 100'),
    ("HP/GstreamerMuxer.cpp", 668, "m_streamParser, m_mp4Muxer"),
    ("HP/GstreamerMuxer.cpp", 935, "CreateMaskDataBufferFromSample"),
    ("HP/GstreamerMuxer.cpp", 1182, '"h265parse"'),
    ("HP/GstreamerMediaConverter.cpp", 719, "Audio::PCM::SubtypeHeader"),
    ("HP/DataSink.cpp", 2723, 'm_maskJSON["buffer_base64"]'),
    ("HP/VideoSourceCache.cpp", 865, "m_response->Cancel()"),
    ("HP/VideoSourceCache.cpp", 1097, "new SMp4ClientContext"),
    ("HP/Constants.cpp", 77, "KEY_SAMPLE_TIMEOUT = 120000"),
    ("HP/MMCache.cpp", 58, "keyFrames < rhs.keyFrames"),
    ("NBL/DomainService.cpp", 336, "AsyncGetCamerasByComponents"),
    ("NBL/NodeService.cpp", 985, "CAMERA_ACCESS_ONLY_ARCHIVE"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("HP/WebSocket.cpp", 193, "PRIORITY_LIVESTREAMING"),
    ("HP/WebSocket.cpp", 211, "seconds(5)"),
    ("HP/WebSocket.cpp", 898, "sp.is_activated()"),
    ("HP/WebSocket.cpp", 1033, 'v["status"]'),
    ("HP/WebSocket.cpp", 1069, "NCrypto::FromBase64"),
    ("HP/OpusConverter.cpp", 85, '"matroskademux"'),
    ("../ngp.axxon/mmss/DeviceIpint_3/SinkEndpointImpl.cpp", 142, "connection->priority() >= priority"),
    (WORKER, 257, "dv.getUint8(1) + dv.getUint8(2)"),
    (WORKER, 264, "bindata.slice(signLen + idLen + idByteLen + tsLen)"),
    (WEB / "src/entities/media/model/constants.ts", 6, "MEDIA_RECONNECT_MS = 3 * SECOND"),
    (WEB / "src/entities/camera/model/sagas.ts", 31, "audio/webm;codecs=opus"),
    (WEB / "src/shared/lib/utils/ws/index.ts", 81, "enable_token_auth"),
    (WEB / "src/shared/lib/utils/video/index.ts", 40, "return ManagedMediaSource"),
    (WEB / "src/shared/lib/utils/camera-stream/index.ts", 77, "currentWidth <= width * 1.1"),
    (WEB / "src/features/mask/model/useMaskWsPackets.ts", 181, "JSON.parse(rawData)"),
    (WEB / "src/features/player/model/constants.ts", 46, "RECOVERY_JITTER = 0.2"),
    (PLAYER / "PlayerMSE.ts", 1004, "this.buffer.appendBuffer("),
    (PLAYER / "PlayerMSE.ts", 1967, "this.mse.addSourceBuffer(codec.mime)"),
    (PLAYER / "PlayerMSE.ts", 2264, "this.video.currentTime = this.bufferEnd"),
    (WEB / "package.json", 121, '"license": "ISC"'),
]


def resolve(file):
    if isinstance(file, Path):
        return file
    prefix, _, relative = file.partition("/")
    if prefix in ALIASES:
        return ALIASES[prefix] / relative
    if file == PREVIOUS and not (ROOT / file).is_file():
        return ROOT.parent / "configurator-backend" / file
    if Path(file).is_absolute():
        return Path(file)
    return (ROOT / file).resolve()


@cache
def lines(path):
    return path.read_text(encoding="utf-8", errors="replace").splitlines()


def label(path):
    return str(path.relative_to(ROOT)) if path.is_relative_to(ROOT) else str(path)


def check(file, first, last, expected=None):
    path = resolve(file)
    location = f"{label(path)}:{first}"
    if first != last:
        location += f"-{last}"
    try:
        source = lines(path)
    except OSError as exc:
        print(f"  РАСХОЖДЕНИЕ {location} — {exc}")
        return False
    if not 1 <= first <= last <= len(source):
        print(f"  РАСХОЖДЕНИЕ {location} — в файле {len(source)} строк")
        return False

    head, tail = source[first - 1].strip(), source[last - 1].strip()
    if expected is not None and expected not in head:
        print(f"  РАСХОЖДЕНИЕ {location} — ожидали {expected!r}, нашли {head!r}")
        return False
    head = head or "[пустая строка]"
    tail = tail or "[пустая строка]"
    detail = head if first == last else f"{head} … {tail}"
    print(f"  {location} — {detail}")
    return True


def main():
    note = NOTE.read_text(encoding="utf-8")
    mismatches = 0
    print("Опоры")
    for file, number, expected in ANCHORS:
        mismatches += not check(file, number, number, expected)

    references = REFERENCE.findall(note)
    counts = Counter()
    print("\nСсылки")
    for file, first, last in references:
        path = resolve(file)
        origin = "веб-клиент" if path.is_relative_to(WEB) else (
            "NGP" if path.is_relative_to(NGP) else "проект"
        )
        counts[origin] += 1
        mismatches += not check(file, int(first), int(last or first))

    print("\nКоличество команд, размеров и примеров")
    methods = re.findall(
        r'const char\* const METHOD_FIELD_\w+ = "(\w+)";',
        "\n".join(lines(ALIASES["HP"] / "WebSocket.cpp")),
    )
    print(f"  Команд в CWSContext: {len(methods)} ({', '.join(methods)})")
    player = [PLAYER / f"{name}.ts" for name in (
        "PlayerMSE", "PlayerNull", "mp4Boxes", "groupSamples",
        "presentedTimeline", "reverseFrames", "reverseSteps",
    )]
    sizes = {path.name: len(lines(path)) for path in [*player, WORKER]}
    for name, size in sizes.items():
        print(f"  {name}: {size} строк")
    print(f"  Всего в выбранных файлах веб-клиента: {sum(sizes.values())} строк")

    example = (struct.pack(">BH", 0, 2) + b"s1" + struct.pack(">Q", 1)).hex(" ")
    until_eos = datetime(9999, 12, 31, 23, 59, 59, 999000) - datetime(1900, 1, 1)
    eos = (until_eos.days * 86400 + until_eos.seconds) * 1000 + until_eos.microseconds // 1000
    print(f"  Пример заголовка: {example}")
    print(f"  EOS (мс от 1900): {eos}, {struct.pack('>Q', eos).hex(' ')}")
    if f"`{example}`" not in note:
        mismatches += 1
        print("  РАСХОЖДЕНИЕ: пример заголовка в заметке не совпал с форматом")
    for question in range(230, 240):
        pattern = rf"^## \d+\. Н-{question}\."
        if len(re.findall(pattern, note, re.MULTILINE)) != 1:
            mismatches += 1
            print(f"  РАСХОЖДЕНИЕ: нужен один раздел Н-{question}")
    for origin, count in sorted(counts.items()):
        print(f"  Ссылки, {origin}: {count}")
    for required_origin in ("NGP", "веб-клиент"):
        if not counts[required_origin]:
            mismatches += 1
            print(f"  РАСХОЖДЕНИЕ: нет ссылок на источник «{required_origin}»")
    print(f"\nИтог: опор {len(ANCHORS)}, ссылок {len(references)}, расхождений {mismatches}")
    return bool(mismatches)


if __name__ == "__main__":
    raise SystemExit(main())
