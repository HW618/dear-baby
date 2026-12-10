# 设计契约与原型同步

> 本文件是 `dear-baby` 界面与交互设计的唯一入口。任何 UI / UX 变更都必须按「设计契约 → 原型 → App」的顺序推进，禁止先改原型或 App 再补文档。

## 1. 权威链

| 层级 | 权威文件 | 职责 |
| :--- | :--- | :--- |
| 1 | [`docs/PRD.md`](../PRD.md) | 产品定位、范围、业务规则与版本变更记录 |
| 2 | [`docs/superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md`](../superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md) | 当前版本（V1.2）界面与交互的详细设计契约；成长中心见 §5 |
| 3 | [`design/prototypes/mobile-v12/DESIGN.md`](../../design/prototypes/mobile-v12/DESIGN.md) | 原型的实现级说明：信息架构、状态、组件复用与同步记录 |
| 4 | 外部 OpenDesign 工程 `dear-baby-prototypes/mobile-v12/` | 原型 HTML 的唯一编辑源 |
| 5 | [`design/prototypes/mobile-v12/`](../../design/prototypes/mobile-v12/) | 从 OpenDesign 覆盖同步的仓库交付副本，不直接手改 |
| 6 | [`app/`](../../app/) | Flutter 客户端实现；以第 2–3 层为准 |

当层级冲突时，按上表从上到下裁决；同一层级内以较新的版本记录为准，并立即修正旧文档。

## 2. 原型事实源与同步方向

- **唯一编辑源**：外部 OpenDesign 工程
  `/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v12/`
- **仓库副本**：`design/prototypes/mobile-v12/`，只做覆盖式交付，不在副本上迭代。
- **同步方向**：OpenDesign → 仓库，禁止反向覆盖。
- **同步命令**：`make design-sync`（调用 `scripts/sync_design_prototype.sh`，覆盖 `index.html` 与 `DESIGN.md`）。
- **校验命令**：`make design-check`（调用 `scripts/check_design_sync.py`）。

如果 OpenDesign 工程不在默认路径，用环境变量覆盖：

```bash
OD_PROTOTYPE_SOURCE=/path/to/dear-baby-prototypes/mobile-v12 make design-sync
```

## 3. 每次设计变更的同步清单

1. 先更新本文件指向的版本设计契约（第 2 层），写清变更点、受影响页面与验收标准。
2. 更新 `mobile-v12/DESIGN.md` 的「本次修正点」和对应章节，并追加同步记录。
3. 在 OpenDesign 工程中修改 `mobile-v12/index.html`，验证交互。
4. 运行 `make design-sync` 覆盖仓库副本。
5. 重新生成受影响的 `design/prototypes/screenshots/mobile-v12-*.png`。
6. 运行 `make design-check`，确认退出码为 `0`；`make check-all` 也会执行同一校验。
7. 若 App 已实现对应界面，同步更新 `app/` 并在同一变更单元内提交；只改一端视为未完成。

## 4. 当前版本锁定项（V1.2.1）

- 底部导航顺序：`成长中心 / 宝宝养成 / 我的家`；启动默认页仍为「宝宝养成」。
- 成长中心分段顺序：`里程碑 / 测量曲线 / 相册`；默认分段为「里程碑」。
- 「测量曲线」首屏直接显示生长曲线图表，最新数值降级为图表下方的紧凑数值条。
- 成长中心新增入口只有右下角 56dp 悬浮加号（FAB）；顶部只保留刷新，分段内不再放置常驻「写一条 / 添加照片」。
- 首页输入区不再单独展示「随手记」标志；原位置改为「拍照」入口，点击直接取景。
- 拍照完成后统一进入「保存到相册 / 编辑 / 重拍 / 取消」四按钮预览；不再分流「记一笔 / 存相册」。
- 照片信息按「标题（地点或正在做什么）→ 说明（经过）→ 写给宝宝的话（引用块）」三层展示。
- 照片编辑顺序固定为照片预览 → 设为里程碑 → 标题 → 说明 → 写给宝宝的话；「设为里程碑」默认不勾选。
- 里程碑展开后隐藏已完成项，默认 5 条未完成事件 + 自定义输入；超过 5 条提供「展开更多 / 收起」。
- 里程碑与家人寄语单击编辑、长按弹出「编辑 / 删除」管理面板；删除必须二次确认，有关联照片时再询问保留或同时删除。
- 相册支持选择模式、全选与批量删除；删除必须二次确认，已关联的里程碑文字保留。
- 首页快捷区提供「健康」入口；「成长」「疫苗」不再作为独立快捷入口，收进健康面板。
- 健康入口打开半屏面板，只做记录入口，不展示最近记录：固定 `体温 / 吃药 / 皮肤 / 生病 / 成长 / 疫苗` 六项，取消「日常」；吐奶已彻底下线（仅历史记录保留），情绪不进健康面板。
- 健康面板「成长 / 疫苗」只是聚合入口；本期不做健康档案。
- 首页「距上次喂养」「上次睡眠 / 已清醒」跨天取最近记录，不受所选日期限制；历史日期才展示该日数据。
- 健康报告接口直接改名 `/health-report`，`operationId` 改为 `getBabiesBabyIdHealthReport`，不保留旧别名。
- 护理照片客户端静默压缩至 ≤1MB，界面不展示压缩提示；相册与成长配图保留原画质、不设产品级上限，服务端仅保留 50MB 技术保护阈值。
- 通知叠放时默认每 5 秒轮播，设置页可选 3 / 5 / 8 / 10 秒；手指按住或展开关闭菜单时暂停。
- 设置页新增「语音识别模型」：默认系统语音，可切换服务器语音；仅保存在本机。
- 「就医数据导出 / 就医报告」统一改为「健康数据导出 / 健康报告」。
- 原型「喂奶」仅允许出现在语音解析关键词中，面向用户的文案统一为「喂养」。
