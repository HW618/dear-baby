# PostgreSQL ↔ SQLite 双向迁移工具设计

- 日期：2026-12-14
- 状态：Draft（待评审）
- 范围：离线双向迁移；不含热迁移、不含媒体字节搬迁

## 1. 背景

V1.3 支持 PostgreSQL 与 SQLite 双后端，但「可插拔」只到启动时选择为止：

- 现有 `backup` / `restore` 是同引擎灾备：PostgreSQL 只产 `database.sql`，SQLite 只产 `database.db`，跨引擎恢复直接报错（`server/internal/service/restore.go`）。
- `docs/API-SPEC.md` §10.8、`docs/ARCHITECTURE.md` 和 V1.3 计划 Task 7 声明的 `migrate-pg-to-sqlite` 从未实现。
- 两套 schema 结构等价、类型平行（UUID/JSONB/TEXT[]/TIMESTAMPTZ/BOOLEAN → TEXT/JSON/INTEGER），无法靠 `pg_dump` 或文件拷贝互通。

本次目标是把「双向迁移」做成可验证、可重复的离线能力，先覆盖用户从云上 PostgreSQL 搬到 NAS SQLite 的真实场景，同时支持 SQLite → PostgreSQL 回迁。

## 2. 目标与非目标

### 2.1 目标

1. 定义版本化的**引擎中立逻辑归档**（gzip tar + JSONL），PG 与 SQLite 都能导出、都能导入。
2. 提供 `archive export` / `archive import` 两个原语，以及 `migrate --from --to` 便捷命令。
3. 完整处理类型、序列、种子表、软删除墓碑与表依赖顺序。
4. 导入必须是原子的、可校验的、失败可回滚的；默认只允许导入空目标。
5. 支持「记录级」迁移：`--drop-media` 丢弃媒体元数据并清理悬空引用。
6. 校验并输出机器可读的迁移报告。
7. 同步更新 API-SPEC、ARCHITECTURE、PRD 与运维文档。

### 2.2 非目标

- 热迁移、双写、CDC、长期双活。
- 媒体字节（图片/视频/APK）搬迁；后续由独立的 `migrate-media` 承担。
- 向非空目标做合并或冲突解决（v1 直接拒绝）。
- 跨 schema 版本的自动降级（归档比目标新时拒绝）。
- 在线增量追平（`--since`、CDC、双写均不进入本次范围）。

## 3. 术语

- **双向迁移**：任意引擎导出 + 任意引擎导入，覆盖四种组合（PG→PG、PG→SQLite、SQLite→PG、SQLite→SQLite）；**不是**两个数据库同时在线互写。
- **规范性记录（canonical row）**：归档中一行 JSON，值与引擎无关。
- **空目标**：目标 schema 已就绪，但 `families` 与 `admin_users` 均为 0 行。种子表允许已有数据。

## 4. 架构

```
┌──────────┐   export   ┌──────────────────────┐   import   ┌──────────┐
│ PostgreSQL│ ─────────▶ │ archive v1 (.tar.gz) │ ─────────▶ │ SQLite   │
└──────────┘            │ manifest + schema    │            └──────────┘
      ▲                 │ data/<table>.jsonl   │                 │
      │      import     │ checksums.sha256     │      export     │
      └──────────────── └──────────────────────┘ ◀───────────────┘
```

- **导出器**（2 个）：PostgreSQL 用 `REPEATABLE READ` 事务取一致性快照；SQLite 用读事务。两者把行规范化为 canonical JSON。
- **归档**：唯一的交换契约，版本化（`format_version = 1`）。
- **导入器**（2 个）：先确保目标 schema，再按外键依赖顺序批量写入；SQLite 关闭外键约束加载、结束后 `foreign_key_check`；PostgreSQL 依赖插入顺序满足外键。
- **类型映射**由「源类型 → canonical → 目标类型」两段组成，canonical 是唯一事实来源；PostgreSQL 导入时以目标列类型决定 JSONB / TEXT[] / BOOLEAN 的编码。

代码位置：

