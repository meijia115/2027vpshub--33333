# store：SQLite 数据库

## 做什么

需求 F1-02，02 号第四节。

- **驱动**：`modernc.org/sqlite`（纯 Go，不需要 C 编译器，`CGO_ENABLED=0` 下支持 linux/amd64、linux/arm64）。
- **打开**：`Open(ctx, config.Paths)` 依次准备数据目录（0700）→ 读取或首次生成 master.key → 先用 0600 创建空数据库文件 → 打开连接 → 执行地基自己的升级脚本。
- **连接设置**：WAL 模式（打开后会确认真的是 WAL，不是就报错）、`busy_timeout=5000`、外键开启。
- **单写连接**：分两个连接池。写连接池只有 1 个连接（`SetMaxOpenConns(1)`），所有写操作排队执行，面板内部不会互相锁住；写事务一开始就拿写锁（`_txlock=immediate`），避免"先读后写"的事务升级失败。读连接池最多 4 个连接并设为只读（`query_only`），WAL 模式下读不挡写；每个连接有自己的页缓存，所以不开太多，照顾 1GB 小机器。
- **权限**：数据库文件及 `-wal`、`-shm` 文件 0600（打开时再确认一遍）。
- **升级脚本**：`Migrate(ctx, 模块名, fs.FS)` 按 `001_xxx.sql`、`002_xxx.sql` 编号顺序执行，每个脚本一个事务，成功后记到 `core_migrations`（模块名、编号、文件名、SHA-256 指纹、UTC 执行时间）；已执行的跳过；编号重复、跳号、文件名格式不对、**已执行过的脚本内容被改过**、数据库里记录了程序里没有的脚本，都返回 `store.migrate_failed`，并且不执行任何新脚本。脚本里不要自己写 BEGIN / COMMIT。
- **设置项**：普通读写、加密读写（值存进 `value_enc`）、是否已保存（给接口的 `has_xxx`）；键名必须通过 `config.ValidateSettingKey`。
- **加密字段**：`Encrypt()` / `Decrypt()` 调用 secret，结果存进以 `_enc` 结尾的字段。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Open(ctx, 路径)` | 打开面板数据库（含 master.key 和地基升级脚本） |
| `OpenWithKey(ctx, 数据库路径, 钥匙)` | 用已准备好的钥匙打开指定路径的数据库 |
| `(*DB).Close()`、`(*DB).Path()` | 关闭、数据库路径 |
| `(*DB).Exec` | 写操作（写连接池） |
| `(*DB).Query`、`(*DB).QueryRow` | 读操作（读连接池） |
| `(*DB).Tx(ctx, 函数)` | 写事务：函数返回错误或 panic 就回滚。函数里只能用传进来的 tx 写，不能再调用 `Exec` / `Tx`，否则会一直等待唯一的写连接 |
| `(*DB).Migrate(ctx, 模块名, 脚本)` | 执行模块的升级脚本 |
| `(*DB).GetSetting`、`SetSetting`、`DeleteSetting` | 普通设置项 |
| `(*DB).SetSecretSetting`、`GetSecretSetting`、`HasSecretSetting` | 加密设置项 |
| `(*DB).Encrypt`、`(*DB).Decrypt` | 加密字段读写 |
| `(*DB).TimezoneSource()` | 给 `clock.New` 用的"取面板时区"函数 |
| `FilePerm`、`BusyTimeoutMillis` | 0600、5000 |

## 地基的 5 张公共表（`migrations/001_core_tables.sql`）

时间一律是 UTC 的 RFC 3339 文字；表都用 STRICT（写错类型直接报错）。

### core_migrations：已执行的升级脚本

| 字段 | 说明 |
|---|---|
| `module` | 模块名 |
| `version` | 脚本编号（001 记为 1），和 module 一起做主键 |
| `filename` | 脚本文件名 |
| `checksum` | 脚本内容的 SHA-256 指纹 |
| `applied_at` | 执行时间 |

### core_settings：所有设置项

| 字段 | 说明 |
|---|---|
| `key` | 主键，键名"模块名.设置名" |
| `value` | 普通设置的值 |
| `value_enc` | 秘密设置加密后的值（`v1:` 开头），接口里永远不返回明文 |
| `updated_at` | 最后修改时间 |

### core_audit：审计日志

`id`、`at`（时间）、`actor`（操作人）、`action`（操作）、`target`（对象）、`result`（结果）、`ip`（访客真实 IP）、`detail`（补充说明）。写入前由 core/events 对秘密打码；按 `at` 建了索引。

### core_tasks：耗时任务

`id`、`task_id`（对外编号，唯一）、`kind`（类型）、`module`（发起模块）、`status`（`pending` / `running` / `succeeded` / `failed` / `interrupted`）、`created_at`、`started_at`、`finished_at`、`result`（JSON 文字）、`error_code` / `error_what` / `error_fix`（失败时的统一错误）。按 `status` 建了索引。

### core_guard：危险改动快照

`id`、`token`（确认令牌，唯一）、`kind`（类型）、`snapshot_enc`（改前快照，加密保存）、`deadline_at`（截止时间）、`status`（`pending` / `confirmed` / `reverted` / `failed`）、`reason`（恢复或失败原因）、`created_at`、`updated_at`。部分唯一索引保证同一类型同一时间只有一个 `pending`（需求 F1-07）。

core_audit、core_tasks、core_guard 本次只建表，读写逻辑由下一次的 events、jobs、guard 实现；它们需要改表时新增 `002_xxx.sql`，不能改 001。

## 依赖

`core/config`、`core/errs`、`core/clock`、`core/secret`、`core/safefile`；第三方 `modernc.org/sqlite`。

## 设置项

读取 `settings.timezone`（`TimezoneSource`）。
