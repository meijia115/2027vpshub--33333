// Package store 属于地基层（core），负责面板唯一的 SQLite 数据库（需求 F1-02，02 号第四节）：
// 打开数据库（WAL、busy_timeout=5000、外键；写连接池只有 1 个连接，读连接池只读）、数据库文件及 -wal、-shm 权限 0600、
// 按模块执行编号升级脚本并记进 core_migrations（发现已执行过的脚本被改过就报错）、
// 地基自己的 5 张公共表（打包在 migrations/ 里）、普通和加密设置项读写、Encrypt / Decrypt。
//
// SQLite 驱动用纯 Go 的 modernc.org/sqlite，不需要 C 编译器。
package store
