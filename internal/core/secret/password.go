package secret

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// Argon2id 参数（需求 F1-03：低内存安全参数，防 1GB 机器内存不够）。
const (
	ArgonMemory  = 19456 // 内存 19456 KiB（19 MB），在 16～32 MB 范围内
	ArgonTime    = 2     // 迭代次数
	ArgonThreads = 1     // 并行数
	ArgonSaltLen = 16    // 盐的长度（字节）
	ArgonKeyLen  = 32    // 结果长度（字节）
)

// MaxConcurrentHash 是同一时间最多进行的密码计算个数（需求 F1-04）：每个要占 19 MB 内存，其余排队。
const MaxConcurrentHash = 2

// 解析已保存的密码时接受的参数上限。保存的字符串万一被改成巨大的内存参数，验证时会把小机器撑爆，所以要设上限。
const (
	maxArgonMemory  = 65536 // 64 MB
	maxArgonTime    = 10
	maxArgonThreads = 4
	maxPasswordLen  = 4096
)

// hashSlots 是密码计算的"座位"，满了就排队。
var hashSlots = make(chan struct{}, MaxConcurrentHash)

// argonIDKey 是实际做计算的函数；测试里会临时换掉，用来证明同时最多 2 个。
var argonIDKey = argon2.IDKey

// argonParams 是一条已保存密码里的参数。
type argonParams struct {
	memory  uint32
	time    uint32
	threads uint8
	salt    []byte
	hash    []byte
}

// acquireSlot 等一个计算座位；等待时 ctx 被取消就放弃排队。
func acquireSlot(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return errs.Wrap(err, errs.CoreCanceled, "等待验证密码时操作被取消", "")
	}
	select {
	case hashSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return errs.Wrap(ctx.Err(), errs.CoreCanceled, "等待验证密码时操作被取消", "")
	}
}

// releaseSlot 让出计算座位。
func releaseSlot() {
	<-hashSlots
}

// HashPassword 用 Argon2id 保存密码（只能验证、不能还原，宪法第 23 条），结果是标准格式
// $argon2id$v=19$m=19456,t=2,p=1$<盐>$<结果>。和验证共用"同时最多 2 个"的限制。
func HashPassword(ctx context.Context, password string) (string, error) {
	if password == "" || len(password) > maxPasswordLen {
		return "", errs.New(errs.CoreInvalidArgument, "密码不能为空，也不能太长", "")
	}
	salt, err := RandomBytes(ArgonSaltLen)
	if err != nil {
		return "", err
	}
	if err := acquireSlot(ctx); err != nil {
		return "", err
	}
	// 用 defer 让出座位：即使计算中途 panic，座位也一定会让出来，不会越用越少。
	defer releaseSlot()
	key := argonIDKey([]byte(password), salt, ArgonTime, ArgonMemory, ArgonThreads, ArgonKeyLen)
	return encodeHash(argonParams{memory: ArgonMemory, time: ArgonTime, threads: ArgonThreads, salt: salt, hash: key}), nil
}

// VerifyPassword 验证密码是否和保存的结果一致，用常量时间比较，防止通过响应快慢猜出内容。
// 能解析旧参数的字符串：以后调整参数时，旧密码仍按它保存时的参数验证。
// 同一时间最多 2 个在计算，其余排队；排队时 ctx 被取消就返回 core.canceled。
func VerifyPassword(ctx context.Context, encoded, password string) (bool, error) {
	p, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	if len(password) > maxPasswordLen {
		return false, nil
	}
	if err := acquireSlot(ctx); err != nil {
		return false, err
	}
	// 同上：即使计算中途 panic，座位也一定会让出来。
	defer releaseSlot()
	got := argonIDKey([]byte(password), p.salt, p.time, p.memory, p.threads, uint32(len(p.hash)))
	return subtle.ConstantTimeCompare(got, p.hash) == 1, nil
}

// encodeHash 生成标准格式的字符串。
func encodeHash(p argonParams) string {
	enc := base64.RawStdEncoding
	return "$argon2id$v=" + strconv.Itoa(argon2.Version) +
		"$m=" + strconv.FormatUint(uint64(p.memory), 10) +
		",t=" + strconv.FormatUint(uint64(p.time), 10) +
		",p=" + strconv.FormatUint(uint64(p.threads), 10) +
		"$" + enc.EncodeToString(p.salt) + "$" + enc.EncodeToString(p.hash)
}

// parseHash 解析标准格式的字符串；格式不对或参数超出上限时返回 secret.hash_invalid（错误里不带原字符串）。
func parseHash(encoded string) (argonParams, error) {
	bad := func(why string) (argonParams, error) {
		return argonParams{}, errs.New(errs.SecretHashInvalid, "", "").WithDetail(why)
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return bad("不是 argon2id 标准格式")
	}
	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return bad("argon2 版本不对")
	}
	var p argonParams
	fields := strings.Split(parts[3], ",")
	if len(fields) != 3 {
		return bad("参数段应该是 m、t、p 三项")
	}
	limits := []struct {
		name string
		max  uint64
	}{{"m", maxArgonMemory}, {"t", maxArgonTime}, {"p", maxArgonThreads}}
	var vals [3]uint64
	for i, f := range fields {
		k, v, ok := strings.Cut(f, "=")
		if !ok || k != limits[i].name {
			return bad("参数段格式不对")
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n == 0 || n > limits[i].max {
			return bad("参数 " + k + " 超出允许范围")
		}
		vals[i] = n
	}
	p.memory, p.time, p.threads = uint32(vals[0]), uint32(vals[1]), uint8(vals[2])
	if uint64(p.memory) < 8*uint64(p.threads) {
		return bad("内存参数太小")
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return bad("盐的格式或长度不对")
	}
	hash, err := enc.DecodeString(parts[5])
	if err != nil || len(hash) < 16 || len(hash) > 64 {
		return bad("结果的格式或长度不对")
	}
	p.salt, p.hash = salt, hash
	return p, nil
}
