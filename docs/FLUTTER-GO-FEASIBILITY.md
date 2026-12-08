# 「亲亲宝贝（Qinqin Baby）」Flutter + Go 技术可行性与架构评估报告

> **技术栈**：客户端 **Flutter（iOS + Android）** + 服务端 **Go（RESTful API + PostgreSQL + Redis）**  
> **范围调整**：V1.0 优先交付 iOS 与 Android 原生体验 App，**微信小程序延后至后期阶段**（复用同一套 Go 后端）。  
> **参考文档**：[PRD.md](file:///home/jp3-wchajl/.t3/projects/dear-baby/docs/PRD.md)（v2.1）

---

## 1. 总体可行性结论

**可行性评级：极高（★★★★★，当前产品阶段的最优工程解之一）。**

将“微信小程序”移出 V1.0 并锁定 **Flutter + Go** 后，此前评估的所有“三端妥协痛点”（小程序 2MB 包体积限制、Canvas 离屏内存上限、双线程手势掉帧、框架早期 API 不稳定等）全部消失。**V1.0 所有高打磨交互在 Flutter 上均可发挥出原生级天花板体验，同时 Go 后端为后期补齐微信小程序留下了 100% 可复用的服务底座。**

---

## 2. 逐项需求落地可行性分析

### 2.1 客户端：Flutter（iOS + Android）

| V1.0 / 演进需求 | Flutter 落地方案 | 体验与可行性评估 |
| :--- | :--- | :--- |
| **奶瓶滑动选奶量控件** | `CustomPainter` + `GestureDetector`（纵向拖拽/点击）+ `HapticFeedback.selectionClick()` | ⭐⭐⭐⭐⭐ 自绘引擎 60/120fps 丝滑渲染，轻松实现奶液液面波纹、刻度吸附和震动反馈，无跨线程卡顿。 |
| **首页 6 层结构 & 二段弹出** | `CustomScrollView` / `ListView.builder` + `OverlayEntry`（快捷按钮上方弹出气泡）+ `resizeToAvoidBottomInset` | ⭐⭐⭐⭐⭐ 软键盘避让与底部安全区（`SafeArea`）极其成熟，键盘弹起时底部输入框吸顶自然不遮挡。 |
| **时间轴左滑编辑/删除** | `flutter_slidable`（自定义编辑/删除滑出操作）+ `showDialog` 二次确认 | ⭐⭐⭐⭐⭐ 手势冲突处理成熟，滚动与左滑互不干扰。 |
| **高清就医长图导出** | 离屏构建长报告 Widget 或 `PictureRecorder` / `Canvas` 绘制 -> 生成高分辨率 PNG 字节 -> 存相册 | ⭐⭐⭐⭐⭐ 不受屏幕物理高度限制，可稳定导出清晰度极高的长图，无小程序 Canvas 崩溃风险。 |
| **适老大字 & 夜间深色模式** | `MaterialApp` 根部注入 `ThemeData`（Light/Dark）+ `MediaQuery.textScaler` 倍率缩放 + `shared_preferences` | ⭐⭐⭐⭐⭐ 仅在本机生效，切换零延迟、零闪烁，文字与图标自适应极佳。 |
| **周/月日历 & 便便色卡** | 周历横向条 + `table_calendar` / 自绘月历；色卡用标准组件网格 | ⭐⭐⭐⭐⭐ 完全可控、视觉精致度高。 |
| **一次性加密链接唤醒** | `app_links` 接管 iOS Universal Links 与 Android App Links + 登录页粘贴口令框 | ⭐⭐⭐⭐⭐ App 端唤醒极稳；在微信内被拦截时由粘贴口令 100% 兜底。 |
| **本地离线队列与安全存储** | `drift` / `sqflite`（SQLite 离线队列与缓存）+ `flutter_secure_storage`（Keychain/Keystore 存 JWT） | ⭐⭐⭐⭐⭐ 离线记录秒上屏、断网幂等队列重传极其稳健。 |
| **V1.1 语音快记 & 生长曲线** | `record` 插件采集 16kHz M4A/WAV 上传 Go -> ASR+LLM；`fl_chart` / `CustomPainter` 绘 WHO 百分位曲线 | ⭐⭐⭐⭐⭐ 音频采样、权限请求、复杂曲线与面积阴影带渲染均为 Flutter 强项。 |

### 2.2 服务端：Go（API Server + PostgreSQL + Redis）

| 服务端核心职责 | Go 落地方案 | 评估说明 |
| :--- | :--- | :--- |
| **HTTP API 与路由鉴权** | `Gin` / `Fiber` / `Echo` + JWT Middleware（Access/Refresh Token） | 性能极高、内存占用极低（单机几十 MB 即可支撑大量家庭），单二进制 Docker 部署简单。 |
| **结构化 + 灵活扩展存储** | **PostgreSQL**（`pgx` + `sqlc` 或 `GORM`），利用 `JSONB` 存 `detail_payload` | 兼具强事务（保证 6 位家庭 ID 唯一性、一次性 Token 原子核销 `UPDATE ... WHERE used_at IS NULL`）与字段灵活扩展。 |
| **实时踢下线 & 防爆破** | **Redis** 存储黑名单/活跃 Session 版本号 + 滑动窗口限流 | 停用成员（如月嫂离开）后毫秒级吊销全端登录态；防止 6 位数字家庭 ID 被恶意撞库。 |
| **多端增量同步** | 基于 `updated_at` 游标 + `is_deleted` 墓碑 + 客户端 `UUID` 幂等主键 | 逻辑简单清晰，天然兼容后续微信小程序端无缝接入。 |
| **前后端契约对齐** | Go 端维护 OpenAPI 3.0 规范（如 `huma` / `swaggo`），自动生成 Flutter Dart Client | 消除 Go 与 Dart 跨语言手写字段不一致的低级 Bug。 |

---

## 3. 需要提前注意的 3 个工程与产品衔接细节

1. **微信分享一键登录链接的“最后一公里”提示（因暂不做小程序）**：
   - 管理员在微信里把“一键登录链接”发给长辈时，微信内置浏览器**会拦截直接拉起第三方 App**。
   - **解决策略（已在 PRD v2.1 中闭环）**：
     - 分享文本同时带**可读指引 + 专属加密口令/链接**，例如：`【亲亲宝贝】邀请您加入“小橙子的家”，请长按复制本消息，打开「亲亲宝贝」App 点击“口令一键登录”即可进入：DB-xxxx...`。
     - 若长辈在浏览器点击链接，则通过 Universal Link / App Links 直接拉起 App 自动登录。
2. **关于「微信小程序」后期无缝接入的预留规范**：
   - Go 服务端从 V1.0 第一天起就要保持**平台无关的纯粹 RESTful API**：
     - 不在核心业务接口里强依赖 iOS/Android 设备专属参数（如 IDFA/OAID）；
     - `MEMBER` 表预先留好 `wechat_openid` / `wechat_unionid` 扩展字段（可空）；
     - 未来开发微信小程序时，只需新建一个独立小程序工程，**直接复用 100% 现成的 Go 后端接口**即可。
3. **当前开发机环境与苹果构建条件说明**：
   - 当前工作区环境（`linux/arm64`）已具备 `go`（`go1.27.1`）与 `docker`（可一键本地拉起 PostgreSQL + Redis）。
   - 后续启动 Flutter 研发时：
     - 需安装 Flutter SDK（可在 Linux/macOS 开发，Android APK/AAB 可在 Linux 直接构建）；
     - **iOS 真机调试与 App Store 打包仍需要 macOS + Xcode 环境**（开发期可在 Android/模拟器或 macOS 上联调）。

---

## 4. 推荐前后端工程目录蓝图（待启动开发时使用）

```text
dear-baby/
├── docs/                       # 需求与架构文档 (PRD.md / API-SPEC.md 等)
├── api/
│   └── openapi.yaml            # 前后端唯一契约 (Go 实现，Dart 自动生成 Client)
├── server/                     # Go 后端工程
│   ├── cmd/api/                # 服务启动入口
│   ├── internal/
│   │   ├── config/             # 配置管理
│   │   ├── domain/             # 领域模型 & 0~6岁标准疫苗目录
│   │   ├── handler/            # HTTP Handlers (Auth/Family/Baby/Care/Vaccine)
│   │   ├── service/            # 业务逻辑 (6位ID混淆生成/5分钟防重/一次性Token/睡眠同步)
│   │   ├── repository/         # PostgreSQL (sqlc/pgx) & Redis (限流/会话吊销)
│   │   └── middleware/         # JWT 鉴权、RBAC 权限校验、限流
│   └── migrations/             # 数据库 SQL 迁移文件
├── app/                        # Flutter 客户端工程 (iOS + Android)
│   └── lib/
│       ├── core/               # 网络层、离线幂等队列(SQLite)、安全存储、深色/大字Theme
│       ├── features/
│       │   ├── auth/           # 邮箱建家 / 家庭ID登录 / 链接口令粘贴登录
│       │   ├── care/           # 首页6层结构 / 奶瓶滑块 / 尿布色卡 / 同步睡眠 / 状况输入
│       │   ├── vaccine/        # 疫苗日历 / 自定义疫苗 / 跳过管理
│       │   └── family/         # 我的家 / 成员权限 / 一次性邀请 / 高清就医长图生成
│       └── generated/          # 由 openapi.yaml 生成的 API Client & Models
└── docker-compose.yml          # 本地 PostgreSQL + Redis 一键开发环境
```

---

## 5. 下一步建议

技术选型（**Flutter + Go + PostgreSQL + Redis**）已完全具备工程落地可行性，且与 V1.0 PRD 高度契合。接下来建议按以下顺序推进（仍先完善设计与契约，再动手建工程）：

1. **输出 `docs/API-SPEC.md`（数据库 DDL + 完整 RESTful API 契约）**：把用户、家庭、一次性 Token、宝宝养成记录（含 `JSONB` 详细结构）、增量同步接口与疫苗表彻底定稿。
2. **输出 V1.0 核心页面交互原型预览（可选）**：用 HTML 渲染出首页 6 层结构、奶瓶滑动控件与尿布色卡面板，直观确认视觉与交互细节。
3. **初始化 `docker-compose.yml` + Go 后端与 Flutter 工程脚手架**，进入正式编码阶段。
