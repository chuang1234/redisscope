package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ---------- 对外数据结构 ----------

type ConnConfig struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Addr     string `json:"addr"`
	Password string `json:"password"`
	DB       int    `json:"db"`
	ReadOnly bool   `json:"readonly"`
}

type DBStat struct {
	Index   int   `json:"index"`
	Keys    int64 `json:"keys"`
	Expires int64 `json:"expires"`
}

type MemPart struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

type TypeCount struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

type Overview struct {
	Version        string      `json:"version"`
	Role           string      `json:"role"`
	Mode           string      `json:"mode"`
	UptimeSeconds  int64       `json:"uptimeSeconds"`
	Clients        int         `json:"clients"`
	UsedMemory     int64       `json:"usedMemory"`
	PeakMemory     int64       `json:"peakMemory"`
	MaxMemory      int64       `json:"maxMemory"`
	FragRatio      float64     `json:"fragRatio"`
	TotalKeys      int64       `json:"totalKeys"`
	KeyspaceHits   int64       `json:"keyspaceHits"`
	KeyspaceMisses int64       `json:"keyspaceMisses"`
	HitRate        float64     `json:"hitRate"`
	OpsPerSec      int64       `json:"opsPerSec"`
	TotalCommands  int64       `json:"totalCommands"`
	Evicted        int64       `json:"evicted"`
	ExpiredKeys    int64       `json:"expiredKeys"`
	ConnectedAt    string      `json:"connectedAt"`
	DBS            []DBStat    `json:"dbs"`
	MemBreakdown   []MemPart   `json:"memBreakdown"`
	Types          []TypeCount `json:"types"`
	SlowLogLen     int64       `json:"slowLogLen"`
	Timestamp      int64       `json:"timestamp"`
}

type KeyMeta struct {
	Key      string `json:"key"`
	Type     string `json:"type"`
	TTL      int64  `json:"ttl"`
	Size     int64  `json:"size"`
	Encoding string `json:"encoding"`
	Len      int64  `json:"len"`
}

type KeyPage struct {
	Cursor string    `json:"cursor"` // 不透明游标：单机是数字，集群是 "节点序号:游标"，用字符串避免精度丢失
	Keys   []KeyMeta `json:"keys"`
	Done   bool      `json:"done"`
}

type KV struct {
	Field string  `json:"field"`
	Value string  `json:"value"`
	Score float64 `json:"score"`
}

type KeyDetail struct {
	Key      string `json:"key"`
	Type     string `json:"type"`
	TTL      int64  `json:"ttl"`
	Size     int64  `json:"size"`
	Encoding string `json:"encoding"`
	Len      int64  `json:"len"`
	Value    string `json:"value"`
	// RawB64 是 string 类型值的原始字节 base64，供前端 Hex / ASCII 视图精确还原，
	// 避免 UTF-8 往返导致二进制字节失真；非 string 类型为空。
	RawB64 string `json:"rawB64,omitempty"`
	Fields []KV   `json:"fields"`
	Cursor uint64 `json:"cursor"`
	// Stream 用消息 ID 做游标，翻页时优先用它
	CursorStr string `json:"cursorStr"`
	HasMore   bool   `json:"hasMore"`
	Truncated bool   `json:"truncated"`
}

type PrefixStat struct {
	Prefix  string `json:"prefix"`
	Keys    int    `json:"keys"`
	Bytes   int64  `json:"bytes"`
	AvgSize int64  `json:"avgSize"`
}

