// Package clock 属于地基层（core），负责时间：数据库和接口里一律存 UTC，显示给人看和定时一律按面板时区
// （设置项 settings.timezone，默认北京时间 Asia/Shanghai）（需求 F1-10，宪法第 31 条）。
//
// 时区数据库已经用 time/tzdata 打包进程序，最小化系统上没有时区数据也能用；代码里不写死任何时差。
// clock 不导入 store：面板时区由调用方用 ZoneFunc 传进来，避免两个包互相导入。
package clock
