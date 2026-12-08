# `app/` — 亲亲宝贝 Flutter 客户端

本目录在**客户端研发 PC** 上开发，并与本仓库另一台 Linux 服务器上的 `server/` 联调。

## 1. 首次在客户端 PC 初始化原生工程外壳

由于主服务端未安装 Flutter SDK，仓库仅预置了 `pubspec.yaml`、`analysis_options.yaml` 与 `lib/` 骨架。首次在客户端 PC 拉取代码后，请执行一次以下命令补齐 `android/` 与 `ios/` 原生壳：

```bash
cd app
flutter create --platforms=ios,android --org com.dearbaby --project-name dear_baby .
# 恢复仓库预置的 pubspec.yaml / analysis_options.yaml / lib/main.dart
git checkout -- pubspec.yaml analysis_options.yaml lib/main.dart
flutter pub get
flutter analyze
```

> 说明：`.gitignore` 已忽略 `.dart_tool/`、`build/`、`Pods/` 等本地构建产物；生成的 `android/` 与 `ios/` 基础工程文件（除密钥、签名证书与 `local.properties` 外）可按需提交到客户端分支。

## 2. 目录约定（对齐 `docs/ARCHITECTURE.md`）

```text
app/lib/
├── core/
│   ├── config/      # AppConfig (--dart-define=API_BASE_URL)
│   ├── network/     # Dio 拦截器、Access/Refresh Token 续期、412/409/429 处理
│   ├── storage/     # flutter_secure_storage + SQLite 离线幂等队列 + 本机偏好
│   └── theme/       # 奶油米白/暖珊瑚主题、长辈大字倍率、夜间护眼深色模式
├── features/
│   ├── auth/        # 注册准入、邮箱建家、家庭ID+身份登录、一次性链接/口令登录
│   ├── care/        # 聚焦首页、4状态专项页、2.5D奶瓶滑块、尿布色卡、同步睡眠、随手记
│   ├── vaccine/     # 0~6岁疫苗日历、详情抽屉(接种前/后)、自定义与跳过
│   └── family/      # 我的家、宝宝档案与512x512头像裁剪、成员权限、就医长图导出
└── generated/       # 由 ../api/openapi.yaml 自动生成的 Dart Client & Models（禁止手改）
```

## 3. 从 OpenAPI 契约生成 Dart 客户端

接口契约以仓库根目录的 [`api/openapi.yaml`](../api/openapi.yaml) 为唯一基准。契约变更后，在客户端 PC 使用 `openapi-generator`（或团队统一的 Dart 生成脚本）重新生成至 `app/lib/generated/`：

```bash
openapi-generator-cli generate \
  -i api/openapi.yaml \
  -g dart-dio \
  -o app/lib/generated \
  --additional-properties=pubName=dear_baby_api,nullableFields=true
```

## 4. 连接服务端联调

1. 确保服务端（Linux 服务器）已运行 `make infra-up && make migrate-up && make server-run`（默认监听 `0.0.0.0:8080`）。
2. 客户端根据网络环境选择 `--dart-define=API_BASE_URL=...`：
   - 同一局域网：`http://<服务端局域网IP>:8080`
   - SSH 端口转发（本机执行 `ssh -L 8080:127.0.0.1:8080 <server-host>`）：`http://127.0.0.1:8080`（Android 模拟器用 `http://10.0.2.2:8080`）
   - 内网穿透 / Tailscale：`http://<tailscale-ip>:8080`
3. 联调冒烟验证：先请求 `GET <API_BASE_URL>/healthz` 确认连通，再在 App 启动时调用 `GET /api/v1/public/registration-policy`。
4. **真机 HTTP 联调提示**：若联调期使用明文 `http://` 而非 `https://`，Android 需在 debug manifest 允许明文流量（`usesCleartextTraffic="true"`），iOS debug Info.plist 需临时配置 `NSAllowsArbitraryLoads`（仅限 Debug，切勿带入 Release）。
