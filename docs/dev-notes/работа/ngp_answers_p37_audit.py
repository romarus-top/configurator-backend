#!/usr/bin/env python3
"""Проверяет опоры, ссылки и границы поиска в ответах Н-222…Н-229."""

from functools import cache
from pathlib import Path
import re
import subprocess


ROOT = Path(__file__).resolve().parents[3]
NOTE = ROOT / "docs/dev-notes/ngp-ответы-3.7.md"
NGP = ROOT.parent / "ngp.axxon"
ALIASES = {
    "HP": "../ngp.axxon/mmss/HttpPlugin",
    "NBL": "../ngp.axxon/BL/NativeBL",
    "P": "../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl",
    "V": "../ngp.axxon/Vendor",
}
REFERENCE = re.compile(r"`([^\s`:]*[/.][^\s`:]*):(\d+)(?:-(\d+))?`")

ANCHORS = [
    ("HP/Constants.cpp", 5, '"hosts/"'),
    ("HP/Constants.cpp", 59, '"/rtspproxy"'),
    ("HP/GstreamerRTSP.cpp", 2889, "mode = ERTSP_LIVE"),
    ("HP/GstreamerRTSP.cpp", 1879, "convertToMainStream(videoEp)"),
    ("HP/CommonUtility.cpp", 207, 'cam.size() - 1) + "0"'),
    ("NBL/IpintConfiguratorHelper.cpp", 1828, "std::to_string(streamIndex)"),
    ("NBL/IpintConfiguratorHelper.cpp", 2836, "composeVideoAP(serviceName, chIndex, 0)"),
    ("NBL/ComponentModel.cpp", 620, "VideoStreaming streaming{ f.AccessPoint()"),
    ("NBL/ComponentConverter.cpp", 641, "set_stream_acess_point(in.Id())"),
    ("NBL/NodeService.cpp", 413, "add_video_streams()"),
    ("NBL/DomainService.cpp", 306, "split_request_by_node(req)"),
    ("HP/MMCache.cpp", 28, "CreatePullConnectionByNsref"),
    ("HP/RTSPLiveStreamContext.cpp", 577, "GetMMOrigin(m_stream.c_str()"),
    ("internal/index/build.go", 437, "NGPUID:     stream.AccessPoint"),
    ("HP/GstreamerRTSP.cpp", 668, "127.0.0.1"),
    ("HP/GstreamerRTSP.cpp", 669, "::1"),
    ("HP/GstreamerRTSP.cpp", 1658, "token = m_systemToken"),
    ("HP/GstreamerRTSP.cpp", 1664, "m_authentificator(ip,"),
    ("HP/GstreamerRTSP.cpp", 2924, 'gst_rtsp_auth_make_basic("bridge", "bridge")'),
    ("HP/GstreamerRTSP.cpp", 2941, "GST_RTSP_HDR_AUTHORIZATION"),
    ("HP/GstreamerRTSP.cpp", 2971, "AuthentificateBasic(msg"),
    ("HP/GstreamerRTSP.cpp", 1721, "second_clock::local_time()"),
    ("HP/UrlBuilder.cpp", 31, "KEY_SIZE_BYTES = 64"),
    ("HP/UrlBuilder.cpp", 43, "CalculateSHA160HMAC"),
    ("HP/UrlBuilder.cpp", 132, "proxyUrl = signUrl"),
    ("HP/UrlBuilder.cpp", 237, "authSession.id = TOKEN_AUTH_SESSION_ID"),
    ("HP/LivePlugin.cpp", 166, "CAMERA_ACCESS_MONITORING_ON_PROTECTION"),
    ("HP/LivePlugin.cpp", 204, "handleLiveRtsp"),
    ("HP/BearerAuthInterceptor.cpp", 95, 'params.find("auth_token")'),
    ("HP/CommonUtility.cpp", 229, "CreateSystemSession"),
    ("HP/GstreamerRTSP.cpp", 520, "res.permissions().begin()->second"),
    ("HP/GstreamerRTSP.cpp", 530, "FEATURE_ACCESS_WEB_UI_LOGIN"),
    ("NBL/SecurityService.cpp", 4021, "GetActiveRoles"),
    ("HP/GstreamerRTSP.cpp", 231, "wr.faceRestricted ? 1u"),
    ("HP/GstreamerRTSP.cpp", 234, "wr.simSearchRestricted ? 8u"),
    ("HP/GstreamerRTSP.cpp", 245, '"/pm%x"'),
    ("HP/GstreamerRTSP.cpp", 1700, "factoryProfile == clientProfile"),
    ("HP/GstreamerRTSP.cpp", 1895, "CAMERA_ACCESS_MONITORING_ON_PROTECTION"),
    ("NBL/NodeService.cpp", 1495, "add_not_found_objects"),
    ("NBL/PermissionsChecker.cpp", 721, "EZS_ArmPrivate"),
    ("NBL/PermissionsIO.cpp", 717, "GetSystemRoleId()] = UNRESTRICTED_PERMISSIONS"),
    ("HP/GstreamerRTSP.cpp", 1908, "!wr.unrestrictedAccess"),
    ("HP/GstreamerRTSP.cpp", 1942, "c.privacy_mask()"),
    ("HP/RTSPLiveStreamContext.cpp", 99, "vnd.onvif.metadata"),
    ("HP/RTSPLiveStreamContext.cpp", 386, "SendOnvifMetadata"),
    ("HP/RTSPLiveStreamContext.cpp", 390, "SendVideoSample"),
    ("V/default.config", 92, "NGP_RTSP_PORT_W=554"),
    ("V/default.config", 93, "NGP_RTSP_PORT_L=20554"),
    ("V/default.config", 94, "NGP_RTSP_OVER_HTTP_PORT=8554"),
    ("HP/Service.cpp", 564, "m_rtspServer->Start()"),
    ("HP/GstreamerRTSP.cpp", 1829, '"service", m_rtspPort.c_str()'),
    ("../ngp.axxon/CIS/HttpServer/src/HttpServer.cpp", 136, "mainConfig.Tls = STlsConfig"),
    ("HP/RTSPBaseStreamContext.cpp", 23, "rtph264pay"),
    ("HP/RTSPBaseStreamContext.cpp", 25, "rtph265pay"),
    ("HP/RTSPBaseStreamContext.cpp", 27, "rtpjpegpay"),
    ("HP/RTSPBaseStreamContext.cpp", 29, "rtpmp4vpay"),
    ("HP/RTSPLiveStreamContext.cpp", 470, "avenc_aac"),
    ("HP/RTSPLiveStreamContext.cpp", 471, "rtpL16pay"),
    ("HP/LivePlugin.cpp", 229, "WIDTH_PARAMETER"),
    ("HP/VideoSourceCache.cpp", 78, "CreateSizeFilter"),
    ("HP/Service.cpp", 441, 'Install("/hls", CreateStaticContentServlet'),
    ("HP/Service.cpp", 470, 'InstallRaw("/ws"'),
    ("HP/Hls.cpp", 298, 'json["stream_url"]'),
    ("HP/GstreamerMuxer.cpp", 703, "mpegtsmux"),
    ("HP/WebSocket.cpp", 1738, "CAMERA_ACCESS_MONITORING_ON_PROTECTION"),
    ("HP/WebSocket.cpp", 927, "CreateConnection(*speakerAP, findAudioCodec"),
    ("HP/WebSocket.cpp", 1069, "NCrypto::FromBase64"),
    ("HP/OpusConverter.cpp", 85, "matroskademux"),
    ("HP/OpusConverter.cpp", 86, "opusdec"),
    ("NBL/IpintConfigurator.cpp", 177, "FEATURE_ACCESS_DEVICES_SETUP"),
    ("P/media/MediaService.proto", 239, "rpc PushStream"),
    ("NBL/media/src/MediaService.cpp", 712, "ensureHasAccess(sinkEndpoint, ctx)"),
    ("NBL/media/src/MediaService.cpp", 722, "sink->ConnectByNameRef(sourceEndpoint"),
    ("NBL/media/src/MediaService.cpp", 1028, "MakePushStreamEndpointName"),
    ("NBL/media/src/MediaService.cpp", 1062, "attachment.source->Push"),
    ("NBL/PermissionsChecker.cpp", 429, "FindCameraByComponent"),
    ("HP/GstreamerRTSP.cpp", 714, "GST_RTSP_STS_UNAUTHORIZED"),
    ("HP/GstreamerRTSP.cpp", 723, "GST_RTSP_STS_FORBIDDEN"),
    ("HP/GstreamerRTSP.cpp", 823, "GST_RTSP_STS_NOT_FOUND"),
    ("HP/DataSink.cpp", 1082, "milliseconds(15000)"),
    ("HP/DataSink.cpp", 1428, "m_peekTimeout"),
    ("HP/GstreamerRTSP.cpp", 1105, "teardownContextIfCurrent"),
    ("HP/GstreamerRTSP.cpp", 1864, "gst_rtsp_thread_pool_set_max_threads"),
]

