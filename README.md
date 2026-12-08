<img src="assets/icon.svg" width="64" height="64" alt="">

# 亲亲宝贝（Qinqin Baby / `dear-baby`）

> 极简快记 · 家庭协同 · 适老友好的跨平台宝宝成长记录应用（V1.0：Flutter iOS/Android + Go RESTful API & SSR + PostgreSQL 16.2 + Redis 7.2 + S3/MinIO）。

## 1. 核心文档与设计契约（SSOT）

| 文档 / 资产 | 路径 | 说明 |
| :--- | :--- | :--- |
| Agent 协作总则 | [AGENTS.md](AGENTS.md) | 跨机研发（服务端 / 客户端）、契约优先、质量门禁与联调规范 |
| OpenAPI 契约（唯一接口基准） | [api/openapi.yaml](api/openapi.yaml) | 85 paths / 102 operations / 56 schemas |
| 数据库 DDL 与后端设计 | [docs/API-SPEC.md](docs/API-SPEC.md) | 25 张表、JSONB 契约、原子操作、Redis Key、RBAC 矩阵 |
| 数据库迁移脚本 | [server/migrations/](server/migrations/) | PostgreSQL 16.2 迁移与约束探针（`000001`–`000004`） |
| 产品需求文档 | [docs/PRD.md](docs/PRD.md) | V1.0 移动端 + v3.0 管理后台需求基线 |
| 技术架构定稿 | [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Go 单体服务（REST API + SSR）+ Flutter 架构图 |
| 高保真交互原型 | [design/prototypes/index.html](design/prototypes/index.html) | 移动端（412×915）与管理后台（1440）可点击原型与截图 |

## 2. 工程目录结构

```text
dear-baby/
├── AGENTS.md                 # 全局 Agent 协作规范与工程边界
├── Makefile                  # 统一构建、迁移、校验与测试入口
├── docker-compose.yml        # 本地 PostgreSQL 16.2 + Redis 7.2 + MinIO
├── .env.example              # 服务端环境变量模板
├── api/openapi.yaml          # 前后端唯一 API 契约
├── docs/                     # PRD / ARCHITECTURE / API-SPEC / 可行性评估
├── design/prototypes/        # HTML 高保真原型与截图
├── scripts/                  # OpenAPI 契约校验等工具脚本
├── server/                   # Go 服务端 (本机 Linux 服务器开发)
│   ├── AGENTS.md             # 服务端开发规范
│   ├── cmd/server/           # 主程序入口 (API + SSR + .well-known)
│   ├── internal/             # config / domain / api / web / service / repo
│   ├── migrations/           # PostgreSQL DDL 迁移
│   └── tests/                # 迁移与约束测试
└── app/                      # Flutter 客户端 (另一台 PC 开发)
    ├── AGENTS.md             # 客户端开发规范
    ├── README.md             # 客户端初始化与联调指南
    ├── pubspec.yaml          # Dart / Flutter 依赖清单
    └── lib/                  # core / features / generated
```

## 3. 快速开始

### 服务端（本 Linux 服务器）

```bash
cp .env.example .env
make infra-up          # 启动 PostgreSQL(5433) + Redis(6379) + MinIO(9000/9001)
make migrate-up        # 初始化 25 张业务表与标准疫苗种子数据
make server-run        # 启动 Go 服务，默认监听 0.0.0.0:8080
```

常用质量校验：

```bash
make check-all         # OpenAPI 校验 + Go vet + Go unit tests
make test-migrations   # 在临时 Docker PG16 容器中跑完整迁移与 28 组约束测试
```

### 客户端（另一台 PC）与联调

详见 [app/README.md](app/README.md) 与 [AGENTS.md](AGENTS.md) 的「跨机开发与联调工作流」章节：

```bash
cd app
flutter pub get
flutter run --dart-define=API_BASE_URL=http://<服务端IP或隧道地址>:8080
```