- `server/cmd/server/main.go`：在现有 `restore` 子命令旁新增 `archive` 与 `migrate` 子命令，二进制仍是 `dearbaby-server`。
- `server/internal/migrate/`：`archive.go`（读写/校验）、`export.go`、`import.go`、`canonical.go`（类型规范化）、`tables.go`（表策略与依赖序）、`report.go`。
- 复用 `repo.OpenSQLite`、`setup.RunPostgresMigrations` 准备目标 schema；复用 `repo` 的 SQLite 时间/参数编码，避免两套规则。
- 现有 `backup` / `restore` 的语义不变，本次不改造它们。

## 5. 归档格式 v1

```
migration-archive.tar.gz
├── manifest.json
├── schema.json
├── sequences.json
├── data/<table>.jsonl
└── checksums.sha256
```

### 5.1 manifest.json

```json
{
  "format": "dear-baby-archive",
  "format_version": 1,
  "schema_epoch": 1,
  "source_schema_version": "000017",
  "app_version": "1.3.x",
  "source_backend": "postgres",
  "source_sqlite_version": "",
  "server_id": "srv_...",
  "snapshot_at": "2026-12-14T09:00:00.000Z",
  "tables": 40,
  "rows": 12345,
  "includes_media": false,
  "includes_secret_keys": false,
  "contains_sensitive_ciphertext": true
}
```

- `includes_secret_keys` 恒为 `false`：归档绝不含 JWT/TOTP/Feistel/媒体签名密钥或数据库密码。
- `contains_sensitive_ciphertext` 表示归档是否含需特别保护的凭据数据：管理员 2FA 密文、数据库密码密文、对象存储密钥密文，以及 SMTP/SMS 密文或对象存储明文 `access_key`。字段名为历史兼容保留，语义是「敏感凭据」而非严格只限密文。
- `schema_epoch` 是引擎中立的逻辑 schema 代次（当前为 `1`）；导入时要求与运行中的二进制一致，不一致则拒绝。`source_schema_version` 仅记录源引擎最近应用的迁移名（PG 为 `000017_app_releases`，SQLite 为 `0004_app_releases`），供排查使用。

### 5.2 schema.json

```json
{
  "tables": [
    {
      "name": "care_records",
      "primary_key": ["id"],
      "columns": [
        {"name": "id", "canonical_type": "uuid", "nullable": false},
        {"name": "start_time", "canonical_type": "timestamp", "nullable": false},
        {"name": "detail_payload", "canonical_type": "json", "nullable": false},
        {"name": "tags", "canonical_type": "json_array", "nullable": false},
        {"name": "is_deleted", "canonical_type": "bool", "nullable": false}
      ],
      "row_count": 1200,
      "sha256": "..."
    }
  ]
}
```

canonical 类型集合：`uuid`、`string`、`text`、`timestamp`、`date`、`bool`、`int`、`float`、`json`、`json_array`、`inet`、`bytes`（当前 schema 无二进制列，保留以防未来）。

### 5.3 data/\<table\>.jsonl

- 每行一条 canonical row，键为列名，`null` 显式写出。
- 行按主键升序（无主键时按全部列排序），保证校验和稳定。
- 时间统一为 **UTC 毫秒定长** `2006-01-02T15:04:05.000Z`，与 SQLite 实现一致；PostgreSQL 微秒精度在归档边界截断到毫秒（见 §9.3）。
- 金额/数值统一为 JSON number；JSONB/TEXT[] 统一为 JSON 结构，不是字符串。
- 软删除行（`is_deleted = true`、`deleted_at` 非空）原样保留，作为墓碑。

**墓碑例外（仅 `care_record_photos`）**：父记录为墓碑的照片行（`care_records.is_deleted = true`）不导出。目标端 `BEFORE INSERT` 校验要求照片所属记录未删除（`server/migrations/sqlite/0001_init.sql` 的 `trg_care_record_photos_validate_insert`，PG `000006` 同义），而无 schema 变更的唯一绕行方式是先把父记录以活动态导入、插入照片后再 `UPDATE` 成墓碑，这会触发 `updated_at`/`version` 触发器并改写归档值。这些照片行不对任何接口可见，删除记录本身、其墓碑及 `storage_objects` 行仍完整迁移；该损失是显式的，报告在表行数中体现（归档行数 = 实际导出行数）。

