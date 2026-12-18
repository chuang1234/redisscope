package main

import (
	"bufio"
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ---------- MONITOR 实时监听（Profiler） ----------

// MonitorEntry 一条被 MONITOR 抓到的命令。
type MonitorEntry struct {
	Seq     int64    `json:"seq"`
	At      int64    `json:"at"` // 本地接收时刻（毫秒）
	Db      string   `json:"db"`
	Client  string   `json:"client"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Raw     string   `json:"raw"`
}

var monitorQuoteRe = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
var monitorDbRe = regexp.MustCompile(`\[(\d+)(?:\s|])`)
var monitorAddrRe = regexp.MustCompile(`([0-9a-fA-F]+(?:\.[0-9a-fA-F]+){3}:\d+|(?:[0-9a-fA-F]*:){2,}[0-9a-fA-F]*:\d+)`)

// monitorSend 按 RESP2 把一条命令写入连接。
func monitorSend(nc net.Conn, args ...string) error {
	var b strings.Builder
	b.WriteString("*" + strconv.Itoa(len(args)) + "\r\n")
	for _, a := range args {
		b.WriteString("$" + strconv.Itoa(len(a)) + "\r\n")
		b.WriteString(a)
		b.WriteString("\r\n")
	}
	_, err := nc.Write([]byte(b.String()))
	return err
}

// monitorReadOK 读一行回复，校验为 `+OK`；`-ERR` 作为错误返回。
func monitorReadOK(br *bufio.Reader) (string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "-") {
		return "", errors.New(strings.TrimPrefix(line, "-"))
	}
	return strings.TrimPrefix(line, "+"), nil
}

// StartMonitor 开启一个独立的 MONITOR 订阅会话。
// 裸 TCP 直连（不复用 go-redis 连接池与 MonitorCmd），避免池在命令结束归还连接时把订阅连接摘除；已在监听时直接返回。
func (a *App) StartMonitor() error {
	a.monMu.Lock()
	if a.monConn != nil {
		a.monMu.Unlock()
		return nil
	}
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	if cfg.Addr == "" {
		a.monMu.Unlock()
		return errors.New("尚未连接")
	}

	nc, err := net.DialTimeout("tcp", cfg.Addr, 6*time.Second)
	if err != nil {
		a.monMu.Unlock()
		return errors.New("监听连接失败：" + err.Error())
	}
	br := bufio.NewReader(nc)
	closeConn := func() { _ = nc.Close() }

	if cfg.Password != "" {
		if err := monitorSend(nc, "AUTH", cfg.Password); err != nil {
			closeConn()
			a.monMu.Unlock()
			return err
		}
		if _, err := monitorReadOK(br); err != nil {
			closeConn()
			a.monMu.Unlock()
			return errors.New("AUTH 失败：" + err.Error())
		}
	}
	if cfg.DB != 0 {
		if err := monitorSend(nc, "SELECT", strconv.Itoa(cfg.DB)); err != nil {
			closeConn()
			a.monMu.Unlock()
			return err
		}
		if _, err := monitorReadOK(br); err != nil {
			closeConn()
			a.monMu.Unlock()
			return errors.New("SELECT 失败：" + err.Error())
		}
	}
	if err := monitorSend(nc, "MONITOR"); err != nil {
		closeConn()
		a.monMu.Unlock()
		return err
	}
	if _, err := monitorReadOK(br); err != nil {
		closeConn()
		a.monMu.Unlock()
		return errors.New("MONITOR 被拒绝：" + err.Error())
	}

	stop := make(chan struct{})
	a.monConn = nc
	a.monStop = stop
	a.monMu.Unlock()

	go a.monitorLoop(nc, br, stop)
	return nil
}

// StopMonitor 关闭订阅会话，幂等。
func (a *App) StopMonitor() {
	a.monMu.Lock()
	stop := a.monStop
	nc := a.monConn
	a.monStop = nil
	a.monConn = nil
	a.monMu.Unlock()
	if stop != nil {
		close(stop)
	}
	if nc != nil {
		_ = nc.Close() // Close 解除阻塞在逐行读取上的 goroutine
	}
}

// monitorLoop 逐行读取 MONITOR 推送，解析后通过事件推给前端；停止或出错时退出。
func (a *App) monitorLoop(nc net.Conn, br *bufio.Reader, stop chan struct{}) {
	defer func() {
		a.monMu.Lock()
		if a.monStop == stop {
			a.monStop = nil
			a.monConn = nil
		}
		a.monMu.Unlock()
		_ = nc.Close()
	}()

	for {
		select {
		case <-stop:
			return
		default:
		}
		line, err := br.ReadString('\n')
		if err != nil {
			select {
			case <-stop:
			default:
				a.emitMonitorStopped("订阅已断开")
			}
			return
		}
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "+")
		line = strings.TrimPrefix(line, "-")
		a.pushMonitorLine(line)
	}
}

// pushMonitorLine 解析一行 MONITOR 推送并发射 monitor.message 事件。
func (a *App) pushMonitorLine(line string) {
	entry, ok := parseMonitorLine(line)
	if !ok {
		return
	}

	a.monMu.Lock()
	a.monSeq++
	entry.Seq = a.monSeq
	a.monMu.Unlock()

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "monitor.message", entry)
	}
}

// parseMonitorLine 解析一行 MONITOR 推送。
// 原生行形如：<时间戳> [<db> <client-addr>] "<CMD>" "<arg>" ...；解析不出的字段留空，Raw 保留整行兜底。
// 返回 ok=false 表示握手行（OK）或空行，不应入库。
func parseMonitorLine(line string) (MonitorEntry, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.EqualFold(line, "OK") {
		return MonitorEntry{}, false
	}

	matches := monitorQuoteRe.FindAllStringSubmatch(line, -1)
	var args []string
	if len(matches) > 0 {
		for _, m := range matches {
			args = append(args, strings.ReplaceAll(m[1], `\"`, `"`))
		}
	} else {
		args = strings.Fields(line)
	}
	if len(args) == 0 {
		return MonitorEntry{}, false
	}

	entry := MonitorEntry{
		At:      time.Now().UnixMilli(),
		Command: strings.ToUpper(args[0]),
		Args:    args[1:],
		Raw:     line,
	}
	if db := monitorDbRe.FindStringSubmatch(line); len(db) > 1 {
		entry.Db = db[1]
	}
	if addr := monitorAddrRe.FindStringSubmatch(line); len(addr) > 1 {
		entry.Client = addr[1]
	}
	return entry, true
}

func (a *App) emitMonitorStopped(reason string) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "monitor.stopped", reason)
	}
}