type Bucket struct {
	Label string `json:"label"`
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

type Analysis struct {
	Sampled    int          `json:"sampled"`
	Scanned    int          `json:"scanned"`
	Prefixes   []PrefixStat `json:"prefixes"`
	TopKeys    []KeyMeta    `json:"topKeys"`
	TTLBuckets []Bucket     `json:"ttlBuckets"`
	TypeBucket []TypeCount  `json:"typeBuckets"`
	TotalBytes int64        `json:"totalBytes"`
	NoTTL      int          `json:"noTTL"`
	// 采样上限诊断：可见节点数与可见键总数，用来解释「采样设了 20000 却只拿到 5000」
	Nodes       int   `json:"nodes"`
	VisibleKeys int64 `json:"visibleKeys"`
	Exhausted   bool  `json:"exhausted"` // 键空间已扫完，不是采样被截断
	// CLUSTER NODES 里节点自报的 master 总数，用来判断"是不是只连到了一个分片"
	ReportedMasters int `json:"reportedMasters"`
}

type SlowEntry struct {
	ID         int64    `json:"id"`
	Time       int64    `json:"time"`
	DurationUS int64    `json:"durationUs"`
	Args       []string `json:"args"`
	Command    string   `json:"command"`
	ClientAddr string   `json:"clientAddr"`
}

type CmdResult struct {
	Kind      string  `json:"kind"`
	Value     any     `json:"value"`
	Raw       string  `json:"raw"`
	ElapsedMS float64 `json:"elapsedMs"`
	// Wrote 表示这条命令可能改动了数据，前端据此让键详情缓存失效
	Wrote bool `json:"wrote"`
}

// ---------- App ----------

type App struct {
	ctx context.Context

	mu       sync.Mutex
	rdb      redis.UniversalClient
	cfg      ConnConfig
	connAt   time.Time
	lastLine string

	// 集群拓扑缓存单独用一把锁，避免和持有 mu 的调用路径互相等待
	mmu sync.Mutex

	// 集群模式下的 master 节点列表，避免每次 SCAN 都重新发现
	masters   []*redis.Client
	mastersAt time.Time

	// 操作历史：独立一把锁，避免和历史落盘、回退互相阻塞
	histMu     sync.Mutex
	hist       []OpRecord
	histSeq    int64
	histLoaded bool

	// 请求快照：命令台请求/响应留痕，独立一把锁，避免和历史落盘互相阻塞
	reqMu     sync.Mutex
	req       []ReqEntry
	reqSeq    int64
	reqLoaded bool

	// 后台心跳：探活失败时通知前端断开，避免界面停在旧数据上
	hbStop chan struct{}

	// MONITOR 实时监听（Profiler）：独立裸 TCP 订阅连接 + 停止通道，单独一把锁避免与业务 mu 竞争
	monMu   sync.Mutex
	monStop chan struct{}
	monConn net.Conn
	monSeq  int64

	// 在途长请求（扫描/分析）的取消句柄；新请求取代旧请求时会先取消上一个，
	// 断开连接/退出时由 CancelActive 统一收口
	reqCancel context.CancelFunc

	// 概览里的重负载项（类型采样、内存构成、慢日志长度）做短时缓存，
	// 否则按 2 秒一次的轮询节奏会把远端实例打满
	typesCache []TypeCount
	typesAt    time.Time
	memParts   []MemPart
	memPartsAt time.Time
	slowLen    int64
	slowLenAt  time.Time

	// 应用内更新：下载好的更新包路径与目标版本，装完后由批处理替换并重启
	updateMu      sync.Mutex
	updatePath    string
	updateVersion string
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if os.Getenv("REDISSCOPE_THEME") == "dark" {
		runtime.WindowSetDarkTheme(ctx)
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopHeartbeat()
	a.cancelLocked()
	a.StopMonitor()
	if a.rdb != nil {
		_ = a.rdb.Close()
		a.rdb = nil
	}
}

// cancelLocked 取消在途长请求，调用方必须已持有 mu。
func (a *App) cancelLocked() {
	if a.reqCancel != nil {
		a.reqCancel()
		a.reqCancel = nil
	}
}

func (a *App) opCtx() (context.Context, context.CancelFunc) {
	base := a.ctx
	if base == nil {
		base = context.Background()
	}
	return context.WithTimeout(base, 20*time.Second)
}

// trackCancel 派生可被主动取消的超时上下文，专供扫描/分析这类重操作。
// 存入新句柄前先取消上一个在途长请求：重复发起时旧 goroutine 尽快退出，
// 不会继续往远端打命令。短读写命令仍走 opCtx，互不影响。
func (a *App) trackCancel(timeout time.Duration) (context.Context, context.CancelFunc) {
	a.mu.Lock()
	if a.reqCancel != nil {
		a.reqCancel()
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), timeout)
	a.reqCancel = cancel
	a.mu.Unlock()
	return ctx, cancel
}

// CancelActive 取消当前在途的扫描/分析请求。前端重新发起、切页离开或断开连接时调用。
func (a *App) CancelActive() {
	a.mu.Lock()
	cancel := a.reqCancel
	a.reqCancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ---------- 连接 ----------

// Connect 建立连接。先按单机握手，若服务端声明 cluster_enabled 则换成集群客户端，
// 集群不可用（例如前面的代理只暴露单节点）时回退单机客户端，保证至少能用。
func (a *App) Connect(cfg ConnConfig) (*Overview, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if strings.TrimSpace(cfg.Addr) == "" {
		cfg.Addr = "127.0.0.1:6379"
	}
	if a.rdb != nil {
		_ = a.rdb.Close()
		a.rdb = nil
	}
	a.StopMonitor()

	ctx, cancel := a.opCtx()
	defer cancel()

	probe := redis.NewClient(&redis.Options{
		Addr:         cfg.Addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		PoolSize:     16,
		DialTimeout:  6 * time.Second,
		ReadTimeout:  20 * time.Second,
		WriteTimeout: 20 * time.Second,
	})
	if err := probe.Ping(ctx).Err(); err != nil {
		_ = probe.Close()
		return nil, fmt.Errorf("连接失败：%w", err)
	}

	var rdb redis.UniversalClient = probe
	if info, err := probe.Do(ctx, "CLUSTER", "INFO").Text(); err == nil && strings.Contains(info, "cluster_enabled:1") {
		cc := redis.NewClusterClient(&redis.ClusterOptions{
			Addrs:          []string{cfg.Addr},
			Password:       cfg.Password,
			PoolSize:       16,
			DialTimeout:    6 * time.Second,
			ReadTimeout:    30 * time.Second,
			WriteTimeout:   20 * time.Second,
			RouteByLatency: true,
		})
		if err := cc.Ping(ctx).Err(); err == nil {
			_ = probe.Close()
			rdb = cc
		} else {
			_ = cc.Close() // 拓扑不可达，退回单机客户端
		}
	}

	a.rdb, a.cfg, a.connAt = rdb, cfg, time.Now()
	a.masters, a.mastersAt = nil, time.Time{}
	a.typesCache, a.typesAt = nil, time.Time{}
	a.memParts, a.memPartsAt = nil, time.Time{}
	a.slowLen, a.slowLenAt = 0, time.Time{}
	_ = a.saveConnLocked(cfg)
	a.stopHeartbeat()
	a.startHeartbeat()
	return a.overviewLocked()
}

func (a *App) Disconnect() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopHeartbeat()
	a.cancelLocked()
	a.StopMonitor()
	if a.rdb != nil {
		_ = a.rdb.Close()
		a.rdb = nil
	}
	return nil
}

// ---------- 心跳探活 ----------

// startHeartbeat 启动后台探活：每 10 秒 PING 一次，连续 2 次失败判定连接已断开，
// 通过 conn.lost 事件通知前端。心跳不持有 mu，避免和正常业务调用互相阻塞。
func (a *App) startHeartbeat() {
	stop := make(chan struct{})
	a.hbStop = stop
	ticker := time.NewTicker(10 * time.Second)
	go func() {
		defer ticker.Stop()
		failCount := 0
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			ctx, cancel := context.WithTimeout(a.baseCtx(), 5*time.Second)
			err := a.rdbPing(ctx)
			cancel()
			if err == nil {
				failCount = 0
				continue
			}
			failCount++
			if failCount < 2 {
				continue
			}
			// 判定失联：关闭客户端、清空状态，通知前端
			a.mu.Lock()
			_ = a.rdb.Close()
			a.rdb = nil
			a.mu.Unlock()
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "conn.lost", err.Error())
			}
			return
		}
	}()
}

