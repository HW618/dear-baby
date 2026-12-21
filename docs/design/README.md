# 设计契约与原型同步

> 本文件是 `dear-baby` 界面与交互设计的唯一入口。任何 UI / UX 变更都必须按「设计契约 → 原型 → App」的顺序推进，禁止先改原型或 App 再补文档。

## 1. 权威链

| 层级 | 权威文件 | 职责 |
| :--- | :--- | :--- |
| 1 | [`docs/PRD.md`](../PRD.md) | 产品定位、范围、业务规则与版本变更记录 |
| 2 | [`docs/superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md`](../superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md)<br>[`docs/superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md`](../superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md)<br>[`docs/superpowers/specs/2026-12-20-v1.4-navigation-media-performance-design.md`](../superpowers/specs/2026-12-20-v1.4-navigation-media-performance-design.md) | 界面与交互设计契约：V1.2.1 成长中心基线 + V1.3 私有化连接/上传中心/双媒体相册导入与后台后端设置 + V1.4 导航回今天/历史日期与专项页逐日滑动/月历滑动换月/媒体缩略图与相册浏览 |
| 3 | [`design/prototypes/mobile-v14/DESIGN.md`](../../design/prototypes/mobile-v14/DESIGN.md)<br>[`design/prototypes/admin-v13/DESIGN.md`](../../design/prototypes/admin-v13/DESIGN.md) | 当前原型的实现级说明：信息架构、状态、组件复用与同步记录；V1.3 与 V1.2.1 说明保留为历史基线 |
| 4 | 外部 OpenDesign 工程 `dear-baby-prototypes/mobile-v14/` 与 `dear-baby-prototypes/admin-v13/` | 当前版本原型 HTML 的唯一编辑源 |
| 5 | [`design/prototypes/mobile-v14/`](../../design/prototypes/mobile-v14/)<br>[`design/prototypes/admin-v13/`](../../design/prototypes/admin-v13/) | 从 OpenDesign 覆盖同步的当前仓库交付副本，不直接手改；`mobile-v13/`、`mobile-v12/` 与 `admin/` 保留可追溯 |
| 6 | [`app/`](../../app/) | Flutter 客户端实现；以第 2–3 层为准 |

当层级冲突时，按上表从上到下裁决；同一层级内以较新的版本记录为准，并立即修正旧文档。

## 2. 原型事实源与同步方向

- **唯一编辑源**：外部 OpenDesign 工程
  `/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v14/`
  与
  `/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/admin-v13/`
- **仓库副本**：`design/prototypes/mobile-v14/` 与 `design/prototypes/admin-v13/`，只做覆盖式交付，不在副本上迭代。
- **版本留档**：`design/prototypes/mobile-v13/`、`mobile-v12/` 与 `admin/` 分别保留 V1.3、V1.2.1 历史交付；`make design-sync` 在对应 OpenDesign 源工程可访问时同步刷新历史副本。
- **同步方向**：OpenDesign → 仓库，禁止反向覆盖。
- **同步命令**：`make design-sync`（调用 `scripts/sync_design_prototype.sh`，覆盖当前 V1.4 移动端与 V1.3 管理后台的 `index.html` 与 `DESIGN.md`，并复制对应版本的截图）。
- **校验命令**：`make design-check`（调用 `scripts/check_design_sync.py`）。

如果 OpenDesign 工程不在默认路径，用环境变量覆盖：

```bash
OD_MOBILE_SOURCE=/path/to/dear-baby-prototypes/mobile-v14 \
OD_ADMIN_SOURCE=/path/to/dear-baby-prototypes/admin-v13 \
OD_LEGACY_MOBILE_V13_SOURCE=/path/to/dear-baby-prototypes/mobile-v13 \
OD_LEGACY_MOBILE_SOURCE=/path/to/dear-baby-prototypes/mobile-v12 \
make design-sync
```

兼容旧脚本调用：`OD_PROTOTYPE_SOURCE` 仍作为当前移动端源目录的备用覆盖变量。

## 3. 每次设计变更的同步清单

