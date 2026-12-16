package secret

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// DefaultPasswordLength 是随机密码的默认长度。
const DefaultPasswordLength = 16

// maxRandomLen 限制一次生成的随机内容长度，防止调用方传错数字把内存吃光。
const maxRandomLen = 4096

// readableChars 是随机密码用的字符：去掉了容易看错的 0、O、1、l、I。
const readableChars = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// randRead 是随机数来源，只用 crypto/rand；测试里会临时换成会失败的函数，检查出错时的处理。
var randRead = rand.Read

// RandomBytes 返回 n 个安全随机字节。
func RandomBytes(n int) ([]byte, error) {
	if n <= 0 || n > maxRandomLen {
		return nil, errs.New(errs.CoreInvalidArgument, "随机内容的长度不对", "").WithDetail("长度：" + strconv.Itoa(n))
	}
	b := make([]byte, n)
	if _, err := randRead(b); err != nil {
		return nil, errs.Wrap(err, errs.SecretRandomFailed, "", "")
	}
	return b, nil
}

// RandomHex 返回 n 个随机字节的十六进制文字（长度是 2n）。
func RandomHex(n int) (string, error) {
	b, err := RandomBytes(n)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// RandomID 返回 32 位随机十六进制标识（16 字节），用于会话、快照令牌等对外暴露的编号（02 号第一节）。
func RandomID() (string, error) {
	return RandomHex(16)
}

// RandomPathSegment 返回 16 位随机十六进制文字，用作面板访问路径这类随机路径段。
func RandomPathSegment() (string, error) {
	return RandomHex(8)
}

// RandomPassword 返回随机密码；length 小于等于 0 时用默认长度 16。
// 生成的密码会登记打码，避免它被意外写进日志或命令输出。
func RandomPassword(length int) (string, error) {
	if length <= 0 {
		length = DefaultPasswordLength
	}
	if length > maxRandomLen {
		return "", errs.New(errs.CoreInvalidArgument, "随机密码太长", "").WithDetail("长度：" + strconv.Itoa(length))
	}
	n := len(readableChars)
	// limit 是不超过 256 的、n 的最大整数倍；大于等于它的随机字节丢掉重抽，保证每个字符出现的机会相同。
	limit := 256 - 256%n
	out := make([]byte, 0, length)
	buf := make([]byte, 64)
	for len(out) < length {
		if _, err := randRead(buf); err != nil {
			return "", errs.Wrap(err, errs.SecretRandomFailed, "", "")
		}
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			out = append(out, readableChars[int(b)%n])
			if len(out) == length {
				break
			}
		}
	}
	s := string(out)
	RegisterRedact(s)
	return s, nil
}
