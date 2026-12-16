package config

import (
	"regexp"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// DefaultTimezone 是面板默认时区：北京时间（宪法第 31 条）。
const DefaultTimezone = "Asia/Shanghai"

// 设置项键名。格式统一为"模块名.设置名"（02 号第四节），所有设置项存在 core_settings 表里。
const (
	// SettingTimezone 是面板时区，值是 IANA 时区名，例如 Asia/Shanghai；没有设置时用 DefaultTimezone。
	SettingTimezone = "settings.timezone"
)

// settingKeyPattern 是设置项键名的格式：模块名.设置名，都只用小写英文、数字、下划线，且以字母开头。
var settingKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// maxSettingKeyLen 限制键名长度，防止误把一大段内容当成键名存进数据库。
const maxSettingKeyLen = 128

// ValidateSettingKey 检查设置项键名是否符合"模块名.设置名"格式；不符合时返回 config.invalid_setting_key。
func ValidateSettingKey(key string) error {
	if len(key) > maxSettingKeyLen || !settingKeyPattern.MatchString(key) {
		return errs.New(errs.ConfigInvalidSettingKey, "", "").WithDetail("键名：" + truncate(key, 64))
	}
	return nil
}

// truncate 按字符截短写进错误详情的内容，避免把超长输入整段写进日志。
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "……"
}