func (a *App) stopHeartbeat() {
	if a.hbStop != nil {
		close(a.hbStop)
		a.hbStop = nil
	}
}

func (a *App) baseCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// rdbPing 加锁取当前客户端快照后 PING；心跳周期内 Connect/Disconnect 会换掉客户端，
// 这里只取快照，不持锁等业务结束。
func (a *App) rdbPing(ctx context.Context) error {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return errors.New("尚未连接")
	}
	return rdb.Ping(ctx).Err()
}

func (a *App) TestConnection(cfg ConnConfig) (string, error) {
	if strings.TrimSpace(cfg.Addr) == "" {
		cfg.Addr = "127.0.0.1:6379"
	}
	rdb := redis.NewClient(&redis.Options{
		Addr: cfg.Addr, Password: cfg.Password, DB: cfg.DB,
		DialTimeout: 6 * time.Second, ReadTimeout: 8 * time.Second,
	})
	defer rdb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return "", err
	}
	v, _ := rdb.Do(ctx, "INFO", "server").Text()
	return firstInfo(v, "redis_version"), nil
}

// InitialPage 允许通过环境变量指定启动页，便于自动化验收与演示。
func (a *App) InitialPage() string {
	switch os.Getenv("REDISSCOPE_PAGE") {
	case "keys", "analysis", "slow", "console", "dash", "history", "cluster":
		return os.Getenv("REDISSCOPE_PAGE")
	}
	return "dash"
}

