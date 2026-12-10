package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ---------- 键扫描 ----------

// filterByType 用 pipeline 批量取 TYPE，留下命中指定类型的键。
// types 为空表示不过滤。KEY 不存在（TYPE 返回 none）的直接丢掉。
func filterByType(ctx context.Context, rdb redis.UniversalClient, keys []string, types []string) []string {
	if len(types) == 0 || len(keys) == 0 {
		return keys
	}
	want := make(map[string]struct{}, len(types))
	for _, t := range types {
		want[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	out := make([]string, 0, len(keys))
	const chunk = 200
	for i := 0; i < len(keys); i += chunk {
		end := i + chunk
		if end > len(keys) {
			end = len(keys)
		}
		batch := keys[i:end]
		pipe := rdb.Pipeline()
		cmds := make([]*redis.StatusCmd, len(batch))
		for j, k := range batch {
			cmds[j] = pipe.Type(ctx, k)
		}
		_, _ = pipe.Exec(ctx)
		for j, c := range cmds {
			t, err := c.Result()
			if err != nil || t == "none" {
				continue
			}
			if _, ok := want[t]; ok {
				out = append(out, batch[j])
			}
		}
	}
	return out
}

// ScanKeys 推一批游标。带类型过滤时会一直往前扫，直到凑够 count 个该类型的键
// （或者扫完 / 到 3 秒软预算），避免"选了 hash 结果列表空空"。
func (a *App) ScanKeys(pattern string, cursor string, count int64, types []string) (*KeyPage, error) {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	if pattern == "" {
		pattern = "*"
	}
	if count <= 0 || count > 2000 {
		count = 500
	}
	ctx, cancel := a.opCtx()
	defer cancel()

	if len(types) == 0 {
		keys, next, done, err := a.scanWith(ctx, rdb, pattern, cursor, count)
		if err != nil {
			return nil, err
		}
		metas := fetchMeta(ctx, rdb, keys, 4)
		sort.Slice(metas, func(i, j int) bool { return metas[i].Key < metas[j].Key })
		return &KeyPage{Cursor: next, Keys: metas, Done: done}, nil
	}

	start := time.Now()
	seen := make(map[string]struct{}, count)
	// 用 make 而不是 var：空结果也要序列化成 []，返回 nil 会在前端变成 null
	metas := make([]KeyMeta, 0, count)
	cur := cursor
	for int64(len(metas)) < count {
		keys, next, done, err := a.scanWith(ctx, rdb, pattern, cur, count)
		if err != nil {
			if len(metas) == 0 {
				return nil, err
			}
			return &KeyPage{Cursor: cur, Keys: metas, Done: false}, nil
		}
		prev := cur
		hit := filterByType(ctx, rdb, keys, types)
		for _, m := range fetchMeta(ctx, rdb, hit, 4) {
			if _, ok := seen[m.Key]; ok {
				continue
			}
			seen[m.Key] = struct{}{}
			metas = append(metas, m)
		}
		cur = next
		if done || next == "" || next == prev || time.Since(start) > 3*time.Second {
			sort.Slice(metas, func(i, j int) bool { return metas[i].Key < metas[j].Key })
			return &KeyPage{Cursor: cur, Keys: metas, Done: done}, nil
		}
		if int64(len(metas)) >= count {
			break
		}
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].Key < metas[j].Key })
	return &KeyPage{Cursor: cur, Keys: metas, Done: false}, nil
}

// KeySearch 是一整次「全库搜索」的结果。
type KeySearch struct {
	Keys      []KeyMeta `json:"keys"`
	Exhausted bool      `json:"exhausted"` // 整个键空间是否已扫完（true 才能下"不存在"的结论）
	Truncated bool      `json:"truncated"` // 命中数量撞到上限，可能还有没返回的
	ElapsedMs int64     `json:"elapsedMs"`
}

