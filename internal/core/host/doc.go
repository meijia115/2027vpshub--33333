// Package host 属于地基层（core），读取主机信息：系统名称和版本、CPU 架构、内存和虚拟内存、硬盘剩余、云厂商识别（至少能识别 GCP）、公网 IPv4/IPv6、当前 SSH 端口、时间是否已同步（需求 F1-13）。
//
// 只读不写：文件路径一律来自 config.Paths，系统命令一律经过 execx.Runner，所以测试可以全部换成假的。
// SSH 端口是防火墙“永远放行 SSH”的依据，任何情况下都至少返回一个端口。
package host
