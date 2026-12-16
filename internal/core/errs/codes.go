package errs

import "sort"

// 常用错误编号。编号一旦用上不得改名（网页和文档会按编号显示帮助，02 号第二节）。
const (
	CoreInvalidArgument = "core.invalid_argument"
	CoreNotFound        = "core.not_found"
	CoreConflict        = "core.conflict"
	CoreInternal        = "core.internal"
	CoreCanceled        = "core.canceled"

	FetchAllSourcesFailed   = "fetch.all_sources_failed"
	FetchChecksumMismatch   = "fetch.checksum_mismatch"
	FirewallLockoutBlocked  = "firewall.lockout_blocked"
	EdgeSelfcheckFailed     = "edge.selfcheck_failed"
	ConfigInvalidPath       = "config.invalid_path"
	ConfigInvalidSettingKey = "config.invalid_setting_key"

	ClockInvalidTimezone = "clock.invalid_timezone"
	ClockInvalidSchedule = "clock.invalid_schedule"

	SecretKeyInvalid     = "secret.key_invalid"
	SecretKeyWriteFailed = "secret.key_write_failed"
	SecretEncryptFailed  = "secret.encrypt_failed"
	SecretDecryptFailed  = "secret.decrypt_failed"
	SecretHashInvalid    = "secret.hash_invalid"
	SecretRandomFailed   = "secret.random_failed"

	ExecxNotAllowed = "execx.not_allowed"
	ExecxTimeout    = "execx.timeout"
	ExecxFailed     = "execx.failed"
	ExecxCanceled   = "execx.canceled"

	SafefileWriteFailed    = "safefile.write_failed"
	SafefileCheckFailed    = "safefile.check_failed"
	SafefileReloadFailed   = "safefile.reload_failed"
	SafefileVerifyFailed   = "safefile.verify_failed"
	SafefileRollbackFailed = "safefile.rollback_failed"

	StoreOpenFailed    = "store.open_failed"
	StoreMigrateFailed = "store.migrate_failed"
	StoreQueryFailed   = "store.query_failed"

	HostReadFailed      = "host.read_failed"
	HostUnsupported     = "host.unsupported"
	HostPublicIPUnknown = "host.public_ip_unknown"

	SvcInvalidName  = "svc.invalid_name"
	SvcActionFailed = "svc.action_failed"
	SvcInvalidUnit  = "svc.invalid_unit"

	EventsUnknownHook  = "events.unknown_hook"
	EventsHookRejected = "events.hook_rejected"

	JobsLowMemory   = "jobs.low_memory"
	JobsInterrupted = "jobs.interrupted"

	GuardBusy            = "guard.busy"
	GuardApplyFailed     = "guard.apply_failed"
	GuardSelfcheckFailed = "guard.selfcheck_failed"
	GuardTokenInvalid    = "guard.token_invalid"
	GuardPersistFailed   = "guard.persist_failed"
	GuardRestoreFailed   = "guard.restore_failed"
	GuardUnknownKind     = "guard.unknown_kind"
)

// Entry 是编号表里的一条：编号和默认的中文说明。
type Entry struct {
	Code string
	What string
	Fix  string
}