// InitialPattern 允许用环境变量指定键浏览页一打开就搜索的模式（演示 / 自动化截图用）。
// 返回空串表示按默认的 * 浏览。
func (a *App) InitialPattern() string {
	return strings.TrimSpace(os.Getenv("REDISSCOPE_PATTERN"))
}

// InitialTypes 允许用环境变量指定键浏览页默认的类型过滤，逗号分隔，
// 比如 hash,string；返回空串表示不过滤。
func (a *App) InitialTypes() string {
	raw := strings.TrimSpace(os.Getenv("REDISSCOPE_TYPES"))
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

// InitialTheme 只有在显式设置 REDISSCOPE_THEME 时才覆盖本地偏好，否则返回空串。
func (a *App) InitialTheme() string {
	switch os.Getenv("REDISSCOPE_THEME") {
	case "dark":
		return "dark"
	case "light":
		return "light"
	}
	return ""
}

// SetTheme 同步切换 Windows 标题栏的明暗，避免浅色界面配深色边框。
func (a *App) SetTheme(dark bool) {
	if a.ctx == nil {
		return
	}
	if dark {
		runtime.WindowSetDarkTheme(a.ctx)
		return
	}
	runtime.WindowSetLightTheme(a.ctx)
}

// DefaultSample 允许用环境变量指定分析页的默认采样量（演示 / 大实例调试用）。
func (a *App) DefaultSample() int64 {
	if v, err := strconv.Atoi(os.Getenv("REDISSCOPE_SAMPLE")); err == nil && v >= 100 && v <= 20000 {
		return int64(v)
	}
	return 3000
}

func (a *App) ConnectionInfo() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rdb == nil {
		return map[string]any{"connected": false}
	}
	return map[string]any{
		"connected": true,
		"addr":      a.cfg.Addr,
		"db":        a.cfg.DB,
		"name":      a.cfg.Name,
		"readonly":  a.cfg.ReadOnly,
		"since":     a.connAt.Format("15:04:05"),
		// 连接建立的绝对时刻（毫秒），前端据此每秒算出"已连接多久"，
		// 不受本地时钟格式、跨天影响
		"sinceMs": a.connAt.UnixMilli(),
		"uptime":  int64(time.Since(a.connAt).Seconds()),
	}
}

// SetReadonly 只翻转当前连接的只读标志，不重建连接池、不重连。
// guardWrite 每次写操作都实时读 a.cfg.ReadOnly，所以翻转后立即生效；
// 顺手把偏好持久化到该连接记录，下次连同一实例沿用。
func (a *App) SetReadonly(readonly bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.Addr == "" {
		return errors.New("尚未连接")
	}
	a.cfg.ReadOnly = readonly
	_ = a.saveConnLocked(a.cfg)
	return nil
}

