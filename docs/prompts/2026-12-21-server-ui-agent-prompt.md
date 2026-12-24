# 提示词：实现服务端 Web 管理后台 UI（V1.5）

> 用法：把本文件全文粘贴给目标 Agent（或让它直接读取本文件路径
> `docs/prompts/2026-12-21-server-ui-agent-prompt.md` 并按此执行）。
> 本提示词编写时已核对过仓库现状；执行 Agent 开工时仍须用 `rg` 复验，不要无条件相信下文行号。

---

你是一名资深 Go SSR 前端工程师（原生 HTML/CSS/JS，无构建链经验者慎入改栈）。
任务：在 `dear-baby` 仓库中，按已定稿的原型与设计契约，完成 **Go 服务端 Web 管理后台
（`/admin/*`）与首次设置向导（`/setup`）的 UI 实现**，重点补齐 V1.5 新增的
「备份与恢复」重建页与「HTTPS / TLS 证书」卡片，并收口其余页面的差异。
**后端 API 已全部实现，不要重新设计接口，不要改 App，不要改原型。**

## 0. 开工前置条件（不满足就停下报告，不要自行造接口）

1. 当前分支必须包含 V1.5 后端：先验算
   `rg -n "getAdminBackupConfig|getAdminSystemTLSCertificate|triggerAdminBackupMediaSync" api/openapi.yaml`
   三个 `operationId` 都存在。再验算后端文件存在：
   `server/internal/service/backup_service.go`、`server/internal/service/backup_run_service.go`、
   `server/internal/api/admin_system_handlers.go`（含 `registerAdminSystemRoutes`）。
2. 任一缺失 → 立即停止，报告「基线分支不对：缺少 V1.5 备份后端」，不要 mock 接口硬写页面。
3. 开工前 `git pull --rebase` 同步远端；本任务在集成分支上新建
   `feat/server-admin-ui-v15` 分支开发（不要直接推 `dev`/`main`，不要 force push）。

## 1. 必读文件（按顺序，带阅读策略——不要全文通读 7000 行原型）

| 顺序 | 文件 | 读法 |
| :-- | :--- | :--- |
| 1 | `AGENTS.md`（根）+ `server/AGENTS.md` | 全文。技术栈锁定、契约优先、质量门禁、SSR/JSON 边界 |
| 2 | `docs/design/README.md` | 全文。V1.5 锁定项与同步规则 |
| 3 | `design/prototypes/admin-v14/DESIGN.md` | **全文精读，这是你的主验收清单**：§一页面与控件清单、§二状态矩阵、§三关键文案、§4.1 的 `?view=&proto=` 路由表 |
| 4 | `docs/superpowers/specs/2026-12-21-v1.5-private-reliability-backup-design.md` | 只读 §2 锁定决策、§4 备份模型、§5 完整导出、§6 恢复与密钥、§7.1 后台 TLS 展示、§9.2/§9.3 界面契约、§10 验收标准、§12 实施顺序 |
| 5 | `docs/superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md` | 只读管理后台相关章节（`/setup` 6 步、6 节点服务健康、后端设置语义），其余与 UI 无关的跳过 |
| 6 | `api/openapi.yaml` | 不要通读。只读你所用路径的定义与 Schema：`BackupDestinationConfig`、`UpdateBackupDestinationConfigRequest`、`BackupDestinationTestResponse`、`BackupKeyStatus`、`SetBackupKeyRequest`、`GenerateBackupKeyResponse`、`BackupMediaRun`、`BackupMediaSyncStatus`、`BackupMediaFailure`、`CreateBackupExportRequest`、`BackupExportJob`、`AdminBackupJob`、`AdminTLSCertificate`，及对应 `operationId` 的 request/response。**字段名以此处为准，禁止猜字段。** |
| 7 | `docs/API-SPEC.md` | 只读平台 RBAC（§5.2 附近）：`platform_super` / `ops` / `support` 权限差异，决定只读态怎么渲染 |
| 8 | `design/prototypes/admin-v14/index.html` | **按视图定点读**：先看 §4.1 路由表定位 `data-view="backup"` / `data-view="settings"` / `data-view="storage"` 的区块，用 `rg -n "data-view|v15-" ` 找锚点再读周边；同时对照截图（见 §7），不要线性通读 |
| 9 | 现有实现 `server/internal/web/templates/admin.html`、`server/internal/web/static/admin.js`、`server/internal/web/static/admin.css`、`setup.html/js/css`、`server/internal/web/handlers.go` | 先摸清现有模式再动手：`admin.html` 是单页多 `data-view` section 切换，`adminBasePath` 通过 `<meta name="admin-base">` 注入；`admin.js` 已有 `esc()`（HTML 转义）、`openModal()`、`apiFetch()`（含 401 refresh 重试）、Toast、抽屉等工具函数，**优先复用，不要重写一套** |