// SearchKeys 在整个键空间里找匹配 pattern 的键。
//
// 为什么不直接复用 ScanKeys：SCAN 的 MATCH 只在"已经扫过的窗口"里过滤，
// 推一批游标就返回，所以还没加载出来的键永远搜不到——这正是"key 明明存在却查不到"的原因。
// 这里持续推进游标，直到命中数量够、或者整个键空间扫完（带 6 秒软预算，超时先返回已找到的）。
func (a *App) SearchKeys(pattern string, limit int64, types []string) (*KeySearch, error) {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	if pattern == "" {
		pattern = "*"
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}

	start := time.Now()
	ctx, cancel := a.opCtx()
	defer cancel()

	res := &KeySearch{Keys: []KeyMeta{}}
	seen := make(map[string]struct{}, 256)
	var found []string
	cursor := ""
	const batch = 2000

	for {
		keys, next, done, err := a.scanWith(ctx, rdb, pattern, cursor, batch)
		if err != nil {
			if len(found) == 0 {
				return nil, err
			}
			break
		}
		prev := cursor
		for _, k := range filterByType(ctx, rdb, keys, types) {
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			found = append(found, k)
		}
		cursor = next

		if done {
			res.Exhausted = true
			break
		}
		if int64(len(found)) >= limit {
			res.Truncated = true
			break
		}
		if time.Since(start) > 6*time.Second {
			break // 大库先给一部分，别让界面一直转
		}
		if next == "" || next == prev {
			res.Exhausted = true // 游标没推进，当作扫完，避免死循环
			break
		}
	}

	if int64(len(found)) > limit {
		found = found[:limit]
		res.Truncated = true
	}
	metas := fetchMeta(ctx, rdb, found, 4)
	sort.Slice(metas, func(i, j int) bool { return metas[i].Key < metas[j].Key })
	res.Keys = metas
	res.ElapsedMs = time.Since(start).Milliseconds()
	return res, nil
}

// ---------- 键详情 ----------