**媒体墓碑的导入暂态**：`baby_album_items`、`diary_entry_photos` 的墓碑行可能引用 `status = 'orphan'` 甚至 `status = 'deleted'` 的对象（管理员执行「清理孤儿对象」后，`MarkOrphansDeleted` 只改对象状态，不删子行）。目标插入校验要求对象 `status = 'active'`，因此导入 `storage_objects` 时把所有非 `active` 行临时写成 `active`：`orphan` 行临时清空 `deleted_at`（本就为 NULL），`deleted` 行临时把 `deleted_at` 置 NULL 以满足 `chk_storage_objects_deleted_at`。全部表加载后、校验与提交前按归档值恢复 `status` 与 `deleted_at`（`storage_objects` 无 `updated_at` 触发器，恢复不改变校验和）。

### 5.4 checksums.sha256

- 每个 `data/<table>.jsonl` 一行 SHA-256，导入前逐表校验，防止截断或篡改。

## 6. CLI

```bash
# 原语：导出
dearbaby-server archive export \
  --from postgres \
  --dsn "postgres://user:pass@host:5433/dear_baby?sslmode=disable" \
  --out ./migration-archive.tar.gz

# 原语：导入
dearbaby-server archive import \
  --to sqlite \
  --dsn ./nas-data/dearbaby.db \
  --in ./migration-archive.tar.gz \
  --identity keep \
  --secrets strip

# 便捷命令：导出到临时归档并立即导入
dearbaby-server migrate \
  --from postgres --from-dsn "postgres://..." \
  --to sqlite --to-dsn ./nas-data/dearbaby.db \
  --drop-media --secrets strip \
  --report ./migration-report.json
```

- **后端显式声明**：`--from`/`--to`（或原语的 `--from`、`--to`）取 `sqlite|postgres`，SQLite 传文件路径，PostgreSQL 传 DSN；不做 DSN 前缀猜测。
- **导入/便捷命令参数**：`--identity keep|adopt`、`--secrets keep|strip`、`--reset-admin-2fa`、`--report <path>`；`migrate` 另有 `--keep-archive <path>` 保留中间归档。
- v1 不提供 `--dry-run`；安全边界由「打开归档即校验校验和」「目标必须为空」「单事务失败回滚」保证。需要演练时先导入一次性目标库。
- 退出码：`0` 成功；`2` 用法或归档/schema 校验失败；`3` 目标非空或版本不兼容；`4` I/O、数据库或收尾错误；`5` 导入后校验失败。
- 不接受「目标非空」的导入，v1 不提供 `--force`。

## 7. 数据覆盖与表策略

表集合以 `server/migrations/sqlite/0001_init.sql` + `0004_app_releases.sql` 为准，共 43 张。**未知表（源库出现但策略表未登记）直接报错**，不静默跳过。

### 7.1 全量复制（默认）

除 §7.2–§7.4 明确列出的表与 §5.3 的 `care_record_photos` 墓碑例外外，全部复制，包括 `storage_objects`、`baby_album_items` 等媒体元数据行。默认不搬媒体字节；报告会提示「媒体文件缺失，请另行迁移或使用 `--drop-media`」。

### 7.2 种子表（先删后插）

`vaccine_catalog`、`milestone_catalog`、`platform_settings`、`app_flags`：导入时先 `DELETE FROM` 目标种子表，再按归档原样 `INSERT`，保留管理员的线上修改。

不能使用 upsert：PostgreSQL 的 `updated_at` 触发器是 `BEFORE UPDATE`，upsert 会改写时间戳，导致导入后的校验和与归档不一致；普通插入不会触发。归档中种子表为空时跳过该表，保留目标自带种子。

### 7.3 特殊表