截图（视觉验收基准，`design/prototypes/screenshots/`）：
`admin-v14-backup-recovery.png`、`admin-v14-destination-edit.png`、`admin-v14-key-setup.png`、
`admin-v14-media-sync.png`、`admin-v14-backup-s3.png`、`admin-v14-export-running.png`、
`admin-v14-storage-paths.png`、`admin-v14-tls-cert.png`，以及 V1.3 的
`admin-v13-health.png`、`admin-v13-backend.png`、`admin-v13-settings-*.png`、`admin-v13-setup*.png`。

## 2. 权威优先级（冲突时按此裁决，禁止静默偏离）

1. `api/openapi.yaml` —— 接口字段、枚举、错误码唯一契约；
2. `docs/superpowers/specs/2026-12-21-v1.5-...md` §9.2/§9.3 —— 界面行为与文案约束；
3. `design/prototypes/admin-v14/DESIGN.md` —— 页面控件与状态矩阵；
4. `design/prototypes/admin-v14/index.html` + 上述截图 —— 视觉与布局细节；
5. 既有实现 —— 仅在不冲突时沿用其代码模式。

发现冲突（例如原型无「应用升级」页但现有后台有 `apprelease` 视图）：**保留已上线功能**，
在其余问题上以契约/原型为准，并在最终报告的「偏差清单」里逐条写明，不要悄悄删功能或悄悄改契约。

## 3. 现状基线（编写时已核验，开工时复验）

- 服务端 UI 已有可运行实现，并非空白：`admin.html` 已含 dashboard / services / database /
  redis / storage / backend / backup（旧版）/ messaging / families / registration /
  reginvites / admins / vaccines / feedback / invites / settings / apprelease / audit 等视图；
  `admin.js` 已对接 50+ 个 `/api/v1/admin/*` 接口（登录+验证码+2FA、仪表盘、家庭、反馈、
  疫苗、审计、消息通道、存储、运维审批等均已 wired）。**这些已完成的部分不要推倒重写。**
- **V1.5 后端已就绪**：`openapi.yaml` 已含 `backup-config`、`backup-config/test`、`backup-key`、
  `backup-key/generate`、`backups`（归档列表/创建/下载票据/删除）、`backups/media-sync`、
  `backups/media-sync/retry-failed`、`backup-exports` 全套（创建/查询/取消/票据/下载/删除）、
  `system/tls-certificate`；`admin_system_handlers.go` 已实现全部 handler。
  本任务是纯前端接线：把调用补进 `admin.js`、把页面补进 `admin.html`、把样式补进 `admin.css`。
- **明确缺口（本任务的全部工作量所在）**：
  1. 「备份」视图仍是旧版（仅创建/列表/下载/删除，写死 `DATA_DIR/backups`），
     缺目的地配置、加密密钥、媒体增量同步、完整归档导出、离线恢复指引，标题应为「备份与恢复」；
  2. 「系统设置」缺 HTTPS / TLS 证书卡片；缺「备份失败提醒」「HTTPS 证书即将过期提醒」通知开关；
  3. 「服务状态」缺 API 节点证书临期/过期告警联动（通知数据走既有 `/admin/notifications`）；
  4. 「对象存储」缺真实路径差异化展示（`local` 隐藏 S3 专属字段、「就医长图」改「健康报告与护理照片」、长路径不断词）；
  5. 「管理员账号」权限矩阵缺备份两行（见 DESIGN.md §1.3-9）；
  6. 侧栏命名与顺序与原型不一致（原型为：平台概览 → 服务健康 → 后端设置 → 数据库 → 缓存 →
     对象存储 → 消息通道 → 备份与恢复；现有为 服务状态 / redis 视图 / 邮件与短信 / 备份 等旧名与旧序），
     已完成部署的后台侧栏应隐藏「首次设置」入口；
  7. 历史遗留文案未收口（`§5.x`/`§7.3` 章节号、`v1.3.0` 版本号、过时的迁移说明），见 DESIGN.md §七第 9 项。

