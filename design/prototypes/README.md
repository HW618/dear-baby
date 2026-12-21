# 「亲亲宝贝」产品原型

基于 [PRD](../../docs/PRD.md)、[V1.4 设计契约](../../docs/superpowers/specs/2026-12-20-v1.4-navigation-media-performance-design.md) 与 [ARCHITECTURE.md](../../docs/ARCHITECTURE.md) 产出的高保真、可点击原型，使用 OpenDesign 生成。设计契约入口与同步规则见 [`docs/design/README.md`](../../docs/design/README.md)。

## 入口

| 原型 | 入口文件 | 说明 |
| :--- | :--- | :--- |
| 原型总览 | [`index.html`](index.html) | V1.0 基础原型与官网的导航页与设计语言说明 |
| 移动端 V1.4 导航与媒体体验 | [`mobile-v14/index.html`](mobile-v14/index.html) | 宝宝养成回今天/整页滑切日期、相册 PageView 大图、缩略图/原图、缩放与沉浸模式、视频时长与蜂窝提醒、保存到系统相册、分区缓存治理；设计说明见 [`mobile-v14/DESIGN.md`](mobile-v14/DESIGN.md) |
| 移动端 V1.3 私有化部署与相册导入 | [`mobile-v13/index.html`](mobile-v13/index.html) | 首次连接服务器、上传中心、图片 + 视频混合导入、Range 播放与设置扩展；设计说明见 [`mobile-v13/DESIGN.md`](mobile-v13/DESIGN.md) |
| 移动端 App | [`mobile/index.html`](mobile/index.html) | Android 优先，412×915 手机外框，桌面居中展示 |
| 移动端 V1.2 记录增强与成长中心 | [`mobile-v12/index.html`](mobile-v12/index.html) | 语音快记与语音模型选择、拍照后直接存相册并可编辑、健康半屏入口面板（体温 / 吃药 / 皮肤 / 生病 / 成长 / 疫苗）、提醒轮播、相册批量删除、成长中心（里程碑 / 测量曲线 / 相册 + FAB）；设计说明见 [`mobile-v12/DESIGN.md`](mobile-v12/DESIGN.md)，V1.0 原型保持不变 |
| 管理后台 V1.3 | [`admin-v13/index.html`](admin-v13/index.html) | 私有化部署 6 步向导、服务健康、后端设置、备份与系统设置；设计说明见 [`admin-v13/DESIGN.md`](admin-v13/DESIGN.md) |
| 网页管理后台 | [`admin/index.html`](admin/index.html) | 桌面端，1440 宽优先，兼容 1280 |
| 公网产品官网 | [`site/index.html`](site/index.html) | 面向访客的单功能聚焦官网：一屏一个功能，下滑切换下一项 |

直接双击 `index.html` 即可在浏览器中打开，无需安装依赖或启动服务。各版本原型均为单文件 HTML（内嵌 CSS/JS），图表用内联 SVG 绘制。关键界面截图见 [`screenshots/`](screenshots/)。

## 设计契约与同步

- **唯一编辑源**：外部 OpenDesign 工程 `dear-baby-prototypes/mobile-v14` 与 `dear-baby-prototypes/admin-v13`。
- **仓库副本**：`design/prototypes/mobile-v14/` 与 `design/prototypes/admin-v13/`，只做覆盖式交付，不在此目录直接迭代。
- **同步**：`make design-sync` 从 OpenDesign 覆盖当前 `index.html`、`DESIGN.md` 与对应截图；源工程可访问时同时刷新 `mobile-v13/` 与 `mobile-v12/` 历史副本。
- **校验**：`make design-check` 校验设计契约、关键交互、截图与副本一致性。
- **变更顺序**：版本设计契约 → 对应 `DESIGN.md` → OpenDesign 原型 → `make design-sync` → 截图 → `make design-check` → App 实现。

## 设计语言

- 底色：奶油米白 `#FDF4E8`，卡片 `#FFFDF9`
- 主色：暖陶土珊瑚 `#E9895B`，深棕文字 `#3E2C23`
- 语义色：鼠尾草绿 `#9CB380`（睡眠/健康）、暖黄 `#F6C667`（提示）、雾蓝 `#A9C4D4`（尿布/水）
- 大圆角 18–28px、柔和低对比阴影、轻微纸感；中文使用 PingFang SC / Noto Sans SC
- 移动端触控热区 ≥ 48dp，主操作位于屏幕下半区，长辈大字模式会实时放大字号与热区

