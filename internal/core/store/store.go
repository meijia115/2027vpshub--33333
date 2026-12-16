package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // 纯 Go 的 SQLite 驱动，不需要 C 编译器（CGO_ENABLED=0 也能用）

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/safefile"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// FilePerm 是数据库文件及 -wal、-shm 文件的权限：只有 root 能读写（需求 F1-02）。
const FilePerm fs.FileMode = 0o600

// dirPerm 是数据目录的权限：含秘密的目录 0700（02 号第一节）。
const dirPerm fs.FileMode = 0o700

// BusyTimeoutMillis 是遇到数据库被锁时最多等待的毫秒数（需求 F1-02）。
const BusyTimeoutMillis = 5000

// maxReadConns 是读连接池的连接数上限。每个连接有自己的页缓存，1GB 小机器上不宜太多。
const maxReadConns = 4

// 连接参数。写连接池只有 1 个连接（同一时间只有一个写操作，不会互相锁住），开启 WAL、外键，
// 事务一开始就拿写锁（_txlock=immediate），避免"先读后写"的事务在升级成写锁时失败。
// 读连接池最多 4 个连接，设成只读（query_only），即使误用也写不进去；WAL 模式下读不会挡住写。
const (
	writeParams = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	readParams  = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=query_only(1)"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// DB 是面板唯一的数据库。写操作走只有 1 个连接的写连接池，读操作走读连接池。
type DB struct {
	path string
	w    *sql.DB
	r    *sql.DB
	key  *secret.Key
}

// Open 打开面板数据库：准备数据目录（0700）→ 读取或首次生成 master.key → 打开数据库（0600、WAL、busy_timeout=5000）
// → 执行地基自己的升级脚本（建好 5 张公共表）。路径全部来自 config.Paths，测试用 config.ForRoot 换到临时目录。
func Open(ctx context.Context, p config.Paths) (*DB, error) {
	for _, dir := range []string{p.DataDir, filepath.Dir(p.MasterKey), filepath.Dir(p.Database)} {
		if err := os.MkdirAll(dir, dirPerm); err != nil {
			return nil, errs.Wrap(err, errs.StoreOpenFailed, "", "")
		}
	}
	key, err := secret.LoadOrCreate(p.MasterKey, safefile.CreateAtomic)
	if err != nil {
		return nil, err
	}
	return OpenWithKey(ctx, p.Database, key)
}

// OpenWithKey 用已经准备好的加密钥匙打开指定路径的数据库，并执行地基自己的升级脚本。
func OpenWithKey(ctx context.Context, path string, key *secret.Key) (*DB, error) {
	if key == nil {
		return nil, errs.New(errs.CoreInvalidArgument, "没有提供加密钥匙", "请把日志发给我")
	}
	// 数据库路径会拼进连接参数，带 ? 或 # 会被误当成参数，所以不接受。
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "?#") {
		return nil, errs.New(errs.CoreInvalidArgument, "数据库路径必须是绝对路径，且不能带 ? 或 #", "").WithDetail(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return nil, errs.Wrap(err, errs.StoreOpenFailed, "", "")
	}
	// 先用 0600 创建一个空文件，SQLite 会把空文件当成新数据库；这样数据库从一开始就不会被别的用户读到。
	if err := safefile.CreateAtomic(path, nil, FilePerm); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, errs.Wrap(err, errs.StoreOpenFailed, "", "")
	}
	db := &DB{path: path, key: key}
	var err error
	if db.w, err = openPool(ctx, path+"?"+writeParams, 1); err != nil {
		return nil, err
	}
	if err := db.checkJournalMode(ctx); err != nil {
		db.closeQuietly()
		return nil, err
	}
	if db.r, err = openPool(ctx, path+"?"+readParams, maxReadConns); err != nil {
		db.closeQuietly()
		return nil, err
	}
	if err := db.Migrate(ctx, "core", coreMigrations()); err != nil {
		db.closeQuietly()
		return nil, err
	}
	if err := db.fixPermissions(); err != nil {
		db.closeQuietly()
		return nil, err
	}
	return db, nil
}