- `schema_migrations`：不导入，目标自己维护。
- `ephemeral_kv`：不导（TTL 缓存，迁移后失效无影响）。
- `sequences`：不按表复制，其值写入归档根部的 `sequences.json`（`{"family_code_seq": 42, ...}`），见 §8。
- `app_meta`：`--identity keep` 时整表不导入（`app_meta` 是实例身份，当前仅保存 `server_id`；将来新增键也属于目标实例），`adopt` 时整表导入。目标保持/生成自己的 `server_id` 后由客户端视为新服务器。
- `app_releases`：默认复制；`--drop-media` 时删除引用 `storage_object_id` 的 Android 发布行（APK 不存在），保留 iOS 外链发布行。
- `audit_logs`：原样复制；append-only 触发器只限制 UPDATE/DELETE，不影响 INSERT。
- `db_backups`、`backup_jobs`、`upload_sessions`、`member_sessions`、`admin_sessions`、`storage_configs`、`db_connection_configs`：默认复制（它们是历史/运维记录，不指向当前后端配置）；`--drop-media` 不清除会话与历史记录，会话由目标重启与新密钥自然失效。

### 7.4 `--drop-media` 记录级清理

执行顺序（导入后、提交前）：

1. 不导入 `storage_objects`、`baby_album_items`、`care_record_photos`、`diary_entry_photos`、`feedback_screenshots`、`health_document_files`、`upload_sessions`（其 `storage_object_id` 外键指向 `storage_objects`）。
2. `babies.avatar_object_id = NULL`。
3. `growth_diary_entries.album_refs = '[]'`（`feedback_tickets` 自 PG `000004` 起已无截图列，截图改由被排除的 `feedback_screenshots` 表承载）。
4. 删除 `app_releases` 中 `storage_object_id IS NOT NULL` 的行。
5. 报告列出被丢弃的表与行数；这些操作计入同一事务。

## 8. 序列

PostgreSQL 的四个运行序列与 SQLite `sequences` 必须对齐：

| 名称 | PostgreSQL | SQLite |
| :--- | :--- | :--- |
| `family_code_seq` | `SELECT last_value, is_called FROM family_code_seq` | `sequences.current_value` |
| `feedback_ticket_no_seq` | 同上 | 同上 |
| `reg_invite_no_seq` | 同上 | 同上 |
| `pwd_reset_no_seq` | 同上 | 同上 |

- 导出：`is_called = false` 时取 `last_value - 1`，否则取 `last_value`。
- 导入：取 `max(目标当前值, 归档值)` 写回，SQLite 与 PostgreSQL 一致。PostgreSQL 通过 `pg_class`/`pg_sequence`（限定 `pg_namespace = 'public'`）读取目标 `last_value`/`is_called` 后换算当前值；仅当目标落后时才 `setval('public.<name>', ...)`。`setval` 非事务性，取最大值可避免目标已发放的编号被回绕复用。
- 不迁移序列会导致工单号、邀请单号、重置单号重复。

## 9. 类型映射

### 9.1 规范

| PostgreSQL | canonical | SQLite |
| :--- | :--- | :--- |
| `UUID` | `uuid`（小写 36 字符） | `TEXT` |
| `TIMESTAMPTZ` / `TIMESTAMP` | `timestamp`（UTC 毫秒定长） | `TIMESTAMP`（同格式文本） |
| `DATE` | `date`（`YYYY-MM-DD`） | `TEXT` |
| `BOOLEAN` | `bool` | `INTEGER` 0/1 |
| `SMALLINT` / `INTEGER` / `BIGINT` | `int` | `INTEGER` |
| `NUMERIC` / `DOUBLE PRECISION` / `REAL` | `float` | `REAL` |
| `JSONB` | `json` | `TEXT`（JSON 文本） |
| `TEXT[]` | `json_array` | `TEXT`（JSON 数组文本） |
| `INET` | `inet`（文本） | `TEXT` |
| `TEXT` / `VARCHAR` / `CHAR` | `string` / `text` | `TEXT` |

### 9.2 导入时的目标类型判定