CODE = ("*.cpp", "*.cc", "*.c", "*.h", "*.hpp")
SEARCHES = [
    ("Определения и вызовы AuthentificateHmac", ("-E",), r"\bAuthentificateHmac[[:space:]]*\(", CODE, 1),
    ("RPC выдачи RTSP/HMAC URL или WebRTC", ("-E",),
     r"^[[:space:]]*rpc[[:space:]]+[[:alnum:]_]*(RTSP|Rtsp|HMAC|Hmac|WHEP|Whep|WebRtc|WebRTC|Sign[A-Za-z]*Url)"
     r"[[:alnum:]_]*[[:space:]]*\(", ("BL/bl.grpc.proto/*.proto",), 0),
    ("WebRTC/WHEP в исходниках и proto", ("-i", "-E"), r"\b(webrtc|whep)\b", (*CODE, "*.proto", "*.js", "*.ts"), 0),
    ("Приём аудио или TLS в живом RTSP HttpPlugin", ("-i", "-E"),
     r"backchannel|back.channel|GST_RTSP_(ANNOUNCE|RECORD|TRANSPORT_MODE_RECORD)|gst_rtsp_auth_set_tls_certificate",
     ("mmss/HttpPlugin/GstreamerRTSP.cpp", "mmss/HttpPlugin/RTSPLiveStreamContext.cpp"), 0),
    ("Явная квота RTSP-сессий в HttpPlugin", ("-E",), r"gst_rtsp_session_pool_set_max_sessions|max-sessions",
     ("mmss/HttpPlugin/*.cpp", "mmss/HttpPlugin/*.h"), 0),
]


