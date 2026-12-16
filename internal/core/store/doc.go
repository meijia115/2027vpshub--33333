// Package store 属于地基层（core），负责 SQLite 数据库：WAL 模式、busy_timeout=5000、单写连接防止锁库；按模块执行升级脚本并记录到 core_migrations；提供 _enc 加密字段读写；数据库文件权限 0600（需求 F1-02，02 号第四节）。
//
// 目前（地基第 1 步，F1-01）这里只是一个能编译通过的空包，还没有可执行代码，具体功能在后续交付中实现。
package store
