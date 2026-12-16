package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// KeySize 是 master.key 的长度：32 字节（AES-256）。
const KeySize = 32

// KeyPerm 是 master.key 文件的权限：只有 root 能读写（02 号第一节）。
const KeyPerm fs.FileMode = 0o600

// cipherPrefix 是加密结果的版本前缀，以后换算法时可以按前缀区分新旧数据。
const cipherPrefix = "v1:"

// Key 是从 master.key 得到的加密钥匙。它不提供任何取出原始字节的方法，也不会被打印出内容。
type Key struct {
	aead cipher.AEAD
}

// CreateFunc 只在文件不存在时原子地创建文件；文件已存在时返回包装了 fs.ErrExist 的错误，绝不覆盖。
// 由 safefile.CreateAtomic 实现。secret 不直接导入 safefile，是因为 safefile 经过 execx 已经间接导入了 secret，
// 直接导入会形成循环；所以由调用方（store.Open）把它传进来。
type CreateFunc func(path string, data []byte, perm fs.FileMode) error

// NewKey 用 32 字节原始密钥生成加密钥匙。长度不对时返回 secret.key_invalid。
func NewKey(raw []byte) (*Key, error) {
	if len(raw) != KeySize {
		return nil, errs.New(errs.SecretKeyInvalid, "", "").WithDetail("长度是 " + strconv.Itoa(len(raw)) + " 字节，应为 32 字节")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, errs.Wrap(err, errs.SecretKeyInvalid, "", "")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errs.Wrap(err, errs.SecretKeyInvalid, "", "")
	}
	return &Key{aead: aead}, nil
}

// LoadOrCreate 读取 master.key；文件不存在时才生成一个新的 32 字节随机密钥，权限 0600。
//
// 文件存在但读不出来或长度不对时，返回 secret.key_invalid，绝不重新生成或覆盖：
// 覆盖等于所有已加密数据作废，违反宪法第 2 优先级"数据不丢"。
// 两个进程同时启动时，create 只会让其中一个创建成功；另一个收到"已存在"后改读对方创建的文件，不会各生成一份。
func LoadOrCreate(path string, create CreateFunc) (*Key, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		return keyFromFile(path, raw)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, errs.Wrap(err, errs.SecretKeyInvalid, "", "")
	}
	if create == nil {
		return nil, errs.New(errs.CoreInvalidArgument, "没有提供创建 master.key 的方法", "请把日志发给我")
	}
	raw, err = RandomBytes(KeySize)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	if err := create(path, raw, KeyPerm); err != nil {
		if errors.Is(err, fs.ErrExist) {
			// 另一个进程刚刚抢先创建了 master.key：改用它创建的那一份，绝不覆盖。
			existing, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil, errs.Wrap(rerr, errs.SecretKeyInvalid, "", "")
			}
			return keyFromFile(path, existing)
		}
		return nil, errs.Wrap(err, errs.SecretKeyWriteFailed, "", "")
	}
	return NewKey(raw)
}

// keyFromFile 检查从文件读到的内容正好是 32 字节；错误详情里只写路径和长度，不写内容。
func keyFromFile(path string, raw []byte) (*Key, error) {
	defer clear(raw)
	if len(raw) != KeySize {
		return nil, errs.New(errs.SecretKeyInvalid, "", "").WithDetail(path + " 的长度是 " + strconv.Itoa(len(raw)) + " 字节，应为 32 字节")
	}
	return NewKey(raw)
}

// Encrypt 用 AES-256-GCM 加密一段文字，每次用新的随机数（nonce），结果是 "v1:" + base64。
// 明文会同时登记打码，之后它即使不小心出现在日志或命令输出里也会被换成 ******。
func (k *Key) Encrypt(plain string) (string, error) {
	if k == nil || k.aead == nil {
		return "", errs.New(errs.SecretKeyInvalid, "加密钥匙没有准备好", "")
	}
	nonce, err := RandomBytes(k.aead.NonceSize())
	if err != nil {
		return "", errs.Wrap(err, errs.SecretEncryptFailed, "", "")
	}
	RegisterRedact(plain)
	out := k.aead.Seal(nonce, nonce, []byte(plain), nil)
	return cipherPrefix + base64.RawStdEncoding.EncodeToString(out), nil
}

// Decrypt 解开 Encrypt 的结果。失败时返回 secret.decrypt_failed，错误里不带密文和明文。
// 解开的明文会登记打码。
func (k *Key) Decrypt(enc string) (string, error) {
	if k == nil || k.aead == nil {
		return "", errs.New(errs.SecretKeyInvalid, "加密钥匙没有准备好", "")
	}
	body, ok := strings.CutPrefix(enc, cipherPrefix)
	if !ok {
		return "", errs.New(errs.SecretDecryptFailed, "", "").WithDetail("加密数据的版本前缀不认识")
	}
	data, err := base64.RawStdEncoding.DecodeString(body)
	if err != nil {
		return "", errs.New(errs.SecretDecryptFailed, "", "").WithDetail("加密数据不是合法的 base64")
	}
	ns := k.aead.NonceSize()
	if len(data) < ns+k.aead.Overhead() {
		return "", errs.New(errs.SecretDecryptFailed, "", "").WithDetail("加密数据太短")
	}
	plain, err := k.aead.Open(nil, data[:ns], data[ns:], nil)
	if err != nil {
		return "", errs.New(errs.SecretDecryptFailed, "", "").WithDetail("校验没通过：数据被改动过，或者 master.key 不是加密时用的那一个")
	}
	s := string(plain)
	RegisterRedact(s)
	return s, nil
}
