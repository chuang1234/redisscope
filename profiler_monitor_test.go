package main

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// 裸 TCP MONITOR 订阅的端到端校验：握手后第二条连接的写命令应能被收到。
// 不可达或需要密码时跳过，不阻塞 CI。
func TestMonitorRawReceive(t *testing.T) {
	nc, err := net.DialTimeout("tcp", "127.0.0.1:6379", 2*time.Second)
	if err != nil {
		t.Skip("redis unreachable: " + err.Error())
	}
	defer nc.Close()
	br := bufio.NewReader(nc)

	if err := monitorSend(nc, "MONITOR"); err != nil {
		t.Fatal(err)
	}
	if _, err := monitorReadOK(br); err != nil {
		t.Skip("MONITOR handshake failed: " + err.Error())
	}

	w := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379", DialTimeout: 2 * time.Second})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.Set(ctx, "diag:raw", "v", 0).Err(); err != nil {
		t.Skip("write failed: " + err.Error())
	}
	w.Get(ctx, "diag:raw")

	gotSet := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		nc.SetReadDeadline(deadline)
		line, err := br.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimPrefix(strings.TrimSpace(line), "+")
		line = strings.TrimPrefix(line, "-")
		e, ok := parseMonitorLine(line)
		if !ok {
			continue
		}
		t.Logf("received: %s %v", e.Command, e.Args)
		if e.Command == "SET" {
			gotSet = true
			break
		}
	}
	_ = w.Close()
	if !gotSet {
		t.Error("did not receive the SET command over MONITOR")
	}
}