// ---------- 连接配置持久化 ----------

func (a *App) configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	dir = filepath.Join(dir, "RedisScope")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "connections.json")
}

func (a *App) SaveConnection(cfg ConnConfig) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.saveConnLocked(cfg)
}

// saveConnLocked 保存连接。匹配规则：优先按「同 ID 且同地址」，其次按地址。
// 地址变了会当成一条新连接新增，而不是把原来的记录覆盖掉——
// 否则从 A 切到 B 时，A 的历史就被 B 顶替了，列表里永远只剩一条。
func (a *App) saveConnLocked(cfg ConnConfig) error {
	list := a.loadConnLocked()
	if cfg.Name == "" {
		cfg.Name = cfg.Addr
	}

	idx := -1
	for i := range list {
		if cfg.ID != "" && list[i].ID == cfg.ID && list[i].Addr == cfg.Addr {
			idx = i
			break
		}
	}
	if idx < 0 {
		for i := range list {
			if list[i].Addr == cfg.Addr {
				idx = i
				break
			}
		}
	}

	if idx >= 0 {
		if cfg.ID == "" {
			cfg.ID = list[idx].ID
		}
		// 最近使用的挪到最前，下次启动直接连它，切换列表里也排第一
		rest := append(append([]ConnConfig{}, list[:idx]...), list[idx+1:]...)
		list = append([]ConnConfig{cfg}, rest...)
	} else {
		// 新地址：换一个不会和已有记录撞车的 ID
		used := map[string]bool{}
		for _, c := range list {
			used[c.ID] = true
		}
		id := fmt.Sprintf("%d", time.Now().UnixNano())
		for used[id] {
			id = fmt.Sprintf("%d", time.Now().UnixNano()+1)
		}
		cfg.ID = id
		list = append([]ConnConfig{cfg}, list...)
	}

	// 落盘前把密码加密成 DPAPI 串；内存里的 cfg 仍保留明文，供连接与回填使用
	enc := make([]ConnConfig, len(list))
	for i := range list {
		c := list[i]
		if c.Password != "" {
			if p, err := encryptSecret(c.Password); err == nil {
				c.Password = p
			}
		}
		enc[i] = c
	}
	buf, _ := json.MarshalIndent(enc, "", "  ")
	return os.WriteFile(a.configPath(), buf, 0o600)
}

func (a *App) loadConnLocked() []ConnConfig {
	buf, err := os.ReadFile(a.configPath())
	if err != nil {
		return nil
	}
	var list []ConnConfig
	if json.Unmarshal(buf, &list) != nil {
		return nil
	}
	for i := range list {
		p, err := decryptSecret(list[i].Password)
		if err != nil {
			// 解密失败（换用户/换机器、密文损坏）：降级为空密码，
			// 不能把一串 DPAPI 密文当成明文密码发去 AUTH
			list[i].Password = ""
		} else {
			list[i].Password = p
		}
	}
	return list
}

func (a *App) ListConnections() []ConnConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := a.loadConnLocked()
	if list == nil {
		list = []ConnConfig{}
	}
	return list
}

func (a *App) RemoveConnection(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := a.loadConnLocked()
	out := make([]ConnConfig, 0, len(list))
	for _, c := range list {
		if c.ID != id {
			out = append(out, c)
		}
	}
	buf, _ := json.MarshalIndent(out, "", "  ")
	return os.WriteFile(a.configPath(), buf, 0o600)
}

// ---------- 概览 ----------

func (a *App) GetOverview() (*Overview, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.overviewLocked()
}

