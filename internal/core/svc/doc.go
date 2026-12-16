// Package svc 属于地基层（core），负责系统服务管理：启动、停止、重启、重载、开机自启开关、状态、最近 N 行日志；写服务文件时统一加上“失败自动重启、不限制重启次数”（需求 F1-08）。
//
// 所有操作都通过 execx.Runner 调用 systemctl、journalctl，不经过 shell；写服务文件走 safefile 的固定步骤，
// 新文件读不进 systemd 时自动换回旧文件。用法见同目录 README.md。
package svc
