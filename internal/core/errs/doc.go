// Package errs 属于地基层（core），提供全项目统一的中文错误格式（错误编号 + 出了什么事 + 你该怎么做，
// 外加只进日志的技术细节）和常用错误编号表（需求 F1-11，02 号第二节）。
//
// Error() 给日志用，技术细节会先经过秘密打码；ToPublic 给网页用，永远不带技术细节。
// 打码函数由 secret 包在启动时用 SetRedactor 登记，这样 errs 不用导入 secret，避免两个包互相导入。
package errs