## 4. 硬约束（违反即返工）

**允许修改**：`server/internal/web/**`（`templates/*.html`、`static/admin.js|admin.css|setup.js|setup.css`；
如确需给模板注入服务端数据，可最小改 `server/internal/web/handlers.go`，且不得绕过 JSON API 改业务逻辑）。
**禁止修改**：`design/prototypes/**`（仓库副本是外部 OpenDesign 工程的覆盖同步产物，手改会被冲掉）、
`app/**`（客户端）、`server/migrations/**`、以及默认禁止改 `api/openapi.yaml` 与
`server/internal/service|repo/**`——若发现接口缺字段/行为与契约不符，**停下并在报告中提出**，
不要在前端发明字段或 mock 数据冒充真实接口。

- 技术栈锁定：Go SSR（`embed.FS`）+ 原生 HTML/CSS/JS 单页多视图。**禁止**引入 Node/Vite/Webpack/
  任何前端构建链或新依赖；新代码必须沿用现有 `data-view` 切换、`esc()`、`apiFetch()`、`openModal()` 等模式。
- 所有数据变更走 `/api/v1/admin/*` JSON 接口；SSR 不得用表单 POST 绕过 API（`server/AGENTS.md` §4）。
- 与原型 mock 的关系：原型 `index.html` 里的 JS 是**内存 mock 状态机**（假数据、假 `.key`、定时器伪进度）。
  只移植其 DOM 结构、CSS 类、文案与交互意图，**不要**把 mock 状态、种子数据、`?proto=` 演示路由、
  `localStorage` 演示态搬进生产代码；生产状态一律来自真实 API 响应。
- 路径与静态资源：注意 `admin-base` meta 与自定义管理路径（`NormalizeAdminPath`），
  新增静态引用不得写死与现有模式不一致的绝对路径。

## 5. 执行步骤（按阶段推进，每阶段自检后再进入下一阶段）

### 阶段 0：差异矩阵（先产出，后编码）

逐视图对照「原型视图/状态 × 现有实现 × 对应 API」，产出一张矩阵（放最终报告里）：
列 = 页面 | 原型状态（DESIGN.md §二矩阵逐行） | 现有实现状态（已有/缺失/过时） | API operationId。
以此矩阵锁定工作项，**不要边看边改、不要顺手重构无关视图**。

### 阶段 1：共享层确认

复用现有 `esc` / `apiFetch` / `openModal` / Toast / 抽屉 / 二次验密弹窗模式
（先 `rg -n "再输入|验密|re-?auth|password.*confirm" server/internal/web/static/admin.js`
找现有敏感操作（如停用家庭、清理缓存）的复验写法，沿用同一交互，不要新造第五种弹窗）。
新增样式以 `admin.css` 现有设计变量为准，原型出现的新类（如 `.v15-key-state`、`.v15-step-grid`、
`.v15-path-tree`）可原样移植命名与规则，但必须先确认与现有类名不冲突。

### 阶段 2（P0）：重建「备份与恢复」页 —— 按 DESIGN.md §1.3 逐项

接口对照（动笔前逐个读 openapi 定义）：`getAdminBackupConfig` / `updateAdminBackupConfig` /
`testAdminBackupDestination` / `getAdminBackupKeyStatus` / `setAdminBackupKey` /
`generateAdminBackupKey` / `listAdminSystemBackups` / `createAdminSystemBackup` /
`createAdminBackupDownloadTicket` + `downloadAdminSystemBackup` / `deleteAdminSystemBackup` /
`getAdminBackupMediaSyncStatus` / `triggerAdminBackupMediaSync` / `retryAdminBackupMediaSyncFailed` /
`listAdminBackupExports` / `createAdminBackupExport` / `getAdminBackupExport` /
`cancelAdminBackupExport` / `createAdminBackupExportDownloadTicket` + `downloadAdminBackupExport` /
`deleteAdminBackupExport`。

1. **配置概览**：页头主按钮「立即备份」（不要再放第二个同名按钮）；卡片内保留「测试连接 / 写入」
   与「编辑备份配置」；展示目的地类型、连接摘要、双路径（WebDAV 显示最终拼接完整 URL）、
   缩略图同步开关状态、计划、最近成功/下次执行。运行中显示四阶段进度（生成压缩包 → 扫描媒体 →
   上传新增或变化 → 校验提交）；失败显示阶段、可公开错误原因、失败文件清单（相对路径 + 状态/原因）、
   「仅重试失败项」。轮询任务状态时，终态（成功/失败/取消）必须停止轮询，切视图/卸载时清理定时器，防重复提交。