// table 是常用错误编号表。默认说明写得比较笼统，调用方可以在 New 里给出更具体的说明。
var table = map[string]Entry{
	CoreInvalidArgument: {CoreInvalidArgument, "填写的内容或调用参数不对", "请检查填写的内容后重试"},
	CoreNotFound:        {CoreNotFound, "要找的内容不存在", "请刷新页面后重试；仍然找不到请把日志发给我"},
	CoreConflict:        {CoreConflict, "和正在进行的操作冲突", "请等当前操作完成后再试"},
	CoreInternal:        {CoreInternal, "面板内部出错了", "请把日志发给我"},
	CoreCanceled:        {CoreCanceled, "操作已被取消", "需要的话请重新操作"},

	FetchAllSourcesFailed:   {FetchAllSourcesFailed, "从 FTP 和 GitHub 都没能下载到需要的文件", "检查服务器能否上网，稍后再试"},
	FetchChecksumMismatch:   {FetchChecksumMismatch, "下载的文件和存档指纹不一致，已停止安装", "稍后重试；多次出现请检查仓库文件是否被改动"},
	FirewallLockoutBlocked:  {FirewallLockoutBlocked, "这条规则会挡住 SSH 端口，已拒绝", "换一个端口，或不要对 SSH 端口下拒绝规则"},
	EdgeSelfcheckFailed:     {EdgeSelfcheckFailed, "切换后从 443 访问不到面板，已自动恢复原来的设置", "查看任务日志里的检查结果"},
	ConfigInvalidPath:       {ConfigInvalidPath, "路径不安全或格式不对，已拒绝", "路径里不能有 ..、斜杠或空名字，请检查后重试"},
	ConfigInvalidSettingKey: {ConfigInvalidSettingKey, "设置项名称格式不对", "设置项名称要写成\"模块名.设置名\"，只用小写英文、数字和下划线"},

	ClockInvalidTimezone: {ClockInvalidTimezone, "面板时区名称无效，已改用北京时间（Asia/Shanghai）", "请在系统设置里重新选择时区"},
	ClockInvalidSchedule: {ClockInvalidSchedule, "定时时间不对", "小时要在 0～23 之间，分钟要在 0～59 之间"},

	SecretKeyInvalid:     {SecretKeyInvalid, "master.key 读不出来或长度不对，为了不让已加密的数据作废，面板已停止使用它", "不要删除或覆盖 master.key；请从备份恢复原来的 master.key 后再启动"},
	SecretKeyWriteFailed: {SecretKeyWriteFailed, "无法创建 master.key", "请检查数据目录的权限和硬盘剩余空间"},
	SecretEncryptFailed:  {SecretEncryptFailed, "加密数据失败", "请把日志发给我"},
	SecretDecryptFailed:  {SecretDecryptFailed, "加密保存的数据解不开", "master.key 可能被换过；请从备份恢复原来的 master.key"},
	SecretHashInvalid:    {SecretHashInvalid, "保存的密码格式不对，无法验证", "请用 vps password 命令重置密码"},
	SecretRandomFailed:   {SecretRandomFailed, "生成安全随机数失败", "请稍后重试；多次出现请把日志发给我"},

	ExecxNotAllowed: {ExecxNotAllowed, "要执行的程序不在允许名单里，已拒绝", "请把日志发给我"},
	ExecxTimeout:    {ExecxTimeout, "系统命令执行超时，已强制结束", "稍后重试；多次出现请把日志发给我"},
	ExecxFailed:     {ExecxFailed, "系统命令执行失败", "查看任务日志里的命令输出"},
	ExecxCanceled:   {ExecxCanceled, "系统命令被取消，已强制结束", "需要的话请重新操作"},

	SafefileWriteFailed:    {SafefileWriteFailed, "写入文件失败，原来的文件没有改动", "请检查硬盘剩余空间和目录权限"},
	SafefileCheckFailed:    {SafefileCheckFailed, "新配置没通过检查，原来的配置没有改动", "查看任务日志里的检查结果，修改后再保存"},
	SafefileReloadFailed:   {SafefileReloadFailed, "新配置生效时服务重载失败，已自动换回原来的配置", "查看任务日志里的服务日志"},
	SafefileVerifyFailed:   {SafefileVerifyFailed, "新配置生效后服务不正常，已自动换回原来的配置", "查看任务日志里的检查结果"},
	SafefileRollbackFailed: {SafefileRollbackFailed, "新配置失败，换回原来的配置也失败了，需要手动处理", "请立即把日志发给我，不要再做其他改动"},

	StoreOpenFailed:    {StoreOpenFailed, "打不开面板数据库", "请检查数据目录的权限和硬盘剩余空间"},
	StoreMigrateFailed: {StoreMigrateFailed, "数据库升级失败，已停止启动以免数据出错", "请把日志发给我，不要手动修改数据库"},
	StoreQueryFailed:   {StoreQueryFailed, "读写面板数据库失败", "请稍后重试；多次出现请把日志发给我"},

	HostReadFailed:      {HostReadFailed, "读取主机信息失败", "请把日志发给我"},
	HostUnsupported:     {HostUnsupported, "这台机器上不支持读取这项信息", "请把日志发给我"},
	HostPublicIPUnknown: {HostPublicIPUnknown, "没能自动查到服务器的公网 IP", "请在系统设置里手动填写公网 IP"},

	SvcInvalidName:  {SvcInvalidName, "服务名称不对，已拒绝", "请把日志发给我"},
	SvcActionFailed: {SvcActionFailed, "操作系统服务失败", "查看该服务的最近日志"},
	SvcInvalidUnit:  {SvcInvalidUnit, "服务文件内容不对，已拒绝", "请把日志发给我"},

	EventsUnknownHook:  {EventsUnknownHook, "使用了没有登记的事件钩子", "请把日志发给我"},
	EventsHookRejected: {EventsHookRejected, "有模块不同意这次操作，已停止", "按提示先处理相关内容后再试"},

	JobsLowMemory:   {JobsLowMemory, "服务器空闲内存不够，任务推迟 30 分钟后仍无法执行", "关掉暂时不用的软件后再试"},
	JobsInterrupted: {JobsInterrupted, "面板重启，这个任务被中断了", "需要的话请重新操作"},

	GuardBusy:            {GuardBusy, "上一个危险改动还在等你确认，请先确认或恢复它", "在页面顶部的倒计时条上点“确认保留”或“立即恢复”"},
	GuardApplyFailed:     {GuardApplyFailed, "改动没能生效，已恢复原来的设置", "查看任务日志里的原因"},
	GuardSelfcheckFailed: {GuardSelfcheckFailed, "改动后自检不通过，已自动恢复原来的设置", "查看任务日志里的检查结果"},
	GuardTokenInvalid:    {GuardTokenInvalid, "确认链接已失效（已用过、已过期或不正确）", "如果设置已经恢复，请重新操作一次"},
	GuardPersistFailed:   {GuardPersistFailed, "设置已保留，但没能保存到硬盘，服务器重启后会回到原来的设置", "请把日志发给我"},
	GuardRestoreFailed:   {GuardRestoreFailed, "自动恢复失败，需要手动处理", "请用 SSH 登录服务器执行 vps firewall-reset 或 vps xray-reset"},
	GuardUnknownKind:     {GuardUnknownKind, "使用了没有登记的危险改动类型", "请把日志发给我"},
}

// Lookup 查编号表里的默认说明。
func Lookup(code string) (Entry, bool) {
	e, ok := table[code]
	return e, ok
}

// Codes 按字母顺序返回编号表里的全部编号，给文档和测试核对用。
func Codes() []string {
	codes := make([]string, 0, len(table))
	for c := range table {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	return codes
}
