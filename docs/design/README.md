# 设计契约与原型同步

> 本文件是 `dear-baby` 界面与交互设计的唯一入口。任何 UI / UX 变更都必须按「设计契约 → 原型 → App」的顺序推进，禁止先改原型或 App 再补文档。

## 1. 权威链

| 层级 | 权威文件 | 职责 |
| :--- | :--- | :--- |
| 1 | [`docs/PRD.md`](../PRD.md) | 产品定位、范围、业务规则与版本变更记录 |
| 2 | [`docs/superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md`](../superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md)<br>[`docs/superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md`](../superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md)<br>[`docs/superpowers/specs/2026-12-20-v1.4-navigation-media-performance-design.md`](../superpowers/specs/2026-12-20-v1.4-navigation-media-performance-design.md)<br>[`docs/superpowers/specs/2026-12-21-v1.5-private-reliability-backup-design.md`](../superpowers/specs/2026-12-21-v1.5-private-reliability-backup-design.md) | 界面与交互设计契约：V1.2.1 成长中心基线 + V1.3 私有化连接/上传中心/双媒体相册导入与后台后端设置 + V1.4 导航回今天/历史日期与专项页逐日滑动/月历滑动换月/媒体缩略图与相册浏览 + V1.5 客户端自签名 HTTPS/证书校验与 Web 管理后台备份恢复配置/真实路径媒体增量同步/加密数据库与配置归档 |
| 3 | [`design/prototypes/mobile-v15/DESIGN.md`](../../design/prototypes/mobile-v15/DESIGN.md)<br>[`design/prototypes/admin-v14/DESIGN.md`](../../design/prototypes/admin-v14/DESIGN.md) | 当前原型的实现级说明：信息架构、状态、组件复用与同步记录；V1.4、V1.3 与 V1.2.1 说明保留为历史基线 |
| 4 | 外部 OpenDesign 工程 `dear-baby-prototypes/mobile-v15/` 与 `dear-baby-prototypes/admin-v14/` | 当前版本原型 HTML 的唯一编辑源 |
| 5 | [`design/prototypes/mobile-v15/`](../../design/prototypes/mobile-v15/)<br>[`design/prototypes/admin-v14/`](../../design/prototypes/admin-v14/) | 从 OpenDesign 覆盖同步的当前仓库交付副本，不直接手改；`mobile-v14/`、`mobile-v13/`、`mobile-v12/`、`admin-v13/` 与 `admin/` 保留可追溯 |
| 6 | [`app/`](../../app/) | Flutter 客户端实现；以第 2–3 层为准 |

当层级冲突时，按上表从上到下裁决；同一层级内以较新的版本记录为准，并立即修正旧文档。

## 2. 原型事实源与同步方向

- **唯一编辑源**：外部 OpenDesign 工程
  `/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v15/`
  与
  `/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/admin-v14/`
- **仓库副本**：`design/prototypes/mobile-v15/` 与 `design/prototypes/admin-v14/`，只做覆盖式交付，不在副本上迭代。
- **版本留档**：`design/prototypes/mobile-v14/`、`mobile-v13/`、`mobile-v12/`、`admin-v13/` 与 `admin/` 分别保留 V1.4、V1.3、V1.2.1 历史交付；`make design-sync` 在对应 OpenDesign 源工程可访问时同步刷新历史副本。
- **同步方向**：OpenDesign → 仓库，禁止反向覆盖。
- **同步命令**：`make design-sync`（调用 `scripts/sync_design_prototype.sh`，覆盖当前 V1.5 移动端与 V1.5 管理后台的 `index.html` 与 `DESIGN.md`，并复制对应版本的截图）。
- **校验命令**：`make design-check`（调用 `scripts/check_design_sync.py`）。

如果 OpenDesign 工程不在默认路径，用环境变量覆盖：

```bash
OD_MOBILE_SOURCE=/path/to/dear-baby-prototypes/mobile-v15 \
OD_ADMIN_SOURCE=/path/to/dear-baby-prototypes/admin-v14 \
OD_LEGACY_MOBILE_V14_SOURCE=/path/to/dear-baby-prototypes/mobile-v14 \
OD_LEGACY_MOBILE_V13_SOURCE=/path/to/dear-baby-prototypes/mobile-v13 \
OD_LEGACY_MOBILE_SOURCE=/path/to/dear-baby-prototypes/mobile-v12 \
OD_LEGACY_ADMIN_V13_SOURCE=/path/to/dear-baby-prototypes/admin-v13 \
make design-sync
```