1. 先更新本文件指向的版本设计契约（第 2 层），写清变更点、受影响页面与验收标准。
2. 更新 `mobile-v14/DESIGN.md` 与 `admin-v13/DESIGN.md` 的对应章节，并追加同步记录。
3. 在 OpenDesign 工程中修改 `mobile-v14/index.html` / `admin-v13/index.html`，验证交互。
4. 运行 `make design-sync` 覆盖仓库副本。
5. 重新生成受影响的 `design/prototypes/screenshots/mobile-v14-*.png` 与 `admin-v13-*.png`。
6. 运行 `make design-check`，确认退出码为 `0`；`make check-all` 也会执行同一校验。
7. 若 App 已实现对应界面，同步更新 `app/` 并在同一变更单元内提交；只改一端视为未完成。

## 4. 当前版本锁定项（V1.4，含 V1.3 / V1.2.1 基线）

### V1.4 增量锁定项（仅移动端；管理后台保持 V1.3）

- 从其他 Tab 切回「宝宝养成」时日期重置为今天；页内再次点击当前 Tab，历史日期回今天，今天则回到顶部；已在今天且位于顶部时不操作。
- 宝宝养成主页仅历史日期启用主体区逐日滑动：左滑下一天、右滑上一天；今天视角禁用，滑回今天后立即禁用；水平位移主导且达到阈值才触发，出生日为下限；底部快捷区、输入区、提醒轮播与弹层不参与日期滑动。
- 「奶量 / 嘘嘘 / 便便 / 睡眠」四个状态专项页始终支持内容区左右滑动逐日切换，并同步全局 `selectedDate`；范围限制在宝宝生日至今天，返回首页后日期一致。
- 月历支持左右滑动切换显示月份（左滑下个月、右滑上个月）；仅改变显示月份，不改变已选日期、不自动确认；边界为宝宝生日所在月至当前月，月份箭头保留。
- 历史日期显示 `‹ M月D日 周X ›` 指示条，左右箭头热区 ≥44px；日期变化后静默预加载相邻日期。
- 时间轴护理/成长卡片不再支持左滑编辑或删除；卡片点击进入详情，详情内的权限、编辑/删除入口与二次确认保持不变。
- 相册与日记媒体默认使用缩略图/视频封面；视频显示 `m:ss` 时长角标，原图按需加载并展示体积与进度。
- 相册大图支持 PageView 式左右滑（首尾不循环）、双击缩放并在放大时锁定横滑、沉浸模式、保存到系统相册及被拒权限引导。
- 蜂窝网络下播放未缓存视频前默认提醒，可在本机设置关闭；已缓存视频与 Wi-Fi 下直接播放。
- 设置页「存储与缓存」分区展示缩略图（上限 200MB）、原图与视频（上限 500MB）及其他本地数据；分区清理互不误伤，清理全部不影响服务器数据与已保存到系统相册的文件。
- 缓存、流量提醒开关等均为本机状态，不同步家人；退出登录或切换服务器按本机策略清理，系统相册文件保留。

### V1.3 / V1.2.1 基线锁定项

- 底部导航顺序：`成长中心 / 宝宝养成 / 我的家`；启动默认页仍为「宝宝养成」。
- 成长中心分段顺序：`里程碑 / 测量曲线 / 相册`；默认分段为「里程碑」。
- 「测量曲线」首屏直接显示生长曲线图表，最新数值降级为图表下方的紧凑数值条。
- 成长中心新增入口只有右下角 56dp 悬浮加号（FAB）；顶部只保留刷新，分段内不再放置常驻「写一条 / 添加照片」。
- 相册 FAB 点击后沿四分之一圆弧展开「拍照 / 拍视频 / 从相册上传」三个圆形按钮，每个按钮配胶囊文字，加号旋转为关闭态；不使用矩形菜单或底部 Sheet。
- 成长中心切换分段直接渲染本地缓存，不自动请求服务端；用户点击顶部刷新（或下拉刷新）后才与服务器增量同步，按钮显示同步中状态。
- 设置页「深色护眼主题」与首页顶栏夜间模式共用单一开关，一键切换深色 / 浅色，不再提供多选模式。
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