- **PostgreSQL 目标**：读取目标 `information_schema.columns`，按目标列类型编码：`jsonb` → `json.Marshal`；`text[]` → `pq.Array`；`boolean` → bool；`timestamptz` → `time.Time`。
- **SQLite 目标**：JSON/JSON 数组写文本；bool 写 0/1；timestamp 写定长文本。
- 源为 SQLite 的 JSON 列（如 `tags`、`detail_payload`、`album_refs`）在导入 PostgreSQL 时按目标类型解析为结构；解析失败时报行级错误，不静默降级为字符串。
- JSON 字面量 `null`：归档中写作 `null`。目标列 `NOT NULL` 且 canonical 类型为 `json` 时，导入写入 JSON 字面量 `null`（PostgreSQL `jsonb 'null'`、SQLite 文本 `null`），而不是 SQL NULL；`NULL` 列则按 SQL NULL 导入。可空 JSON 列无法区分二者，归档统一按 `null` 处理，这是显式取舍。

### 9.3 时间精度

归档统一截断到毫秒，与运行期 `sqliteTimeLayout` 一致（`server/internal/repo/sqlite.go`）。PostgreSQL 的微秒部分在归档边界丢失，这是显式取舍：保证 `(updated_at, id)` 游标在两引擎下同构。文档需同步修正 API-SPEC §10.7.2 目前写的 6 位微秒描述。

## 10. 导入规则

### 10.1 目标必须为空

- 确保 schema：SQLite 用 `repo.OpenSQLite`（自动执行 `0001`–`0004`）；PostgreSQL 用 `setup.RunPostgresMigrations`（幂等）。
- 空目标判定：`families` = 0 且 `admin_users` = 0。种子表有行不算非空。
- 非空目标直接拒绝（退出码 3），v1 不做合并。

### 10.2 身份（`--identity`）

| 值 | 行为 |
| :--- | :--- |
| `keep`（默认） | 整表不导入 `app_meta`（实例身份，当前仅 `server_id`）；目标保持/生成自己的 `server_id`，客户端把它当新服务器。 |
| `adopt` | 整表导入 `app_meta`；报告打印 `server_id`，运维须确保目标 `config.json` 使用同一 `server_id` 后才启动。 |

### 10.3 密钥与敏感数据（`--secrets`）

| 值 | 行为 |
| :--- | :--- |
| `keep`（默认） | 原样复制加密列；目标必须使用与源相同的 `TOTP_ENC_KEY`、`SECRET_ENC_KEY`，否则管理员 2FA、数据库密码与对象存储密钥无法解密。 |
| `strip` | 重置 `admin_users`：`twofa_enabled=0`、`twofa_secret_enc=NULL`、`force_twofa_setup=0`；`db_connection_configs.password_enc=NULL`；`storage_configs.secret_key_enc=NULL`、`access_key=NULL`；`platform_settings` 的 `messaging.smtp_config` 删除 `password_enc`、`messaging.sms_config` 删除 `access_key_id`/`access_key_secret_enc`，两者 `secret_ref` 回退为 `env:*` 且 `configured=false`。 |

`--reset-admin-2fa` 是 `--secrets strip` 的子集，可单独使用。

归档永远不包含密钥；`--secrets keep` 只复制密文。

### 10.4 事务与顺序

- 单次导入一个事务：SQLite 与 PostgreSQL 都使用单个事务。任何错误整体回滚，目标保持空。
- 表顺序由**目标 schema 的外键元数据**做拓扑排序，而不是硬编码清单；检测到环时拒绝导入并报告环中的表（SQLite 与 PostgreSQL 一致），不静默放宽外键。V1.3 schema 本身无环。
- SQLite 加载期间 `PRAGMA foreign_keys=OFF`，提交前恢复并执行 `PRAGMA foreign_key_check`；PostgreSQL 全程启用外键。SQLite 连接池固定单连接（`repo.OpenSQLite` 的 `MaxOpenConns(1)`），设置后必须读回 `PRAGMA foreign_keys` 确认已生效，否则拒绝导入。
- 批量插入：默认 500 行/批，`--batch-size` 可调，上限 1000 行/批（保证列数 × 行数不超过 SQLite 32766 个绑定参数）；JSONL 流式读取，内存有界。
- 主键冲突视为错误并回滚（目标已保证为空，冲突意味着归档重复）。
- §5.3 的媒体墓碑暂态：加载 `storage_objects` 时把归档为非 `active` 的行临时写为 `active`（`deleted` 行同时把 `deleted_at` 置 NULL），并记录原 `status`/`deleted_at`；全部表加载后、校验前恢复归档值。

