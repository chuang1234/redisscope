//go:build windows

package main

import (
	"encoding/base64"
	"errors"
	"strings"
	"syscall"
	"unsafe"
)

// secretPrefix 标记落盘的密码是 DPAPI 加密串。无前缀的连接记录视为旧版明文，
// 读取时原样保留，下次保存时再迁移成加密格式。
const secretPrefix = "dpapi:"

type dataBlob struct {
	cbData uint32
	pbData *byte
}

var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	procCryptProtectData   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procLocalFree          = kernel32.NewProc("LocalFree")
)

func dpapiProtect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("dpapi: 空数据")
	}
	in := dataBlob{cbData: uint32(len(data)), pbData: &data[0]}
	var out dataBlob
	r, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, err
	}
	defer freeBlob(&out)
	if out.cbData == 0 || out.pbData == nil {
		return nil, errors.New("dpapi: 空密文")
	}
	// 缓冲区由 LocalAlloc 持有，必须在释放前拷进 Go 切片，否则返回的是悬垂指针
	dst := make([]byte, out.cbData)
	copy(dst, unsafe.Slice(out.pbData, int(out.cbData)))
	return dst, nil
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("dpapi: 空密文")
	}
	in := dataBlob{cbData: uint32(len(data)), pbData: &data[0]}
	var out dataBlob
	r, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, err
	}
	defer freeBlob(&out)
	if out.cbData == 0 || out.pbData == nil {
		return nil, errors.New("dpapi: 空明文")
	}
	dst := make([]byte, out.cbData)
	copy(dst, unsafe.Slice(out.pbData, int(out.cbData)))
	return dst, nil
}

// freeBlob 释放 DPAPI 通过 LocalAlloc 返回的缓冲区。
func freeBlob(b *dataBlob) {
	if b.pbData != nil {
		procLocalFree.Call(uintptr(unsafe.Pointer(b.pbData)))
		b.pbData = nil
		b.cbData = 0
	}
}

// encryptSecret 用 DPAPI（当前 Windows 用户凭据）加密；空密码原样返回空串。
// 密文绑定当前用户与本机，换用户/换机器后无法解开（见 decryptSecret 的降级处理）。
func encryptSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	blob, err := dpapiProtect([]byte(plain))
	if err != nil {
		return "", err
	}
	return secretPrefix + base64.StdEncoding.EncodeToString(blob), nil
}

// decryptSecret 解密 dpapi: 前缀串；无前缀视为旧版明文原样返回（兼容迁移）。
// 解密失败（换用户/换机器、密文损坏）返回空串与错误，由调用方决定降级策略。
func decryptSecret(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	if !strings.HasPrefix(encoded, secretPrefix) {
		return encoded, nil
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, secretPrefix))
	if err != nil {
		return "", err
	}
	plain, err := dpapiUnprotect(blob)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
