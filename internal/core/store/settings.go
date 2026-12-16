package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// zoneReadTimeout 是读取面板时区设置的最长时间；读不出来时 clock 会退回默认时区，不能让显示卡住。
const zoneReadTimeout = 5 * time.Second

// GetSetting 读取普通设置项。没有这一项时第二个返回值为 false。
// 加密保存的设置项用这个方法读不到明文，只会得到空字符串，请用 GetSecretSetting。
func (db *DB) GetSetting(ctx context.Context, key string) (string, bool, error) {
	if err := config.ValidateSettingKey(key); err != nil {
		return "", false, err
	}
	var value string
	err := db.r.QueryRowContext(ctx, "SELECT value FROM core_settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return value, true, nil
}

// SetSetting 保存普通设置项（新增或覆盖）。同名的加密值会被清掉，一个键只保存一种值。
func (db *DB) SetSetting(ctx context.Context, key, value string) error {
	if err := config.ValidateSettingKey(key); err != nil {
		return err
	}
	return db.upsert(ctx, key, value, "")
}

// SetSecretSetting 加密保存秘密设置项（值存进 value_enc 字段，value 字段留空）。
// 明文不会出现在数据库、日志和错误信息里。
func (db *DB) SetSecretSetting(ctx context.Context, key, plain string) error {
	if err := config.ValidateSettingKey(key); err != nil {
		return err
	}
	enc, err := db.Encrypt(plain)
	if err != nil {
		return err
	}
	return db.upsert(ctx, key, "", enc)
}

// GetSecretSetting 读取并解密秘密设置项。没有这一项（或这一项不是加密保存的）时第二个返回值为 false。
func (db *DB) GetSecretSetting(ctx context.Context, key string) (string, bool, error) {
	enc, ok, err := db.secretColumn(ctx, key)
	if err != nil || !ok {
		return "", false, err
	}
	plain, err := db.Decrypt(enc)
	if err != nil {
		return "", false, err
	}
	return plain, true, nil
}

// HasSecretSetting 判断秘密设置项是否已保存，给接口返回 has_xxx 用（接口里永远不返回明文，02 号第一节）。
func (db *DB) HasSecretSetting(ctx context.Context, key string) (bool, error) {
	_, ok, err := db.secretColumn(ctx, key)
	return ok, err
}

// DeleteSetting 删除设置项；本来就没有时不算错误。
func (db *DB) DeleteSetting(ctx context.Context, key string) error {
	if err := config.ValidateSettingKey(key); err != nil {
		return err
	}
	_, err := db.Exec(ctx, "DELETE FROM core_settings WHERE key = ?", key)
	return err
}

// TimezoneSource 返回给 clock.New 用的"取面板时区"函数，读取设置项 settings.timezone；没有设置时返回空字符串（用默认时区）。
func (db *DB) TimezoneSource() clock.ZoneFunc {
	return func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), zoneReadTimeout)
		defer cancel()
		v, _, err := db.GetSetting(ctx, config.SettingTimezone)
		return v, err
	}
}

// secretColumn 读出某个设置项加密后的值；没有这一项或值为空时第二个返回值为 false。
func (db *DB) secretColumn(ctx context.Context, key string) (string, bool, error) {
	if err := config.ValidateSettingKey(key); err != nil {
		return "", false, err
	}
	var enc string
	err := db.r.QueryRowContext(ctx, "SELECT value_enc FROM core_settings WHERE key = ?", key).Scan(&enc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return enc, enc != "", nil
}

// upsertSQL 新增一条设置项，键名已存在时改为覆盖。
const upsertSQL = "INSERT INTO core_settings (key, value, value_enc, updated_at) VALUES (?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, value_enc = excluded.value_enc, updated_at = excluded.updated_at"

// upsert 新增或覆盖一条设置项。
func (db *DB) upsert(ctx context.Context, key, value, enc string) error {
	_, err := db.Exec(ctx, upsertSQL, key, value, enc, clock.FormatUTC(clock.Now()))
	return err
}
