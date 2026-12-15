package main

import (
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// TopoNode 单个集群节点的拓扑信息（CLUSTER NODES 解析结果）。
type TopoNode struct {
	ID       string `json:"id"`
	Address  string `json:"address"`
	Role     string `json:"role"`     // master / slave
	MasterID string `json:"masterId"` // slave 指向的主节点 id；master 为 "-"
	Flags    string `json:"flags"`
	Slots    string `json:"slots"` // 槽位区间原文，如 "0-5460"
	Online   bool   `json:"online"`
}

// Topology 集群拓扑。单机/哨兵下 mode=standalone，nodes 为空，前端给降级提示。
type Topology struct {
	Mode  string     `json:"mode"`
	Nodes []TopoNode `json:"nodes"`
}

// ClusterTopology 读取当前连接的集群拓扑。仅一次 CLUSTER NODES，不走采样扫描。
func (a *App) ClusterTopology() (*Topology, error) {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}

	ctx, cancel := a.trackCancel(10 * time.Second)
	defer cancel()

	_, isCluster := rdb.(*redis.ClusterClient)
	if !isCluster {
		return &Topology{Mode: "standalone", Nodes: []TopoNode{}}, nil
	}

	raw, err := rdb.Do(ctx, "CLUSTER", "NODES").Text()
	if err != nil {
		return nil, err
	}

	topo := &Topology{Mode: "cluster", Nodes: []TopoNode{}}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 {
			continue
		}
		addr := f[1]
		if i := strings.Index(addr, "@"); i >= 0 {
			addr = addr[:i]
		}
		flags := f[2]
		role := "master"
		if strings.Contains(flags, "slave") {
			role = "slave"
		}
		// link-state 在第 8 列（下标 7）；handshake/fail 节点视为离线
		linkState := f[7]
		online := linkState == "connected" &&
			!strings.Contains(flags, "handshake") &&
			!strings.Contains(flags, "fail")
		slots := ""
		if len(f) > 8 {
			slots = strings.Join(f[8:], " ")
		}
		topo.Nodes = append(topo.Nodes, TopoNode{
			ID:       f[0],
			Address:  addr,
			Role:     role,
			MasterID: f[3],
			Flags:    flags,
			Slots:    slots,
			Online:   online,
		})
	}
	return topo, nil
}