## 11. 校验与报告

导入结束后、提交前执行：

1. 每张表 `SELECT count(*)` 与归档 `row_count` 一致；打开归档时同时核对每张表 JSONL 的实际行数与 `row_count`，不一致即视为损坏（退出码 2）。
2. 从目标重新导出 canonical 流，逐表计算 SHA-256，与归档 `checksums.sha256` 对比（`--verify` 模式可单独运行）。
3. 序列值不小于归档值（PostgreSQL 与 SQLite 一致）。
4. SQLite：`PRAGMA integrity_check` = `ok`，`PRAGMA foreign_key_check` 为空；PostgreSQL：无外键违例（插入期已强制）。
5. 悬空引用检查：`--drop-media` 时 `babies.avatar_object_id IS NULL`、`growth_diary_entries.album_refs = '[]'`、`app_releases.storage_object_id IS NULL`、无 `storage_objects` 行。
6. §5.3 媒体墓碑暂态必须在第 1–2 步之前恢复为归档状态，否则校验和比较失败。

校验在 `--secrets strip`/`--reset-admin-2fa` 之前执行；脱敏造成的差异由报告中的 `secrets_stripped` 标记，不计为校验失败。

成功时 `--report` 写入完整报告：源/目标后端、归档版本、每表源行数/目标行数/状态、序列、丢弃表、脱敏项、校验和对比、耗时。任一项失败则不提交并退出码 5；失败时 CLI 在 stderr 输出表/列级错误，不写半成品报告。

## 12. 失败与恢复

- **运维约束**：导出前应停止旧服务或让其进入只读；一致性快照只保证数据库视图，不保证与对象存储一致。迁移前先备份旧库；验收通过前不要下线旧库。目标文件与归档权限 `0600`。
- SQLite 源以只读模式打开（不执行迁移、不改主库文件），但 SQLite 仍可能在同目录创建 `-shm`/`-wal` 边车文件，因此源目录必须可写；只读挂载的备份目录需先复制到可写目录再导出。
- 导出失败：不产生半成品归档；临时文件清理。
- 归档校验失败：拒绝导入（退出码 2）。
- 导入失败：事务回滚，目标保持空；报告给出行级错误（表、主键、列）。
- 提交成功后的收尾失败（恢复 SQLite `foreign_keys=ON`、写 `--report` 文件）不得伪装成「数据未导入」：函数同时返回已完成的报告与明确标注「数据已提交」的错误，CLI 以非零码提示收尾问题；重试会因目标非空被拒绝，运维应据报告确认数据后仅修复收尾项。
- 目标非空或版本不兼容：导入前拒绝（退出码 3）。
- 导入成功但校验失败：回滚；如目标为 PostgreSQL 且回滚不可行（DDL 已提交），报告明确要求重建空库。

## 13. 安全

- 归档包含全部家庭数据与（默认）媒体元数据，按敏感文件处理：建议 `age`/7z 加密后传输，落盘权限 `0600`。
- 归档不含任何密钥、数据库密码或明文凭据；`includes_secret_keys = false`。
- `--secrets strip` 用于新服务器场景；`--secrets keep` 时运维负责安全地把源 `TOTP_ENC_KEY` 带到目标（不写入归档）。
- 报告与日志不得输出密码、密文、token 或完整 DSN。

## 14. 测试

### 14.1 单元

- canonical 类型：每种 PG 类型与 SQLite 类型相互转换；NULL、空字符串、空数组、JSONB 标量/对象/数组。
- 时间：毫秒截断、时区、`is_called=false` 序列。
- 表策略：源表未登记必须报错；`--drop-media` 清理规则。
- 归档：读写、校验和、损坏归档拒绝。

### 14.2 集成（SQLite，无需外部服务）