func (a *App) overviewLocked() (*Overview, error) {
	if a.rdb == nil {
		return nil, errors.New("尚未连接")
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	rdb := a.rdb

	raw, err := rdb.Do(ctx, "INFO").Text()
	if err != nil {
		return nil, err
	}
	m := parseInfo(raw)

	o := &Overview{
		Version:        m["redis_version"],
		Role:           m["role"],
		Mode:           m["redis_mode"],
		UptimeSeconds:  toI64(m["uptime_in_seconds"]),
		Clients:        int(toI64(m["connected_clients"])),
		UsedMemory:     toI64(m["used_memory"]),
		PeakMemory:     toI64(m["used_memory_peak"]),
		MaxMemory:      toI64(m["maxmemory"]),
		FragRatio:      toF64(m["mem_fragmentation_ratio"]),
		KeyspaceHits:   toI64(m["keyspace_hits"]),
		KeyspaceMisses: toI64(m["keyspace_misses"]),
		OpsPerSec:      toI64(m["instantaneous_ops_per_sec"]),
		TotalCommands:  toI64(m["total_commands_processed"]),
		Evicted:        toI64(m["evicted_keys"]),
		ExpiredKeys:    toI64(m["expired_keys"]),
		ConnectedAt:    a.connAt.Format("2006-01-02 15:04:05"),
		Timestamp:      time.Now().UnixMilli(),
	}
	if tot := o.KeyspaceHits + o.KeyspaceMisses; tot > 0 {
		o.HitRate = float64(o.KeyspaceHits) / float64(tot) * 100
	}

	// 集群下 DBSIZE 只反映单个节点，累加各 master 才是真实总数
	if cc, ok := rdb.(*redis.ClusterClient); ok {
		var total int64
		for _, m := range a.masterClients(ctx, cc) {
			if n, err := m.DBSize(ctx).Result(); err == nil {
				total += n
			}
		}
		o.TotalKeys = total
	} else if n, err := rdb.DBSize(ctx).Result(); err == nil {
		o.TotalKeys = n
	}

	// 各 db 键数（只匹配 db0 / db15 这类，排除 db0_distrib_* 统计字段）
	for k, v := range m {
		if !isDBKey(k) {
			continue
		}
		var idx int
		if _, err := fmt.Sscanf(k, "db%d", &idx); err != nil {
			continue
		}
		st := DBStat{Index: idx}
		for _, seg := range strings.Split(v, ",") {
			kv := strings.SplitN(seg, "=", 2)
			if len(kv) != 2 {
				continue
			}
			switch kv[0] {
			case "keys":
				st.Keys = toI64(kv[1])
			case "expires":
				st.Expires = toI64(kv[1])
			}
		}
		o.DBS = append(o.DBS, st)
	}
	sort.Slice(o.DBS, func(i, j int) bool { return o.DBS[i].Index < o.DBS[j].Index })

	// 内存构成（Redis 7/8 的字段名是 dataset.bytes / overhead.total 这类）
	// 注意：RESP3 下 MEMORY STATS 返回 map，RESP2 下返回扁平数组，两种都要兼容
	// 30 秒缓存：这是站点级信息，没必要跟着 2 秒的指标轮询重算
	if time.Since(a.memPartsAt) > 30*time.Second {
		a.memParts = nil
		if res, err := rdb.Do(ctx, "MEMORY", "STATS").Result(); err == nil {
			vals := map[string]int64{}
			switch v := res.(type) {
			case map[interface{}]interface{}:
				for k, val := range v {
					if ks, ok := k.(string); ok {
						vals[ks] = toI64(fmt.Sprint(val))
					}
				}
			case []interface{}:
				for i := 0; i+1 < len(v); i += 2 {
					if ks, ok := v[i].(string); ok {
						vals[ks] = toI64(fmt.Sprint(v[i+1]))
					}
				}
			}
			dataset := vals["dataset.bytes"]
			startup := vals["startup.allocated"]
			clients := vals["clients.normal"]
			repl := vals["replication.backlog"]
			lua := vals["lua.caches"] + vals["functions.caches"]
			overhead := vals["overhead.total"]
			other := overhead - startup - clients - repl - lua
			if other < 0 {
				other = 0
			}
			add := func(name string, b int64) {
				if b > 0 {
					a.memParts = append(a.memParts, MemPart{Name: name, Bytes: b})
				}
			}
			add("数据", dataset)
			add("启动", startup)
			add("客户端", clients)
			add("复制积压", repl)
			add("Lua/函数", lua)
			add("其他开销", other)
			a.memPartsAt = time.Now()
		}
	}
	o.MemBreakdown = append([]MemPart(nil), a.memParts...)
	if len(o.MemBreakdown) == 0 && o.UsedMemory > 0 {
		o.MemBreakdown = []MemPart{{Name: "已用", Bytes: o.UsedMemory}}
	}

	// 类型分布：60 秒缓存，采样 500 个键（原先每次轮询 2000 次串行 TYPE）
	if a.typesCache == nil || time.Since(a.typesAt) > 60*time.Second {
		a.typesCache = a.sampleTypes(ctx, rdb, 500)
		a.typesAt = time.Now()
	}
	o.Types = a.typesCache

	if time.Since(a.slowLenAt) > 30*time.Second {
		if n, err := rdb.SlowLogLen(ctx).Result(); err == nil {
			a.slowLen = n
		}
		a.slowLenAt = time.Now()
	}
	o.SlowLogLen = a.slowLen
	return o, nil
}

// sampleTypes 采样若干键统计类型分布：批量 SCAN + pipeline TYPE，不再逐键往返。
func (a *App) sampleTypes(ctx context.Context, rdb redis.UniversalClient, limit int) []TypeCount {
	keys := make([]string, 0, limit)
	token := ""
	for len(keys) < limit {
		batch, next, done, err := a.scanWith(ctx, rdb, "*", token, 1000)
		if err != nil {
			break
		}
		keys = append(keys, batch...)
		token = next
		if done {
			break
		}
	}
	if len(keys) > limit {
		keys = keys[:limit]
	}
	counts := map[string]int{}
	const chunk = 200
	for start := 0; start < len(keys); start += chunk {
		end := start + chunk
		if end > len(keys) {
			end = len(keys)
		}
		part := keys[start:end]
		pipe := rdb.Pipeline()
		cmds := make([]*redis.StatusCmd, len(part))
		for i, k := range part {
			cmds[i] = pipe.Type(ctx, k)
		}
		_, _ = pipe.Exec(ctx)
		for i := range part {
			if t, err := cmds[i].Result(); err == nil {
				counts[t]++
			}
		}
	}
	out := make([]TypeCount, 0, len(counts))
	for t, c := range counts {
		out = append(out, TypeCount{Type: t, Count: c})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// ---------- 集群感知的 SCAN ----------

// 集群游标用 56 位存节点内游标、高 8 位存 master 序号，前端只当作不透明令牌透传。
const clusterNodeShift = 56

// masterClients 缓存集群的 master 节点，避免每次 SCAN 都重新发现拓扑。
func (a *App) masterClients(ctx context.Context, cc *redis.ClusterClient) []*redis.Client {
	a.mmu.Lock()
	defer a.mmu.Unlock()
	if len(a.masters) > 0 && time.Since(a.mastersAt) < 10*time.Minute {
		return a.masters
	}
	var list []*redis.Client
	_ = cc.ForEachMaster(ctx, func(_ context.Context, cl *redis.Client) error {
		list = append(list, cl)
		return nil
	})
	if len(list) == 0 {
		return a.masters
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Options().Addr < list[j].Options().Addr })
	a.masters, a.mastersAt = list, time.Now()
	return list
}

func (a *App) resetMasters() {
	a.mmu.Lock()
	a.masters, a.mastersAt = nil, time.Time{}
	a.mmu.Unlock()
}

// scanWith 在单机下等价于 SCAN；在集群下按 master 逐个扫描，游标里带节点序号，
// 这样「继续加载」能真的把整个集群扫完，而不是只看连上的那一个节点。
// token 形如 "节点序号:节点内游标"，空字符串表示从头开始。
func (a *App) scanWith(ctx context.Context, rdb redis.UniversalClient, pattern string, token string, count int64) ([]string, string, bool, error) {
	if count <= 0 {
		count = 500
	}
	if cc, ok := rdb.(*redis.ClusterClient); ok {
		list := a.masterClients(ctx, cc)
		if len(list) == 0 {
			return nil, "", true, errors.New("集群没有可用的 master 节点")
		}
		idx, cur := parseScanToken(token)
		var acc []string
		for {
			if idx >= uint64(len(list)) {
				return acc, "", true, nil
			}
			keys, next, err := list[idx].Scan(ctx, cur, pattern, count).Result()
			if err != nil {
				a.resetMasters()
				if len(acc) > 0 {
					return acc, fmt.Sprintf("%d:%d", idx, cur), false, nil
				}
				return nil, "", false, err
			}
			acc = append(acc, keys...)
			if next != 0 {
				return acc, fmt.Sprintf("%d:%d", idx, next), false, nil
			}
			if idx+1 >= uint64(len(list)) {
				return acc, "", true, nil
			}
			idx++
			cur = 0
			if len(acc) >= int(count) {
				return acc, fmt.Sprintf("%d:%d", idx, cur), false, nil
			}
		}
	}
	cur, _ := strconv.ParseUint(token, 10, 64)
	keys, next, err := rdb.Scan(ctx, cur, pattern, count).Result()
	if err != nil {
		return nil, "", false, err
	}
	if next == 0 {
		return keys, "", true, nil
	}
	return keys, strconv.FormatUint(next, 10), false, nil
}

// parseScanToken 解析游标令牌，非法或空时从头开始。
func parseScanToken(token string) (uint64, uint64) {
	if token == "" {
		return 0, 0
	}
	if i := strings.Index(token, ":"); i > 0 {
		idx, _ := strconv.ParseUint(token[:i], 10, 64)
		cur, _ := strconv.ParseUint(token[i+1:], 10, 64)
		return idx, cur
	}
	cur, _ := strconv.ParseUint(token, 10, 64)
	return 0, cur
}

// fetchMeta 分批 pipeline 取类型与 TTL；集群下 pipeline 会按 slot 自动分组。
func fetchMeta(ctx context.Context, rdb redis.UniversalClient, keys []string, workers int) []KeyMeta {
	out := make([]KeyMeta, len(keys))
	if len(keys) == 0 {
		return out
	}
	const chunk = 100
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for start := range jobs {
				end := start + chunk
				if end > len(keys) {
					end = len(keys)
				}
				part := keys[start:end]
				pipe := rdb.Pipeline()
				types := make([]*redis.StatusCmd, len(part))
				ttls := make([]*redis.DurationCmd, len(part))
				for i, k := range part {
					types[i] = pipe.Type(ctx, k)
					ttls[i] = pipe.TTL(ctx, k)
				}
				_, _ = pipe.Exec(ctx)
				for i, k := range part {
					m := KeyMeta{Key: k, TTL: -1}
					if t, err := types[i].Result(); err == nil {
						m.Type = t
					}
					if d, err := ttls[i].Result(); err == nil {
						m.TTL = int64(d / time.Second)
						if d < 0 {
							m.TTL = -1
						}
					}
					out[start+i] = m
				}
			}
		}()
	}
	for start := 0; start < len(keys); start += chunk {
		jobs <- start
	}
	close(jobs)
	wg.Wait()
	return out
}

// ---------- 工具 ----------

func parseInfo(raw string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, ":"); i > 0 {
			m[line[:i]] = strings.TrimSpace(line[i+1:])
		}
	}
	return m
}

func firstInfo(raw, key string) string { return parseInfo(raw)[key] }

// isDBKey 判断 k 是否是 db0 / db15 这种纯数据库键，排除 db0_distrib_* 统计字段。
func isDBKey(k string) bool {
	if !strings.HasPrefix(k, "db") || len(k) < 3 {
		return false
	}
	for _, c := range k[2:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func toI64(s string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return v
}

func toF64(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func (a *App) logf(format string, args ...any) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "app:log", fmt.Sprintf(format, args...))
}
