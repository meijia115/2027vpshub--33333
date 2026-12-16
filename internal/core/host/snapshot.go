package host

import "context"

// Snapshot 汇总全部主机信息，给 vps status 和概览页用。
// 某一项失败只在该项的 Err 字段里记下统一错误，其他项照常读取，整体永远不失败。
// 硬盘容量按 Paths.Root 所在的硬盘算：真实机器上就是根分区。
func (p *Probe) Snapshot(ctx context.Context) Info {
	var info Info
	info.OS, info.OSErr = p.OS(ctx)
	info.Arch = Arch()
	info.Memory, info.MemoryErr = p.Memory(ctx)
	info.Disk, info.DiskErr = DiskFree(p.Paths.Root)
	info.Cloud = p.Cloud(ctx)
	info.PublicIPs, info.PublicIPErr = p.PublicIPs(ctx)
	info.SSH, info.SSHErr = p.SSHPorts(ctx)
	info.TimeSync, info.TimeSyncErr = p.TimeSync(ctx)
	return info
}