兼容旧脚本调用：`OD_PROTOTYPE_SOURCE` 仍作为当前移动端源目录的备用覆盖变量。

## 3. 每次设计变更的同步清单

1. 先更新本文件指向的版本设计契约（第 2 层），写清变更点、受影响页面与验收标准。
2. 更新 `mobile-v15/DESIGN.md` 与 `admin-v14/DESIGN.md` 的对应章节，并追加同步记录。
3. 在 OpenDesign 工程中修改 `mobile-v15/index.html` / `admin-v14/index.html`，验证交互。
4. 运行 `make design-sync` 覆盖仓库副本。
5. 重新生成受影响的 `design/prototypes/screenshots/mobile-v15-*.png` 与 `admin-v14-*.png`。
6. 运行 `make design-check`，确认退出码为 `0`；`make check-all` 也会执行同一校验。
7. 若 App 已实现对应界面，同步更新 `app/` 并在同一变更单元内提交；只改一端视为未完成。

## 4. 当前版本锁定项（V1.5，含 V1.4 / V1.3 / V1.2.1 基线）

### V1.5 增量锁定项

- 客户端不展示备份中心、完整导出、个人 WebDAV 或客户端加密；V1.5 移动端只新增自签名 HTTPS、证书详情、按 `(server_id, endpoint_origin)` 端点隔离的 TOFU 证书指纹固定（跳过系统默认校验）、证书变更阻断与风险状态。
- 自签名 HTTPS 默认关闭跳过校验，二维码和首次探测不得自动开启；首次连接确认仅临时放行读取 `server-info`，完成身份确认并保存档案后才持久化指纹，**不连带放开公网 WAN 端点校验**；关闭信任后必须立即重探，严禁将自签名证书伪造为「系统可信」。
- 证书警示页必须直接展示 SAN 与 SHA-256 指纹（支持复制），使用警示色与感叹号图标，安全退出为主按钮；风险态需同步透出到设置页与登录页；HTTP 连接不渲染虚假证书卡片；面向家长页面清除 `§6.x` 章节号、`V1.3` 徽标与底层协议术语。
- 管理后台「系统设置 → 服务器连接与二维码」旁必须展示服务器 TLS 证书主题、SAN、签发者、有效期与可复制 SHA-256 指纹；临期（≤30 天）/ 过期与备份失败联动「服务健康 → API 节点」、通知铃铛与已配置的邮件通道。
- 备份与恢复仅在 Web 管理后台面向服务器管理员开放；客户端不提供入口、只读备份状态或任何恢复操作。
- 服务器真实存储按「入档年月」分目录：原图 `media/originals/YYYY/MM/{family_id}/{purpose}/`，缩略图独立 `media/thumbnails/YYYY/MM/{family_id}/{purpose}/`；修改拍摄时间不搬动真实文件；对象存储页 `local` 模式隐藏 S3 专属字段，用途文案统一使用「健康报告 / 护理与健康照片」。
- Web 管理后台可编辑备份目的地，至少支持本地 / 挂载目录（直接配置两条绝对路径，无冗余根目录）与通用 WebDAV（子目录路径实时预览拼接后的完整目标 URL）；保存与测试前执行规范化、防 `..` 遍历、防两路径重叠、防与 `DATA_DIR` 重叠与 WebDAV 必填校验。
- 数据库与配置每次生成全量压缩加密归档；`storage = local` 时媒体保留真实路径直接增量上传，不打包、不加密，默认仅同步 `originals/`（「同时同步缩略图缓存」开关默认关闭），按相对路径、大小、修改时间与内容哈希跳过未变化文件；失败态展示失败文件清单并支持「仅重试失败项」。
- `storage = s3` 时仅备份数据库、配置与对象元数据清单，后台如实提示依赖 S3 侧自身容灾并禁用「立即同步媒体」。
- 完整归档导出仍由管理员按需异步触发（含磁盘余量预检、进度与取消、输出位置选择、到期自动清理与手动删除释放空间）：媒体按「拍摄或记录年月」组织且不加密，数据库、完整配置和对象关系清单在所有导出方式中强制加密。
- 加密密钥支持随机生成（一次性展示 / 复制 / 下载 `.key` 文件）或手动输入 / 导入，不回显、不进入备份产物与日志；指纹不得为无盐口令 SHA-256，由带 `server_id` 盐 KDF 派生的 KeyID 写入归档头；更换密钥、开启 WebDAV 跳过校验、下载 / 删除归档需管理员二次验密；平台角色权限矩阵补齐备份与密钥权限行。
- 恢复仅通过宿主机离线 CLI（命令指引按 `local_mount` / `webdav` 动态展示），后台不提供在线一键恢复；旧服务器必须平滑升级且不丢失数据，迁移支持预检、断点续跑和校验，回退使用升级前备份。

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