2. **加密密钥**：展示未设置/已设置、KeyID 短摘要（强调带 `server_id` 盐 KDF 派生、非无盐 SHA-256）、更新时间；
   「随机生成」（一次性明文 + 复制 + 下载 `.key` 文件，blob 下载，关闭不再回显）与「手动输入/导入 `.key`」
   （≥16 位、显示/隐藏切换、确认输入）两条路径；保存、更换均需管理员二次验密；
   未设置密钥时禁用全量备份触发，归档列表为空态，**禁止出现「旧密钥生成的历史归档」类自相矛盾文案**。
3. **目的地编辑弹窗**：`local_mount`（两条独立绝对路径，无冗余根目录）与 `webdav`
   （地址/用户名/密码不回显 + 实时最终 URL 预览）双模式切换，切换时重置对应草稿；
   前端先做规范化与防呆（去尾 `/`、拒绝 `..`、两路径必填且不得相同/包含、不得与
   `DATA_DIR`/`media`/`incoming` 重叠、WebDAV 首次或缺密码时必填——最终以服务端校验为准，前端报错须透传服务端 `message`）；
   开启「跳过 WebDAV 证书校验」需二次确认 + 二次验密；弹窗高度必须在 1440×900 下完整显示「计划」「保留策略」
   （双栏或放宽 `.modal-body` 高度，参照原型修复方式）。
4. **数据库与配置归档列表**：文件名/时间/大小/状态/KeyID；下载（先取 ticket 再下载）与删除均需二次确认 + 二次验密；
   固定文案「每次全量 · 压缩 · 加密」，不提供明文/增量开关。
5. **媒体增量备份双分支**：以存储后端类型（向存储/后端接口确认 `storage` 为 `local|s3`）分流——
   `local`：默认仅同步 `originals/`，「同时同步缩略图缓存」开关默认关闭；展示新增/变化/**跳过未变化**/失败数与上传体积；
   「立即同步媒体」在密钥未设或目的地未就绪（`destReady`）时禁用；失败清单可展开 + 「仅重试失败项」。
   `s3`：渲染 S3 容灾说明态，禁用「立即同步媒体」，文案照 DESIGN.md §三，不得出现 `DATA_DIR/media` 字样。
6. **完整归档导出**：输出位置选择、创建后按导出任务状态轮询进度/已写体积、可取消、完成态展示路径/体积/到期时间，
   下载需二次验密，删除释放空间；空间预检失败时透传服务端报错并提示。
7. **离线恢复指引**：按当前目的地类型动态渲染 CLI：`local_mount` 直接给本地绝对路径命令；
   `webdav` 先提示把归档与媒体同步/挂载到宿主机本地再执行。**后台不提供在线一键恢复按钮。**

### 阶段 3（P0）：TLS 证书卡片与告警联动

1. 「系统设置」在「服务器连接与二维码」旁新增「HTTPS / TLS 证书」卡片，数据来自
   `getAdminSystemTLSCertificate`：TLS 模式、主题、SAN、签发者、有效期与剩余天数、完整 SHA-256 指纹 + 一键复制；
   临期 ≤30 天 / 已过期显示告警样式；HTTP 模式如实表达「未开启 HTTPS」，**禁止渲染虚假的证书正常态**。
2. 「服务健康/服务状态」API 节点同步证书告警（可用既有 services 数据或通知数据呈现，两处口径一致）。
3. 「通知设置」新增「备份失败提醒」「HTTPS 证书即将过期提醒」开关；落库前先核对 settings 接口 Schema
   是否有对应字段——有则接真实保存，没有则**不要假装保存成功**，在偏差清单报告「缺 API」并停在前端禁用态待后端补齐。

### 阶段 4（P1）：其余页面收口

- 对象存储页：真实路径树（原图/缩略图按入档年月分目录）；`local` 隐藏 S3 专属「访问密钥」「HeadBucket」；
  「就医长图」→「健康报告与护理照片」；长路径避免把 `{family_id}` 断词截断（优化 `word-break` 而非硬截断）。
- 管理员账号权限矩阵补两行：「备份配置与手动执行」（超管 ✓ / 运维 ✓ / 客服 —）、
  「备份加密密钥与归档下载」（超管 ✓ / 运维 只读 / 客服 —），与 API-SPEC §5.2 一致。