// closeQuietly 在打开过程中出错时释放已经打开的连接；此时要返回的是打开失败的原因，关闭本身的错误不再另外报告。
func (db *DB) closeQuietly() {
	_ = db.Close()
}

// openPool 打开一个连接池并确认能连上；连接参数在每个新连接上都会生效。
func openPool(ctx context.Context, dsn string, maxConns int) (*sql.DB, error) {
	pool, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errs.Wrap(err, errs.StoreOpenFailed, "", "")
	}
	pool.SetMaxOpenConns(maxConns)
	pool.SetMaxIdleConns(maxConns)
	if err := pool.PingContext(ctx); err != nil {
		// 连接没打开成功，关闭只是释放资源，关闭本身的错误没有意义。
		_ = pool.Close()
		return nil, errs.Wrap(err, errs.StoreOpenFailed, "", "")
	}
	return pool, nil
}

// checkJournalMode 确认数据库确实处在 WAL 模式；某些文件系统不支持 WAL，这时宁可报错也不悄悄降级。
func (db *DB) checkJournalMode(ctx context.Context) error {
	var mode string
	if err := db.w.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return errs.Wrap(err, errs.StoreOpenFailed, "", "")
	}
	if !strings.EqualFold(mode, "wal") {
		return errs.New(errs.StoreOpenFailed, "数据库没能切换到 WAL 模式", "").WithDetail("journal_mode=" + mode)
	}
	return nil
}

// fixPermissions 把数据库文件和 -wal、-shm 文件的权限设为 0600。SQLite 创建 -wal、-shm 时沿用数据库文件的权限，
// 这里再确认一遍，防止系统 umask 或以前的文件权限不对。还没生成的文件跳过。
func (db *DB) fixPermissions() error {
	for _, p := range []string{db.path, db.path + "-wal", db.path + "-shm"} {
		if err := os.Chmod(p, FilePerm); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errs.Wrap(err, errs.StoreOpenFailed, "", "")
		}
	}
	return nil
}

// coreMigrations 返回地基自己的升级脚本（打包在程序里）。
func coreMigrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		// migrations 目录是编译时打包进来的，fs.Sub 只会因为目录名写错而失败，属于程序错误。
		panic(err)
	}
	return sub
}

// Path 返回数据库文件的路径。
func (db *DB) Path() string {
	return db.path
}

// Close 关闭数据库的全部连接。
func (db *DB) Close() error {
	var list []error
	if db.r != nil {
		list = append(list, db.r.Close())
	}
	if db.w != nil {
		list = append(list, db.w.Close())
	}
	return errors.Join(list...)
}

// Exec 执行一条写操作（走写连接池）。
func (db *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	res, err := db.w.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return res, nil
}

// Query 执行一条读操作（走读连接池），用完必须 Close 返回的 Rows。
func (db *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	rows, err := db.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return rows, nil
}

// QueryRow 读一行（走读连接池）；没有数据时 Scan 返回 sql.ErrNoRows。
func (db *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return db.r.QueryRowContext(ctx, query, args...)
}

// Tx 在一个写事务里执行 fn：fn 返回错误就回滚，否则提交。
// 注意：写连接池只有 1 个连接，fn 里只能用传进来的 tx 写，不能再调用 db.Exec 或 db.Tx，否则会一直等下去。
func (db *DB) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := db.w.BeginTx(ctx, nil)
	if err != nil {
		return errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	// 提交以后再回滚不会有任何效果；fn 出错或中途 panic 时靠它回滚、交还唯一的写连接。
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return nil
}

// Encrypt 用 master.key 加密一段文字，结果存进以 _enc 结尾的字段（02 号第四节）。
func (db *DB) Encrypt(plain string) (string, error) {
	return db.key.Encrypt(plain)
}

// Decrypt 解开 Encrypt 的结果。
func (db *DB) Decrypt(enc string) (string, error) {
	return db.key.Decrypt(enc)
}