## 5. V1.5 原型交付范围（当前）

- **移动端 `mobile-v15`**：继承 `mobile-v14` 全部能力，仅新增证书不受信任、证书详情、按 `(server_id, endpoint_origin)` 隔离的 TOFU 指纹固定（跳过系统默认校验）、证书指纹已变更阻断与已跳过风险状态；不包含备份中心、完整导出、个人 WebDAV 或客户端加密。
- **管理后台 `admin-v14`**：继承 `admin-v13`，在「系统设置」新增 HTTPS / TLS 证书卡片与到期告警，并重建「备份与恢复」：可编辑目的地类型与连接信息、独立数据库/配置保存路径与媒体保存路径（含 WebDAV 路径预览与校验）、管理员密钥（随机生成/下载 `.key` + 带盐 KDF 派生 KeyID + 二次验密）、数据库与配置全量压缩加密备份、`local` / `s3` 分支（`local` 默认仅同步 `originals/`，失败清单重试）、按需异步完整归档导出（含磁盘预检、取消与删除释放空间）、按目的地动态展示的离线恢复 CLI 与真实存储路径说明。
- **同步路由**：原型支持通过 `?proto=` 直达关键状态（移动端：`cert-untrusted`、`cert-skip`、`cert-changed`、`server-network-skipped`；管理后台：`?view=backup&proto=` 含 `key-setup`、`destination-edit`、`local-destination`、`media-sync`、`backup-running`、`backup-failed`、`storage-s3`、`export-running`，`?view=settings&proto=` 含 `tls-cert`、`tls-expiring`），用于评审、截图与回归；`docs/superpowers/specs/2026-12-21-v1.5-private-reliability-backup-design.md` 是 V1.5 设计契约的唯一详细来源。
- **同步状态**：2026-12-21 已完成 V1.5 契约、两侧 `DESIGN.md`、`mobile-v15/index.html` 与 `admin-v14/index.html` 原型改造，并重拍/新增全部 V1.5 截图、同步 `scripts/check_design_sync.py`；`make design-sync && make design-check` 校验通过。
- **截图**：`design/prototypes/screenshots/mobile-v15-*.png` 与 `admin-v14-*.png`。
- **历史交付**：`mobile-v14/`、`mobile-v13/`、`mobile-v12/`、`admin-v13/` 与 `admin/` 原样保留。

### V1.4 历史交付（已同步）

- **移动端**：`mobile-v14` 继承 V1.3 全部连接、上传、相册导入与 Range 播放能力，新增宝宝养成 Tab 回今天/回顶、历史日期逐日滑动、四大状态专项页逐日滑动、月历左右滑动换月、历史日期指示条、时间轴取消左滑、相册 PageView 大图、缩略图/原图两阶段加载、双击缩放、沉浸模式、视频封面与时长角标、蜂窝播放提醒、保存到系统相册、权限被拒引导、存储与缓存分区清理。
- **管理后台**：保持 `admin-v13`，本版无后台页面变更。
- **截图**：`design/prototypes/screenshots/mobile-v14-*.png` 与 `admin-v13-*.png`。
- **历史交付**：`mobile-v13/`、`mobile-v12/` 与 `admin/` 原样保留，可追溯上一版视觉与交互。

## 6. V1.3 原型交付范围（历史交付）

- **移动端**：首次连接服务器（扫码 / 手输 / 局域网发现）、server-info 加载与失败、`setup_required`、`server_id` 不一致阻断、服务器与网络（LAN / WAN / 离线）、上传中心（队列 / 续传 / 通知 / 失败 / 过期 / 空态）、相册混合多选（≤50）、导入预览、缺失拍摄时间集中确认、离线地点降级、去重结果、视频 Range 播放、两批导入。
- **管理后台**：`/setup` 6 步向导与 Token 状态、环境变量覆盖、6 节点服务健康、后端设置与重启提示、SQLite / PostgreSQL、none / redis、local / S3、备份、系统设置连接二维码。
- **截图**：`design/prototypes/screenshots/mobile-v13-*.png` 与 `admin-v13-*.png`。
- **V1.2.1 基线**：`mobile-v12/` 与 `admin/` 原样保留，可追溯到上一版视觉与交互。
