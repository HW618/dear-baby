#!/usr/bin/env python3
"""dear-baby 设计契约与原型同步校验。

用法:
    python3 scripts/check_design_sync.py

检查项:
  1. 设计契约入口与版本设计文档存在
  1a. V1.3 移动端 / 管理后台原型与设计说明存在，且关键契约状态齐全
  1b. V1.4 移动端原型与设计说明存在，且导航/媒体/缓存关键契约齐全
  1c. V1.5 移动端仅保留证书交互；管理后台具备可编辑目的地、独立保存路径、
      管理员密钥、配置全量加密归档与媒体真实路径增量备份
  2. 底部导航顺序为 成长中心 / 宝宝养成 / 我的家
  3. 启动默认页仍为宝宝养成
  4. 成长中心默认分段为里程碑，分段顺序为 里程碑 / 测量曲线 / 相册
  5. 测量分段首屏包含生长曲线图表
  6. 首页输入区使用拍照入口，不再保留随手记标志
  7. 成长中心只保留 FAB 新增入口
  8. 拍照完成提供 保存到相册 / 编辑 / 重拍 / 取消 四个动作
  9. 照片编辑包含标题、说明、写给宝宝的话与里程碑开关
 10. 相册支持选择模式、全选与批量删除
 11. 健康入口为半屏面板，包含 体温 / 吃药 / 皮肤 / 生病 / 成长 / 疫苗 六项，且不再有日常分段
 12. 吐奶从快捷区、标签与日常状况入口彻底下线；首页上次喂养 / 上次睡眠跨天取数
 13. 设置页包含语音识别模型与提醒轮播间隔
 14. 命名统一为健康数据导出 / 健康报告，报告接口直接改名 /health-report
 15. 面向用户的文案不出现「喂奶」
 16. DESIGN.md 与版本设计文档包含当前锁定项
17. V1.2.1 / V1.3 / V1.4 / V1.5 关键截图存在
 18. 仓库副本与 OpenDesign 源工程一致（源工程可访问时）
"""
from __future__ import annotations

import hashlib
import os
import re
import struct
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PROTO_DIR = ROOT / "design/prototypes/mobile-v12"
PROTO = PROTO_DIR / "index.html"
DESIGN = PROTO_DIR / "DESIGN.md"
V13_PROTO_DIR = ROOT / "design/prototypes/mobile-v13"
V13_PROTO = V13_PROTO_DIR / "index.html"
V13_DESIGN = V13_PROTO_DIR / "DESIGN.md"
V14_PROTO_DIR = ROOT / "design/prototypes/mobile-v14"
V14_PROTO = V14_PROTO_DIR / "index.html"
V14_DESIGN = V14_PROTO_DIR / "DESIGN.md"
V15_PROTO_DIR = ROOT / "design/prototypes/mobile-v15"
V15_PROTO = V15_PROTO_DIR / "index.html"
V15_DESIGN = V15_PROTO_DIR / "DESIGN.md"
ADMIN13_PROTO_DIR = ROOT / "design/prototypes/admin-v13"
ADMIN13_PROTO = ADMIN13_PROTO_DIR / "index.html"
ADMIN13_DESIGN = ADMIN13_PROTO_DIR / "DESIGN.md"
ADMIN14_PROTO_DIR = ROOT / "design/prototypes/admin-v14"
ADMIN14_PROTO = ADMIN14_PROTO_DIR / "index.html"
ADMIN14_DESIGN = ADMIN14_PROTO_DIR / "DESIGN.md"
CONTRACT_INDEX = ROOT / "docs/design/README.md"
DESIGN_SPEC = (
    ROOT
    / "docs/superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md"
)
V13_DESIGN_SPEC = (
    ROOT
    / "docs/superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md"
)
V14_DESIGN_SPEC = (
    ROOT
    / "docs/superpowers/specs/2026-12-20-v1.4-navigation-media-performance-design.md"
)
V15_DESIGN_SPEC = (
    ROOT
    / "docs/superpowers/specs/2026-12-21-v1.5-private-reliability-backup-design.md"
)
SCREENSHOTS = [
    ROOT / "design/prototypes/screenshots/mobile-v12-home-camera.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-home-cross-day.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-growth-milestone.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-growth-curve.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-photo-preview.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-photo-edit.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-album-select.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-album-radial.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-health-entry.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-diary-milestone.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-diary-manage.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-banner-carousel.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-settings-asr.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-settings-dark.png",
    ROOT / "design/prototypes/screenshots/mobile-v12-export-health.png",
]
V13_SCREENSHOTS = [
    ROOT / "design/prototypes/screenshots/mobile-v13-connect.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-server-found.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-server-network.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-upload-center.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-import-picker.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-import-preview.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-import-missing.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-import-dedup.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-video-player.png",
    ROOT / "design/prototypes/screenshots/mobile-v13-settings.png",
]
V14_SCREENSHOTS = [
    ROOT / "design/prototypes/screenshots/mobile-v14-history-date.png",
    ROOT / "design/prototypes/screenshots/mobile-v14-album-video.png",
    ROOT / "design/prototypes/screenshots/mobile-v14-album-lightbox.png",
    ROOT / "design/prototypes/screenshots/mobile-v14-cellular-video.png",
    ROOT / "design/prototypes/screenshots/mobile-v14-save-permission.png",
    ROOT / "design/prototypes/screenshots/mobile-v14-storage-cache.png",
]
V15_SCREENSHOTS = [
    ROOT / "design/prototypes/screenshots/mobile-v15-cert-untrusted.png",
    ROOT / "design/prototypes/screenshots/mobile-v15-cert-skip.png",
    ROOT / "design/prototypes/screenshots/mobile-v15-cert-changed.png",
    ROOT / "design/prototypes/screenshots/mobile-v15-server-network-skipped.png",
]
ADMIN13_SCREENSHOTS = [
    ROOT / "design/prototypes/screenshots/admin-v13-setup.png",
    ROOT / "design/prototypes/screenshots/admin-v13-health.png",
    ROOT / "design/prototypes/screenshots/admin-v13-backend.png",
    ROOT / "design/prototypes/screenshots/admin-v13-backup.png",
    ROOT / "design/prototypes/screenshots/admin-v13-settings-qr.png",
    ROOT / "design/prototypes/screenshots/admin-v13-permission.png",
    ROOT / "design/prototypes/screenshots/admin-v13-load-failed.png",
]
ADMIN14_SCREENSHOTS = [
    ROOT / "design/prototypes/screenshots/admin-v14-backup-recovery.png",
    ROOT / "design/prototypes/screenshots/admin-v14-destination-edit.png",
    ROOT / "design/prototypes/screenshots/admin-v14-key-setup.png",
    ROOT / "design/prototypes/screenshots/admin-v14-media-sync.png",
    ROOT / "design/prototypes/screenshots/admin-v14-storage-paths.png",
    ROOT / "design/prototypes/screenshots/admin-v14-tls-cert.png",
    ROOT / "design/prototypes/screenshots/admin-v14-backup-s3.png",
    ROOT / "design/prototypes/screenshots/admin-v14-export-running.png",
]
DEFAULT_SOURCE = Path(
    "/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v12"
)
DEFAULT_V13_MOBILE_SOURCE = Path(
    "/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v13"
)
DEFAULT_V13_ADMIN_SOURCE = Path(
    "/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/admin-v13"
)
DEFAULT_V14_MOBILE_SOURCE = Path(
    "/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v14"
)
DEFAULT_V15_MOBILE_SOURCE = Path(
    "/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v15"
)
DEFAULT_V14_ADMIN_SOURCE = Path(
    "/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/admin-v14"
)

