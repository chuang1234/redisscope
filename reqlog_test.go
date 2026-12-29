package main

import (
	"os"
	"strings"
	"testing"
)

// 快照落盘的纯本地校验：不连 Redis，只验证记录、敏感过滤、截断、上限与清空。
// 历史文件指向临时目录，不碰真实配置。
func newReqLogTestApp(t *testing.T) *App {
	t.Helper()
	os.Setenv("APPDATA", t.TempDir())
	return &App{cfg: ConnConfig{Addr: "127.0.0.1:6379", DB: 0}}
}

func TestReqLogRecordAndRead(t *testing.T) {
	a := newReqLogTestApp(t)

	a.recordReqLog("PING", &CmdResult{Kind: "status", Raw: "PONG", ElapsedMS: 0.3}, nil)
	a.recordReqLog("GET missing", &CmdResult{Kind: "error", Raw: "(nil)", ElapsedMS: 0.2}, nil)
	a.recordReqLog("broken ", nil, os.ErrInvalid)

	list := a.RequestLog(10000)
	if len(list) != 3 {
		t.Fatalf("应记录 3 条，实际 %d", len(list))
	}
	// 最新在前
	if list[0].Command != "broken" {
		t.Fatalf("最新一条应为 broken，实际 %q", list[0].Command)
	}
	if list[0].Kind != "error" || list[0].Output != os.ErrInvalid.Error() {
		t.Fatalf("错误记录的 kind/output 不符：%+v", list[0])
	}
	// 成功条目的输入输出保留
	var ping *ReqEntry
	for i := range list {
		if list[i].Command == "PING" {
			ping = &list[i]
		}
	}
	if ping == nil {
		t.Fatal("PING 记录缺失")
	}
	if ping.Output != "PONG" || ping.Addr != "127.0.0.1:6379" {
		t.Fatalf("PING 记录字段不符：%+v", ping)
	}
}

func TestReqLogSensitiveSkipped(t *testing.T) {
	a := newReqLogTestApp(t)
	a.recordReqLog("AUTH supersecret", &CmdResult{Kind: "status", Raw: "OK"}, nil)
	a.recordReqLog("CONFIG SET requirepass x", &CmdResult{Kind: "status", Raw: "OK"}, nil)
	if len(a.RequestLog(10000)) != 0 {
		t.Fatal("敏感命令不应落盘")
	}
}

func TestReqLogOutputTruncated(t *testing.T) {
	a := newReqLogTestApp(t)
	big := strings.Repeat("x", reqOutputMax+500)
	a.recordReqLog("GET big", &CmdResult{Kind: "string", Raw: big}, nil)
	got := a.RequestLog(1)[0].Output
	if !strings.HasSuffix(got, "（输出已截断）") {
		t.Fatalf("超长输出应带截断提示，末尾：%q", got[len(got)-20:])
	}
	if len([]rune(got)) <= reqOutputMax {
		t.Fatal("截断后长度应超过上限提示部分")
	}
}

func TestReqLogMaxAndClear(t *testing.T) {
	a := newReqLogTestApp(t)
	for i := 0; i < reqLogMax+20; i++ {
		a.recordReqLog("PING", &CmdResult{Kind: "status", Raw: "PONG"}, nil)
	}
	if got := len(a.RequestLog(10000)); got != reqLogMax {
		t.Fatalf("上限应为 %d，实际 %d", reqLogMax, got)
	}
	if err := a.ClearRequestLog(); err != nil {
		t.Fatalf("ClearRequestLog: %v", err)
	}
	if len(a.RequestLog(10000)) != 0 {
		t.Fatal("清空后应无记录")
	}
}
