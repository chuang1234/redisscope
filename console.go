package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// 命令台历史：和操作历史分开落盘。这里记的是"敲过哪些命令"，
// 目的是让 ↑/↓ 回溯在重启后还在；不存任何返回值。
const consoleHistoryMax = 200

func (a *App) consoleHistoryPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	dir = filepath.Join(dir, "RedisScope")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "console-history.json")
}

// ConsoleHistory 返回命令台历史（最新在前、去重）。读不到就返回空列表。
func (a *App) ConsoleHistory() []string {
	buf, err := os.ReadFile(a.consoleHistoryPath())
	if err != nil {
		return []string{}
	}
	var list []string
	if json.Unmarshal(buf, &list) != nil {
		return []string{}
	}
	if list == nil {
		list = []string{}
	}
	return list
}

// AddConsoleHistory 记录一条已执行的命令。
// 敏感命令（AUTH、CONFIG 改访问控制）不落盘；新命令置顶、去重，超 200 条截断。
// 写盘失败不影响命令执行本身。
func (a *App) AddConsoleHistory(line string) {
	line = strings.TrimSpace(line)
	if line == "" || isSensitiveConsoleCommand(line) {
		return
	}
	list := a.ConsoleHistory()
	out := make([]string, 0, len(list)+1)
	out = append(out, line)
	for _, x := range list {
		if x != line {
			out = append(out, x)
		}
	}
	if len(out) > consoleHistoryMax {
		out = out[:consoleHistoryMax]
	}
	buf, _ := json.MarshalIndent(out, "", "  ")
	_ = os.WriteFile(a.consoleHistoryPath(), buf, 0o600)
}

// isSensitiveConsoleCommand 命中即不进历史：涉及凭据或修改访问控制的命令。
// CONFIG GET 不涉及写，放行；CONFIG SET requirepass / masterauth 等跳过。
func isSensitiveConsoleCommand(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return true
	}
	switch strings.ToUpper(fields[0]) {
	case "AUTH":
		return true
	case "CONFIG":
		for _, f := range fields[1:] {
			if strings.EqualFold(f, "SET") {
				return true
			}
		}
	}
	return false
}