// KeyDetail 读一个键的详情。游标统一用字符串传：
// hash/set/zset/list 走数字游标，Stream 走消息 ID（上次返回的最后一条），
// 这样 Stream 翻页是"接着上一页往下 XRANGE"，而不是每页都从头取。
func (a *App) KeyDetail(key string, cursor string, count int64) (*KeyDetail, error) {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	if count <= 0 || count > 500 {
		count = 100
	}
	cur64, _ := strconv.ParseUint(strings.TrimSpace(cursor), 10, 64)
	ctx, cancel := a.opCtx()
	defer cancel()

	// 类型 / 编码 / 体积 / TTL 一次 pipeline 拿回，省掉 4 次往返
	pipe := rdb.Pipeline()
	typeCmd := pipe.Type(ctx, key)
	encCmd := pipe.ObjectEncoding(ctx, key)
	sizeCmd := pipe.MemoryUsage(ctx, key, 0)
	ttlCmd := pipe.TTL(ctx, key)
	_, _ = pipe.Exec(ctx)

	typ, err := typeCmd.Result()
	if err != nil {
		return nil, err
	}
	if typ == "none" {
		return nil, fmt.Errorf("键 %s 不存在", key)
	}

	d := &KeyDetail{Key: key, Type: typ, TTL: -1}
	if enc, err := encCmd.Result(); err == nil {
		d.Encoding = enc
	}
	if size, err := sizeCmd.Result(); err == nil {
		d.Size = size
	}
	if ttl, err := ttlCmd.Result(); err == nil {
		d.TTL = int64(ttl / time.Second)
		if ttl < 0 {
			d.TTL = -1
		}
	}

	switch typ {
	case "string":
		n, _ := rdb.StrLen(ctx, key).Result()
		d.Len = n
		if n > 256*1024 {
			v, err := rdb.GetRange(ctx, key, 0, 256*1024).Result()
			if err == nil {
				d.Value = v
				d.Truncated = true
			}
		} else if v, err := rdb.Get(ctx, key).Result(); err == nil {
			d.Value = v
		}
	case "hash":
		d.Len, _ = rdb.HLen(ctx, key).Result()
		vals, next, err := rdb.HScan(ctx, key, cur64, "", count).Result()
		if err != nil {
			return nil, err
		}
		for i := 0; i+1 < len(vals); i += 2 {
			d.Fields = append(d.Fields, KV{Field: vals[i], Value: vals[i+1]})
		}
		d.Cursor, d.HasMore = next, next != 0
	case "set":
		d.Len, _ = rdb.SCard(ctx, key).Result()
		vals, next, err := rdb.SScan(ctx, key, cur64, "", count).Result()
		if err != nil {
			return nil, err
		}
		for _, v := range vals {
			d.Fields = append(d.Fields, KV{Field: v, Value: v})
		}
		d.Cursor, d.HasMore = next, next != 0
	case "zset":
		d.Len, _ = rdb.ZCard(ctx, key).Result()
		vals, next, err := rdb.ZScan(ctx, key, cur64, "", count).Result()
		if err != nil {
			return nil, err
		}
		for i := 0; i+1 < len(vals); i += 2 {
			score, _ := strconv.ParseFloat(vals[i+1], 64)
			d.Fields = append(d.Fields, KV{Field: vals[i], Value: vals[i+1], Score: score})
		}
		d.Cursor, d.HasMore = next, next != 0
	case "list":
		d.Len, _ = rdb.LLen(ctx, key).Result()
		end := int64(cur64) + count - 1
		vals, err := rdb.LRange(ctx, key, int64(cur64), end).Result()
		if err != nil {
			return nil, err
		}
		for i, v := range vals {
			d.Fields = append(d.Fields, KV{Field: strconv.Itoa(int(cur64) + i), Value: v})
		}
		next := cur64 + uint64(len(vals))
		d.Cursor, d.HasMore = next, int64(next) < d.Len
	case "stream":
		d.Len, _ = rdb.XLen(ctx, key).Result()
		// 上一页最后一条的 ID 当游标：XRANGE (id + 表示"从这条之后开始"
		start := "-"
		if c := strings.TrimSpace(cursor); c != "" && c != "0" {
			start = "(" + c
		}
		msgs, err := rdb.XRangeN(ctx, key, start, "+", count).Result()
		if err != nil {
			return nil, err
		}
		for _, msg := range msgs {
			buf, _ := json.Marshal(msg.Values)
			d.Fields = append(d.Fields, KV{Field: msg.ID, Value: string(buf)})
			d.CursorStr = msg.ID
		}
		d.Cursor, d.HasMore = uint64(len(msgs)), int64(len(msgs)) == count && len(msgs) > 0
	case "ReJSON-RL", "json":
		d.Len, _ = rdb.Do(ctx, "JSON.ARRLEN", key).Int64()
		if raw, err := rdb.Do(ctx, "JSON.GET", key, "$").Text(); err == nil {
			d.Value = prettyJSON(raw)
		}
	case "none":
		return nil, fmt.Errorf("键 %s 不存在", key)
	default:
		if v, err := rdb.Do(ctx, "DUMP", key).Text(); err == nil {
			d.Value = v
		}
	}
	return d, nil
}

func prettyJSON(raw string) string {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	buf, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return raw
	}
	return string(buf)
}

// ---------- 修改 ----------

func (a *App) guardWrite() error {
	if a.cfg.ReadOnly {
		return errors.New("当前连接处于只读模式，已阻止写操作")
	}
	return nil
}