@cache
def source(path):
    prefix, _, rest = path.partition("/")
    if prefix in ALIASES:
        path = f"{ALIASES[prefix]}/{rest}"
    try:
        return (ROOT / path).read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError:
        return []


def source_line(path, line):
    lines = source(path)
    return lines[line - 1] if 1 <= line <= len(lines) else ""


def check_anchors():
    failures = 0
    print("== Опорные строки ==")
    for path, line, expected in ANCHORS:
        actual = source_line(path, line)
        ok = expected in actual
        failures += not ok
        print(f"[{'ok' if ok else 'ошибка'}] {path}:{line} | {actual.strip()}")
    print(f"Опор: {len(ANCHORS)}, расхождений: {failures}\n")
    return failures


def check_references():
    total = failures = 0
    print("== Ссылки заметки ==")
    for number, line in enumerate(NOTE.read_text(encoding="utf-8").splitlines(), 1):
        for match in REFERENCE.finditer(line):
            path, first, last = match.groups()
            start, end = int(first), int(last or first)
            ok = 1 <= start <= end <= len(source(path))
            total += 1
            failures += not ok
            print(f"[{'ok' if ok else 'ошибка'}] заметка:{number} {match[0][1:-1]} | {source_line(path, start).strip()}")
    print(f"Ссылок: {total}, расхождений: {failures}\n")
    return failures


def check_scope():
    failures = 0
    print("== Поиски по исходникам NGP ==")
    for name, options, pattern, paths, expected in SEARCHES:
        result = subprocess.run(
            ["git", "-C", str(NGP), "grep", "-n", *options, "-e", pattern, "--", *paths],
            capture_output=True,
            text=True,
            check=False,
        )
        matches = result.stdout.splitlines()
        ok = result.returncode in (0, 1) and len(matches) == expected
        failures += not ok
        print(f"[{'ok' if ok else 'ошибка'}] {name} | совпадений {len(matches)}, ожидалось {expected}")
        for match in matches:
            print(f"  {match}")
        if result.stderr:
            print(result.stderr.rstrip())
    print(f"Поисков: {len(SEARCHES)}, расхождений: {failures}\n")
    return failures


def main():
    failures = check_anchors() + check_references() + check_scope()
    print(f"ИТОГ: расхождений {failures}")
    return int(failures != 0)


if __name__ == "__main__":
    raise SystemExit(main())
