package events

import (
	"context"
	"net/netip"
	"strings"
	"unicode/utf8"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
	"github.com/meijia115/2027vpshub/internal/core/store"
)

// MaxFieldLen 是审计每个文字字段最多保留的字符数（按字符算，不按字节），防止一条异常记录把表撑大。
const MaxFieldLen = 512

// MaxListLimit 是 List 一次最多返回的条数。
const MaxListLimit = 500

// truncatedMark 是字段被截断时追加的说明，让看记录的人知道后面还有内容。
const truncatedMark = "…（已截断）"

// AuditEntry 是一条审计记录，字段和 core_audit 表一一对应。
type AuditEntry struct {
	ID     int64  `json:"id"`
	At     string `json:"at"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Target string `json:"target"`
	Result string `json:"result"`
	IP     string `json:"ip"`
	Detail string `json:"detail"`
}

// Auditor 把审计记录写进 core_audit 表。
type Auditor struct {
	db    *store.DB
	clock *clock.Clock
}

// NewAuditor 创建审计器；c 为空时用不带时区的默认时钟（审计只存 UTC，用不到时区）。
func NewAuditor(db *store.DB, c *clock.Clock) *Auditor {
	if c == nil {
		c = clock.New(nil)
	}
	return &Auditor{db: db, clock: c}
}

// cleanField 先打码再限制长度。必须先打码：如果先截断，秘密被截成半截后就认不出来了。
func cleanField(s string) string {
	s = secret.Redact(s)
	if utf8.RuneCountInString(s) <= MaxFieldLen {
		return s
	}
	keep := MaxFieldLen - utf8.RuneCountInString(truncatedMark)
	r := []rune(s)
	return string(r[:keep]) + truncatedMark
}

// normalizeIP 解析并规范化 IP；空字符串表示没有访客 IP（例如 SSH 里执行的 vps 命令）。
// IPv4 映射的 IPv6（::ffff:192.0.2.1）转回 IPv4，免得同一个访客在记录里出现两种写法。
func normalizeIP(ip string) (string, error) {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return "", nil
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", errs.Wrap(err, errs.CoreInvalidArgument, "访客 IP 格式不对，审计记录没有写入", "请把日志发给我")
	}
	return addr.Unmap().String(), nil
}

// Audit 写一条审计记录。actor、action、result 不能为空；action 建议写成“模块名.动作”，例如 auth.login。
// 所有文字字段写入前先打码并限制长度；ip 格式不对时返回 core.invalid_argument，不写入。
func (a *Auditor) Audit(ctx context.Context, actor, action, target, result, ip, detail string) error {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(action) == "" || strings.TrimSpace(result) == "" {
		return errs.New(errs.CoreInvalidArgument, "审计记录缺少操作人、操作或结果", "请把日志发给我")
	}
	addr, err := normalizeIP(ip)
	if err != nil {
		return err
	}
	if a.db == nil {
		return errs.New(errs.CoreInternal, "审计器没有连接数据库", "")
	}
	_, err = a.db.Exec(ctx,
		"INSERT INTO core_audit (at, actor, action, target, result, ip, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
		clock.FormatUTC(a.clock.Now()), cleanField(actor), cleanField(action), cleanField(target),
		cleanField(result), addr, cleanField(detail))
	// store.Exec 已经把数据库错误包装成 store.query_failed，这里原样返回。
	return err
}

// List 按编号从新到旧返回审计记录，给以后的“登录记录”页面翻页用。
// beforeID 大于 0 时只返回编号比它小的记录（上一页最后一条的编号）；limit 要在 1～MaxListLimit 之间。
func (a *Auditor) List(ctx context.Context, limit int, beforeID int64) ([]AuditEntry, error) {
	if limit < 1 || limit > MaxListLimit {
		return nil, errs.New(errs.CoreInvalidArgument, "每页条数不对", "").WithDetail("limit 要在 1～500 之间")
	}
	if a.db == nil {
		return nil, errs.New(errs.CoreInternal, "审计器没有连接数据库", "")
	}
	rows, err := a.db.Query(ctx,
		"SELECT id, at, actor, action, target, result, ip, detail FROM core_audit WHERE (? <= 0 OR id < ?) ORDER BY id DESC LIMIT ?",
		beforeID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	// Close 的错误不影响已经读出的数据，读的过程中的错误由 rows.Err 报告。
	defer func() { _ = rows.Close() }()
	list := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.Target, &e.Result, &e.IP, &e.Detail); err != nil {
			return nil, errs.Wrap(err, errs.StoreQueryFailed, "", "")
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return list, nil
}
