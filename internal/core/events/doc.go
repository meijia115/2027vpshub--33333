// Package events 属于地基层（core），负责把任务进度推送给网页、写审计日志（含真实 IP，秘密打码），并提供进程内事件钩子 cert.renewed、site.before_delete、app.before_uninstall、app.after_uninstall（需求 F1-12，02 号第十节）。
//
// 目前（地基第 1 步，F1-01）这里只是一个能编译通过的空包，还没有可执行代码，具体功能在后续交付中实现。
package events
