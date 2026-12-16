package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// openTest 在临时目录里打开一个真的 SQLite 数据库，测试结束自动关闭；不碰任何系统目录。
func openTest(t *testing.T) (*DB, config.Paths) {
	t.Helper()
	p := config.ForRoot(t.TempDir())
	db, err := Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, p
}

func pragmaInt(t *testing.T, pool *sql.DB, name string) int {
	t.Helper()
	var v int
	if err := pool.QueryRowContext(context.Background(), "PRAGMA "+name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpenSetsUpDatabase(t *testing.T) {
	db, p := openTest(t)
	if db.Path() != p.Database {
		t.Fatalf("数据库路径不对：%q", db.Path())
	}
	for name, pool := range map[string]*sql.DB{"写连接池": db.w, "读连接池": db.r} {
		var mode string
		if err := pool.QueryRowContext(context.Background(), "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			t.Fatalf("%s 应该是 WAL 模式：%q %v", name, mode, err)
		}
		if v := pragmaInt(t, pool, "busy_timeout"); v != BusyTimeoutMillis {
			t.Fatalf("%s 的 busy_timeout 应为 5000，实际 %d", name, v)
		}
		if v := pragmaInt(t, pool, "foreign_keys"); v != 1 {
			t.Fatalf("%s 应该开启外键", name)
		}
	}
	if v := pragmaInt(t, db.r, "query_only"); v != 1 {
		t.Fatal("读连接池应该是只读的")
	}
	if v := pragmaInt(t, db.w, "query_only"); v != 0 {
		t.Fatal("写连接池不应该是只读的")
	}
	if n := db.w.Stats().MaxOpenConnections; n != 1 {
		t.Fatalf("写连接池应该只有 1 个连接，实际 %d", n)
	}
	if n := db.r.Stats().MaxOpenConnections; n != maxReadConns {
		t.Fatalf("读连接池应该有 %d 个连接，实际 %d", maxReadConns, n)
	}
	for _, table := range []string{"core_migrations", "core_settings", "core_audit", "core_tasks", "core_guard"} {
		var n int
		if err := db.QueryRow(context.Background(), "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&n); err != nil || n != 1 {
			t.Fatalf("公共表 %s 没有建好：%d %v", table, n, err)
		}
	}
	var module, filename, checksum, appliedAt string
	var version int
	err := db.QueryRow(context.Background(), "SELECT module, version, filename, checksum, applied_at FROM core_migrations").Scan(&module, &version, &filename, &checksum, &appliedAt)
	if err != nil || module != "core" || version != 1 || filename != "001_core_tables.sql" || len(checksum) != 64 {
		t.Fatalf("升级记录不对：%s %d %s %s %v", module, version, filename, checksum, err)
	}
	if ts, err := clock.ParseUTC(appliedAt); err != nil || time.Since(ts) > time.Hour || !strings.HasSuffix(appliedAt, "Z") {
		t.Fatalf("执行时间应该是 UTC：%q %v", appliedAt, err)
	}
	key, err := os.ReadFile(p.MasterKey)
	if err != nil || len(key) != secret.KeySize {
		t.Fatalf("master.key 没有生成：%d %v", len(key), err)
	}
}

func TestFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上不检查 Unix 文件权限")
	}
	db, p := openTest(t)
	if err := db.SetSetting(context.Background(), "demo.value", "x"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{p.Database, p.Database + "-wal", p.Database + "-shm", p.MasterKey} {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatalf("%s 不存在：%v", f, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s 的权限应为 0600，实际 %o", f, info.Mode().Perm())
		}
	}
	info, err := os.Stat(p.DataDir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("数据目录权限应为 0700：%v", err)
	}
}

func TestReopenKeepsDataAndKey(t *testing.T) {
	p := config.ForRoot(t.TempDir())
	ctx := context.Background()
	db, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	fake := "FAKE_SECRET_store_reopen"
	if err := db.SetSecretSetting(ctx, "demo.token", fake); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	keyBefore, _ := os.ReadFile(p.MasterKey)
	db2, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	got, ok, err := db2.GetSecretSetting(ctx, "demo.token")
	if err != nil || !ok || got != fake {
		t.Fatalf("重新打开后应该还能解开：%q %v %v", got, ok, err)
	}
	keyAfter, _ := os.ReadFile(p.MasterKey)
	if string(keyBefore) != string(keyAfter) {
		t.Fatal("重新打开时 master.key 被改动了")
	}
	var n int
	if err := db2.QueryRow(ctx, "SELECT count(*) FROM core_migrations WHERE module = 'core'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("已执行的脚本不应该重复执行：%d %v", n, err)
	}
}

func TestOpenBadMasterKey(t *testing.T) {
	p := config.ForRoot(t.TempDir())
	if err := os.MkdirAll(p.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.MasterKey, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(context.Background(), p)
	if !errs.Is(err, errs.SecretKeyInvalid) {
		t.Fatalf("master.key 长度不对时应该拒绝启动：%v", err)
	}
	data, _ := os.ReadFile(p.MasterKey)
	if string(data) != "short" {
		t.Fatal("坏的 master.key 被覆盖了")
	}
	if _, err := os.Stat(p.Database); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("master.key 不对时不应该创建数据库")
	}
}

func TestOpenErrors(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	blocker := filepath.Join(root, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, config.ForRoot(blocker)); !errs.Is(err, errs.StoreOpenFailed) {
		t.Fatalf("数据目录建不出来时应该返回 store.open_failed：%v", err)
	}
	key, err := secret.NewKey(make([]byte, secret.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWithKey(ctx, filepath.Join(root, "a.db"), nil); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("没有钥匙时应该报错：%v", err)
	}
	for _, bad := range []string{"relative.db", filepath.Join(root, "a?mode=ro.db"), filepath.Join(root, "a#b.db")} {
		if _, err := OpenWithKey(ctx, bad, key); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("路径 %q 应该被拒绝：%v", bad, err)
		}
	}
	if _, err := OpenWithKey(ctx, filepath.Join(blocker, "a.db"), key); !errs.Is(err, errs.StoreOpenFailed) {
		t.Fatalf("目录建不出来时应该返回 store.open_failed：%v", err)
	}
	dirAsDB := filepath.Join(root, "dir.db")
	if err := os.Mkdir(dirAsDB, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWithKey(ctx, dirAsDB, key); !errs.Is(err, errs.StoreOpenFailed) {
		t.Fatalf("数据库路径是目录时应该返回 store.open_failed：%v", err)
	}
	notDB := filepath.Join(root, "not.db")
	if err := os.WriteFile(notDB, []byte(strings.Repeat("这不是数据库文件", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWithKey(ctx, notDB, key); !errs.Is(err, errs.StoreOpenFailed) {
		t.Fatalf("不是数据库的文件应该打不开：%v", err)
	}
}

func scripts(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, body := range files {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

func countMigrations(t *testing.T, db *DB, module string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM core_migrations WHERE module = ?", module).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func tableExists(t *testing.T, db *DB, name string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestMigrateRunsInOrderAndSkipsApplied(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	files := map[string]string{
		"001_init.sql": "CREATE TABLE demo_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL);",
		"002_more.sql": "ALTER TABLE demo_items ADD COLUMN note TEXT NOT NULL DEFAULT '';\nCREATE INDEX demo_items_name ON demo_items (name);\n",
		"README.md":    "不是脚本，应该被忽略",
		"sub/x.sql":    "子目录里的文件不理会",
	}
	if err := db.Migrate(ctx, "demo", scripts(files)); err != nil {
		t.Fatal(err)
	}
	if n := countMigrations(t, db, "demo"); n != 2 {
		t.Fatalf("应该记录 2 个脚本，实际 %d", n)
	}
	if _, err := db.Exec(ctx, "INSERT INTO demo_items (name, note) VALUES (?, ?)", "a", "b"); err != nil {
		t.Fatalf("两个脚本都应该已生效：%v", err)
	}
	// 再执行一次：全部跳过，不报错。
	if err := db.Migrate(ctx, "demo", scripts(files)); err != nil {
		t.Fatal(err)
	}
	files["003_extra.sql"] = "CREATE TABLE demo_extra (id INTEGER PRIMARY KEY);"
	if err := db.Migrate(ctx, "demo", scripts(files)); err != nil {
		t.Fatal(err)
	}
	if n := countMigrations(t, db, "demo"); n != 3 || !tableExists(t, db, "demo_extra") {
		t.Fatalf("新增的 003 应该执行，记录数 %d", n)
	}
	if err := db.Migrate(ctx, "empty", scripts(nil)); err != nil {
		t.Fatalf("没有脚本的模块不应该报错：%v", err)
	}
}

func TestMigrateDetectsChangedScript(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, "demo", scripts(map[string]string{"001_init.sql": "CREATE TABLE demo_a (id INTEGER);"})); err != nil {
		t.Fatal(err)
	}
	cases := map[string]map[string]string{
		"内容被改": {"001_init.sql": "CREATE TABLE demo_a (id INTEGER, x TEXT);"},
		"改了名字": {"001_other.sql": "CREATE TABLE demo_a (id INTEGER);"},
		"脚本没了": {},
	}
	for name, files := range cases {
		err := db.Migrate(ctx, "demo", scripts(files))
		if !errs.Is(err, errs.StoreMigrateFailed) {
			t.Fatalf("%s：应该返回 store.migrate_failed：%v", name, err)
		}
	}
	files := map[string]string{"001_init.sql": "CREATE TABLE demo_a (id INTEGER, x TEXT);", "002_next.sql": "CREATE TABLE demo_b (id INTEGER);"}
	if err := db.Migrate(ctx, "demo", scripts(files)); err == nil || !strings.Contains(err.Error(), "被改过") {
		t.Fatalf("改过的脚本没有被发现：%v", err)
	}
	if tableExists(t, db, "demo_b") {
		t.Fatal("发现脚本被改过时不应该再执行新脚本")
	}
}

func TestMigrateRejectsBadScriptSets(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	cases := []struct {
		name  string
		files map[string]string
	}{
		{"跳号", map[string]string{"001_a.sql": "SELECT 1;", "003_c.sql": "SELECT 1;"}},
		{"编号重复", map[string]string{"001_a.sql": "SELECT 1;", "001_b.sql": "SELECT 1;"}},
		{"不从1开始", map[string]string{"002_a.sql": "SELECT 1;"}},
		{"编号为0", map[string]string{"000_a.sql": "SELECT 1;"}},
		{"文件名不对", map[string]string{"1_a.sql": "SELECT 1;"}},
		{"说明有大写", map[string]string{"001_Init.sql": "SELECT 1;"}},
		{"说明有横线", map[string]string{"001_a-b.sql": "SELECT 1;"}},
		{"编号是四位", map[string]string{"0001_a.sql": "SELECT 1;"}},
		{"没有说明", map[string]string{"001.sql": "SELECT 1;"}},
		{"说明为空", map[string]string{"001_.sql": "SELECT 1;"}},
	}
	for _, c := range cases {
		if err := db.Migrate(ctx, "demo", scripts(c.files)); !errs.Is(err, errs.StoreMigrateFailed) {
			t.Fatalf("%s：应该返回 store.migrate_failed：%v", c.name, err)
		}
	}
	if n := countMigrations(t, db, "demo"); n != 0 {
		t.Fatalf("脚本集有问题时一个都不应该执行，实际记录 %d 个", n)
	}
	for _, bad := range []string{"", "Demo", "1demo", "de-mo", "de.mo"} {
		if err := db.Migrate(ctx, bad, scripts(nil)); !errs.Is(err, errs.StoreMigrateFailed) {
			t.Fatalf("模块名 %q 应该被拒绝：%v", bad, err)
		}
	}
	if err := db.Migrate(ctx, "demo", nil); !errs.Is(err, errs.StoreMigrateFailed) {
		t.Fatalf("没有脚本来源时应该报错：%v", err)
	}
	if err := db.Migrate(ctx, "demo", brokenFS{}); !errs.Is(err, errs.StoreMigrateFailed) {
		t.Fatalf("读不出脚本时应该报错：%v", err)
	}
}

// brokenFS 是一个怎么读都失败的文件系统。
type brokenFS struct{}

func (brokenFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

func TestMigrateFailedScriptIsRolledBack(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	files := map[string]string{
		"001_ok.sql":  "CREATE TABLE demo_ok (id INTEGER);",
		"002_bad.sql": "CREATE TABLE demo_half (id INTEGER);\nCREATE TABL demo_broken (id INTEGER);",
	}
	err := db.Migrate(ctx, "demo", scripts(files))
	if !errs.Is(err, errs.StoreMigrateFailed) || !strings.Contains(err.Error(), "002_bad.sql") {
		t.Fatalf("写错的脚本应该返回 store.migrate_failed 并写明文件名：%v", err)
	}
	if !tableExists(t, db, "demo_ok") || tableExists(t, db, "demo_half") {
		t.Fatal("001 应该已生效，002 的改动应该全部撤销")
	}
	if n := countMigrations(t, db, "demo"); n != 1 {
		t.Fatalf("失败的脚本不应该被记录，实际记录 %d 个", n)
	}
}

func TestSettings(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	if _, ok, err := db.GetSetting(ctx, config.SettingTimezone); err != nil || ok {
		t.Fatalf("还没设置时应该读不到：%v %v", ok, err)
	}
	if err := db.SetSetting(ctx, config.SettingTimezone, "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(ctx, config.SettingTimezone, "Asia/Tokyo"); err != nil {
		t.Fatal(err)
	}
	v, ok, err := db.GetSetting(ctx, config.SettingTimezone)
	if err != nil || !ok || v != "Asia/Tokyo" {
		t.Fatalf("设置项应该被覆盖：%q %v %v", v, ok, err)
	}
	if err := db.DeleteSetting(ctx, config.SettingTimezone); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := db.GetSetting(ctx, config.SettingTimezone); ok {
		t.Fatal("删除后不应该还能读到")
	}
	if err := db.DeleteSetting(ctx, config.SettingTimezone); err != nil {
		t.Fatalf("删除不存在的设置项不应该报错：%v", err)
	}
}

func TestSettingKeyValidation(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	fake := "FAKE_SECRET_store_badkey"
	bad := "bad key"
	checks := map[string]error{
		"GetSetting":       func() error { _, _, err := db.GetSetting(ctx, bad); return err }(),
		"SetSetting":       db.SetSetting(ctx, bad, "x"),
		"SetSecretSetting": db.SetSecretSetting(ctx, bad, fake),
		"GetSecretSetting": func() error { _, _, err := db.GetSecretSetting(ctx, bad); return err }(),
		"HasSecretSetting": func() error { _, err := db.HasSecretSetting(ctx, bad); return err }(),
		"DeleteSetting":    db.DeleteSetting(ctx, bad),
	}
	for name, err := range checks {
		if !errs.Is(err, errs.ConfigInvalidSettingKey) {
			t.Fatalf("%s：键名格式不对应该返回 config.invalid_setting_key：%v", name, err)
		}
		if strings.Contains(err.Error(), fake) {
			t.Fatalf("%s：错误里出现了假秘密：%v", name, err)
		}
	}
}

// TestSecretSettings 是 T-08 在 store 这一处的检查：假秘密加密保存后，数据库文件、报错里都看不到它。
func TestSecretSettings(t *testing.T) {
	db, p := openTest(t)
	ctx := context.Background()
	fake := "FAKE_SECRET_store_value_" + "0001"
	if has, err := db.HasSecretSetting(ctx, "demo.api_token"); err != nil || has {
		t.Fatalf("还没保存时不应该有：%v %v", has, err)
	}
	if err := db.SetSecretSetting(ctx, "demo.api_token", fake); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.GetSecretSetting(ctx, "demo.api_token")
	if err != nil || !ok || got != fake {
		t.Fatalf("解密结果不对：%q %v %v", got, ok, err)
	}
	if has, err := db.HasSecretSetting(ctx, "demo.api_token"); err != nil || !has {
		t.Fatalf("保存后应该有：%v %v", has, err)
	}
	plain, ok, err := db.GetSetting(ctx, "demo.api_token")
	if err != nil || !ok || plain != "" {
		t.Fatalf("普通读法不应该读到秘密：%q %v %v", plain, ok, err)
	}
	var enc string
	if err := db.QueryRow(ctx, "SELECT value_enc FROM core_settings WHERE key = ?", "demo.api_token").Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "v1:") || strings.Contains(enc, fake) {
		t.Fatalf("value_enc 里应该是密文：%q", enc)
	}
	for _, f := range []string{p.Database, p.Database + "-wal"} {
		data, err := os.ReadFile(f)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		if strings.Contains(string(data), fake) {
			t.Fatalf("%s 里出现了明文秘密", f)
		}
	}
	// 密文被破坏时报错，错误里不带明文和密文。
	if _, err := db.Exec(ctx, "UPDATE core_settings SET value_enc = ? WHERE key = ?", "v1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "demo.api_token"); err != nil {
		t.Fatal(err)
	}
	_, ok, err = db.GetSecretSetting(ctx, "demo.api_token")
	if ok || !errs.Is(err, errs.SecretDecryptFailed) || strings.Contains(err.Error(), fake) {
		t.Fatalf("密文损坏时应该返回 secret.decrypt_failed 且不带明文：%v %v", ok, err)
	}
	// 改成普通值后，秘密值被清掉。
	if err := db.SetSetting(ctx, "demo.api_token", "plain"); err != nil {
		t.Fatal(err)
	}
	if has, _ := db.HasSecretSetting(ctx, "demo.api_token"); has {
		t.Fatal("改成普通值后不应该还留着秘密值")
	}
	if _, ok, err := db.GetSecretSetting(ctx, "missing.key"); err != nil || ok {
		t.Fatalf("不存在的秘密设置项应该读不到：%v %v", ok, err)
	}
}

func TestEncryptDecrypt(t *testing.T) {
	db, _ := openTest(t)
	enc, err := db.Encrypt("FAKE_SECRET_store_enc")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := db.Decrypt(enc); err != nil || got != "FAKE_SECRET_store_enc" {
		t.Fatalf("加解密不对：%q %v", got, err)
	}
	if _, err := db.Decrypt("v1:bad"); !errs.Is(err, errs.SecretDecryptFailed) {
		t.Fatalf("坏密文应该报错：%v", err)
	}
}

func TestTimezoneSource(t *testing.T) {
	db, _ := openTest(t)
	c := clock.New(db.TimezoneSource())
	ts := time.Date(2026, 12, 16, 1, 20, 0, 0, time.UTC)
	if got := c.Format(ts); got != "2026-12-16 09:20:00" {
		t.Fatalf("没有设置时应该按北京时间显示：%q", got)
	}
	if err := db.SetSetting(context.Background(), config.SettingTimezone, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	if got := c.Format(ts); got != "2026-12-15 20:20:00" {
		t.Fatalf("改时区后显示应该跟着变：%q", got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.TimezoneSource()(); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库关闭后读取时区应该报错：%v", err)
	}
	if got := c.Format(ts); got != "2026-12-16 09:20:00" {
		t.Fatalf("读不到时区时应该退回北京时间：%q", got)
	}
}

func TestClosedDatabaseErrors(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.GetSecretSetting(ctx, "demo.key"); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库关闭后读秘密设置应该报错：%v", err)
	}
	if err := db.SetSetting(ctx, "demo.key", "x"); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库关闭后写设置应该报错：%v", err)
	}
	if err := db.Migrate(ctx, "demo", scripts(map[string]string{"001_a.sql": "SELECT 1;"})); !errs.Is(err, errs.StoreMigrateFailed) {
		t.Fatalf("数据库关闭后执行升级脚本应该报错：%v", err)
	}
	if err := db.Tx(ctx, func(*sql.Tx) error { return nil }); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库关闭后开事务应该报错：%v", err)
	}
}

func TestExecQueryTx(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, "demo", scripts(map[string]string{"001_init.sql": "CREATE TABLE demo_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL);"})); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO demo_items (name) VALUES (?)", "first"); err != nil {
		t.Fatal(err)
	}
	err := db.Tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO demo_items (name) VALUES (?)", "second")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("中途出错")
	err = db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO demo_items (name) VALUES (?)", "rolled-back"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("事务函数的错误应该原样返回：%v", err)
	}
	rows, err := db.Query(ctx, "SELECT name FROM demo_items ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "first,second" {
		t.Fatalf("出错的事务应该回滚：%v", names)
	}
	if _, err := db.Exec(ctx, "INSERT INTO no_such_table VALUES (1)"); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("写错的语句应该返回 store.query_failed：%v", err)
	}
	if _, err := db.Query(ctx, "SELECT * FROM no_such_table"); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("写错的查询应该返回 store.query_failed：%v", err)
	}
	if _, err := db.r.ExecContext(ctx, "INSERT INTO demo_items (name) VALUES ('x')"); err == nil {
		t.Fatal("读连接池应该写不进去")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := db.Tx(canceled, func(*sql.Tx) error { return nil }); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("已取消时开事务应该报错：%v", err)
	}
	// 事务函数 panic 时也要交还唯一的写连接，之后的写操作不能被卡住。
	func() {
		defer func() { _ = recover() }()
		_ = db.Tx(ctx, func(*sql.Tx) error { panic("模拟程序错误") })
	}()
	done := make(chan error, 1)
	go func() {
		_, err := db.Exec(ctx, "INSERT INTO demo_items (name) VALUES (?)", "after-panic")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("事务 panic 后写连接没有交还")
	}
}

func TestConcurrentWrites(t *testing.T) {
	db, _ := openTest(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errCh := make(chan error, 40)
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			errCh <- db.SetSetting(ctx, "demo.k"+strconv.Itoa(i), strconv.Itoa(i))
		}(i)
		go func() {
			defer wg.Done()
			_, _, err := db.GetSetting(ctx, config.SettingTimezone)
			errCh <- err
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("同时读写时出错（可能锁库）：%v", err)
		}
	}
	var n int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM core_settings WHERE key LIKE 'demo.k%'").Scan(&n); err != nil || n != 20 {
		t.Fatalf("应该写入 20 条：%d %v", n, err)
	}
}

func TestCoreMigrationsEmbedded(t *testing.T) {
	entries, err := fs.ReadDir(coreMigrations(), ".")
	if err != nil || len(entries) == 0 || entries[0].Name() != "001_core_tables.sql" {
		t.Fatalf("地基升级脚本没有打包进程序：%v %v", entries, err)
	}
}
