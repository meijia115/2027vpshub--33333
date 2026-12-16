// Package safefile 属于地基层（core），是改配置文件的唯一入口（需求 F1-06，宪法第 15 条）：
// 写同目录临时文件 → 检查命令检查临时文件 → 旧文件另存为 <文件名>.vpshub.bak → 改名替换 → 重载服务 →
// 重载后检查 → 不正常就换回旧文件并再重载一次；原来没有这个文件的，失败时删掉新文件。
//
// 另外提供 WriteAtomic（临时文件 + Sync + 改名）和 CreateAtomic（只在不存在时创建，绝不覆盖），
// 给其他地基包写非配置文件用。检查命令通过 execx.Runner 执行，重载服务通过 Reloader 接口执行。
package safefile
