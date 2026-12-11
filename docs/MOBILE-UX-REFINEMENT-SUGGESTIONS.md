# 亲亲宝贝移动端 UX 优化、Bug 修复与缓存架构修改建议

> **对应分支**：`feat/mobile-ux-refinement`（基于 `dev`）  
> **同步原型**：[design/prototypes/mobile/index.html](../design/prototypes/mobile/index.html)  
> **适用范围**：Flutter 客户端（`app/`）后续开发改造与对应文档修订（本文档依据已确认的 Grill-Me 产品与架构决策编写，服务端契约暂无需强制破坏性变更）

---

## 一、已对齐的产品决策总览

| 编号 | 主题 | 已确认决策 | 原型状态 |
| :--- | :--- | :--- | :--- |
| **需求 1** | 历史日期底部聚焦态 | 切换至历史日期后，隐藏底部「快捷入口 + 随手记」，底部并排展示两个虚浮按钮：`回到今天`（左，实心珊瑚主按钮）与 `＋ 添加记录`（右，浅底描边次按钮）；点击 `添加记录` **原位平滑展开**快捷入口与随手记（带「收起记录」状态，展开不弹键盘）；**只读成员**仅展示居中的 `回到今天`、隐藏 `添加记录`。 | 已更新 |
| **需求 2** | 禁止主动弹出输入法 | 仅用户明确点击输入框（或**点击奶量数字**弹出输入数字小窗）时自动弹键盘；其余表单展开、标签切换、弹窗关闭返回首页均不主动抢焦点，防止遮挡视线。 | 已更新 |
| **需求 3** | 首页日历增加「今天」 | 日历弹窗底部操作栏采用三等分居中布局：`取消`（左）、`今天`（**居中显示**）、`查看`（右）。点 `今天` **仅将月历翻回本月并高亮选中今天**（方便继续查看或调整），点 `查看` 才真正切换首页并关闭弹窗。 | 已更新 |
| **Bug 1** | 生成邀请链接返回黑屏 | 排查定位根因（主复现路径为 `我的家 → 邀请家人一起记录`，同时覆盖 `成员与权限` 弹窗上下文问题），给出弹窗上下文隔离、根路由防误退保护与在线邀请收敛方案。 | 客户端专项 |
| **Bug 2** | 补录喂养奶瓶拖动 & 比例 | 原因定位为手势竞技场冲突与瓶身绘制过窄（45px×166px）。建议瓶身调粗为圆润比例、改为垂直拖拽锁定外层滚动并支持点击刻度快速定位。 | 已更新 |
| **优化 1** | 客户端本地缓存机制 | 采用 4 层缓存：头像按去签名后的稳定 `objectKey` 路径落盘（无需改服务端即可去重拉）；已查看过的所有历史日期均持久化缓存；**退出登录时彻底清理所有家庭业务缓存且不保留本机 UI 偏好**。 | 架构建议 |

---

## 二、客户端代码修改建议（逐项对应文件与位置）

### 1. 需求 1：历史日期聚焦与「添加记录」原位展开

**目标文件**：[app/lib/features/home/home_page.dart](../app/lib/features/home/home_page.dart)