- 建库 → 造家庭/成员/宝宝/护理/成长/疫苗/标签/审计数据 → 导出 → 导入新库 → 行数、校验和、integrity、foreign_key_check 全通过。
- 启动 HTTP 栈连导入后的库，冒烟读取首页、护理、成长、疫苗接口。
- `--drop-media`：造媒体行与引用 → 导入后确认表被排除、avatar 为 NULL、album_refs 为 `[]`、无悬空引用。
- 媒体墓碑：删除相册条目/日记配图（对象转 `orphan`）→ 导出入库 → 校验和一致、对象恢复 `orphan`；对象已被管理员清理为 `deleted`（保留 `deleted_at`）→ 导入成功且恢复 `status`/`deleted_at`；删除护理记录（照片行保留）→ 导出不含该照片行，记录墓碑本身完整。
- 暂态恢复分批边界：>200 个非 `active` 对象时逐批恢复完整。
- 提交后收尾失败：`--report` 指向不可写路径时返回报告与「数据已提交」错误，目标数据仍存在。
- 多批边界：`--batch-size=1` 覆盖含多行与 25 行种子表的导入。
- 序列合并：目标序列已领先归档时不被回绕。
- 敏感数据：`--secrets strip` 后校验仍通过（校验先于脱敏），摘要为 `null` 的消息配置不 panic。
- 失败路径：校验和不匹配回滚且目标保持空；归档列与目标不一致时拒绝；归档 JSONL 行数与 `row_count` 不一致时拒绝。

### 14.3 集成（PostgreSQL，Docker 或 `MIGRATION_TEST_PG_DSN`）

- 两个方向各跑一次：PG→SQLite、SQLite→PG；对比每表行数与 canonical 校验和。
- 往返测试：PG→归档→SQLite→归档→PG，canonical 校验和一致（时间按毫秒）。
- 序列、种子表、软删除墓碑、`--identity adopt/keep`、`--secrets strip` 各有用例。
- 无 PostgreSQL 环境时 `t.Skip`，但 CI 的 `make test-migrations` 脚本应覆盖。

### 14.4 质量门禁

- `make server-vet && make server-test && make server-build`
- 修改迁移相关时 `make test-migrations`
- 契约/文档改动后 `make check-all`

## 15. 契约与文档影响

- `docs/API-SPEC.md` §10.8：把 `migrate-pg-to-sqlite` 的描述替换为 `archive export|import` + `migrate`，明确双向、离线、无媒体字节、无热迁移。
- `docs/ARCHITECTURE.md`：更新 `cmd/` 目录说明与「不支持运行期热切换」的边界。
- `docs/PRD.md` v3.0：同步后端切换与迁移的产品描述。
- `docs/superpowers/plans/2026-12-12-...` Task 7：勾选并改写已实现项。
- `docs/API-SPEC.md` §10.7.2：修正时间戳精度描述为 3 位毫秒（与实现一致）。
- 新增 `docs/operations/private-deployment.md`（目前不存在）的「数据库迁移」章节：维护窗口、备份、命令、校验、回滚、已知限制。

## 16. 里程碑

| 里程碑 | 内容 | 完成标准 |
| :--- | :--- | :--- |
| M1 | canonical 模型 + SQLite 导出/导入 + 归档读写 + 报告 | SQLite→SQLite 往返校验和一致；单元与集成测试通过 |
| M2 | PostgreSQL 导出/导入 + 跨引擎双向 + 序列 + 种子 | PG↔SQLite 双向集成测试通过；`make test-migrations` 通过 |
| M3 | `--drop-media`、`--identity`、`--secrets`、文档与契约同步 | 用户场景（云 PG → NAS SQLite，记录级）演练通过；`make check-all` 通过 |

## 17. 已决策事项与开放问题

### 已决策

1. 双向迁移采用「一种归档 + 两导出器 + 两导入器」，不做 4 条直连路径。
2. 不做热迁移、双写、CDC；迁移需要维护窗口。
3. v1 只允许空目标，不做合并。
4. 媒体字节不在 v1 范围；提供 `--drop-media` 满足记录级迁移。
5. 归档时间统一毫秒，接受 PostgreSQL 微秒精度损失。
6. 归档不含密钥；加密列默认复制密文，`--secrets strip` 用于新服务器。

### 开放问题

- 无（实现阶段如发现 schema 新表，按「未登记即报错」处理并补策略）。