- 侧栏：按 DESIGN.md §1.1 对齐「平台」组顺序与命名（服务健康、缓存、消息通道、备份与恢复）；
  已完成部署时隐藏「首次设置」入口（原型导航链接是演示专用，不要搬进生产侧栏）。
- 文案收口：清 `§x.x` 章节号、`v1.3.0` 等旧版本号，迁移说明同步为「离线双向迁移工具」表述，
  「跳过未变化」不得出现错别字。既有 `apprelease`（应用升级）视图保留，其入口位置在偏差清单中说明。

### 阶段 5（P1）：状态完备性（对照 DESIGN.md §二状态矩阵逐行过）

每个页面/卡片都要有：加载中、成功、空态、失败（透传服务端 `code`+`message`，不吞错）、
无权限只读态（403 时禁用写按钮而非只隐藏入口——服务端仍是最终防线）、运行中/禁用/防重复提交。
表单校验错误要定位到字段；网络失败给重试入口；长耗时操作有进度或明确「生成中」态，禁止假进度条冒充真状态。

## 6. 安全红线（本任务高危面，逐条自查）

- 密钥/WebDAV 密码：只进不出——不回显、不填回输入框、不进 `localStorage`/日志/`console.log`；生成密钥的明文只在一次性弹窗存活，关闭即从 DOM 与变量中清除。
- 下载 `.key`、归档、完整导出：走 ticket 流程，下载前二次验密；文件名/路径用服务端返回值渲染时必须过 `esc()`。
- 全部 API 返回数据渲染一律经现有 `esc()` 转义后拼 HTML，禁止把接口字符串裸 `innerHTML`（存储型 XSS）；
  特别注意文件名、错误原因、备份任务名、证书 SAN/主题等可被外部影响的字段。
- 二次验密（更换密钥、开启 TLS 跳过、下载/删除归档）不得做成纯前端摆设：必须真实调用后端验密/票据接口（以 openapi 为准），失败即阻断并计数提示。
- 不得在前端写死服务器地址、令牌、任何凭据；接口基址沿用现有 `apiFetch` 约定。

## 7. 验证（全部真实运行，禁止只口头声称通过）

代码门禁（在仓库根执行）：

```bash
make server-vet && make server-test && make server-build
```

> 本任务预期不改 `api/openapi.yaml`，故不跑 `validate-openapi`；若你改了契约或 Go 逻辑，
> 必须补跑 `make validate-openapi`（与 `make check-all` 含设计同步校验）并在报告中说明原因。

手工冒烟（SQLite 零外部依赖模式即可起服，细节看 `Makefile` 的 `server-run` 与 `.env.example`）：

```bash
curl -sf http://127.0.0.1:8080/healthz
```

然后浏览器逐项核对（桌面 1440×900 为主）：管理员登录（含验证码/2FA 既有流程不回归）、
备份页六种状态、TLS 卡片正常/临期/未开启 HTTPS 三态、对象存储 `local`/`s3` 两态、
深色/窄屏下弹窗不裁切。把改动前后截图与 `design/prototypes/screenshots/admin-v14-*.png` 并排比对一遍，
布局与文案偏差逐项消除或写进偏差清单。条件允许时打开浏览器控制台确认无 JS 报错、
无重复轮询请求、切视图后轮询停止。

## 8. 交付与报告格式

分支 `feat/server-admin-ui-v15`，提交遵循 Conventional Commits（`feat(server): ...`），
一阶段一提交或一页一提交，保持可审查。最终回复必须包含：

1. **差异矩阵**（阶段 0 产物）：页面 × 状态的行，标注 已实现 / 本次补齐 / 未做（含原因）；
2. **改动文件清单**：逐文件一句话说明改了什么；声明未改 `design/prototypes/**`、`app/**`、`api/openapi.yaml`（如改了，说明契约变更依据）；
3. **验证证据**：实际运行的命令与真实输出摘要（vet/test/build 全绿）、手工冒烟步骤与截图；
4. **偏差清单**：与原型/契约不一致或因缺 API 未接线之处，逐条列明，禁止静默偏离；
5. **假设清单**：你替产品做的默认决策（如通知开关落库方式、侧栏命名取舍），供 reviewer 拍板。

注意：本仓库当前工作区可能存在他人未提交的 V1.5 后端改动；开工前先 `git status` 确认基线，
不要把不属于本任务的改动卷入你的提交，也不要回退他人改动。