- **现状位置**：`_HomePageState`（约第 35–66 行）与 `_bottomArea`（第 1044–1127 行）。目前 `!store.selectedDateIsToday` 时仅在快捷条上方叠放居中的 `回到今天`，下方的 `ListView` 快捷区与 `_composer` 依然常驻。
- **修改建议**：
  1. 在 `_HomePageState` 新增状态：`bool _historyRecorderExpanded = false;`
  2. 在切换日期时（`store.selectDate` / `store.goToToday` 或监听 `store.selectedDate` 变化）自动复位 `_historyRecorderExpanded = false` 并收起键盘（`FocusManager.instance.primaryFocus?.unfocus()`）。
  3. 改造 `_bottomArea`（第 1044 行起）：
     - 当 `store.selectedDateIsToday == true`：保持现有「快捷入口栏 + 随手记」常驻布局。
     - 当 `!store.selectedDateIsToday`：
       - **虚浮按钮行**（`Padding` 包裹 `Row`）：
         - 左侧：`回到今天`（`FilledButton.icon`，`height: 50`，实心 `palette.coral` 背景白字，带 `Icons.chevron_left_rounded`）；
         - 若 `store.canRecord` 为 `true`：右侧紧跟 `添加记录` / `收起记录`（`OutlinedButton.icon` 或浅底描边卡片按钮，`height: 50`，`palette.card` 背景、`palette.coral` 描边，展开态切为 `palette.coralSoft` + 关闭图标）；
         - 若 `!store.canRecord`（只读成员）：隐藏 `添加记录`，`回到今天` 居中显示（宽度与单个快捷按钮一致）。
       - **记录输入区域**：使用 `AnimatedSize` / `AnimatedSwitcher` 受控显隐：仅当 `_historyRecorderExpanded && store.canRecord` 时才渲染快捷入口栏与 `_composer`。
       - **点击展开时不弹键盘**：点击 `添加记录` 仅 `setState(() => _historyRecorderExpanded = true)`，**绝不调用 `_noteFocus.requestFocus()`**。
       - 补录随手记发送成功（`_sendComposer` 第 1796 行之后）后，除 `_composerExpanded = false` 外，同步将 `_historyRecorderExpanded = false` 收起底部区域。

---

### 2. 需求 2：禁止默认/被动弹出输入法

**排查发现的 3 处显式抢焦点代码 + 1 处焦点回弹隐患**：

