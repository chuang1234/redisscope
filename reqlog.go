package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 请求快照（命令台请求 / 响应留痕） ----------
//
// 这套落盘与另外两套历史分工不同，不要混用：
//
//	· console-history.json：只存命令文本，供 ↑/↓ 回溯，不存返回值
//	· history.json：写操作改前快照，用于一键回退
//	· req-log.json：命令台每次执行的「输入命令 + 输出结果 + 元信息」，用于审计回看
//
// 只记录命令台手动敲下并执行的命令；键浏览、分析等后台自动请求不进这里。
const (
	reqLogMax    = 10000     // 最多保留最近 10000 条
	reqOutputMax = 16 * 1024 // 单条输出截断上限（rune 计），避免大 GET 撑爆文件
)

// ReqEntry 是一条命令台请求快照：输入、输出和当时的连接上下文。
type ReqEntry struct {
	ID        string  `json:"id"`
	Seq       int64   `json:"seq"`
	Time      int64   `json:"time"` // 本地时刻，毫秒
	Addr      string  `json:"addr"`
	DB        int     `json:"db"`
	Command   string  `json:"command"` // 输入命令原文
	Kind      string  `json:"kind"`    // ok / error
	Output    string  `json:"output"`  // 截断后的输出（对应 CmdResult.Raw）
	ElapsedMS float64 `json:"elapsedMs"`
	Wrote     bool    `json:"wrote"`
}

type reqLogFile struct {
	Seq   int64      `json:"seq"`
	Items []ReqEntry `json:"items"`
}

func (a *App) reqLogPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	dir = filepath.Join(dir, "RedisScope")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "req-log.json")
}

// ensureReqLogLocked 只从磁盘读一次；调用方必须持有 reqMu。
func (a *App) ensureReqLogLocked() {
	if a.reqLoaded {
		return
	}
	a.reqLoaded = true
	buf, err := os.ReadFile(a.reqLogPath())
	if err != nil {
		return
	}
	var f reqLogFile
	if json.Unmarshal(buf, &f) != nil {
		return
	}
	a.req = f.Items
	if f.Seq > a.reqSeq {
		a.reqSeq = f.Seq
	}
}

// saveReqLogLocked 先写临时文件再改名，避免进程被杀时留下半个 JSON。
func (a *App) saveReqLogLocked() {
	data, err := json.MarshalIndent(reqLogFile{Seq: a.reqSeq, Items: a.req}, "", "  ")
	if err != nil {
		return
	}
	path := a.reqLogPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// clampReqOutput 超长输出按 rune 截断，保留可读的尾部提示。
func clampReqOutput(s string) string {
	r := []rune(s)
	if len(r) <= reqOutputMax {
		return s
	}
	return string(r[:reqOutputMax]) + "\n…（输出已截断）"
}

// recordReqLog 在命令执行后落一条快照。敏感命令（AUTH、CONFIG SET 等）不落盘；
// 写盘失败不影响命令执行本身。调用方不能持有 a.mu。
func (a *App) recordReqLog(line string, res *CmdResult, execErr error) {
	line = strings.TrimSpace(line)
	if line == "" || isSensitiveConsoleCommand(line) {
		return
	}

	a.reqMu.Lock()
	defer a.reqMu.Unlock()
	a.ensureReqLogLocked()

	kind := "ok"
	output := ""
	wrote := false
	elapsed := 0.0
	if res != nil {
		output = res.Raw
		wrote = res.Wrote
		elapsed = res.ElapsedMS
		if res.Kind == "error" {
			kind = "error"
		}
	}
	if execErr != nil {
		kind = "error"
		output = execErr.Error()
	}

	a.mu.Lock()
	addr, db := a.cfg.Addr, a.cfg.DB
	a.mu.Unlock()

	a.reqSeq++
	entry := ReqEntry{
		Seq:       a.reqSeq,
		ID:        fmt.Sprintf("req-%d", a.reqSeq),
		Time:      time.Now().UnixMilli(),
		Addr:      addr,
		DB:        db,
		Command:   line,
		Kind:      kind,
		Output:    clampReqOutput(output),
		ElapsedMS: elapsed,
		Wrote:     wrote,
	}
	a.req = append([]ReqEntry{entry}, a.req...)
	if len(a.req) > reqLogMax {
		a.req = a.req[:reqLogMax]
	}
	a.saveReqLogLocked()
}

// ---------- 对外绑定 ----------

// RequestLog 返回请求快照（最新在前、去重前）。limit 非法时按上限处理。
func (a *App) RequestLog(limit int64) []ReqEntry {
	a.reqMu.Lock()
	defer a.reqMu.Unlock()
	a.ensureReqLogLocked()
	if limit <= 0 || limit > reqLogMax {
		limit = reqLogMax
	}
	n := len(a.req)
	if int64(n) > limit {
		n = int(limit)
	}
	out := make([]ReqEntry, n)
	copy(out, a.req[:n])
	return out
}

func (a *App) RequestLogPath() string { return a.reqLogPath() }

// ClearRequestLog 清空全部请求快照。
func (a *App) ClearRequestLog() error {
	a.reqMu.Lock()
	defer a.reqMu.Unlock()
	a.ensureReqLogLocked()
	a.req = nil
	a.saveReqLogLocked()
	return nil
}
