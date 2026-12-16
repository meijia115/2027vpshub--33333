package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// moduleNamePattern 是模块名格式：小写英文开头，只用小写英文、数字、下划线（和表名前缀一致）。
var moduleNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// scriptNamePattern 是升级脚本文件名格式：三位编号 + 下划线 + 小写说明 + .sql，例如 001_core_tables.sql。
var scriptNamePattern = regexp.MustCompile(`^([0-9]{3})_[a-z0-9_]+\.sql$`)

// script 是一个升级脚本。
type script struct {
	version  int
	name     string
	body     string
	checksum string
}

// appliedScript 是 core_migrations 里记下的一条已执行脚本。
type appliedScript struct {
	name     string
	checksum string
}

// Migrate 按编号顺序执行某个模块的升级脚本（02 号第四节）：fsys 根目录下的 001_xxx.sql、002_xxx.sql……
// 每个脚本在一个事务里执行，成功后记进 core_migrations（模块名、编号、文件名、指纹、UTC 执行时间）；
// 已执行过的跳过。编号重复、跳号、文件名格式不对、已执行过的脚本内容被改过、数据库记录了程序里没有的脚本，
// 都返回 store.migrate_failed，不执行任何新脚本。根目录下不是 .sql 的文件不理会。
// 脚本里不要自己写 BEGIN / COMMIT，事务由这里负责。
func (db *DB) Migrate(ctx context.Context, module string, fsys fs.FS) error {
	fail := func(what string, err error) error {
		e := errs.New(errs.StoreMigrateFailed, "", "").WithDetail("模块 " + module + "：" + what)
		return e.WithErr(err)
	}
	if !moduleNamePattern.MatchString(module) {
		return fail("模块名格式不对", nil)
	}
	if fsys == nil {
		return fail("没有提供升级脚本", nil)
	}
	scripts, err := loadScripts(fsys)
	if err != nil {
		return fail("读取升级脚本失败", err)
	}
	applied, err := db.appliedScripts(ctx, module)
	if err != nil {
		return fail("读取已执行的升级记录失败", err)
	}
	byVersion := make(map[int]script, len(scripts))
	for _, s := range scripts {
		byVersion[s.version] = s
	}
	for v, rec := range applied {
		s, ok := byVersion[v]
		if !ok {
			return fail("数据库里记录的第 "+strconv.Itoa(v)+" 号脚本 "+rec.name+" 在程序里找不到（数据库可能比程序新）", nil)
		}
		if s.name != rec.name || s.checksum != rec.checksum {
			return fail("已执行过的脚本 "+rec.name+" 被改过（指纹对不上），已执行过的脚本不允许修改，请新增一个编号更大的脚本", nil)
		}
	}
	for _, s := range scripts {
		if _, done := applied[s.version]; done {
			continue
		}
		if err := db.runScript(ctx, module, s); err != nil {
			return fail("执行 "+s.name+" 失败，这个脚本的改动已全部撤销", err)
		}
	}
	return nil
}

// loadScripts 读取并检查 fsys 根目录下的全部 .sql 脚本，按编号排好。
func loadScripts(fsys fs.FS) ([]script, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var scripts []script
	seen := map[int]string{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		m := scriptNamePattern.FindStringSubmatch(name)
		if m == nil {
			return nil, errs.New(errs.StoreMigrateFailed, "", "").WithDetail("文件名格式不对：" + name + "（应为 001_说明.sql，说明只用小写英文、数字、下划线）")
		}
		v, _ := strconv.Atoi(m[1]) // 正则已保证是三位数字
		if prev, dup := seen[v]; dup {
			return nil, errs.New(errs.StoreMigrateFailed, "", "").WithDetail("编号重复：" + prev + " 和 " + name)
		}
		seen[v] = name
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(body)
		scripts = append(scripts, script{version: v, name: name, body: string(body), checksum: hex.EncodeToString(sum[:])})
	}
	sort.Slice(scripts, func(i, j int) bool { return scripts[i].version < scripts[j].version })
	for i, s := range scripts {
		if s.version != i+1 {
			return nil, errs.New(errs.StoreMigrateFailed, "", "").WithDetail("编号不连续：应该是第 " + strconv.Itoa(i+1) + " 号，实际是 " + s.name)
		}
	}
	return scripts, nil
}

// appliedScripts 读出某个模块已执行的脚本；core_migrations 还没建（全新数据库）时返回空。
func (db *DB) appliedScripts(ctx context.Context, module string) (map[int]appliedScript, error) {
	var n int
	if err := db.w.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'core_migrations'").Scan(&n); err != nil {
		return nil, err
	}
	applied := map[int]appliedScript{}
	if n == 0 {
		return applied, nil
	}
	rows, err := db.w.QueryContext(ctx, "SELECT version, filename, checksum FROM core_migrations WHERE module = ?", module)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v int
		var rec appliedScript
		if err := rows.Scan(&v, &rec.name, &rec.checksum); err != nil {
			return nil, err
		}
		applied[v] = rec
	}
	return applied, rows.Err()
}

// runScript 在一个事务里执行脚本并记录；任何一步失败，整个脚本的改动都撤销。
func (db *DB) runScript(ctx context.Context, module string, s script) error {
	return db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, s.body); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			"INSERT INTO core_migrations (module, version, filename, checksum, applied_at) VALUES (?, ?, ?, ?, ?)",
			module, s.version, s.name, s.checksum, clock.FormatUTC(clock.Now()))
		return err
	})
}
