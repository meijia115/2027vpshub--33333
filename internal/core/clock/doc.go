// Package clock 属于地基层（core），负责时区：数据库一律存 UTC，显示和定时按面板时区（设置项 settings.timezone，默认 Asia/Shanghai）；代码里禁止写死时差（需求 F1-10，宪法第 31 条）。
//
// 目前（地基第 1 步，F1-01）这里只是一个能编译通过的空包，还没有可执行代码，具体功能在后续交付中实现。
package clock
