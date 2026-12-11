#!/usr/bin/env python3
"""dear-baby 设计契约与原型同步校验。

用法:
    python3 scripts/check_design_sync.py

检查项:
  1. 设计契约入口与版本设计文档存在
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
 17. 关键截图存在
 18. 仓库副本与 OpenDesign 源工程一致（源工程可访问时）
"""
from __future__ import annotations

import hashlib
import os
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PROTO_DIR = ROOT / "design/prototypes/mobile-v12"
PROTO = PROTO_DIR / "index.html"
DESIGN = PROTO_DIR / "DESIGN.md"
CONTRACT_INDEX = ROOT / "docs/design/README.md"
DESIGN_SPEC = (
    ROOT
    / "docs/superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md"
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
DEFAULT_SOURCE = Path(
    "/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v12"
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


def main() -> int:
    for path in (CONTRACT_INDEX, DESIGN_SPEC, PROTO, DESIGN):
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

    for shot in SCREENSHOTS:
        check(shot.is_file(), f"missing screenshot: {shot.relative_to(ROOT)}")

    source = Path(os.environ.get("OD_PROTOTYPE_SOURCE", str(DEFAULT_SOURCE)))
    if (source / "index.html").is_file():
        check(
            sha256(source / "index.html") == sha256(PROTO),
            "repo prototype differs from OpenDesign source; run make design-sync",
        )
        if (source / "DESIGN.md").is_file():
            check(
                sha256(source / "DESIGN.md") == sha256(DESIGN),
                "repo DESIGN.md differs from OpenDesign source; run make design-sync",
            )
    else:
        warnings.append(
            f"OpenDesign source not found at {source}; skipped byte-for-byte sync check"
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
