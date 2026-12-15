//go:build !windows

package main

// secretPrefix 仅为与 Windows 版保持同一字段格式；非 Windows 构建不做加密，
// 直接明文透传（本工具目标平台为 Windows，这个分支只保证其它平台能编译通过）。
const secretPrefix = "dpapi:"

func encryptSecret(plain string) (string, error) { return plain, nil }

func decryptSecret(encoded string) (string, error) { return encoded, nil }