failures: list[str] = []
warnings: list[str] = []


def check(condition: bool, message: str) -> None:
    if not condition:
        failures.append(message)


def read(path: Path) -> str:
    if not path.is_file():
        failures.append(f"missing file: {path.relative_to(ROOT)}")
        return ""
    return path.read_text(encoding="utf-8")


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def png_size(path: Path) -> tuple[int, int] | None:
    try:
        header = path.read_bytes()[:24]
    except OSError:
        return None
    if len(header) < 24 or header[:8] != b"\x89PNG\r\n\x1a\n":
        return None
    return struct.unpack(">II", header[16:24])


def main() -> int:
    for path in (
        CONTRACT_INDEX,
        DESIGN_SPEC,
        PROTO,
        DESIGN,
        V13_DESIGN_SPEC,
        V13_PROTO,
        V13_DESIGN,
        V14_DESIGN_SPEC,
        V14_PROTO,
        V14_DESIGN,
        V15_DESIGN_SPEC,
        V15_PROTO,
        V15_DESIGN,
        ADMIN13_PROTO,
        ADMIN13_DESIGN,
        ADMIN14_PROTO,
        ADMIN14_DESIGN,
    ):
        read(path)
    if failures:
        report()
        return 1

    html = read(PROTO)
    design = read(DESIGN)
    spec = read(DESIGN_SPEC)

    tabs = re.findall(r'data-tab="([^"]+)"', html)
    check(
        tabs == ["growth-center", "home", "family"],
        f"tab order must be growth-center/home/family, got {tabs}",
    )
    check(
        bool(re.search(r"\bscreen:\s*'home'", html)),
        "default screen must remain home (宝宝养成)",
    )
    check(
        bool(re.search(r"\bsegment:\s*'diary'", html)),
        "growth center default segment must be diary (里程碑)",
    )
    segments = re.findall(r'data-gc-seg="([^"]+)"', html)
    check(
        segments == ["diary", "measure", "album"],
        f"segment order must be diary/measure/album, got {segments}",
    )
    check(
        "gc-chart-card" in html and "growthChartSVG(metric, range)" in html,
        "measure segment must render the growth chart first",
    )
    check(
        'id="composerCameraBtn"' in html
        and 'aria-label="拍照记录"' in html
        and 'id="composerTagBtn"' not in html,
        "home composer must expose the camera entry and remove the 随手记 button",
    )
    check(
        "data-gc-chart-metric" in html and "data-gc-chart-range" in html,
        "growth chart must expose metric and range controls",
    )
    check(
        'id="gcFab"' in html and 'id="gcAddBtn"' not in html,
        "growth center must expose only the FAB add entry",
    )
    check(
        "health: { label: '健康'" in html and "quickActions" in html,
        "home quick strip must declare the 健康 entry",
    )
    check(
        "RETIRED_QUICK_IDS" in html and "growth" in html and "vaccine" in html,
        "growth and vaccine must be retired from the home quick strip",
    )
    check(
        'id="photoSave"' in html and 'id="photoEdit"' in html
        and 'id="photoRetake"' in html and 'id="photoCancel"' in html
        and 'id="forkRecord"' not in html,
        "camera preview must expose 保存到相册 / 编辑 / 重拍 / 取消 and drop the 记一笔 fork",
    )
    check(
        "function openPhotoEditorSheet" in html
        and 'id="photoTitle"' in html and 'id="photoDesc"' in html and 'id="photoMsg"' in html
        and 'id="photoMilestoneToggle"' in html and "data-photo-milestone" in html,
        "photo editor must expose title/description/message and a milestone toggle",
    )
    check(
        "albumSelectMode" in html and "albumDeleteSelected" in html and "albumSelectAll" in html,
        "album must support select mode, select-all and batch delete",
    )
    check(
        "function openHealthMenu" in html
        and "HEALTH_ENTRIES" in html
        and 'data-health-tab=' not in html
        and 'data-screen="health"' not in html,
        "health must be a half-sheet entry menu, not a full-screen tabbed page",
    )
    health_block = re.search(r"const HEALTH_ENTRIES = \[(.*?)\];", html, re.S)
    health_ids = re.findall(r"id:\s*'([^']+)'", health_block.group(1)) if health_block else []
    check(
        health_ids == ["temp", "medicine", "skin", "illness", "growth", "vaccine"],
        f"health entries must be temp/medicine/skin/illness/growth/vaccine, got {health_ids}",
    )
    quick_ids_block = re.search(r"const QUICK_IDS = \[(.*?)\];", html, re.S)
    quick_ids = re.findall(r"'([^']+)'", quick_ids_block.group(1)) if quick_ids_block else []
    check("spit" not in quick_ids, f"spit must be retired from the quick strip, got {quick_ids}")
    retired_block = re.search(r"const RETIRED_QUICK_IDS = \[(.*?)\];", html, re.S)
    retired_ids = re.findall(r"'([^']+)'", retired_block.group(1)) if retired_block else []
    check("spit" in retired_ids, f"spit must be listed in RETIRED_QUICK_IDS, got {retired_ids}")
    tags_block = re.search(r"const TAGS = \[(.*?)\];", html, re.S)
    check(
        bool(tags_block) and "吐奶" not in tags_block.group(1),
        "吐奶 must be removed from the preset tag list",
    )
    check(
        "latestFeedOverall" in html
        and "latestCompletedSleepOverall" in html
        and "isTodaySelected() ? latestFeedOverall() : lastFeedFor()" in html
        and "dayLabel(lf.at)" in html,
        "home live cards must resolve last feed/sleep across days",
    )
    check(
        'id="gcMilestoneCustom"' in html and 'id="gcMilestoneMore"' in html
        and 'id="photoMilestoneCustom"' in html and 'id="photoMilestoneMore"' in html,
        "milestone pickers must expose custom input and expand-more",
    )
    check(
        "function openDiaryActions" in html
        and "function confirmDeleteDiary" in html
        and 'id="gcDiaryDelete"' in html
        and 'id="keepLinkedPhotos"' in html
        and 'id="deleteLinkedPhotos"' in html,
        "diary entries must support long-press manage, delete confirm and linked photo prompt",
    )
    editor_start = html.find("function openPhotoEditorSheet")
    editor_end = html.find("function ", editor_start + 10)
    editor_block = html[editor_start:editor_end] if editor_start >= 0 else ""
    check(
        editor_block.find('id="photoMilestoneToggle"') != -1
        and editor_block.find('id="photoTitle"') != -1
        and editor_block.find('id="photoMilestoneToggle"') < editor_block.find('id="photoTitle"'),
        "photo editor must place the milestone switch before the title field",
    )
    check(
        'id="asrModelSelect"' in html and 'id="reminderIntervalSelect"' in html,
        "settings must expose ASR model and reminder interval selectors",
    )
    check(
        'id="nightModeToggle"' in html and 'id="nightModeSelect"' not in html,
        "settings must use a single dark-mode switch instead of a mode selector",
    )
    check(
        'class="gc-add-radial"' in html
        and html.count('class="gc-add-item"') == 3
        and "gc-add-menu" not in html,
        "album FAB must open a radial circular menu, not a rectangular menu",
    )
    check(
        'id="gcCacheNote"' in html and "is-syncing" in html,
        "growth center must render cached data and show sync state on manual refresh",
    )
    check(
        "健康数据导出" in html and "健康报告" in html
        and "就医数据导出" not in html and "就医报告" not in html,
        "user-facing export/report naming must use 健康数据导出 / 健康报告",
    )
    check(
        "≤512KB" not in html and "≤1MB" not in html,
        "care photo compression hints must be removed from the prototype",
    )

    for index, line in enumerate(html.splitlines(), start=1):
        if "喂奶" not in line:
            continue
        if "奶粉|喝奶|喂奶|奶" in line:
            continue
        failures.append(f"user-facing 喂奶 found at index.html:{index}")

    for phrase in ("里程碑 / 测量曲线 / 相册", "成长中心 / 宝宝养成 / 我的家"):
        check(phrase in design, f"DESIGN.md missing locked phrase: {phrase}")
        check(phrase in spec, f"design spec missing locked phrase: {phrase}")
    check(
        "保存到相册 / 编辑 / 重拍 / 取消" in design,
        "DESIGN.md must describe the four camera preview actions",
    )
    check(
        "半屏入口面板" in design and "2 列 6 项" in design and "取消「日常」" in design,
        "DESIGN.md must describe the half-sheet health entry menu",
    )
    check(
        "吐奶已彻底下线" in design and "跨天统计" in design,
        "DESIGN.md must record the 吐奶 retirement and cross-day live cards",
    )
    check(
        "半屏入口面板" in spec and "体温" in spec and "生病" in spec,
        "design spec must describe the half-sheet health entry menu",
    )
    check(
        "健康数据导出" in spec and "健康报告" in spec,
        "design spec must use 健康数据导出 / 健康报告 naming",
    )
    check(
        "/health-report" in spec
        and "getBabiesBabyIdHealthReport" in spec
        and "不保留旧路径别名" in spec,
        "design spec must record the direct /health-report rename",
    )
    check(
        "MilestoneCatalogItem" in spec
        and "achieved_entry_id" in spec
        and "待最终确认" not in spec,
        "design spec must lock the server-side milestone achieved fields",
    )
    check(
        "MilestoneCatalogItem.achieved" in design,
        "DESIGN.md must note that production uses server-side achieved",
    )

    check(
        "当前契约版本" in design and "V1.2.1" in design,
        "DESIGN.md must declare 当前契约版本：V1.2.1",
    )

    # ---- V1.3 mobile prototype ----
    v13 = read(V13_PROTO)
    v13_design = read(V13_DESIGN)
    v13_spec = read(V13_DESIGN_SPEC)

    v13_tabs = re.findall(r'data-tab="([^"]+)"', v13)
    check(
        v13_tabs == ["growth-center", "home", "family"],
        f"V1.3 tab order must remain growth-center/home/family, got {v13_tabs}",
    )
    check(
        bool(re.search(r"\bscreen:\s*'home'", v13)),
        "V1.3 default screen must remain home (宝宝养成)",
    )
    check(
        bool(re.search(r"\bsegment:\s*'diary'", v13)),
        "V1.3 growth center default segment must remain diary (里程碑)",
    )
    v13_segments = re.findall(r'data-gc-seg="([^"]+)"', v13)
    check(
        v13_segments == ["diary", "measure", "album"],
        f"V1.3 segment order must be diary/measure/album, got {v13_segments}",
    )
    check(
        'class="gc-add-radial"' in v13
        and v13.count('class="gc-add-item"') == 3
        and "gc-add-menu" not in v13,
        "V1.3 album FAB must keep the radial circular menu",
    )
    check(
        'id="composerCameraBtn"' in v13 and 'aria-label="拍照记录"' in v13,
        "V1.3 home must keep the camera entry",
    )

    for screen in ("connect", "server-mismatch", "server-network", "upload-center", "album-import"):
        check(
            f'data-screen="{screen}"' in v13,
            f"V1.3 mobile missing screen: {screen}",
        )
    for action in ("scan", "manual", "discover"):
        check(
            f'data-connect-action="{action}"' in v13,
            f"V1.3 first-connection must offer {action}",
        )
    check(
        "setupRecheck" in v13 and "setupUrl" in v13 and "setupOpenUrl" in v13
        and "服务器还没有完成初始化" in v13,
        "V1.3 setup_required must show setup_url, open and recheck actions",
    )
    check(
        "server-mismatch" in v13 and "mismatchBack" in v13 and "server_id" in v13,
        "V1.3 must block server_id mismatch and keep the original profile",
    )
    check(
        "endpoint-row" in v13 and "networkRecheck" in v13 and "networkChange" in v13
        and "LAN" in v13 and "WAN" in v13,
        "V1.3 server-network must expose LAN/WAN candidates and recheck",
    )
    check(
        "正在重新检测地址" in v13 and "网络不可用 · 等待恢复" in v13
        and "已回退到公网连接" in v13,
        "V1.3 network switch must cover switching/offline/WAN fallback states",
    )
    for status in ("uploading", "aligning", "paused", "waiting", "expired", "failed", "done"):
        check(
            f"{status}: {{ label:" in v13,
            f"V1.3 upload state missing: {status}",
        )
    for code in (
        "UPLOAD_OFFSET_MISMATCH",
        "UPLOAD_HASH_MISMATCH",
        "UPLOAD_SESSION_EXPIRED",
        "GEO_NOT_AVAILABLE",
    ):
        check(code in v13, f"V1.3 mobile must surface contract state {code}")
    check(
        "系统通知未开启" in v13 and "notifyOpenSettings" in v13,
        "V1.3 upload center must show notification-denied guidance",
    )
    check(
        "没有进行中的上传" in v13 and "等待网络" in v13 and "已过期" in v13,
        "V1.3 upload center must cover empty/waiting/expired states",
    )
    check(
        "单次最多选择 50 项" in v13 and "已选择 " in v13 and "/ 50 项" in v13,
        "V1.3 gallery import must lock the 50-item batch limit",
    )
    check(
        "importNextBatch" in v13 and "第 2 批" in v13 and "100 项验收按多批表达" in v13,
        "V1.3 100-item acceptance must be expressed as a second batch",
    )
    check(
        "? 'video' : 'image'" in v13 and "import-duration" in v13 and "1080 × 1920" in v13,
        "V1.3 gallery import must mix images and videos with duration/resolution",
    )
    check(
        "openMissingTimeModal" in v13 and "data-missing-choice=\"file\"" in v13
        and "data-missing-choice=\"date\"" in v13 and "data-missing-choice=\"today\"" in v13,
        "V1.3 missing capture time must offer file/date/today choices",
    )
    check(
        "V13_IMPORT_LOCATIONS" in v13 and "示例市 · 示例区" in v13
        and "街道" not in re.search(r"const V13_IMPORT_LOCATIONS = \[(.*?)\];", v13, re.S).group(1),
        "V1.3 locations must stop at city/district without street/POI",
    )
    check(
        "videoRange" in v13 and "Range" in v13 and "openVideoPlayer" in v13,
        "V1.3 video playback must expose Range seeking",
    )
    check(
        "跳过" in v13 and "已在相册" in v13 and "已加入上传队列" in v13
        and "already_exists · 复用已有条目" in v13,
        "V1.3 import must cover already_exists skip and submitted result",
    )
    for sensitive in ("object_key", "Bucket", "Access Key", "Secret Key", "DATABASE_URL"):
        check(
            sensitive not in v13,
            f"V1.3 mobile must not expose sensitive field: {sensitive}",
        )
    check(
        not re.search(r"AKIA[0-9A-Z]{16}", v13),
        "V1.3 mobile must not contain real-looking AWS access keys",
    )
    for index, line in enumerate(v13.splitlines(), start=1):
        if "喂奶" not in line:
            continue
        if "奶粉|喝奶|喂奶|奶" in line:
            continue
        failures.append(f"V1.3 user-facing 喂奶 found at mobile-v13/index.html:{index}")

    for phrase in (
        "V1.3",
        "页面清单",
        "状态矩阵",
        "组件复用与新增",
        "关键文案",
        "与 V1.2.1 的差异",
        "明确不做",
    ):
        check(phrase in v13_design, f"V1.3 DESIGN.md missing section/phrase: {phrase}")
    check(
        "V1.3" in v13_spec and "setup_required" in v13_spec and "server_id" in v13_spec,
        "V1.3 design spec must define setup_required and server_id behavior",
    )
    check(
        "mobile-v13" in read(CONTRACT_INDEX) and "admin-v13" in read(CONTRACT_INDEX),
        "docs/design/README.md must point to both V1.3 prototype workspaces",
    )

    # ---- V1.4 mobile prototype ----
    v14 = read(V14_PROTO)
    v14_design = read(V14_DESIGN)
    v14_spec = read(V14_DESIGN_SPEC)

    v14_tabs = re.findall(r'data-tab="([^"]+)"', v14)
    check(
        v14_tabs == ["growth-center", "home", "family"],
        f"V1.4 tab order must remain growth-center/home/family, got {v14_tabs}",
    )
    check(
        bool(re.search(r"\bscreen:\s*'home'", v14)),
        "V1.4 default screen must remain home (宝宝养成)",
    )
    check(
        bool(re.search(r"\bsegment:\s*'diary'", v14)),
        "V1.4 growth center default segment must remain diary (里程碑)",
    )
    v14_segments = re.findall(r'data-gc-seg="([^"]+)"', v14)
    check(
        v14_segments == ["diary", "measure", "album"],
        f"V1.4 segment order must be diary/measure/album, got {v14_segments}",
    )
    check(
        'id="historyDateBar"' in v14
        and 'id="historyPrevDay"' in v14
        and 'id="historyNextDay"' in v14
        and 'id="historyDateLabel"' in v14,
        "V1.4 history date bar must expose previous/next controls and label",
    )
    check(
        "state.screen === 'home' && !isTodaySelected()" in v14
        and "ignoreSelector: '.home-bottom, .quickbar, .composer, .banner-menu, .history-date-arrow'" in v14
        and "Math.abs(dx) >= 72" in v14
        and "Math.abs(dx) > Math.abs(dy) * 1.25" in v14,
        "V1.4 home swipe must only be enabled on history dates, exclude bottom areas and use horizontal-dominant thresholds",
    )
    check(
        "$$('.status-scroll').forEach" in v14
        and "state.screen.indexOf('status-') === 0" in v14
        and "stepSelectedDate(direction === 'left' ? 1 : -1, direction)" in v14,
        "V1.4 milk/pee/poop/sleep status pages must support horizontal day switching",
    )
    check(
        "const minMonth = monthIndex(dateFromISO(babyBirthISO()))" in v14
        and "const maxMonth = monthIndex(dateFromISO(todayISO()))" in v14
        and "const canShiftMonth = (delta) =>" in v14
        and "attachHorizontalSwipe(content" in v14
        and "suppressCalendarClick" in v14,
        "V1.4 month calendar must swipe between months within birth/current bounds without selecting a date",
    )
    check(
        "scroller.scrollTo({ top: 0, behavior: 'smooth' })" in v14
        and "if (!isTodaySelected()) selectDate(todayISO());" in v14,
        "V1.4 home tab must reset history to today or scroll to top on today",
    )
    check(
        "silentPreloadAdjacentDates" in v14 and "state.v14.preloadedDates" in v14,
        "V1.4 date changes must preload adjacent dates",
    )
    check(
        v14.count("attachSwipe(") == 1,
        "V1.4 timeline must not invoke the legacy record left-swipe editor",
    )
    check(
        "lightboxTrack" in v14
        and "lightbox-slide" in v14
        and "function goLightboxPage" in v14,
        "V1.4 album lightbox must render a PageView-style slide track",
    )
    check(
        "function startLightboxOriginalDownload" in v14
        and "function saveLightboxMediaToSystemAlbum" in v14
        and "查看原图 ·" in v14
        and "预览图" in v14,
        "V1.4 media lightbox must load originals on demand and save to system album",
    )
    check(
        "lightboxZoom = lightboxZoom > 1 ? 1 : 2.2;" in v14
        and "dragging = lightboxZoom <= 1;" in v14,
        "V1.4 double-tap zoom must lock horizontal paging while enlarged",
    )
    check(
        "lightboxImmersed" in v14 and "is-immersed" in v14,
        "V1.4 lightbox must support immersion mode",
    )
    check(
        "lightbox-video-dur" in v14
        and "formatDuration" in v14
        and "非 Wi-Fi 网络提醒" in v14
        and "当前非 Wi-Fi 网络，继续播放？" in v14
        and "cellularVideoWarnToggle" in v14,
        "V1.4 video media must expose duration badges and cellular playback warning",
    )
    check(
        "已保存到手机相册" in v14
        and "去系统设置" in v14
        and "重试" in v14
        and "无法保存到系统相册" in v14,
        "V1.4 save-to-album must cover success and permission-denied guidance",
    )
    check(
        "storageCacheSection" in v14
        and "clearThumbCacheBtn" in v14
        and "clearOrigCacheBtn" in v14
        and "clearOtherCacheBtn" in v14
        and "clearCacheBtn" in v14,
        "V1.4 settings must expose partitioned and full cache clearing",
    )
    check(
        "已缓存缩略图" in v14
        and "上限 200 MB" in v14
        and "已缓存原图与视频" in v14
        and "上限 500 MB" in v14
        and "其他本地数据" in v14
        and "清理全部缓存" in v14
        and "不影响服务器数据与已保存到手机相册的文件" in v14,
        "V1.4 storage cache must document partitions, limits and safe clear scope",
    )
    check(
        ".modal-scrim { z-index: 11; }" in v14
        and bool(re.search(r"\.modal-layer \{[^}]*z-index: 12", v14))
        and bool(re.search(r"\.toast \{[^}]*z-index: 13", v14)),
        "V1.4 modal and toast overlays must stay above the lightbox layer",
    )
    for index, line in enumerate(v14.splitlines(), start=1):
        if "喂奶" not in line:
            continue
        if "奶粉|喝奶|喂奶|奶" in line:
            continue
        failures.append(f"V1.4 user-facing 喂奶 found at mobile-v14/index.html:{index}")

    for phrase in (
        "V1.4",
        "V1.4-A",
        "V1.4-C",
        "页面与状态清单",
        "宝宝养成日期交互状态机",
        "相册大图（Lightbox PageView）状态机",
        "存储与缓存分区",
        "关键文案表",
        "复用组件与原型限制",
        "同步记录",
    ):
        check(phrase in v14_design, f"V1.4 DESIGN.md missing section/phrase: {phrase}")
    check(
        "已按评审通过结果同步至" in v14_design
        and "design/prototypes/mobile-v14" in v14_design,
        "V1.4 DESIGN.md must record the completed repository sync",
    )
    for phrase in (
        "V1.4-A",
        "V1.4-B",
        "V1.4-C",
        "thumb_url",
        "PageView",
        "蜂窝网络下播放视频前提醒",
        "200MB",
        "500MB",
    ):
        check(phrase in v14_spec, f"V1.4 design spec missing phrase: {phrase}")
    check(
        "mobile-v14" in read(CONTRACT_INDEX)
        and "admin-v13" in read(CONTRACT_INDEX)
        and "2026-12-20-v1.4" in read(CONTRACT_INDEX),
        "docs/design/README.md must point to V1.4 mobile and V1.3 admin workspaces",
    )

    # ---- V1.5 mobile prototype ----
    v15 = read(V15_PROTO)
    v15_design = read(V15_DESIGN)
    v15_spec = read(V15_DESIGN_SPEC)

    v15_tabs = re.findall(r'data-tab="([^"]+)"', v15)
    check(
        v15_tabs == ["growth-center", "home", "family"],
        f"V1.5 tab order must remain growth-center/home/family, got {v15_tabs}",
    )
    check(
        bool(re.search(r"\bscreen:\s*'home'", v15)),
        "V1.5 default screen must remain home (宝宝养成)",
    )
    check(
        bool(re.search(r"\bsegment:\s*'diary'", v15)),
        "V1.5 growth center default segment must remain diary (里程碑)",
    )
    v15_segments = re.findall(r'data-gc-seg="([^"]+)"', v15)
    check(
        v15_segments == ["diary", "measure", "album"],
        f"V1.5 segment order must be diary/measure/album, got {v15_segments}",
    )
    check(
        "state.screen === 'home' && !isTodaySelected()" in v15
        and "ignoreSelector: '.home-bottom, .quickbar, .composer, .banner-menu, .history-date-arrow'"
        in v15
        and "$$('.status-scroll').forEach" in v15
        and "const canShiftMonth = (delta) =>" in v15,
        "V1.5 mobile must retain V1.4 home/status/calendar swipe behavior",
    )
    check(
        'data-screen="cert-untrusted"' in v15,
        "V1.5 mobile missing screen: cert-untrusted",
    )
    check(
        'data-screen="cert-changed"' in v15
        and "function renderCertChanged" in v15
        and "上次信任的旧指纹" in v15
        and "本次收到的新指纹" in v15,
        "V1.5 mobile must expose the fingerprint-change block screen",
    )
    for proto in ("cert-untrusted", "cert-skip", "cert-changed", "server-network-skipped"):
        check(
            f"proto === '{proto}'" in v15,
            f"V1.5 mobile missing ?proto= route: {proto}",
        )
    for forbidden in (
        "备份中心",
        "完整导出",
        "个人 WebDAV",
        "客户端加密",
        "renderBackup",
        'data-screen="backup-center"',
        'data-screen="export-upload"',
        'data-screen="personal-webdav"',
        'data-v15-action="open-backup-center"',
    ):
        check(
            forbidden not in v15,
            f"V1.5 mobile must not expose backup/export UI: {forbidden}",
        )
    check(
        "function renderCertUntrusted" in v15
        and "function openCertWarning" in v15
        and "HTTPS 证书不受信任" in v15
        and 'id="v15CertCancel"' in v15
        and "仍然跳过证书校验" in v15
        and "不会由二维码或首次探测自动开启" in v15,
        "V1.5 self-signed HTTPS must show certificate details, risk confirm and safe default focus",
    )
    cert_untrusted_start = v15.find("function renderCertUntrusted")
    cert_untrusted_end = v15.find("function renderCertChanged", cert_untrusted_start)
    cert_untrusted_block = (
        v15[cert_untrusted_start:cert_untrusted_end] if cert_untrusted_start >= 0 else ""
    )
    check(
        "v15-alert-art" in cert_untrusted_block
        and "v13-hero-art" not in cert_untrusted_block
        and "SAN" in cert_untrusted_block
        and "复制指纹" in cert_untrusted_block
        and 'class="btn btn-primary" data-go="connect">返回检查地址' in cert_untrusted_block
        and 'class="btn btn-ghost" data-v15-action="cert-continue">了解风险并继续'
        in cert_untrusted_block,
        "V1.5 cert-untrusted must use warning art, show SAN/fingerprint and keep safe exit primary",
    )
    cert_changed_start = v15.find("function renderCertChanged")
    cert_changed_end = v15.find("function openCertWarning", cert_changed_start)
    cert_changed_block = (
        v15[cert_changed_start:cert_changed_end] if cert_changed_start >= 0 else ""
    )
    check(
        "v15-alert-art" in cert_changed_block
        and "v13-hero-art" not in cert_changed_block
        and "上次信任的旧指纹" in cert_changed_block
        and "本次收到的新指纹" in cert_changed_block,
        "V1.5 cert-changed must compare old/new fingerprints with warning art",
    )
    open_warning_start = v15.find("function openCertWarning")
    open_warning_end = v15.find("function openCertDetails", open_warning_start)
    open_warning_block = (
        v15[open_warning_start:open_warning_end] if open_warning_start >= 0 else ""
    )
    check(
        "srv_demo_7f3a9c" not in open_warning_block
        and "仅对当前地址" in open_warning_block
        and "确认身份并保存档案后才记住此指纹" in open_warning_block
        and 'id="v15CertCancel"' in open_warning_block,
        "V1.5 first-connection warning must not fabricate server_id and must defer pinning until save",
    )
    check(
        "pendingPin" in v15
        and "pinnedEndpoints" in v15
        and "previousFingerprint" in v15
        and "function v15PinEndpoint" in v15
        and "v15EndpointOriginFor" in v15
        and "pendingPin = { serverId: null" in v15
        and "pinnedEndpoints.push({ serverId, endpointOrigin, fingerprint" in v15,
        "V1.5 TOFU pinning must be isolated by (server_id, endpoint_origin)",
    )
    skip_start = v15.find("if (action === 'enable-skip')")
    skip_end = v15.find("if (action === 'disable-skip')", skip_start)
    skip_block = v15[skip_start:skip_end] if skip_start >= 0 else ""
    check(
        "pendingPin = { serverId: null" in skip_block
        and "runServerProbe('ready')" in skip_block
        and "navigate('server-network')" not in skip_block,
        "V1.5 first-connection skip must probe server-info before identity confirmation",
    )
    disable_start = v15.find("if (action === 'disable-skip')")
    disable_end = v15.find("if (action === 'cert-changed-continue')", disable_start)
    disable_block = v15[disable_start:disable_end] if disable_start >= 0 else ""
    check(
        "v15.rechecking = true" in disable_block
        and "v15SyncTlsMode()" in disable_block
        and "navigate('cert-untrusted')" in disable_block,
        "V1.5 disabling skipped verification must immediately re-probe and never fake system trust",
    )
    check(
        "仅对当前地址" in v15
        and "公网 WAN 端点仍使用系统校验" in v15
        and "server_id" in v15
        and "当前连接未校验证书" in v15
        and 'data-v15-action="disable-skip"' in v15
        and 'class="btn btn-safe btn-sm" data-v15-action="disable-skip"' in v15
        and "state.v15.tlsMode = 'skipped'" in v15
        and "state.v15.tlsMode = 'trusted'" in v15,
        "V1.5 certificate skip must be per-server, default-off, visible and reversible",
    )
    check(
        "const http = state.server.httpWarn || state.v15.tlsMode === 'http'" in v15
        and "也不会展示虚假的证书主题" in v15
        and "此连接不适用 HTTPS 证书校验" in v15,
        "V1.5 HTTP mode must hide the fake HTTPS certificate card",
    )
    check(
        "const v15AnyUnverifiedEndpoint = () =>" in v15
        and "unverifiedCert ? 'badge-amber'" in v15
        and "settingsServerRow" in v15
        and "未校验证书" in v15,
        "V1.5 unverified-cert risk must propagate to settings and login cards",
    )
    check(
        ".v15-tls-muted { color: var(--muted-ink); font-size: 11.5px;" in v15
        and ".v15-code {" in v15
        and "font-size: 11px;" in v15
        and "html.elder .v15-tls-muted" in v15
        and "html.elder .v15-inline-actions .btn" in v15
        and "min-height: 48px" in v15,
        "V1.5 certificate typography must meet 11.5px/11px minimums and elder-mode 48px targets",
    )
    check(
        "state.server.version" in v15
        and "version: 'v1.5.0'" in v15
        and "_dearbaby._tcp" in v15,
        "V1.5 mobile must show v1.5.0 and align discovery copy with mDNS",
    )
    check(
        not re.search(
            r"§6\.|TLS CERTIFICATE|UPLOAD SESSION|>SCOPE<|v13-kicker\">V1\.3",
            v15,
        ),
        "V1.5 mobile must remove section numbers, V1.3 badges and English kickers from user-facing screens",
    )
    for index, line in enumerate(v15.splitlines(), start=1):
        if "喂奶" not in line:
            continue
        if "奶粉|喝奶|喂奶|奶" in line:
            continue
        failures.append(f"V1.5 user-facing 喂奶 found at mobile-v15/index.html:{index}")

    for phrase in (
        "V1.5",
        "页面与状态清单",
        "状态矩阵",
        "关键文案",
        "原型直达与截图",
        "组件复用与原型限制",
        "同步记录",
        "design/prototypes/mobile-v15",
        "不包含备份中心",
    ):
        check(phrase in v15_design, f"V1.5 mobile DESIGN.md missing section/phrase: {phrase}")
    check(
        "已按 V1.5 契约及第八节修订清单完成改造" in v15_design
        and "design/prototypes/mobile-v15" in v15_design
        and "待原型" not in v15_design
        and "待重拍" not in v15_design
        and "待拍" not in v15_design,
        "V1.5 mobile DESIGN.md must record completed prototype/screenshot sync",
    )
    for phrase in (
        "V1.5",
        "入档年月",
        "拍摄或记录年月",
        "SHA-256",
        "每次全量",
        "压缩",
        "数据库与配置保存路径",
        "媒体保存路径",
        "增量上传",
        "不打包",
        "完整导出",
        "WebDAV",
        "数据库与配置",
        "媒体不加密",
        "跳过证书校验",
        "server_id",
        "离线 CLI",
        "平滑升级",
        "最近 14 份",
        "客户端完全不展示",
    ):
        check(phrase in v15_spec, f"V1.5 design spec missing phrase: {phrase}")
    check(
        "mobile-v15" in read(CONTRACT_INDEX)
        and "admin-v14" in read(CONTRACT_INDEX)
        and "2026-12-21-v1.5" in read(CONTRACT_INDEX),
        "docs/design/README.md must point to V1.5 mobile and V1.5 admin workspaces",
    )
    contract_index = read(CONTRACT_INDEX)
    check(
        "已完成 V1.5 契约" in contract_index
        and "make design-sync && make design-check" in contract_index
        and "待同步" not in contract_index,
        "docs/design/README.md must record completed V1.5 prototype and screenshot sync",
    )

    # ---- V1.3 admin prototype ----
    admin = read(ADMIN13_PROTO)
    admin_design = read(ADMIN13_DESIGN)
    check(
        'id="setupScreen"' in admin and 'id="openSetupLink"' in admin,
        "V1.3 admin must expose the standalone /setup screen",
    )
    setup_block = re.search(r"const SETUP_STEPS = \[(.*?)\];", admin, re.S)
    setup_titles = re.findall(r"title: '([^']+)'", setup_block.group(1)) if setup_block else []
    check(
        setup_titles == ["数据库", "缓存", "对象存储", "管理员", "测试与确认", "应用并重启"],
        f"V1.3 /setup must have six ordered steps, got {setup_titles}",
    )
    for code in (
        "SETUP_TOKEN_INVALID",
        "SETUP_TOKEN_EXPIRED",
        "SETUP_ALREADY_COMPLETED",
        "SETUP_ENV_OVERRIDE",
    ):
        check(code in admin, f"V1.3 admin must surface setup state {code}")
    check(
        "当前值由环境变量 DATABASE_URL 覆盖" in admin
        and "页面修改不会生效" in admin
        and "disabled" in admin,
        "V1.3 /setup must render env-overridden fields read-only",
    )
    health_block = re.search(r"function healthNodes\(\) \{(.*?)\n\}", admin, re.S)
    health_names = re.findall(r"name: '([^']+)'", health_block.group(1)) if health_block else []
    check(
        health_names == ["API", "数据库", "缓存", "对象存储", "消息通道", "定时任务"],
        f"V1.3 service health must have six ordered nodes, got {health_names}",
    )
    check(
        "backend:" in health_block.group(1) if health_block else False,
        "V1.3 each health node must display its backend",
    )
    check(
        "BACKEND_TEST_FAILED" in admin and "backendBlockedBanner" in admin
        and "backendPendingBanner" in admin and "data-backend-ack" in admin,
        "V1.3 backend settings must cover test failure, non-empty block and pending restart",
    )
    check(
        "在线重启" in admin and "宿主机重启" in admin,
        "V1.3 backend/config changes must require a host restart",
    )
    check(
        'data-db-view="sqlite"' in admin and 'data-db-view="postgres"' in admin,
        "V1.3 database page must distinguish SQLite and PostgreSQL",
    )
    check(
        'data-cache-view="none"' in admin and 'data-cache-view="redis"' in admin
        and "不提供 Key 浏览" in admin and "缓存清理" in admin
        and 'data-action="cache-clear"' not in admin
        and 'data-action="cache-keys"' not in admin,
        "V1.3 cache page must support none/redis without key browsing or cache clear",
    )
    check(
        'data-storage-view="local"' in admin and 'data-storage-view="s3"' in admin
        and "孤儿扫描" in admin and "读写测试" in admin,
        "V1.3 storage page must support local/S3 with orphan scan and read/write test",
    )
    check(
        'data-action="backup-create"' in admin
        and 'data-action="download-backup"' in admin
        and 'data-action="delete-backup"' in admin,
        "V1.3 backup page must create, download and delete backups",
    )
    check(
        "备份包默认不包含 config.json" in admin
        and "S3 后端只备份媒体清单" in admin
        and "宿主机离线恢复" in admin,
        "V1.3 backup page must explain excluded secrets, S3 manifest and offline restore",
    )
    check(
        'id="settingsQr"' in admin and "连接二维码" in admin
        and "LAN_BASE_URL" in admin and "WAN_BASE_URL" in admin,
        "V1.3 system settings must expose LAN/WAN candidates, QR and env override",
    )
    check(
        "消息通道（邮件 / 短信）" in admin and "<h1>邮件与短信</h1>" not in admin,
        "V1.3 messaging page title must use 消息通道",
    )
    check(
        "403 · FORBIDDEN" in admin and "SERVICE_UNAVAILABLE" in admin,
        "V1.3 admin must expose explicit permission-denied and load-failure states",
    )
    for phrase in ("V1.3", "页面清单", "状态矩阵", "组件", "关键文案", "与 V1.2 后台的差异"):
        check(phrase in admin_design, f"V1.3 admin DESIGN.md missing section/phrase: {phrase}")
    check(
        not re.search(r"AKIA[0-9A-Z]{16}", admin),
        "V1.3 admin prototype must not contain real-looking AWS access keys",
    )

    # ---- V1.5 admin prototype ----
    admin14 = read(ADMIN14_PROTO)
    admin14_design = read(ADMIN14_DESIGN)
    check(
        'data-view="backup"' in admin14
        and "备份与恢复" in admin14
        and "function renderBackup" in admin14
        and "state.v15" in admin14,
        "V1.5 admin must upgrade the backup workspace to 备份与恢复",
    )
    check(
        'id="backupHeaderRun"' in admin14
        and "立即备份" in admin14
        and admin14.count('data-action="v15-destination-edit"') == 1,
        "V1.5 admin backup header must use 立即备份 and keep a single 编辑备份配置 action",
    )
    check(
        'id="tlsCertCard"' in admin14
        and "HTTPS / TLS 证书" in admin14
        and 'id="v15TlsFingerprint"' in admin14
        and 'data-action="v15-copy-tls-fingerprint"' in admin14
        and "function tlsAlertLevel" in admin14
        and "function renderTlsCard" in admin14
        and "当前由反向代理终止 TLS" in admin14
        and "function healthNodes" in admin14
        and "tlsAlertLevel()" in admin14
        and "notifyBackupFail" in admin14
        and "notifyCertExpiring" in admin14
        and "HTTPS 证书即将过期提醒" in admin14
        and "function allNotifications" in admin14,
        "V1.5 admin must show the TLS certificate card with fingerprint, expiry alerts and notification links",
    )
    check(
        'id="v15DestType"' in admin14
        and 'value="local_mount"' in admin14
        and 'value="webdav"' in admin14
        and "本地 / 挂载目录" in admin14
        and "通用 WebDAV" in admin14
        and "function openDestinationEditModal" in admin14
        and 'data-action="v15-destination-save"' in admin14,
        "V1.5 admin backup destination must be editable across local/mount and WebDAV",
    )
    check(
        "数据库与配置保存路径" in admin14
        and "媒体保存路径" in admin14
        and 'id="v15ConfigPath"' in admin14
        and 'id="v15MediaPath"' in admin14
        and "数据库与配置保存路径、媒体保存路径不能相同" in admin14
        and "不能互相包含" in admin14,
        "V1.5 admin must configure database/config and media save paths independently with overlap protection",
    )
    check(
        "function normalizeStorePath" in admin14
        and "function hasDotDotSegment" in admin14
        and "function pathOverlaps" in admin14
        and "function localPathProtectedIssue" in admin14
        and "function webdavFinalUrl" in admin14
        and "function readDestinationDraft" in admin14
        and "function validateDestinationDraft" in admin14
        and "function switchDestinationType" in admin14
        and 'id="v15UrlPreview"' in admin14
        and "最终完整目标 URL 预览" in admin14
        and "保存路径不能包含 .. 路径片段" in admin14
        and "本地保存路径不能与 DATA_DIR" in admin14
        and "请填写 WebDAV 密码（已保存密码不会回显）" in admin14,
        "V1.5 admin destination modal must validate paths, reject DATA_DIR overlaps and preview final WebDAV URLs",
    )
    check(
        "function openBackupKeyModal" in admin14
        and 'id="v15KeyNew"' in admin14
        and 'id="v15KeyConfirm"' in admin14
        and "设置密钥" in admin14
        and "更换密钥" in admin14
        and "密钥丢失不可恢复" in admin14
        and 'data-action="v15-key-save"' in admin14,
        "V1.5 admin must let the administrator set/change a non-echoed backup key with loss warning",
    )
    check(
        "function switchKeyMode" in admin14
        and "function generateBackupKey" in admin14
        and "function downloadKeyFile" in admin14
        and "随机生成高强度密钥" in admin14
        and "v15-key-download" in admin14
        and "v15-key-import" in admin14
        and 'id="v15KeyFile"' in admin14
        and "v15-key-toggle-vis" in admin14
        and "KDF 派生" in admin14
        and "KeyID" in admin14,
        "V1.5 admin backup key modal must support random generation, .key download/import, visibility toggle and salted-KDF KeyID copy",
    )
    check(
        "数据库与配置全量备份" in admin14
        and "每次全量 · 压缩 · 加密" in admin14
        and "db-config-" in admin14
        and ".tar.gz.enc" in admin14
        and "完整服务器配置" in admin14
        and 'data-action="v15-archive-delete"' in admin14,
        "V1.5 admin must create full compressed encrypted database/config archives",
    )
    check(
        "媒体增量备份" in admin14
        and "DATA_DIR/media" in admin14
        and "保留真实路径" in admin14
        and "不打包、不加密" in admin14
        and "相对路径 + 大小 + 修改时间 + 内容 SHA-256" in admin14
        and "源文件删除不会自动删除" in admin14
        and 'data-action="v15-media-sync"' in admin14,
        "V1.5 admin media backup must preserve real paths and incrementally upload only changed files",
    )
    check(
        "同步缩略图缓存" in admin14
        and "同时同步缩略图缓存" in admin14
        and 'id="v15SyncThumbnails"' in admin14
        and "syncThumbnails: false" in admin14
        and "默认关闭：仅同步 originals/" in admin14
        and "跳过未变化" in admin14
        and "跳过失变化" not in admin14,
        "V1.5 admin media backup must default to originals-only, keep the thumbnail toggle off and fix 跳过未变化",
    )
    check(
        "S3 容灾说明" in admin14
        and "媒体增量同步在此模式下禁用" in admin14
        and "立即同步媒体（S3 模式不可用）" in admin14
        and "对象元数据清单" in admin14,
        "V1.5 admin must expose the S3 disaster-recovery branch and disable media sync",
    )
    check(
        "失败文件清单" in admin14
        and "仅重试失败项" in admin14
        and 'data-action="v15-retry-failed"' in admin14
        and "Insufficient Storage" in admin14,
        "V1.5 admin backup failure must expose failed file details and retry-failed-only",
    )
    check(
        "完整归档导出" in admin14
        and "媒体按拍摄/记录年月组织且不加密" in admin14
        and "数据库、完整配置与对象关系清单使用当前管理员密钥加密" in admin14
        and "对象关系清单" in admin14,
        "V1.5 admin full archive export must separate unencrypted media from encrypted sensitive data",
    )
    check(
        "输出位置" in admin14
        and "磁盘余量预检通过" in admin14
        and "正在生成完整归档导出" in admin14
        and "取消导出并清理临时文件" in admin14
        and "删除释放空间" in admin14
        and 'data-action="v15-export-confirm"' in admin14
        and 'data-action="v15-export-cancel"' in admin14
        and 'data-action="v15-export-download-confirm"' in admin14
        and 'data-action="v15-export-delete-confirm"' in admin14,
        "V1.5 admin export must cover output selection, disk precheck, async progress/cancel and downloadable/delete lifecycle",
    )
    check(
        "function requestAdminReauth" in admin14
        and "管理员二次验密" in admin14
        and 'data-action="v15-reauth-confirm"' in admin14
        and "下载完整导出 · 管理员二次验密" in admin14
        and "删除完整导出 · 管理员二次验密" in admin14
        and "跳过 WebDAV 证书校验 · 管理员二次验密" in admin14
        and "更换备份加密密钥 · 管理员二次验密" in admin14,
        "V1.5 admin must require admin re-authentication for sensitive backup, key and export actions",
    )
    check(
        "宿主机离线恢复" in admin14
        and "dear-baby restore --backup" in admin14
        and "后台不提供在线一键恢复" in admin14
        and "WebDAV 目的地" in admin14
        and "先将 WebDAV 上的归档与媒体目录同步 / 挂载到宿主机本地" in admin14
        and "local_mount" in admin14,
        "V1.5 admin restore must stay offline and explain validation before cutover",
    )
    check(
        "DATA_DIR/media/originals/YYYY/MM/<span class=\"np\">{family_id}</span>/<span class=\"np\">{purpose}</span>" in admin14
        and "DATA_DIR/media/thumbnails/YYYY/MM/<span class=\"np\">{family_id}</span>/<span class=\"np\">{purpose}</span>" in admin14
        and "真实存储按<b>入档年月</b>分目录" in admin14
        and "完整归档导出按<b>拍摄或记录年月</b>组织" in admin14,
        "V1.5 admin storage must separate original/thumbnail roots and archive month from export month",
    )
    check(
        "(local ? '' : '<div class=\"kv-item\"><dt>访问密钥</dt>" in admin14
        and "local ? '目录可写 / 小对象写读 / Range' : 'HeadBucket / 小对象写读 / Range'" in admin14
        and "健康报告与护理照片" in admin14
        and "就医长图" not in admin14
        and '<span class="np">{family_id}</span>' in admin14
        and ".kv-item dd.v15-path{word-break:normal;overflow-wrap:break-word;}" in admin14
        and ".kv-item dd.v15-path .np{white-space:nowrap;}" in admin14,
        "V1.5 admin local storage must hide S3-only fields, rename usage and avoid breaking path variables",
    )
    check(
        "备份配置与手动执行" in admin14
        and "备份加密密钥与归档下载" in admin14,
        "V1.5 admin role matrix must include backup execution and key/archive permissions",
    )
    check(
        "跳过失变化" not in admin14
        and "mountRoot" not in admin14
        and "dearbaby.app" not in admin14
        and "v1.3.0" not in admin14
        and "SQLite → PostgreSQL 不在自动迁移范围" not in admin14
        and "就医长图" not in admin14
        and "§5." not in admin14
        and "§7.3" not in admin14,
        "V1.5 admin must remove stale copy, dearbaby.app SaaS context, mountRoot and typo 跳过失变化",
    )
    sidebar_match = re.search(r'<aside class="sidebar"[^>]*>(.*?)</aside>', admin14, re.S)
    sidebar_html = sidebar_match.group(1) if sidebar_match else ""
    check(
        "首次设置" not in sidebar_html
        and 'data-view="setup"' not in sidebar_html
        and 'data-setup="open"' in admin14
        and "SaaS" not in admin14
        and "付费套餐" not in admin14,
        "V1.5 admin must hide completed setup from sidebar and remove SaaS subscription context",
    )
    for forbidden in (
        "恢复密钥",
        "生成并下载私钥",
        "v15-snapshot",
        "增量快照",
        "recoveryKey",
    ):
        check(
            forbidden not in admin14,
            f"V1.5 admin must not keep the discarded recovery-key/snapshot model: {forbidden}",
        )
    for proto in (
        "key-setup",
        "destination-edit",
        "local-destination",
        "media-sync",
        "backup-running",
        "backup-failed",
        "storage-s3",
        "export-running",
        "tls-cert",
        "tls-expiring",
    ):
        check(
            f"proto === '{proto}'" in admin14,
            f"V1.5 admin missing ?proto= route: {proto}",
        )
    for phrase in (
        "V1.5",
        "页面与控件清单",
        "状态矩阵",
        "原型直达与截图",
        "同步记录",
        "design/prototypes/admin-v14",
        "本地 / 挂载目录",
        "通用 WebDAV",
        "数据库与配置保存路径",
        "媒体保存路径",
    ):
        check(
            phrase in admin14_design,
            f"V1.5 admin DESIGN.md missing section/phrase: {phrase}",
        )
    check(
        "已按 V1.5 契约及第七节修订清单完成改造" in admin14_design
        and "design/prototypes/admin-v14" in admin14_design
        and "待原型" not in admin14_design
        and "待重拍" not in admin14_design
        and "待拍" not in admin14_design,
        "V1.5 admin DESIGN.md must record completed prototype/screenshot sync",
    )
    check(
        not re.search(r"AKIA[0-9A-Z]{16}", admin14),
        "V1.5 admin prototype must not contain real-looking AWS access keys",
    )

    for shot in SCREENSHOTS:
        check(shot.is_file(), f"missing screenshot: {shot.relative_to(ROOT)}")
    for shot in (
        V15_SCREENSHOTS
        + V14_SCREENSHOTS
        + V13_SCREENSHOTS
        + ADMIN14_SCREENSHOTS
        + ADMIN13_SCREENSHOTS
    ):
        check(shot.is_file(), f"missing screenshot: {shot.relative_to(ROOT)}")
    for shot in V15_SCREENSHOTS:
        if shot.is_file():
            check(
                png_size(shot) == (824, 1830),
                f"V1.5 mobile screenshot must be 412x915 @2x (824x1830): {shot.relative_to(ROOT)}",
            )
    for shot in ADMIN14_SCREENSHOTS:
        if shot.is_file():
            check(
                png_size(shot) == (1440, 900),
                f"V1.5 admin screenshot must be 1440x900: {shot.relative_to(ROOT)}",
            )

    v12_source = Path(os.environ.get("OD_LEGACY_MOBILE_SOURCE", str(DEFAULT_SOURCE)))
    v13_source = Path(
        os.environ.get("OD_LEGACY_MOBILE_V13_SOURCE", str(DEFAULT_V13_MOBILE_SOURCE))
    )
    v14_source = Path(
        os.environ.get("OD_LEGACY_MOBILE_V14_SOURCE", str(DEFAULT_V14_MOBILE_SOURCE))
    )
    v15_source = Path(
        os.environ.get(
            "OD_MOBILE_SOURCE",
            os.environ.get("OD_PROTOTYPE_SOURCE", str(DEFAULT_V15_MOBILE_SOURCE)),
        )
    )
    admin13_source = Path(
        os.environ.get("OD_LEGACY_ADMIN_V13_SOURCE", str(DEFAULT_V13_ADMIN_SOURCE))
    )
    admin14_source = Path(os.environ.get("OD_ADMIN_SOURCE", str(DEFAULT_V14_ADMIN_SOURCE)))
    for label, src, proto, design_path in (
        ("mobile-v12", v12_source, PROTO, DESIGN),
        ("mobile-v13", v13_source, V13_PROTO, V13_DESIGN),
        ("mobile-v14", v14_source, V14_PROTO, V14_DESIGN),
        ("mobile-v15", v15_source, V15_PROTO, V15_DESIGN),
        ("admin-v13", admin13_source, ADMIN13_PROTO, ADMIN13_DESIGN),
        ("admin-v14", admin14_source, ADMIN14_PROTO, ADMIN14_DESIGN),
    ):
        if (src / "index.html").is_file():
            check(
                sha256(src / "index.html") == sha256(proto),
                f"repo {label} prototype differs from OpenDesign source; run make design-sync",
            )
            if (src / "DESIGN.md").is_file():
                check(
                    sha256(src / "DESIGN.md") == sha256(design_path),
                    f"repo {label} DESIGN.md differs from OpenDesign source; run make design-sync",
                )
        else:
            warnings.append(
                f"OpenDesign source not found at {src}; skipped {label} byte-for-byte sync check"
            )

    report()
    return 1 if failures else 0


def report() -> None:
    if failures:
        print("design-check: FAIL")
        for item in failures:
            print(f"  - {item}")
    else:
        print("design-check: PASS")
    for item in warnings:
        print(f"  ! {item}")


if __name__ == "__main__":
    sys.exit(main())
