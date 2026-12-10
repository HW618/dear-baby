# app/AGENTS.md — Flutter 客户端开发与联调规范

> 本文件是对根目录 [AGENTS.md](../AGENTS.md) 的客户端专项补充，在客户端研发 PC 上开发 `app/` 时必须遵守。

---

## 1. 目录与模块职责

遵循 [docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md) 与 [docs/FLUTTER-GO-FEASIBILITY.md](../docs/FLUTTER-GO-FEASIBILITY.md)：

```text
app/lib/
├── core/
│   ├── config/      # AppConfig（--dart-define=API_BASE_URL，禁止硬编码服务器地址）
│   ├── network/     # Dio 拦截器：Bearer JWT、Refresh 续期、If-Match、409/412/429 处理
│   ├── storage/     # SecureStorage（Token）+ SQLite 离线队列 + SharedPreferences（本机偏好）
│   └── theme/       # 暖奶油主题（#FDF4E8 / #E9895B / #3E2C23）、长辈大字倍率、夜间护眼
├── features/
│   ├── auth/        # 准入策略检测、邮箱建家、家庭ID+7预设/自定义身份登录、链接口令粘贴
│   ├── care/        # 聚焦首页 7 层、4 状态专项页、2.5D 奶瓶滑块、尿布色卡、同步睡眠、随手记
│   ├── vaccine/     # 0~6 岁疫苗日历、接种前后注意事项抽屉、自定义疫苗与跳过管理
│   └── family/      # 我的家、宝宝档案（512×512 头像裁剪）、成员与权限、就医高清长图导出
└── generated/       # 由 ../api/openapi.yaml 生成的 Dart Models & API Client
```

**生成物禁止手改**：`app/lib/generated/` 下的任何文件均应通过 OpenAPI 代码生成覆盖更新；如需扩展方法，请在 `core/network/` 或 feature repository 中封装。

---

## 2. 离线队列、幂等与同步规范

1. **本地优先上屏**：新建护理记录（喂养 / 尿布 / 睡眠补录 / 日常状况）时，客户端先生成 **UUID v4/v7** 作为 `id`，写入本地 SQLite 离线队列并立即渲染 UI，联网后幂等提交至服务端。
2. **5 分钟防重闭环**：收到 `409` 且 `code == "DUPLICATE_WITHIN_5_MINUTES"` 时，展示文案 *“X 分钟前【成员名】刚记录过一次 XX，是否仍要保存？”*；仅当用户确认后携带 `force: true` 重试。
3. **并发编辑与 `If-Match`**：编辑现有记录/宝宝档案/成员时附带 `version`（`If-Match`）；收到 `412 Precondition Failed` 时提示数据已被家人更新并拉取最新状态，禁止静默强制覆盖。
4. **增量同步与墓碑**：回前台、切换日期或下拉刷新时携带 `(since, since_id)` 调用 `/sync`，对返回列表中 `is_deleted == true` 的记录从本地缓存移除。
5. **亲喂 vs 睡眠计时边界**：
   - **母乳亲喂计时**：仅在发起人手机本地按时间戳计算（防切后台丢失），由记录者自由选择先喂哪一侧（无「推荐先喂」），支持本机设置「单边最长时长」（默认 15 分钟，可关闭或自定义 1–60 分钟）到时弹窗提醒但不自动暂停，点保存后才上传服务端；
   - **睡眠实时计时**：全家庭服务端同步（`sleep/start` -> `sleep/stop`）；<5 分钟结束或补录需弹出确认「本次睡眠仅 X 分钟，时间过短，是否仍然记录？」，选择「不记录」则丢弃而不计入统计。

---

## 3. 单位、时间与本地个性化边界

1. **请求前归一化**：无论本机设为 `ml` 还是 `oz`、`℃` 还是 `℉`，发送给服务端前**必须换算为整数/数值 `ml` 与 `℃`**，避免双端浮点与统计口径歧义。
2. **本机独立存储（仅本机生效，退出登录时随缓存一并清空）**：
   - 长辈关怀大字模式（全局 `textScaler` 倍率 + ≥48dp 触控热区）
   - 夜间护眼模式（跟随系统 / 夜间定时 / 始终开启 / 始终关闭）
   - 计量单位（`ml`/`oz`、`℃`/`℉`）
   - 快捷区 3 个主按钮 + 最多 6 个左滑扩展项顺序
   - 记录偏好（点击喂养后：先选类型 / 直接打开上次类型）
   - 首页条件横幅「7 天内不再提醒」本地静默时间戳
   - 一次性提示已读标记（「左滑查看更多记录方式」「左滑还有辅食」）
   - 亲喂单边最长时长提醒（默认 15 分钟，支持关闭、10/15/20/30 分钟或自定义 1–60 分钟）

---

## 4. 产品细节与视觉对照基准

实现任何页面或交互前，务必对照 [docs/PRD.md](../docs/PRD.md)（v3.0）与 [design/prototypes/mobile/index.html](../design/prototypes/mobile/index.html) / [design/prototypes/screenshots/](../design/prototypes/screenshots/)：
- 喂养子类型固定顺序：`奶粉 -> 亲喂 -> 母乳(瓶) -> 辅食/饮水`；宝宝未满 6 个自然月时辅食默认在屏幕外可左滑到达。
- 喂养时间快捷固定为：`现在 / -5分 / -10分 / -15分 / -20分 / -30分 / 自定义`（自定义只改时间不改日期，今天不能晚于现在）。
- 皮肤自定义状态最多 20 字，仅归属当前记录（`status_note`），不写入全家标签池。
- 宝宝头像上传限 JPG/PNG/WebP、≤5MB，客户端先居中裁剪为 512×512 并圆形预览再请求预签名 URL 上传并绑定 `avatar_object_id`。
- 停用/移除成员与退出登录均需二次确认；新建宝宝档案前强制确认《儿童个人信息保护规则及监护人须知》。

---

## 5. 客户端自检与联调清单

提交客户端代码或开始双机联调前，必须完成：
1. 确保 `api/openapi.yaml` 与服务端保持同一 commit / 分支基准；
2. 运行 `flutter analyze` 零 error / 零未处理 warning；
3. 运行 `flutter test` 全部通过（核心逻辑如 `oz/ml` 换算、跨夜睡眠归属、离线队列重放需配单元测试）；
4. 使用 `--dart-define=API_BASE_URL=http://<server>:8080` 验证：
   - `GET /healthz` 连通；
   - `GET /api/v1/public/registration-policy` 驱动登录页「创建家庭」显隐。
