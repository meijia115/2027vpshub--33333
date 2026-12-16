-- 地基自己的 5 张公共表（02 号第四节）。
-- 时间一律存 UTC 的 RFC 3339 文字，例如 2026-12-16T01:20:00Z；字段名以 _enc 结尾的是用 master.key 加密后的内容。
-- 表都用 STRICT：写进错误类型的值会直接报错，而不是悄悄存成别的类型。

-- core_migrations：已执行的升级脚本，每个模块每个编号一行。
CREATE TABLE core_migrations (
    module     TEXT    NOT NULL, -- 模块名，例如 core、sites
    version    INTEGER NOT NULL, -- 脚本编号，001_xxx.sql 记为 1
    filename   TEXT    NOT NULL, -- 脚本文件名
    checksum   TEXT    NOT NULL, -- 脚本内容的 SHA-256 指纹（十六进制），用来发现"执行过的脚本被改过"
    applied_at TEXT    NOT NULL, -- 执行时间（UTC）
    PRIMARY KEY (module, version)
) STRICT;

-- core_settings：所有设置项，键名格式"模块名.设置名"。
CREATE TABLE core_settings (
    key        TEXT NOT NULL PRIMARY KEY, -- 键名，例如 settings.timezone
    value      TEXT NOT NULL DEFAULT '',  -- 普通设置的值
    value_enc  TEXT NOT NULL DEFAULT '',  -- 秘密设置加密后的值（v1: 开头）；接口里永远不返回明文
    updated_at TEXT NOT NULL              -- 最后修改时间（UTC）
) STRICT;

-- core_audit：审计日志。写入前由 core/events 对秘密打码。
CREATE TABLE core_audit (
    id     INTEGER PRIMARY KEY,
    at     TEXT    NOT NULL,            -- 时间（UTC）
    actor  TEXT    NOT NULL,            -- 操作人
    action TEXT    NOT NULL,            -- 操作，例如 auth.login
    target TEXT    NOT NULL DEFAULT '', -- 对象
    result TEXT    NOT NULL,            -- 结果
    ip     TEXT    NOT NULL DEFAULT '', -- 访客真实 IP
    detail TEXT    NOT NULL DEFAULT ''  -- 补充说明
) STRICT;
CREATE INDEX core_audit_at ON core_audit (at);

-- core_tasks：耗时任务。面板重启时由 core/jobs 把 running 改成 interrupted。
CREATE TABLE core_tasks (
    id          INTEGER PRIMARY KEY,
    task_id     TEXT    NOT NULL UNIQUE,     -- 对外编号（32 位随机十六进制）
    kind        TEXT    NOT NULL,            -- 类型，例如 appstore.install
    module      TEXT    NOT NULL DEFAULT '', -- 发起任务的模块
    status      TEXT    NOT NULL CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'interrupted')),
    created_at  TEXT    NOT NULL,            -- 创建时间（UTC）
    started_at  TEXT    NOT NULL DEFAULT '', -- 开始时间（UTC），还没开始时为空
    finished_at TEXT    NOT NULL DEFAULT '', -- 结束时间（UTC），还没结束时为空
    result      TEXT    NOT NULL DEFAULT '', -- 结果（JSON 文字）
    error_code  TEXT    NOT NULL DEFAULT '', -- 失败时统一错误的编号
    error_what  TEXT    NOT NULL DEFAULT '', -- 失败时统一错误的"出了什么事"
    error_fix   TEXT    NOT NULL DEFAULT ''  -- 失败时统一错误的"你该怎么做"
) STRICT;
CREATE INDEX core_tasks_status ON core_tasks (status);

-- core_guard：危险改动快照。同一类型同一时间只允许一个未确认的改动（需求 F1-07），由部分唯一索引保证。
CREATE TABLE core_guard (
    id           INTEGER PRIMARY KEY,
    token        TEXT    NOT NULL UNIQUE,     -- 确认令牌（32 位随机十六进制）
    kind         TEXT    NOT NULL,            -- 类型，例如 firewall
    snapshot_enc TEXT    NOT NULL,            -- 改前快照，加密保存（可能含密钥）
    deadline_at  TEXT    NOT NULL,            -- 截止时间（UTC），过了还没确认就自动恢复
    status       TEXT    NOT NULL CHECK (status IN ('pending', 'confirmed', 'reverted', 'failed')),
    reason       TEXT    NOT NULL DEFAULT '', -- 自动恢复或失败的原因
    created_at   TEXT    NOT NULL,            -- 创建时间（UTC）
    updated_at   TEXT    NOT NULL             -- 最后修改时间（UTC）
) STRICT;
CREATE UNIQUE INDEX core_guard_one_pending ON core_guard (kind) WHERE status = 'pending';