- 运行时服务器档案：扫码、手动输入、局域网发现；LAN 优先、WAN 自动回退；地址切换必须校验 `server_id`，不一致立即阻断。
- `setup_required=true` 时不展示「保存并继续」，只提供 `setup_url`、复制 / 打开与「设置完成后重新检查」。
- 上传使用 TUS 后台上传；系统回收或切后台可继续，主动上滑关闭 App 或 Android 强制停止不保证继续；重新打开后继续未完成任务。
- 上传中心必须覆盖进行中、等待网络、暂停、过期、失败、完成；`UPLOAD_OFFSET_MISMATCH` 从 HEAD 重新对齐，`UPLOAD_HASH_MISMATCH` 可重试或移除。
- 相册导入为图片 + 视频混合多选，单次最多 50 项；100 项验收通过两批导入表达，不画成单次 100 项。
- 拍摄时间来自 EXIF / 视频容器；缺失时集中确认（文件时间 / 指定日期 / 今天）；地点只到城市 / 区县，离线地名库不可用时隐藏地点并允许手动补充。
- 客户端不展示 S3 Bucket、object_key、数据库 / Redis / S3 密钥、绝对服务器域名；上传只表达相对地址与 `upload_id + upload_token`。
- 管理端 `/setup` 固定 6 步：数据库 → 缓存 → 对象存储 → 管理员 → 测试与确认 → 应用并重启；环境变量覆盖项只读。
- 服务健康固定 6 节点：API / 数据库 / 缓存 / 对象存储 / 消息通道 / 定时任务，并显示当前 backend。
- 后端切换只保存并提示重启，不做运行时热切换；目标非空且未迁移时阻断保存，需显式确认。
- 数据库页区分 SQLite / PostgreSQL；缓存页只有 none / redis，无 Key 浏览、无缓存清理；对象存储页区分 local / S3。
- 备份页支持创建、列表、下载、删除；备份包不包含 `config.json`、数据库 / Redis / S3 密钥；S3 只备份媒体清单，完整恢复依赖外部备份。
- 系统设置展示 LAN / WAN 候选地址、连接二维码与环境变量覆盖提示。
- 明确不做：运行时热切换后端、在线第三方地理编码、POI / 街道级地点、相册公开分享 / 评论 / 点赞 / AI 打标、自动生成护理记录。

## 5. V1.4 原型交付范围（已同步）

- **移动端**：`mobile-v14` 继承 V1.3 全部连接、上传、相册导入与 Range 播放能力，新增宝宝养成 Tab 回今天/回顶、历史日期逐日滑动、四大状态专项页逐日滑动、月历左右滑动换月、历史日期指示条、时间轴取消左滑、相册 PageView 大图、缩略图/原图两阶段加载、双击缩放、沉浸模式、视频封面与时长角标、蜂窝播放提醒、保存到系统相册、权限被拒引导、存储与缓存分区清理。
- **管理后台**：保持 `admin-v13`，本版无后台页面变更。
- **截图**：`design/prototypes/screenshots/mobile-v14-*.png` 与 `admin-v13-*.png`。
- **历史交付**：`mobile-v13/`、`mobile-v12/` 与 `admin/` 原样保留，可追溯上一版视觉与交互。

## 6. V1.3 原型交付范围（历史交付）

- **移动端**：首次连接服务器（扫码 / 手输 / 局域网发现）、server-info 加载与失败、`setup_required`、`server_id` 不一致阻断、服务器与网络（LAN / WAN / 离线）、上传中心（队列 / 续传 / 通知 / 失败 / 过期 / 空态）、相册混合多选（≤50）、导入预览、缺失拍摄时间集中确认、离线地点降级、去重结果、视频 Range 播放、两批导入。
- **管理后台**：`/setup` 6 步向导与 Token 状态、环境变量覆盖、6 节点服务健康、后端设置与重启提示、SQLite / PostgreSQL、none / redis、local / S3、备份、系统设置连接二维码。
- **截图**：`design/prototypes/screenshots/mobile-v13-*.png` 与 `admin-v13-*.png`。
- **V1.2.1 基线**：`mobile-v12/` 与 `admin/` 原样保留，可追溯到上一版视觉与交互。