## 覆盖范围

移动端：登录/建家（身份输入 + 7 个预设，含月嫂；开放注册时显示「创建新家庭」，支持自定义 6–20 位家庭 ID 与冲突推荐）、聚焦首页（日历图标 + **条件通知栈（叠放卡片 + 序号 / 指示点，默认 5 秒轮播，逐条关闭后自动顺延）** + 4 个放大状态卡 + 紧凑喂养/睡眠双卡 + 时间轴 + 三个主快捷按钮 + 左滑扩展项 + **底部拍照记录（保存到相册 / 编辑 / 重拍 / 取消）**）、4 个状态专项页（奶量/嘘嘘/便便/睡眠）、历史日期与补录（一个快捷按钮宽的「回到今天」）、上次喂养/上次睡眠抽屉、喂养（亲喂计时 + 2.5D 奶瓶 + 左侧数字与瓶内刻度线 + 最近三次右列 + 键盘输入 + 10ml/5ml 步进 + 时间快捷 `现在/-5/-10/-15/-20/-30/自定义`）、尿布（色卡与异常提示）、家庭同步睡眠（睡着后快捷区「醒了」+ <5 分钟提示）、疫苗日历与疫苗详情（接种前/后注意事项 + 每种疫苗专属提醒）、全家共用自定义标签、日常状况（皮肤支持 20 字自定义）、宝宝头像上传（拍照/相册 + 512×512 居中裁剪 + 恢复默认）、我的家、成员与权限（自定义身份/月嫂）、健康数据导出（新增体重/身高双趋势图与独立范围）、个性化设置（大字/夜间/单位/记录偏好/快捷区动作）、**成长中心（默认里程碑；单击编辑、长按管理；测量曲线首屏图表；宝贝相册批量删除）**、**健康快捷入口 → 半屏入口面板（体温 / 吃药 / 皮肤 / 生病 / 成长 / 疫苗）→ 对应记录或测量 Sheet（身高 + 体重、kg/斤本地切换、可选头围）→ 首页统一时间轴 → 完整生长曲线**。

网页端（管理后台）：登录、平台概览（业务 KPI + 服务健康条）、服务状态、数据库、对象存储、邮件与短信、家庭管理与详情抽屉（含账号救援）、注册与准入、注册邀请、管理员账号与角色矩阵、疫苗库维护、反馈处理、成员邀请监控、操作日志（模块 / 风险筛选）、系统设置与邀请 H5 预览、**动态管理路径（默认 `/admin`，旧路径立即 404，`ADMIN_PATH` 仅初始化）**。

公网官网：品牌首屏与真实 App 首页截图、顶部「使用说明 / 下载」快捷按钮、产品介绍、**单功能纵向聚焦流（一屏仅展示一个功能，滚动吸附到下一项，每项配真实 App 截图）**、三步使用说明、App 下载地址与二维码、家庭隐私承诺、常见问题、开放注册状态切换、创建家庭与邀请码弹窗。**页面不展示管理端入口。**

管理后台 v3.0 关键交互：开放注册开关（关闭时移动端提示「当前仅限邀请注册，请联系客服」并隐藏创建家庭）、注册验证（邮箱 / 短信）独立开关（默认关闭，测试环境可不配置发信通道）、注册邀请（链接 + 口令，24h/72h/7d/自定义有效期，1–20 次生效次数，延期 / 撤销 / 兑换记录）、家庭超管密码重置（16 位随机临时密码 + 24h 一次性链接，重置即踢下线、登录强制改密）、数据库与对象存储受控修改（重新认证 + 原因 + 二次确认 + 测试连接、保存后标记待重启）、管理员账号与角色（平台超管 / 运维 / 客服，预留免费 / 付费套餐）、操作日志按模块与风险等级筛选导出。

## 原型边界

