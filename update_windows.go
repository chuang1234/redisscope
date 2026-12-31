//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// CREATE_NO_WINDOW：以无窗口方式拉起 cmd，避免更新时闪一个黑框
const createNoWindow = 0x08000000

// writeUpdateScript 生成自替换批处理。
//
// Windows 上运行中的 exe 不能被覆盖，但可以被重命名，所以套路是：
//   1) ren 自身为 .old（失败就等一秒重试，直到进程真正退出）
//   2) 把新 exe move 回原位
//   3) start 新 exe
//   4) 删除 .old 和脚本自己
func writeUpdateScript(exe, newPath string) (string, error) {
	dir := filepath.Dir(exe)
	script := filepath.Join(dir, "redisscope-update.cmd")

	// % 在批处理里有含义，路径里正常不会出现；" 用占位符替换避免破坏 set 语句
	safe := func(p string) string {
		return strings.ReplaceAll(p, "\"", "")
	}
	exe = safe(exe)
	newPath = safe(newPath)

	body := fmt.Sprintf(`@echo off
chcp 65001 >nul
setlocal EnableExtensions
set "EXE=%s"
set "NEW=%s"
del /f /q "%%EXE%%.old" >nul 2>&1
set /a TRY=0
:wait
set /a TRY+=1
if %%TRY%% gtr 60 exit /b 1
ren "%%EXE%%" "%%EXE%%.old" >nul 2>&1
if exist "%%EXE%%" (
  timeout /t 1 /nobreak >nul
  goto wait
)
move /y "%%NEW%%" "%%EXE%%" >nul 2>&1
if exist "%%NEW%%" (
  ren "%%EXE%%.old" "%%EXE%%" >nul 2>&1
  exit /b 1
)
start "" "%%EXE%%"
del /f /q "%%EXE%%.old" >nul 2>&1
del /f /q "%%~f0" >nul 2>&1
exit /b 0
`, exe, newPath)

	// cmd 默认按 ANSI 读脚本，故含中文路径时靠 chcp 65001 + UTF-8 无 BOM 保证
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		return "", fmt.Errorf("无法写入更新脚本（目录不可写？）：%v", err)
	}
	return script, nil
}

// launchUpdateScript 无窗口、不等待地启动更新脚本。
func launchUpdateScript(script string) error {
	cmd := exec.Command("cmd", "/c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	// 立即释放句柄，脚本在独立进程里继续跑
	return cmd.Process.Release()
}