1. **[app/lib/features/home/home_page.dart:1535-1539](../app/lib/features/home/home_page.dart#L1535-L1539)**：
   - 现状：点击 `随手记 ▾` 标签胶囊时触发了 `if (_composerExpanded) _noteFocus.requestFocus();`。
   - 建议：**删除该行 `_noteFocus.requestFocus()`**；展开标签栏和快捷值（如选 `体温` 再点 `37.0`）不应弹键盘遮挡页面，只有用户点击右侧 `TextField` 时系统才自然弹出键盘。
2. **[app/lib/features/care/daily_sheet.dart:425-428](../app/lib/features/care/daily_sheet.dart#L425-L428)**：
   - 现状：皮肤状态点击 `＋自定义` 展开内联输入框时设置了 `autofocus: true`。
   - 建议：**移除 `autofocus: true`**，让用户看清提示「仅属于当前记录，不进入全家标签池」后点击输入框再输入。
3. **[app/lib/core/widgets/common.dart:691-721](../app/lib/core/widgets/common.dart#L691-L721)**（`showTextInputDialog`）：
   - 现状：函数签名默认为 `bool autofocus = true`，导致所有单字段输入弹窗（如 [home_page.dart:1666](../app/lib/features/home/home_page.dart#L1666) 新增自定义标签）一打开就自动弹键盘。
   - 建议：
     - 将 `showTextInputDialog` 默认参数改为 `bool autofocus = false`；
     - **保留例外**（依 Q2.1 决策 B）：在 [feeding_sheet.dart:728](../app/lib/features/care/feeding_sheet.dart#L728) `_editAmount()`（用户明确点击奶瓶旁大数字准备输 ml/oz 数值）处，显式传入 `autofocus: true`。
4. **全局焦点回收**：
   - 在 `showAppSheet`（[common.dart:618](../app/lib/core/widgets/common.dart#L618)）打开前与关闭后、`HomeShell` 切换 Tab 时、以及切换日期时调用 `FocusManager.instance.primaryFocus?.unfocus()`，避免关闭弹窗或切页后 Flutter 自动将焦点还原给之前的 `TextField` 导致键盘回弹。

---

### 3. 需求 3：首页日历底部居中增加「今天」按钮

**目标文件**：[app/lib/features/home/home_page.dart:229-240](../app/lib/features/home/home_page.dart#L229-L240)（`_pickDate`）

- **现状根因**：当前使用 Flutter 原生 `showDatePicker(...)`，Material 组件仅支持 `cancelText` 与 `confirmText` 两个动作按钮，无法在底部居中放入「今天」按钮。
- **修改建议**：
  - 使用项目统一的暖奶油风格自定义月历弹窗（基于 `showAppSheet` + `SheetFrame` 或自定义 `Dialog` 内嵌 `CalendarDatePicker` / 自绘 7 列月历网格，与原型 [index.html](../design/prototypes/mobile/index.html) `openMonthSheet` 一致）：
    - 限制可选范围：`firstDate = dateOnly(store.baby.birthday)`，`lastDate = dateOnly(DateTime.now())`。
    - 弹窗内部维护临时态 `DateTime pendingDate`（初始值为 `store.selectedDate`）与当前显示月份 `DateTime displayMonth`。
    - 底部操作栏采用三列等分布局（或对称布局）：左侧为 `取消`（`TextButton`），**正中间居中放置 `今天`（次按钮/浅珊瑚胶囊）**，右侧为 `查看`（`FilledButton`）。
    - **交互语义（已对齐 Q3.1 方案 B）**：
      - 点击日历某天：仅更新 `pendingDate` 并高亮选中，不立即关闭；
      - 点击居中 **`今天`**：将 `displayMonth` 切回本月、`pendingDate = dateOnly(DateTime.now())` 并重绘高亮今天（**不关闭弹窗**，方便用户在今天基础上确认或再选相邻日期）；
      - 点击 **`取消`**：直接关闭弹窗；
      - 点击 **`查看`**：调用 `store.selectDate(pendingDate)` 并关闭弹窗。

---

### 4. Bug 1：生成邀请链接后，返回黑屏且系统返回键无效

**排查与根因分析**（对应路径 3 `我的家 → 邀请家人一起记录` 及成员邀请相关链路）：

1. **Modal / Sheet 上下文与多 pop 风险（高危黑屏根因）**：
   - 在 [common.dart:586](../app/lib/core/widgets/common.dart#L586)（`SheetFrame`）和多个页面（[family_page.dart:280](../app/lib/features/family/family_page.dart#L280)、[members_page.dart:365](../app/lib/features/family/members_page.dart#L365)、[home_page.dart:1858](../app/lib/features/home/home_page.dart#L1858)）中，弹窗动作回调频繁直接捕获**外层页面 `context`** 调用 `Navigator.of(context).pop()`。
   - 一旦出现快速连点、动画未结束点击或异步回调竞态导致多执行一次 `pop()`，就会把根路由 `HomeShell` 从 `MaterialApp` 的 `Navigator` 栈顶弹出——Flutter 路由栈变空后会**立即渲染纯黑屏，且 `canPop == false` 导致物理返回键/侧滑完全失效**。
2. **`_AddMemberSheet` 弹窗生命周期隐患**：
   - [members_page.dart:721-723](../app/lib/features/family/members_page.dart#L721-L723) 在 BottomSheet 内部 `Navigator.of(context).pop()` 后，立即拿同一个正在销毁的 `context` 调用 `showDialog`（`_showCreated`），在部分系统/动画时序下会导致弹窗挂载或路由状态异常。
3. **`FamilyPage._showInvite` 残留演示版逻辑**：
   - [family_page.dart:277-347](../app/lib/features/family/family_page.dart#L277-L347) 当前仍使用硬编码本地口令 `QB-...` 和「演示版不会真正发出邀请」文案，既未走在线邀请接口，也与 [members_page.dart:363](../app/lib/features/family/members_page.dart#L363) 割裂。

- **修复建议**：
  1. **根路由防黑屏守卫**（[app/lib/features/home/home_shell.dart](../app/lib/features/home/home_shell.dart)）：
     - 在 `HomeShell` 外层增加 `PopScope`（或确认所有 `Navigator.of(context).pop()` 前仅用弹窗自身的 `sheetContext` / `dialogContext`，禁止在根页面调用无保护的 `pop()`）。
     - 在 `showAppSheet`（[common.dart:618](../app/lib/core/widgets/common.dart#L618)）中建议提供统一关闭辅助或要求回调使用 `sheetContext` + `ModalRoute.of(sheetContext)?.isCurrent == true` 判断，防止二次 pop 击穿到下层页面或根路由。
  2. **清理 `FamilyPage._showInvite`（[family_page.dart:277](../app/lib/features/family/family_page.dart#L277)）**：
     - 在在线模式（`store.isOnlineMode`）下，点击「邀请家人一起记录」应引导/展示可签发一次性链接的未停用非本人成员列表，直接调用 `store.issueMemberInviteLink(member.id)` 签发真实链接与口令（若暂无可邀请成员，引导跳转 `MembersPage` 新增成员）；不再弹出硬编码 `QB-...` 演示占位。
  3. **修复 `MembersPage` 创建后弹窗生命周期（[members_page.dart:579-584, 720-723](../app/lib/features/family/members_page.dart#L720-L723)）**：
     - `_AddMemberSheetState._save()` 改为 `Navigator.of(context).pop(member)` 把创建好的 `FamilyMember` 返回给 `_showAddMember`；
     - 由外层 `MembersPage` 在 `await showAppSheet<FamilyMember>(...)` 返回非空且 `context.mounted` 后再调用 `_showCreated(...)`。
  4. **统一在线模式「生成一次性登录链接」反馈**（[members_page.dart:363-379](../app/lib/features/family/members_page.dart#L363-L379)）：
     - 生成链接期间增加防重复点击 loading 保护；关闭 BottomSheet 时使用 `sheetContext` 并确保仅 pop 当前 Sheet 路由；成功后除复制剪贴板外，建议用弹窗/卡片展示一次性链接与 6 位口令（方便管理员核对或再次复制），弹窗关闭用 `dialogContext`。

---

### 5. Bug 2：`补录喂养` 无法拖动奶瓶（拖动变整页滑动）& 奶瓶偏细长

**目标文件**：[app/lib/features/care/feeding_sheet.dart](../app/lib/features/care/feeding_sheet.dart) 与 [app/lib/core/widgets/common.dart:597-602](../app/lib/core/widgets/common.dart#L597-L602)

- **现状根因**：
  1. `SheetFrame` 内容区由 `SingleChildScrollView` 包裹（`common.dart:598`），而奶瓶 `GestureDetector`（`feeding_sheet.dart:500-509`）使用了 `onPanStart / onPanUpdate`（全向平移识别器）。在手势竞技场中，全向识别器会被外层垂直 `Scrollable` 抢占，导致竖向拖动奶瓶时整个 BottomSheet 内容区跟着上下滚动、奶量不动。
  2. 奶瓶整体容器高 `224` 宽 `98`（`feeding_sheet.dart:464, 497`），且 `_BottlePainter`（`feeding_sheet.dart:1090`）中写死了 `bodyWidth = size.width * 0.46`（即实际瓶身仅 `45px` 宽 × `165.8px` 高，高宽比高达 `3.68:1`，视觉过于细长）。
- **修改建议**：
  1. **加粗奶瓶比例**（[feeding_sheet.dart:464-511, 1086-1198](../app/lib/features/care/feeding_sheet.dart#L464-L511)）：
     - 将 `bottleHeight` 调整为 `200.0`，奶瓶容器宽 `120.0`；
     - `_BottlePainter` 中 `bodyWidth` 从 `size.width * 0.46` 提升为 **`size.width * 0.78`**（约 `93.6px` 宽 × `148px` 瓶身高，圆润饱满的奶瓶比例），同步微调瓶盖（`bodyWidth * 0.50`）、瓶颈（`bodyWidth * 0.64`）、奶嘴与内部刻度线长度，使视觉比例与更新后的原型一致。
     - 注意校验小屏（如 `360dp` 宽）下左侧刻度 `40` + 奶瓶 `120` + 间距 `8` + 右侧控制区（`34` 步进按钮 + 居中数值 + `34` 步进按钮）的横向余量，确保右侧大数字与「最近三次」胶囊不溢出。
  2. **彻底解决拖动抢手势冲突**：
     - 给 `SheetFrame`（[common.dart:516](../app/lib/core/widgets/common.dart#L516)）新增可选参数 `ScrollPhysics? scrollPhysics`（默认 `null`）；
     - `FeedingSheet` 在 `_draggingBottle == true` 时给 `SheetFrame` 传入 `scrollPhysics: const NeverScrollableScrollPhysics()`；
     - 奶瓶区域改用 **`onVerticalDragStart` / `onVerticalDragUpdate` / `onVerticalDragEnd` / `onVerticalDragCancel`**（垂直拖拽识别器在手势竞技场优先响应），并同时绑定 **`onTapDown`** 支持直接点击瓶身任意刻度高度快速定位奶量。

---

## 三、架构师联合建议：客户端本地缓存体系重构

### 1. 现状诊断（为什么现在头像每次刷新都重拉？）

1. **头像缓存失效根因**：
   - 服务端 [baby_service.go:158](../server/internal/service/baby_service.go#L158) 每次上传头像会生成含新 UUID 的 `objectKey`（`families/{familyId}/babies/{babyId}/avatar-{uuid}.{ext}`），但每次客户端调 `GET /api/v1/family` 获取宝宝档案时，服务端都会实时签发一张**带新时间戳/签名的 S3/MinIO 预签名 URL**（`avatar_url` 的 query 参数每次不同）。
   - 客户端 [BabyAvatar（common.dart:28）](../app/lib/core/widgets/common.dart#L28) 直接使用 Flutter 原生 `Image.network(avatarPath)`，Flutter `ImageCache` 以**完整 URL 字符串**为 Key，导致每次刷新都会被判定为新图片重新发起下载并闪烁。
2. **全量单 Key JSON 瓶颈与历史日期丢失**：
   - 目前 [app_store.dart:17](../app/lib/core/data/app_store.dart#L17) 用 `SharedPreferences` 单 Key（`dear_baby_state_v1`）序列化全量快照（含全部 `records`），记录数达到数千条后每次 `save()` 都会全量 `jsonEncode` 阻塞主线程。
   - `_hydratedDates`（`app_store.dart:39`）仅存放在内存中，App 重启后历史已拉取日期集合丢失。
   - [pubspec.yaml](../app/pubspec.yaml) 尚未引入 `path_provider`（文件目录落盘）或 `sqflite`（结构化存储）。

### 2. 四层本地缓存架构设计（已对齐 Q6.1）

| 层级 | 缓存对象 | 存储介质与 Cache Key | 读取与失效/更新策略 |
| :--- | :--- | :--- | :--- |
| **L1：媒体文件盘缓存** | 宝宝头像（512×512 PNG）（及后续 V1.1 相册/导出图） | `path_provider` `ApplicationSupportDirectory/media_cache/`；<br>以 **`Uri.parse(avatarUrl).path`（去掉签名 query 的稳定对象路径）做 SHA-1/安全文件名** 作为 Cache Key（无需修改服务端接口） | 1. 渲染 `BabyAvatar` 先查本地缓存映射表（`babyId -> {cacheKey, localPath}`），存在则直接 `Image.file`，**零网络请求、零闪烁**；<br>2. 仅当服务端 `avatar_url` 的 `Uri.path` 变化（家人上传了新头像），才使用预签名 URL 下载新图落盘并清理旧图文件；<br>3. 本机上传新头像成功后，直接把本地刚裁剪的 512×512 文件写入缓存目录并绑定当前 `Uri.path`，连刚上传后那次刷新也无需回源；<br>4. 若服务端返回 `avatar_url == null`，删除本地头像缓存文件并回退橙子默认插画。<br>*（可选增强：后续服务端 `BabyProfile` 可补充只读字段 `avatar_object_id`，语义更直观，当前 `Uri.path` 方案可即刻生效。）* |
| **L2：低频元数据** | `family`、`baby`、`members`、`custom_tags`、`vaccines`（0~6 岁目录+接种态）、`registration_policy` | 结构化本地存储（轻量阶段可拆分为独立持久化文件或 SQLite 表，不再与 `records` 混写） | 启动先加载本地快照秒开首页；随后异步执行 `refreshFromServer()` 增量校对与替换。其中 0~6 岁标准疫苗模板几乎静态，可按家庭接种记录增量覆盖。 |
| **L3：高频护理记录与历史日期** | `care_records`、同步游标 `(since, since_id)`、**所有已查看过的历史日期集合** | 推荐演进至 `sqflite`（按 `id` 主键、`at` / `end_at` / `updated_at` 建索引，并新增 `hydrated_dates(baby_id, date_key)` 表）；<br>若短期快速迭代，也可先用 `path_provider` 按月份分片 JSON 文件（`records_YYYY_MM.json`）+ 持久化 `hydrated_dates` | 1. 增量同步 `/sync` 返回的新增/修改/墓碑删除记录直接按 `id` Upsert/Delete，无需全量重写所有历史；<br>2. 用户切到某历史日期时，若 `hydrated_dates` 已命中则先秒出本地数据，并在后台/手动下拉时按需补拉校验；所有已查看过的历史日期冷启动后仍保留离线可查；<br>3. 离线队列 `OfflineMutation` 保持强持久化，联网按序重放。 |
| **L4：不落盘/严控态与登出全清** | 一次性邀请链接/口令、临时密码、验证码、`active_sleep` | 仅内存临时展示（敏感凭证禁止落盘）；`active_sleep` 本地仅做启动瞬间兜底，以服务端最新态为准 | **退出登录 / 会话失效全清规则（已对齐 Q6.1）**：<br>调用 `logout()`（[app_store.dart:433](../app/lib/core/data/app_store.dart#L433)）或 `_handleSessionExpired()`（[app_store.dart:145](../app/lib/core/data/app_store.dart#L145)）时：<br>1. 清除 JWT Token、AuthMeta、SyncCursor、离线队列、CustomTagIds；<br>2. 清除 L1 头像本地缓存目录及映射、L2 家庭/宝宝/成员/疫苗缓存、L3 全量护理记录与 `hydrated_dates`；<br>3. **同时重置/清除本机 UI 偏好**（`AppSettings`：大字模式、夜间护眼、单位 `ml/oz` 与 `℃/℉`、快捷区排序、喂养偏好、横幅静默、提示已读标记全部恢复默认值）。 |

> **工程协作提示（给后续改 `app/` 的提示）**：  
> - `pubspec.yaml` 建议至少新增 `path_provider`（用于 L1 头像文件落盘与 L3 分片存储）；若决定直接上 `sqflite` 也符合 [app/AGENTS.md](../app/AGENTS.md) 原定技术路线。  
> - **规则对齐提醒**：当前 [app/AGENTS.md](../app/AGENTS.md) 第 3.2 节与 [AGENTS.md](../AGENTS.md) 第 5.7 节将大字/夜间/单位等归为「本机独立存储」，本次已确认**退出登录时不保留本机 UI 偏好**（即随退出一起清空复位），后续在客户端 PC 实现 `logout()` 时需同步更新 [app/AGENTS.md](../app/AGENTS.md) 的对应说明，避免后续开发误留偏好。

---

## 四、后续客户端自检与验收清单

客户端 PC 按上述建议完成修改后，按仓库规范执行：
1. `cd app && flutter analyze`（确保零 error / 零新增 warning）；
2. `cd app && flutter test`（补充覆盖：**头像路径缓存 Key 解析与失效**、**奶瓶拖动/步进与单测**、**历史日期收起/展开态**、**退出登录全清偏好与业务缓存**）；
3. 真机/模拟器重点手测：
   - 切换历史日期 → 确认底部仅剩 `回到今天` + `添加记录`，无键盘弹出；点 `添加记录` 展开快捷区与随手记，仍无键盘弹出；点输入框才弹键盘；
   - 日历弹窗 → 翻到前几个月后点最左侧 `今天`，确认跳回本月且高亮今天、弹窗不关闭，再点 `查看` 回到今天；
   - `我的家 → 邀请家人一起记录` 及 `成员与权限 → 生成一次性登录链接 / 新增成员` → 生成并复制后点页面左上角 `<` 与手机系统返回键，确认逐层正常返回、无黑屏；
   - `补录喂养` → 奶瓶形态圆润饱满，上下拖动奶瓶实时调节 `ml` 且外层弹窗不跟随上下滑动；
   - 宝宝有头像时多次下拉刷新 / 重启 App → 抓包或日志确认未重复下载同一 `objectKey` 的头像文件，且切换头像或退出登录后旧头像缓存被正确清理。
