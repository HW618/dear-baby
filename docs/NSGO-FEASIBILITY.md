# 「亲亲宝贝（Qinqin Baby）」NSGo 框架可行性评估报告

> **评估对象**：NSGo（`github.com/nsgo-dev/nsgo`）  
> **参考依据**：[PRD.md](file:///home/jp3-wchajl/.t3/projects/dear-baby/docs/PRD.md)（v2.0）、[TECH-EVALUATION.md](file:///home/jp3-wchajl/.t3/projects/dear-baby/docs/TECH-EVALUATION.md) 及 NSGo 官方技能说明  
> **评估目标**：验证 NSGo 是否适合作为「亲亲宝贝」iOS + Android + 微信小程序（及 Go 服务端全栈）的核心技术栈。

---

## 1. 总体结论

**可行性评级：中高可行性（非常契合 Go 全栈诉求，但必须先做 1~2 天微信小程序端关键能力 PoC 验证，再最终锁定）。**

NSGo 的定位是 **“用 Go 编写应用逻辑、响应式信号图与布局，各平台调用各自原生视图（Native Views）进行渲染”**，原生支持 `ios`、`android_arm64`、`miniprogram_wechat`、`web` 及桌面端。对于希望覆盖 **iOS + Android + 微信小程序** 且偏好 **Go 单语言全栈** 的项目，NSGo 在产品特性匹配度上远高于传统 Go GUI 方案。

---

## 2. 需求逐项匹配度分析（对照 V1.0 ~ V2.0 PRD）

| PRD 核心需求 | NSGo 能力支撑情况 | 匹配度 |
| :--- | :--- | :---: |
| **三端同步覆盖**（iOS / Android / 微信小程序） | 同一套 Go 代码编译构建 `ios`、`android_arm64`、`miniprogram_wechat` 目标；App 端直接映射原生视图而非 WebView 套壳。 | ⭐⭐⭐⭐⭐ |
| **首页 6 层结构 & 导航栏** | 提供 `ui.TabShell` / `mobile.TabBar`（支持系统底部 Tab）、`base.NewNav` + `ui.NavPage`（系统导航头与返回手势）、`ui.List` / `core.List`（回收复用长列表）。 | ⭐⭐⭐⭐⭐ |
| **周/月日历与日期时间选择** | 内置 `ui.Calendar`、`ui.DatePicker`、`ui.TimeField`，可直接组合出 7 天周日历与展开月历/指定年月日选择器。 | ⭐⭐⭐⭐⭐ |
| **底部弹出子选项 & 精简确认面板** | 内置 `ui.Popover`（贴近触发按钮上方弹出二级选项）、`ui.Sheet`（支持 `CloseOnSwipe` 下滑关闭）、`ui.AlertDialog` / `cx.ShowAlert`（删除/退出二次确认）。 | ⭐⭐⭐⭐⭐ |
| **奶瓶滑动控件 & 便便色卡** | 提供 `core.Canvas`（2D 绘图）与 `core.PanEvent`（全阶段触摸坐标），可用于自绘奶瓶液位滑动控件与可视化便便色卡。 | ⭐⭐⭐⭐ |
| **高清就医长图导出** | 提供 `cx.Capture(&ref, done)` 将指定视图或画布直接导出为 **PNG 字节**，配合 **`mobile.SavePhoto`** 直接保存至系统相册（iOS 声明 `NSPhotoLibraryAddUsageDescription`，Android 29+ 免权限）。 | ⭐⭐⭐⭐⭐ |
| **大字模式 & 夜间深色模式（本机生效）** | `ui.ColorsOf(cx)` + `cx.SetTheme` + `StyleFunc` 支持原地响应浅/深色切换；`cx.Storage()` / `core.NewPersisted` 本地持久化本机偏好；`locales/` YAML 目录统一管理文案，天然规避硬编码。 | ⭐⭐⭐⭐⭐ |
| **一次性加密链接唤醒** | `nsgo.yaml` 支持声明 `url_schemes` 与 `app_links`（Universal Links / App Links），通过 `mobile.OpenedURL(cx)` 监听冷/热启动链接；微信小程序通过 `miniprogram.LaunchOptions` / `miniprogram.OnShow` 获取启动参数；另有 `ui.Input` 支持手动粘贴口令登录。 | ⭐⭐⭐⭐⭐ |
| **M2 扫码登录 & M3 微信绑定** | M2 扫码：内置 `cx.ScanCode`（macOS/iOS/Android 支持，需配合 `cx.Env().CanScanCode()` 判定）；<br>M3 微信登录：内置 `cx.SignInMiniProgram` 与 `miniprogram` 包（支持分享、订阅消息 `RequestSubscribeMessage` 等）。 | ⭐⭐⭐⭐ |
| **离线队列与 C/S 架构同构** | 纯 Go SQLite（`github.com/ncruces/go-sqlite3`）+ `cx.Secrets()`（系统钥匙串存登录凭证）+ `cx.Env().Network()` 监听网络态；官方直接提供 `server-todolist`（Gin + GORM + Postgres）模板与 `dev.services` 联调机制，可实现 **Client + Server 全 Go 同构**。 | ⭐⭐⭐⭐⭐ |
| **工程测试与 AI 辅助开发** | 内置 `nsgotest` 无头 UI 测试框架及 `nsgo mcp` 自动化驱动，可在不启动真机的情况下完成大量交互流回归测试。 | ⭐⭐⭐⭐⭐ |

---

## 3. 风险点与短板评估（必须重点关注）

在决定采用 NSGo 前，需要清醒评估以下 5 项现实制约：

### 3.1 框架早期演进风险（最高优先级关注）
- NSGo 官方说明中明确提示：**“NSGo is early and changes quickly, with no stable API yet.”**
- 这意味着随着 V1.0 -> V1.1 -> V2.0 的跨版本开发周期，框架 API 仍可能发生破坏性调整，社区第三方现成“业务级轮子”（如现成的国内母婴曲线组件、左滑删除列表组件）不如 Vue/React/Flutter 丰富，很多交互需要基于 `ui`/`base`/`core` 原语自己打磨。

### 3.2 微信小程序目标的未知边界与限制
- **能力缺失排查**：NSGo 文档明确指出，不同 target 存在差异，**必须在动手前核对版本源码中的 `docs/roadmap.md`**。已知在小程序目标下，`core.WebView`、`core.Native`、`core.Shader` 等会返回 `errors.ErrUnsupported`。
- **包体积与首屏加载**：Go 代码编译至微信小程序（涉及 Wasm/胶水运行时及 `locales` 资源）后的主包/分包体积需要实测，确保符合微信小程序包大小限制，且冷启动首屏渲染能压在 `1.5s` 以内。
- **跨端能力对等验证**：需实测 `miniprogram_wechat` 目标下 **① `cx.Capture` + `mobile.SavePhoto` 导出就医长图到相册**、**② 键盘弹起时 `PaddingEnv: {Bottom: EnvKeyboard}` 与底部输入框的联动**、**③ 软键盘输入中文（拼音/手写）与多行文本表现**。

### 3.3 局部交互需要自行封装或微调
- **列表左滑操作（Swipe-to-Delete/Edit）**：NSGo 标准组件表里未直接提供现成的“左滑露底菜单”行组件，时间轴卡片的左滑删除/编辑需要基于 `core.PanEvent` + `ui.List` 自行组合实现（或改用长按 `ui.ContextMenu` / 点击进详情页底部删除）。
- **V1.1 录音采集与 ASR 链路**：文档虽提及 `CanRecognizeSpeech`（系统语音识别能力查询）及音频播放包 `audio`，但 V1.1 需要将**客户端原始录音音频传给服务端做方言兼容 ASR + LLM 解析**，需提前确认 NSGo 当前版本在 iOS / Android / 微信小程序三端是否原生暴露了统一录音采集接口。
- **V1.1 生长曲线图表**：内置 `base/plot` 需确认是否支持多条 WHO 百分位参考带填充与平滑曲线；若不支持，需用 `core.Canvas` 自绘。

### 3.4 构建与运行环境硬门槛
- **Go 版本要求**：NSGo 文档要求 **Go 1.27.4 或更高版本**（当前工作区环境为 `go1.27.1` on `linux/arm64`，需要升级 Go）。
- **iOS 构建环境**：编译和运行 iOS 目标（`ios` / `ios_simulator`）仍需在 **macOS + Xcode** 环境下进行（Windows/Linux 无法直接构建与签名 Apple 目标，但可开发共用 Go 代码与运行无头测试/Web/Android/小程序构建，具体可用目标需安装 `nsgo` 后执行 `nsgo doctor` 检查）。

---

## 4. 对比总结：NSGo vs Uni-app vs Flutter + 小程序

| 对比项 | NSGo (Go 全栈) | Uni-app (Vue 3 + TS) | Flutter + 独立小程序 |
| :--- | :--- | :--- | :--- |
| **前端语言与后端语言统一性** | ⭐⭐⭐⭐⭐（Go 一统 Client + Server） | ⭐⭐⭐⭐（TS 一统 Client + Node Server） | ⭐⭐（Dart + TS/WXML + 后端） |
| **App 端渲染本质** | 各平台**真·原生视图** | WebView 为主（部分 nvue） | 自绘引擎（Skia/Impeller） |
| **微信小程序生态成熟度** | ⭐⭐⭐（早期演进中，需验证 roadmap） | ⭐⭐⭐⭐⭐（微信生态极其成熟） | ⭐⭐⭐⭐⭐（独立开发无妥协） |
| **社区组件与中文踩坑资料** | ⭐⭐（官方内置组件全，但第三方业务组件少） | ⭐⭐⭐⭐⭐（海量国内业务轮子） | ⭐⭐⭐⭐（App 端极其丰富） |
| **框架稳定性风险** | ⚠️ 早期快速迭代，API 未锁定 | ✅ 长期稳定成熟 | ✅ 长期稳定成熟 |

---

## 5. 推荐落地路径（“先探针、再定夺”）

如果你非常看好 **Go 全栈 + 真原生渲染** 的架构优势，建议**不要盲目直接开干业务，也不要直接否决**，而是花 **1~2 天做一次极小成本的可行性探针（PoC）**：

1. **环境检查与文档核对**：
   - 将 Go 升级至 `>= 1.27.4`，安装 `nsgo` CLI，运行 `nsgo doctor` 检查当前机器支持的目标；
   - 拉取最新 `github.com/nsgo-dev/nsgo` 后，第一时间阅读源码目录中的 **`docs/roadmap.md`**，确认 `ios`、`android_arm64`、`miniprogram_wechat` 三端已实现与缺失特性清单。
2. **三项关键场景最小 Demo 验证**（在微信小程序与手机模拟器/真机跑通）：
   - **探针 1**：验证 `miniprogram_wechat` 构建包体积、首屏启动耗时、中文输入法与底部输入框吸顶表现；
   - **探针 2**：用 `core.Canvas` + `core.PanEvent` 写一个极简“奶瓶滑动控件”，确认三端跟手流畅度；
   - **探针 3**：验证 `cx.Capture` + `mobile.SavePhoto` 在 App 和微信小程序里能否稳定生成并保存就医长图；顺便确认录音接口（为 V1.1 探路）。
3. **决策闸门**：
   - 若以上 3 个探针均顺利跑通且 `docs/roadmap.md` 无核心阻塞 -> **果断选用 NSGo（Go 全栈）**；
   - 若微信小程序端包体积、输入法或长图/录音存在早期缺失阻塞 -> 退回 **Uni-app (Vue3+TS)** 或 **Flutter(App) + 独立小程序**，后端仍可沿用你熟悉的 **Go (Gin + Postgres)**！