- 数据仅保存在内存中，刷新页面即恢复演示数据。
- 邀请链接、注册邀请、导出、批量导入、打开 App、复制口令、发送重置邮件、测试连接、重启、清理缓存、强制下线等均为前端模拟，不连接后端、不产生真实文件或消息。
- 后台密码、Token 与访问密钥一律脱敏展示，原型中不出现真实凭据。
- 页面右上角的「原型导航」仅用于快速浏览屏幕，不属于产品界面；其中的宝宝月龄与睡眠状态开关仅用于演示 6 个月前后辅食入口和两种睡眠卡片。
- 「原型导航」中的注册入口开关用于演示开放注册 / 仅限邀请两种家长端表现；官网首屏的「开放 / 仅邀请」开关同理。
- 过去日期支持补录，保存时会二次确认；补录记录单独归档，不计入今天。
- 条件通知栈的「本次关闭」仅更新当前页面内的演示状态，不写服务端；刷新后恢复初始两条通知。「7天内不再提醒」使用浏览器本地静默时间戳。
- 登录身份、快捷区配置、自定义标签保存在本地状态；原型记录人固定为「妈妈」，只读权限未真正拦截记录操作。
- 官网的 App 下载、二维码、创建家庭与邀请码校验均为前端模拟，不连接后端；管理路径修改只更新原型状态，不产生真实路由。
- 源工程位于 OpenDesign 项目 `dear-baby-prototypes`，可继续在其中迭代；本目录为交付副本。

## 新增截图

| 截图 | 内容 |
| :--- | :--- |
| [`screenshots/mobile-v14-history-date.png`](screenshots/mobile-v14-history-date.png) | 宝宝养成历史日期指示条与返回今天入口 |
| [`screenshots/mobile-v14-album-video.png`](screenshots/mobile-v14-album-video.png) | 相册视频封面与 `m:ss` 时长角标 |
| [`screenshots/mobile-v14-album-lightbox.png`](screenshots/mobile-v14-album-lightbox.png) | 大图预览、预览图角标与按需查看原图 |
| [`screenshots/mobile-v14-cellular-video.png`](screenshots/mobile-v14-cellular-video.png) | 蜂窝网络播放视频前的流量确认 |
| [`screenshots/mobile-v14-save-permission.png`](screenshots/mobile-v14-save-permission.png) | 保存系统相册时的权限被拒引导与重试 |
| [`screenshots/mobile-v14-storage-cache.png`](screenshots/mobile-v14-storage-cache.png) | 设置页存储与缓存分区、上限与清理入口 |
| [`screenshots/mobile-notification-stack.png`](screenshots/mobile-notification-stack.png) | 首页条件通知栈与「还有 1 条」叠放层级 |
| [`screenshots/mobile-growth-quick.png`](screenshots/mobile-growth-quick.png) | 首页左滑快捷条中的「成长」入口 |
| [`screenshots/mobile-growth-sheet.png`](screenshots/mobile-growth-sheet.png) | 成长测量 Sheet：身高、体重、kg/斤与头围 |
| [`screenshots/mobile-growth-curve.png`](screenshots/mobile-growth-curve.png) | 体重与身高双趋势曲线 |
| [`screenshots/mobile-report-trends.png`](screenshots/mobile-report-trends.png) | 健康报告中的生长趋势 |
| [`screenshots/mobile-register-open.png`](screenshots/mobile-register-open.png) | 开放注册时的创建家庭入口 |
| [`screenshots/mobile-family-id-conflict.png`](screenshots/mobile-family-id-conflict.png) | 自定义家庭 ID 冲突与推荐 |
| [`screenshots/admin-site-path.png`](screenshots/admin-site-path.png) | 系统设置中的动态管理路径 |
| [`screenshots/site-home.png`](screenshots/site-home.png) | 公网产品官网首屏 |
| [`screenshots/site-focus-feature.png`](screenshots/site-focus-feature.png) | 单功能聚焦卡：一屏仅展示一个功能 |
| [`screenshots/site-focus-feature-mobile.png`](screenshots/site-focus-feature-mobile.png) | 移动端单功能聚焦与「继续下滑」提示 |
| [`screenshots/site-focus-flow.png`](screenshots/site-focus-flow.png) | 六个单功能聚焦屏的完整长图 |
