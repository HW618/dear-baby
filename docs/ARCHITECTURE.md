# 「亲亲宝贝（Qinqin Baby）」系统技术架构定稿

> **文档状态**：技术选型已定稿（不急于编码，用于指导下一步接口设计与原型/脚手架搭建）  
> **关联文档**：[PRD.md](file:///home/jp3-wchajl/.t3/projects/dear-baby/docs/PRD.md)（v2.1）、[FLUTTER-GO-FEASIBILITY.md](file:///home/jp3-wchajl/.t3/projects/dear-baby/docs/FLUTTER-GO-FEASIBILITY.md)

---

## 1. 最终技术栈锁定

| 层级 | 选型方案 | 职责范围 |
| :--- | :--- | :--- |
| **移动端 App（V1.0）** | **Flutter（Dart）** | 覆盖 iOS 与 Android，负责「宝宝养成」「我的家」、奶瓶滑动控件、就医长图导出、本地离线队列与大字/夜间主题（微信小程序延后至后期接入同一 Go API） |
| **后端 API 服务** | **Go（RESTful API + OpenAPI 3.0）** | 提供认证鉴权、6–20 位自定义家庭 ID、一次性邀请 Token、RBAC 权限守卫、5 分钟防重校验、增量数据同步、疫苗目录等接口 |
| **网页端（H5 + 后台）** | **Go 原生服务端渲染（`templ` / `html/template` + HTMX + Tailwind）** | 1. **邀请链接 H5 落地页**：微信/浏览器秒开引导唤醒 App 与口令复制<br>2. **运营管理后台**：家庭概览、0~6 岁标准疫苗库维护、反馈处理 |
| **数据与缓存** | **PostgreSQL + Redis** | PostgreSQL（含 `JSONB`）承载业务持久化与强事务；Redis 负责登录防爆破限流、验证码 TTL 与成员停用即时踢下线 |

---

## 2. 系统总体部署与通信拓扑

```mermaid
flowchart TB
    Mobile["Flutter App (iOS / Android)"]
    Browser["手机浏览器 / 微信内置浏览器 (邀请 H5)"]
    AdminWeb["PC 浏览器 (运营管理后台)"]

    subgraph GoServer["Go 单体服务 / 二进制部署"]
        API["RESTful API 模块 (/api/v1/*)"]
        SSR["Go SSR 网页渲染模块 (/invite/*, /admin/*)"]
        Embed["embed.FS (静态资源/CSS/HTMX)"]
    end

    PG[("PostgreSQL (业务主库 + JSONB)")]
    RD[("Redis (限流/一次性防护/Session黑名单)")]

    Mobile -- "HTTPS JSON + JWT + UUID幂等同步" --> API
    Browser -- "GET /invite/:token (秒开HTML)" --> SSR
    AdminWeb -- "SSR HTML + HTMX 局部交互" --> SSR
    API --> PG
    API --> RD
    SSR --> PG
    SSR --> RD
```

### 架构核心优势
1. **极简技术矩阵（仅 Dart + Go）**：无 Node.js / Vite 构建链，Go 后端与网页端编译为单个二进制文件即可运行部署。
2. **邀请落地页秒开**：`/invite/:token` 由 Go 直接服务端输出轻量 HTML，配合 Universal Links / App Links 静态配置（`/.well-known/apple-app-site-association` 与 `assetlinks.json`），零加载等待。
3. **平滑演进能力**：API 保持平台无关，未来补充微信小程序（V2/M3）或 AI 语音接口（V1.1）时直接挂载 `/api/v1/*` 即可。

---

## 3. 目标工程目录结构（待确认接口后初始化）

```text
dear-baby/
├── docs/
│   ├── PRD.md                     # 产品需求文档 (v2.1 定稿)
│   ├── ARCHITECTURE.md            # 本技术架构定稿文档
│   └── API-SPEC.md                # (待生成) 数据库 DDL 与 API 接口契约
├── api/
│   └── openapi.yaml               # 前后端接口唯一契约 (生成 Flutter Dart Client)
├── server/                        # Go 后端 + Go SSR 网页端
│   ├── cmd/server/                # 主程序入口 (API + Web SSR + .well-known)
│   ├── internal/
│   │   ├── config/                # 环境变量与配置
│   │   ├── domain/                # 领域模型 & 内置标准疫苗库
│   │   ├── api/                   # RESTful Handlers & 中间件(JWT/RBAC/限流)
│   │   ├── web/                   # Go SSR 模板 (邀请H5落地页 / 运营管理后台)
│   │   ├── service/               # 业务逻辑 (家庭ID校验/一次性Token/防重/同步)
│   │   └── repo/                  # PostgreSQL (pgx/sqlc) & Redis 访问层
│   └── migrations/                # PostgreSQL DDL 迁移脚本
├── app/                           # Flutter 客户端 (iOS + Android)
│   └── lib/
│       ├── core/                  # HTTP拦截器、SQLite离线队列、SecureStorage、主题/大字
│       ├── features/              # auth / care / vaccine / family 四大业务域
│       └── generated/             # OpenAPI 自动生成的 Dart 请求与模型
└── docker-compose.yml             # 本地 PostgreSQL + Redis 编排
```