func (a *App) UpdateString(key, value string, ttlSeconds int64) error {
	a.mu.Lock()
	rdb, err := a.rdb, a.guardWrite()
	a.mu.Unlock()
	if rdb == nil {
		return errors.New("尚未连接")
	}
	if err != nil {
		return err
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	if ttlSeconds > 0 {
		return rdb.Set(ctx, key, value, time.Duration(ttlSeconds)*time.Second).Err()
	}
	return rdb.Set(ctx, key, value, 0).Err()
}

func (a *App) UpsertField(key, field, value string, score float64) error {
	a.mu.Lock()
	rdb, err := a.rdb, a.guardWrite()
	a.mu.Unlock()
	if rdb == nil {
		return errors.New("尚未连接")
	}
	if err != nil {
		return err
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	typ, err := rdb.Type(ctx, key).Result()
	if err != nil {
		return err
	}
	switch typ {
	case "hash":
		return rdb.HSet(ctx, key, field, value).Err()
	case "set":
		return rdb.SAdd(ctx, key, field).Err()
	case "zset":
		return rdb.ZAdd(ctx, key, redis.Z{Score: score, Member: field}).Err()
	case "list":
		return rdb.RPush(ctx, key, value).Err()
	default:
		return fmt.Errorf("类型 %s 不支持该操作", typ)
	}
}

func (a *App) DeleteField(key, field string) error {
	a.mu.Lock()
	rdb, err := a.rdb, a.guardWrite()
	a.mu.Unlock()
	if rdb == nil {
		return errors.New("尚未连接")
	}
	if err != nil {
		return err
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	typ, _ := rdb.Type(ctx, key).Result()
	switch typ {
	case "hash":
		return rdb.HDel(ctx, key, field).Err()
	case "set":
		return rdb.SRem(ctx, key, field).Err()
	case "zset":
		return rdb.ZRem(ctx, key, field).Err()
	case "list":
		idx, _ := strconv.ParseInt(field, 10, 64)
		if err := rdb.LSet(ctx, key, idx, "__REDISSCOPE_DELETED__").Err(); err != nil {
			return err
		}
		return rdb.LRem(ctx, key, 1, "__REDISSCOPE_DELETED__").Err()
	default:
		return fmt.Errorf("类型 %s 不支持删除字段", typ)
	}
}

func (a *App) DeleteKeys(keys []string) (int64, error) {
	a.mu.Lock()
	rdb, err := a.rdb, a.guardWrite()
	a.mu.Unlock()
	if rdb == nil {
		return 0, errors.New("尚未连接")
	}
	if err != nil {
		return 0, err
	}
	if len(keys) == 0 {
		return 0, nil
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	return rdb.Del(ctx, keys...).Result()
}

func (a *App) ExpireKey(key string, seconds int64) (bool, error) {
	a.mu.Lock()
	rdb, err := a.rdb, a.guardWrite()
	a.mu.Unlock()
	if rdb == nil {
		return false, errors.New("尚未连接")
	}
	if err != nil {
		return false, err
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	if seconds <= 0 {
		return rdb.Persist(ctx, key).Result()
	}
	return rdb.Expire(ctx, key, time.Duration(seconds)*time.Second).Result()
}

func (a *App) RenameKey(oldKey, newKey string) error {
	a.mu.Lock()
	rdb, err := a.rdb, a.guardWrite()
	a.mu.Unlock()
	if rdb == nil {
		return errors.New("尚未连接")
	}
	if err != nil {
		return err
	}
	ctx, cancel := a.opCtx()
	defer cancel()
	return rdb.Rename(ctx, oldKey, newKey).Err()
}

// ---------- 分析 ----------

func (a *App) Analyze(sample int64) (*Analysis, error) {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	if sample <= 0 || sample > 20000 {
		sample = 3000
	}
	// 分析是用户主动触发的重操作，给足时间，且不受 2 秒轮询那套短超时限制
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	keys := make([]string, 0, sample)
	token := ""
	scanned := 0
	exhausted := false
	for int64(len(keys)) < sample {
		batch, next, done, err := a.scanWith(ctx, rdb, "*", token, 1000)
		if err != nil {
			break
		}
		scanned += len(batch)
		keys = append(keys, batch...)
		token = next
		if done {
			exhausted = true
			break
		}
	}
	if int64(len(keys)) > sample {
		keys = keys[:sample]
	}

	// 分块 + 并发：3000 个键 = 30 个批次、每批 300 条命令，
	// 比一次性 9000 条命令的单管道稳得多，也不会把远端连接堵死
	metas := fetchMetaSized(ctx, rdb, keys, 8)

	an := &Analysis{Sampled: len(metas), Scanned: scanned, Exhausted: exhausted}
	// 诊断信息：可见几个节点、一共多少键。采样数上不去时能一眼看出原因
	an.Nodes = 1
	if cc, ok := rdb.(*redis.ClusterClient); ok {
		list := a.masterClients(ctx, cc)
		if len(list) > 0 {
			an.Nodes = len(list)
		}
		for _, m := range list {
			if n, err := m.DBSize(ctx).Result(); err == nil {
				an.VisibleKeys += n
			}
		}
		// 节点自报的集群规模：如果它说有 3 个 master 而这里只连到 1 个，
		// 说明其余分片的地址在当前网络不可达
		if raw, err := rdb.Do(ctx, "CLUSTER", "NODES").Text(); err == nil {
			for _, line := range strings.Split(raw, "\n") {
				f := strings.Fields(line)
				if len(f) < 3 {
					continue
				}
				flags := f[2]
				if strings.Contains(flags, "master") && !strings.Contains(flags, "fail") && !strings.Contains(flags, "handshake") {
					an.ReportedMasters++
				}
			}
		}
	} else if n, err := rdb.DBSize(ctx).Result(); err == nil {
		an.VisibleKeys = n
	}
	prefixMap := map[string]*PrefixStat{}
	for _, m := range metas {
		an.TotalBytes += m.Size
		if m.TTL < 0 {
			an.NoTTL++
		}
		p := keyPrefix(m.Key)
		ps, ok := prefixMap[p]
		if !ok {
			ps = &PrefixStat{Prefix: p}
			prefixMap[p] = ps
		}
		ps.Keys++
		ps.Bytes += m.Size
	}
	for _, ps := range prefixMap {
		if ps.Keys > 0 {
			ps.AvgSize = ps.Bytes / int64(ps.Keys)
		}
		an.Prefixes = append(an.Prefixes, *ps)
	}
	sort.Slice(an.Prefixes, func(i, j int) bool { return an.Prefixes[i].Bytes > an.Prefixes[j].Bytes })

	// 大 key 排行
	bySize := make([]KeyMeta, len(metas))
	copy(bySize, metas)
	sort.Slice(bySize, func(i, j int) bool { return bySize[i].Size > bySize[j].Size })
	if len(bySize) > 20 {
		bySize = bySize[:20]
	}
	an.TopKeys = bySize

	// TTL 分布
	buckets := []Bucket{{Label: "永久"}, {Label: "<1 小时"}, {Label: "1-24 小时"}, {Label: ">1 天"}}
	for _, m := range metas {
		idx := 0
		switch {
		case m.TTL < 0:
			idx = 0
		case m.TTL < 3600:
			idx = 1
		case m.TTL < 86400:
			idx = 2
		default:
			idx = 3
		}
		buckets[idx].Count++
		buckets[idx].Bytes += m.Size
	}
	an.TTLBuckets = buckets

	// 类型分布
	tc := map[string]int{}
	for _, m := range metas {
		tc[m.Type]++
	}
	for t, c := range tc {
		an.TypeBucket = append(an.TypeBucket, TypeCount{Type: t, Count: c})
	}
	sort.Slice(an.TypeBucket, func(i, j int) bool { return an.TypeBucket[i].Count > an.TypeBucket[j].Count })

	return an, nil
}

// fetchMetaSized 与 fetchMeta 相同，但额外取 MEMORY USAGE（分析页需要体积）。
func fetchMetaSized(ctx context.Context, rdb redis.UniversalClient, keys []string, workers int) []KeyMeta {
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
				typeCmds := make([]*redis.StatusCmd, len(part))
				ttlCmds := make([]*redis.DurationCmd, len(part))
				sizeCmds := make([]*redis.IntCmd, len(part))
				for i, k := range part {
					typeCmds[i] = pipe.Type(ctx, k)
					ttlCmds[i] = pipe.TTL(ctx, k)
					sizeCmds[i] = pipe.MemoryUsage(ctx, k, 5)
				}
				_, _ = pipe.Exec(ctx)
				for i, k := range part {
					m := KeyMeta{Key: k, TTL: -1}
					if t, err := typeCmds[i].Result(); err == nil {
						m.Type = t
					}
					if d, err := ttlCmds[i].Result(); err == nil {
						m.TTL = int64(d / time.Second)
						if d < 0 {
							m.TTL = -1
						}
					}
					if s, err := sizeCmds[i].Result(); err == nil {
						m.Size = s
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

func keyPrefix(key string) string {
	parts := strings.Split(key, ":")
	if len(parts) >= 2 {
		return parts[0] + ":" + parts[1]
	}
	return parts[0]
}

// ---------- 慢日志 ----------

func (a *App) SlowLog(count int64) ([]SlowEntry, error) {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	if count <= 0 || count > 256 {
		count = 128
	}
	ctx, cancel := a.opCtx()
	defer cancel()

	// 直接用原始命令解析：go-redis 的类型化 SlowLogCmd 在 RESP3 下对
	// 嵌套数组的字段顺序判定有偏差，会报 can't parse array/set/push reply。
	raw, err := rdb.Do(ctx, "SLOWLOG", "GET", count).Result()
	if err != nil {
		return nil, err
	}
	items, _ := raw.([]interface{})
	out := make([]SlowEntry, 0, len(items))
	for _, it := range items {
		row, ok := it.([]interface{})
		if !ok || len(row) < 4 {
			continue
		}
		args := make([]string, 0, 4)
		if arr, ok := row[3].([]interface{}); ok {
			for _, a := range arr {
				args = append(args, anyToString(a))
			}
		}
		cmd := ""
		if len(args) > 0 {
			cmd = args[0]
		}
		addr := ""
		if len(row) > 4 {
			addr = anyToString(row[4])
		}
		out = append(out, SlowEntry{
			ID:         anyToI64(row[0]),
			Time:       anyToI64(row[1]),
			DurationUS: anyToI64(row[2]),
			Args:       args,
			Command:    cmd,
			ClientAddr: addr,
		})
	}
	return out, nil
}

func anyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	default:
		return fmt.Sprint(t)
	}
}

func anyToI64(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	case string:
		return toI64(t)
	default:
		return 0
	}
}

// ---------- 命令台 ----------

func (a *App) RunCommand(line string) (*CmdResult, error) {
	a.mu.Lock()
	rdb, err := a.rdb, a.guardWrite()
	readonly := a.cfg.ReadOnly
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	args, perr := splitCommand(line)
	if perr != nil {
		return nil, perr
	}
	if len(args) == 0 {
		return nil, errors.New("命令为空")
	}
	cmd := strings.ToLower(fmt.Sprint(args[0]))
	if isDangerous(cmd) {
		return nil, fmt.Errorf("命令 %s 会破坏数据或服务状态，已拦截", strings.ToUpper(cmd))
	}
	if err != nil && isWriteCmd(cmd) {
		return nil, err
	}
	if readonly && isWriteCmd(cmd) {
		return nil, errors.New("只读模式：该命令被拦截")
	}

	ctx, cancel := a.opCtx()
	defer cancel()
	start := time.Now()
	res, derr := rdb.Do(ctx, args...).Result()
	elapsed := float64(time.Since(start).Microseconds()) / 1000.0
	if derr != nil && derr != redis.Nil {
		return &CmdResult{Kind: "error", Value: derr.Error(), Raw: derr.Error(), ElapsedMS: elapsed}, nil
	}

	kind, val := formatRedisValue(res)
	raw := ""
	switch v := val.(type) {
	case string:
		raw = v
	default:
		if buf, e := json.MarshalIndent(v, "", "  "); e == nil {
			raw = string(buf)
		} else {
			raw = fmt.Sprint(v)
		}
	}
	return &CmdResult{Kind: kind, Value: val, Raw: raw, ElapsedMS: elapsed}, nil
}

func formatRedisValue(res any) (string, any) {
	switch v := res.(type) {
	case nil:
		return "nil", nil
	case string:
		return "string", v
	case int64:
		return "integer", v
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			_, cv := formatRedisValue(item)
			out = append(out, cv)
		}
		return "array", out
	case []string:
		return "array", v
	case map[interface{}]interface{}:
		out := map[string]any{}
		for mk, mv := range v {
			_, cv := formatRedisValue(mv)
			out[fmt.Sprint(mk)] = cv
		}
		return "map", out
	case map[string]interface{}:
		out := map[string]any{}
		for mk, mv := range v {
			_, cv := formatRedisValue(mv)
			out[mk] = cv
		}
		return "map", out
	case float64:
		return "double", v
	case bool:
		return "boolean", v
	default:
		return "string", fmt.Sprint(v)
	}
}

func isDangerous(cmd string) bool {
	switch cmd {
	case "flushall", "flushdb", "shutdown", "debug", "monitor", "swapdb":
		return true
	}
	return false
}

var writeCmds = map[string]bool{
	"set": true, "setnx": true, "setex": true, "psetex": true, "getset": true, "getdel": true,
	"del": true, "unlink": true, "rename": true, "renamenx": true, "expire": true, "pexpire": true,
	"expireat": true, "persist": true, "move": true, "copy": true, "restore": true, "migrate": true,
	"incr": true, "decr": true, "incrby": true, "decrby": true, "append": true, "setrange": true,
	"hset": true, "hmset": true, "hdel": true, "hincrby": true, "hincrbyfloat": true,
	"lpush": true, "rpush": true, "lpop": true, "rpop": true, "lset": true, "lrem": true,
	"ltrim": true, "linsert": true, "rpoplpush": true,
	"sadd": true, "srem": true, "spop": true, "smove": true,
	"zadd": true, "zrem": true, "zincrby": true, "zremrangebyrank": true, "zremrangebyscore": true,
	"xadd": true, "xdel": true, "xtrim": true, "xgroup": true, "xack": true, "xclaim": true,
	"setbit": true, "bitop": true, "pfadd": true,
	"eval": true, "evalsha": true, "script": true, "config": true, "acl": true, "client": true,
}

func isWriteCmd(cmd string) bool { return writeCmds[cmd] }

// splitCommand 按空格切分命令，支持单双引号与反斜杠转义。
func splitCommand(line string) ([]any, error) {
	var out []any
	var cur strings.Builder
	inQuote := byte(0)
	started := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case inQuote == 0 && (c == ' ' || c == '\t'):
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		case inQuote == 0 && (c == '"' || c == '\''):
			inQuote = c
			started = true
		case inQuote != 0 && c == inQuote:
			inQuote = 0
		case c == '\\' && i+1 < len(line):
			i++
			switch line[i] {
			case 'n':
				cur.WriteByte('\n')
			case 'r':
				cur.WriteByte('\r')
			case 't':
				cur.WriteByte('\t')
			default:
				cur.WriteByte(line[i])
			}
			started = true
		default:
			cur.WriteByte(c)
			started = true
		}
	}
	if inQuote != 0 {
		return nil, errors.New("引号未闭合")
	}
	if started {
		out = append(out, cur.String())
	}
	return out, nil
}