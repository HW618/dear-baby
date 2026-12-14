# 私有化部署：数据库迁移运维

本页是 `dear-baby` 离线数据库迁移的操作说明。迁移工具位于 `server/internal/migrate/`，命令由 `dearbaby-server` 子命令提供：

- `archive export` / `archive import`：引擎中立归档的导出与导入。
- `migrate`：导出到临时归档并立即导入（`--keep-archive` 可保留归档）。

支持四条路径：PostgreSQL→PostgreSQL、PostgreSQL→SQLite、SQLite→PostgreSQL、SQLite→SQLite。迁移是**离线**的：不支持热迁移、双写或 CDC，需要维护窗口。

## 1. 适用范围与边界

- 只导入**空目标**：目标 `families = 0` 且 `admin_users = 0`。种子表有行不算非空；非空目标直接拒绝（退出码 `3`），v1 不提供合并或 `--force`。
- 媒体**字节**不在迁移范围内。归档只包含媒体元数据（`storage_objects` 等行）。
  - 图片/视频需要保留时：自行复制对象存储桶或本地媒体目录，并保证对象 Key、Bucket 与后端配置一致。
  - 无法复制媒体时：使用 `--drop-media`，只迁记录；相册条目、护理照片、日记配图、反馈截图、健康文档文件与上传会话不会导入，`babies.avatar_object_id` 置空、`growth_diary_entries.album_refs` 置 `[]`。
- 时间统一截断到 UTC 毫秒（与 SQLite 运行期格式一致），PostgreSQL 的微秒部分会丢失。
- `care_records.is_deleted = true` 的墓碑记录会迁移，但其 `care_record_photos` 行不导出：目标端插入校验禁止给已删除记录挂照片，且这些行对任何接口不可见。护理记录墓碑本身完整保留。
- 归档可能包含管理员 2FA、数据库密码、对象存储密钥、SMTP/SMS 配置的**密文**，绝不含 JWT/TOTP/媒体签名密钥或明文密码。归档按敏感文件处理：`0600` 权限，传输前加密（如 `age`/7z）。

## 2. 迁移前检查

1. 选择维护窗口，停止旧服务写入（或让旧服务只读）。
2. 备份旧数据库与对象存储；确认备份可恢复。
3. 准备目标：
   - SQLite：目标文件路径所在目录可写；不存在时由导入创建并执行 `0001`–`0004` 初始化。
   - PostgreSQL：目标库可达、账号可建表；导入会执行迁移到最新版本。
4. 确认归档与目标磁盘余量（归档大小 + 解压临时空间）。
5. 决定两个策略：
   - `--identity keep`（默认）：目标保留/生成自己的 `server_id`，客户端视为新服务器；不导入 `app_meta`。`adopt`：导入源 `app_meta`，目标 `config.json` 必须使用同一 `server_id` 后才能启动。
   - `--secrets strip`：新服务器推荐。重置管理员 2FA、数据库密码、对象存储密钥、SMTP/SMS 密文；`keep` 则要求目标使用与源相同的 `TOTP_ENC_KEY`、`SECRET_ENC_KEY`。

## 3. 命令

```bash
# 场景 A：云上 PostgreSQL → NAS SQLite，只迁记录
dearbaby-server archive export \
  --from postgres \
  --dsn "postgres://user:password@host:5432/dear_baby?sslmode=disable" \
  --out /backup/dearbaby-$(date +%Y%m%d).tar.gz \
  --drop-media

dearbaby-server archive import \
  --to sqlite \
  --dsn /data/dearbaby.db \
  --in /backup/dearbaby-YYYYMMDD.tar.gz \
  --identity keep --secrets strip \
  --report /backup/migration-report.json

# 场景 B：SQLite → PostgreSQL（例如从 NAS 迁回服务器）
dearbaby-server archive export --from sqlite --dsn /data/dearbaby.db --out /backup/sqlite.tar.gz
dearbaby-server archive import --to postgres --dsn "postgres://..." --in /backup/sqlite.tar.gz --identity keep --secrets strip

# 场景 C：一步完成（中间归档默认写临时文件并删除）
dearbaby-server migrate \
  --from postgres --from-dsn "postgres://..." \
  --to sqlite --to-dsn /data/dearbaby.db \
  --drop-media --secrets strip \
  --report /backup/migration-report.json
```

完整导入在单个事务中完成；失败整体回滚，目标保持空。归档在导入前逐表校验 SHA-256，校验失败不会写库。

## 4. 结果校验

- 命令退出码：
  - `0` 成功
  - `2` 用法错误或归档/schema 校验失败
  - `3` 目标非空或版本不兼容
  - `4` I/O、数据库或提交后收尾错误
  - `5` 导入后校验失败
- `--report` 的 JSON 中 `verified` 应为 `true`；逐表 `imported` 与 `archived` 一致；`sequences` 不小于源值。
- 启动目标服务后检查：
  - `curl -sf http://127.0.0.1:8080/healthz` 返回 `{"status":"ok",...}`；
  - 客户端登录、首页、护理、成长、疫苗接口抽样；
  - `--drop-media` 时后台存储页面无媒体文件计数残留。
- 若导入在提交后因报告写入或 SQLite 外键开关恢复失败而报错，错误会注明数据已提交；先核对报告与库内数据，再只修复收尾项，不要重复导入（目标已非空）。

## 5. 回滚

迁移不会修改源库。验收通过前保留旧服务与旧库；新服务验收失败时：

1. 停止新服务；
2. 保持新库与报告用于排查；
3. 让旧服务继续使用原库与配置；
4. 修复问题后，用新的空目标重新导入。

## 6. 已知限制

- 目标必须为空；不支持合并、增量同步、热迁移。
- 媒体字节不搬迁；`migrate-media`（local ↔ s3）尚未提供。
- 归档时间精度为毫秒；可空 JSON 列无法区分 JSON 字面量 `null` 与 SQL NULL（归档统一写作 `null`）。
- 已删除护理记录的照片行不迁移（见第 1 节）。
- 新建的 NAS 服务器通常使用新的 `server_id`；客户端会把其视为新服务器。需要沿用旧身份时使用 `--identity adopt` 并同步 `config.json`。
