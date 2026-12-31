//go:build !windows

package main

import "errors"

// writeUpdateScript 在非 Windows 平台不需要（也不支持）自替换。
func writeUpdateScript(exe, newPath string) (string, error) {
	return "", errors.New("当前平台需要手动替换程序文件")
}

func launchUpdateScript(script string) error {
	return errors.New("当前平台不支持应用内替换")
}
