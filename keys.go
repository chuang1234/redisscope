package main

import (
	"context"
	"encoding/base64"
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
	ctx, cancel := a.trackCancel(20 * time.Second)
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
	ctx, cancel := a.trackCancel(20 * time.Second)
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
		var raw []byte
		var err error
		if n > 256*1024 {
			raw, err = rdb.GetRange(ctx, key, 0, 256*1024).Bytes()
			if err == nil {
				d.Truncated = true
			}
		} else {
			raw, err = rdb.Get(ctx, key).Bytes()
		}
		if err == nil {
			d.Value = string(raw)
			d.RawB64 = base64.StdEncoding.EncodeToString(raw)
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
	// 先留快照：SET 之后就再也取不到原值了
	before, oldTTL, existed := snapshotStringPrev(ctx, rdb, key)
	if ttlSeconds > 0 {
		err = rdb.Set(ctx, key, value, time.Duration(ttlSeconds)*time.Second).Err()
	} else {
		err = rdb.Set(ctx, key, value, 0).Err()
	}
	if err != nil {
		return err
	}
	a.noteStringOp(key, before, value, existed, oldTTL, "")
	return nil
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
	// 写入前先取旧值，写后取不到
	before, existed := "", false
	switch typ {
	case "hash":
		if v, e := rdb.HGet(ctx, key, field).Result(); e == nil {
			before, existed = v, true
		}
	case "set":
		if n, e := rdb.SIsMember(ctx, key, field).Result(); e == nil {
			existed = n
		}
	case "zset":
		if sc, e := rdb.ZScore(ctx, key, field).Result(); e == nil {
			before, existed = strconv.FormatFloat(sc, 'g', -1, 64), true
		}
	}

	switch typ {
	case "hash":
		err = rdb.HSet(ctx, key, field, value).Err()
	case "set":
		err = rdb.SAdd(ctx, key, field).Err()
	case "zset":
		err = rdb.ZAdd(ctx, key, redis.Z{Score: score, Member: field}).Err()
	case "list":
		err = rdb.RPush(ctx, key, value).Err()
	default:
		return fmt.Errorf("类型 %s 不支持该操作", typ)
	}
	if err != nil {
		return err
	}

	switch typ {
	case "hash":
		a.noteFieldOp("hash-field", "修改哈希字段", key, field, before, value, existed, "")
	case "set":
		a.noteFieldOp("set-member", "添加集合成员", key, field, "", field, existed, "")
	case "zset":
		a.noteFieldOp("zset-member", "修改有序集合成员", key, field, before, fmt.Sprint(score), existed, "")
	case "list":
		a.noteFieldOp("list-append", "追加列表元素", key, "", "", value, false, "")
	}
	return nil
}

// UpdateEntry 修改一个已存在条目的内容。和 UpsertField 的区别：
// UpsertField 是「新增 / 覆盖一个新条目」，这里只改已有内容，且不同结构语义不同：
//
//	hash : field 的值改成 value
//	list : 索引 field 的元素改成 value
//	set  : 把成员 field 换成 value（集合的成员本身就是值）
//	zset : 成员 field 的分数改成 score；value 非空且与 field 不同时顺带重命名成员
func (a *App) UpdateEntry(key, field, value string, score float64) error {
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
		before, existed := "", false
		if v, e := rdb.HGet(ctx, key, field).Result(); e == nil {
			before, existed = v, true
		}
		if err := rdb.HSet(ctx, key, field, value).Err(); err != nil {
			return err
		}
		a.noteFieldOp("hash-field", "修改哈希字段", key, field, before, value, existed, "")
		return nil

	case "list":
		idx, perr := strconv.ParseInt(field, 10, 64)
		if perr != nil {
			return fmt.Errorf("列表位置 %q 不是合法索引", field)
		}
		before, e := rdb.LIndex(ctx, key, idx).Result()
		if e != nil {
			return fmt.Errorf("第 %d 项读不到（可能已被删除）", idx)
		}
		if err := rdb.LSet(ctx, key, idx, value).Err(); err != nil {
			return err
		}
		a.noteListSetOp(key, field, before, value)
		return nil

	case "set":
		if value == "" {
			return errors.New("新的成员内容不能为空")
		}
		if value == field {
			return nil
		}
		existed, _ := rdb.SIsMember(ctx, key, field).Result()
		if !existed {
			return fmt.Errorf("成员 %s 已经不存在", field)
		}
		// 一个事务里换掉，避免中途失败出现「旧的删了新的没加」
		pipe := rdb.TxPipeline()
		pipe.SRem(ctx, key, field)
		pipe.SAdd(ctx, key, value)
		if _, err := pipe.Exec(ctx); err != nil {
			return err
		}
		a.noteSetRenameOp(key, field, value)
		return nil

	case "zset":
		before, existed := 0.0, false
		if sc, e := rdb.ZScore(ctx, key, field).Result(); e == nil {
			before, existed = sc, true
		}
		if !existed {
			return fmt.Errorf("成员 %s 已经不存在", field)
		}
		if value != "" && value != field {
			if _, e := rdb.ZScore(ctx, key, value).Result(); e == nil {
				return fmt.Errorf("成员 %s 已存在，不能重名", value)
			}
			pipe := rdb.TxPipeline()
			pipe.ZRem(ctx, key, field)
			pipe.ZAdd(ctx, key, redis.Z{Score: score, Member: value})
			if _, err := pipe.Exec(ctx); err != nil {
				return err
			}
			a.noteZSetRenameOp(key, field, value, before, score)
			return nil
		}
		if err := rdb.ZAdd(ctx, key, redis.Z{Score: score, Member: field}).Err(); err != nil {
			return err
		}
		a.noteZSetScoreOp(key, field, before, score)
		return nil
	}
	return fmt.Errorf("类型 %s 不支持直接修改条目", typ)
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

	before, existed := "", false
	switch typ {
	case "hash":
		if v, e := rdb.HGet(ctx, key, field).Result(); e == nil {
			before, existed = v, true
		}
	case "set":
		if n, e := rdb.SIsMember(ctx, key, field).Result(); e == nil {
			existed = n
		}
	case "zset":
		if sc, e := rdb.ZScore(ctx, key, field).Result(); e == nil {
			before, existed = strconv.FormatFloat(sc, 'g', -1, 64), true
		}
	case "list":
		idx, _ := strconv.ParseInt(field, 10, 64)
		if v, e := rdb.LIndex(ctx, key, idx).Result(); e == nil {
			before, existed = v, true
		}
	}

	switch typ {
	case "hash":
		err = rdb.HDel(ctx, key, field).Err()
	case "set":
		err = rdb.SRem(ctx, key, field).Err()
	case "zset":
		err = rdb.ZRem(ctx, key, field).Err()
	case "list":
		idx, _ := strconv.ParseInt(field, 10, 64)
		if err = rdb.LSet(ctx, key, idx, "__REDISSCOPE_DELETED__").Err(); err != nil {
			return err
		}
		err = rdb.LRem(ctx, key, 1, "__REDISSCOPE_DELETED__").Err()
	default:
		return fmt.Errorf("类型 %s 不支持删除字段", typ)
	}
	if err != nil {
		return err
	}

	switch typ {
	case "hash":
		a.noteFieldOp("hash-field", "删除哈希字段", key, field, before, "", existed, "")
	case "set":
		a.noteFieldOp("set-member", "移除集合成员", key, field, "", "", existed, "")
	case "zset":
		a.noteFieldOp("zset-member", "移除有序集合成员", key, field, before, "", existed, "")
	case "list":
		a.noteFieldOp("list-remove", "删除列表元素", key, field, before, "", existed, "")
	}
	return nil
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
	// 删除前留快照：小键存 DUMP，回退时能原样 RESTORE 回来
	dumps, ttls, types := snapshotDelete(ctx, rdb, keys)
	n, derr := rdb.Del(ctx, keys...).Result()
	if derr != nil {
		return n, derr
	}
	if n > 0 {
		a.noteDeleteOp(keys, types, dumps, ttls, n)
	}
	return n, nil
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
	oldTTL := int64(-1)
	if d, e := rdb.TTL(ctx, key).Result(); e == nil && d > 0 {
		oldTTL = int64(d.Seconds())
	}
	var ok bool
	if seconds <= 0 {
		ok, err = rdb.Persist(ctx, key).Result()
	} else {
		ok, err = rdb.Expire(ctx, key, time.Duration(seconds)*time.Second).Result()
	}
	if err != nil {
		return ok, err
	}
	if ok {
		a.noteExpireOp(key, oldTTL, seconds, "")
	}
	return ok, nil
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
	if err := rdb.Rename(ctx, oldKey, newKey).Err(); err != nil {
		return err
	}
	a.noteRenameOp(oldKey, newKey, "")
	return nil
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
	// 分析是用户主动触发的重操作，给足时间，且不受 2 秒轮询那套短超时限制；
	// 走 trackCancel，重复发起或断连时可被尽快取消
	ctx, cancel := a.trackCancel(120 * time.Second)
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
				if ctx.Err() != nil {
					return // 被取消：不再继续往远端发命令
				}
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
		if ctx.Err() != nil {
			break
		}
		jobs <- start
	}
	close(jobs)
	wg.Wait()
	return out
}

// fetchMetaFull 批量补采编码、占用字节与长度（导出用）。
// 入参 metas 已带 Key/Type/TTL，这里补齐 Encoding/Size/Len；只发元数据命令，
// 不整键读值。分两批：先 pipeline 取 Type/Encoding/MemoryUsage，再按类型取长度。
func fetchMetaFull(ctx context.Context, rdb redis.UniversalClient, metas []KeyMeta, workers int) []KeyMeta {
	if len(metas) == 0 {
		return metas
	}
	if workers < 1 {
		workers = 1
	}
	const chunk = 100
	types := make([]string, len(metas))
	encs := make([]string, len(metas))
	sizes := make([]int64, len(metas))
	lens := make([]int64, len(metas))

	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)

	// 第一批：类型 / 编码 / 体积
	for start := 0; start < len(metas); start += chunk {
		end := start + chunk
		if end > len(metas) {
			end = len(metas)
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(start, end int) {
			defer wg.Done()
			<-sem
			if ctx.Err() != nil {
				return
			}
			pipe := rdb.Pipeline()
			typeCmds := make([]*redis.StatusCmd, end-start)
			encCmds := make([]*redis.StringCmd, end-start)
			sizeCmds := make([]*redis.IntCmd, end-start)
			for i := start; i < end; i++ {
				typeCmds[i-start] = pipe.Type(ctx, metas[i].Key)
				encCmds[i-start] = pipe.ObjectEncoding(ctx, metas[i].Key)
				sizeCmds[i-start] = pipe.MemoryUsage(ctx, metas[i].Key, 5)
			}
			_, _ = pipe.Exec(ctx)
			for i := start; i < end; i++ {
				if t, err := typeCmds[i-start].Result(); err == nil {
					types[i] = t
				}
				if e, err := encCmds[i-start].Result(); err == nil {
					encs[i] = e
				}
				if s, err := sizeCmds[i-start].Result(); err == nil {
					sizes[i] = s
				}
			}
		}(start, end)
	}
	wg.Wait()

	// 第二批：按类型取长度（string/hash/set/zset/list/stream）；ReJSON 不采长度
	for start := 0; start < len(metas); start += chunk {
		end := start + chunk
		if end > len(metas) {
			end = len(metas)
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(start, end int) {
			defer wg.Done()
			<-sem
			if ctx.Err() != nil {
				return
			}
			pipe := rdb.Pipeline()
			lenCmds := make([]*redis.IntCmd, end-start)
			for i := start; i < end; i++ {
				typ := types[i]
				if typ == "" {
					typ = metas[i].Type
				}
				k := metas[i].Key
				switch typ {
				case "string":
					lenCmds[i-start] = pipe.StrLen(ctx, k)
				case "hash":
					lenCmds[i-start] = pipe.HLen(ctx, k)
				case "set":
					lenCmds[i-start] = pipe.SCard(ctx, k)
				case "zset":
					lenCmds[i-start] = pipe.ZCard(ctx, k)
				case "list":
					lenCmds[i-start] = pipe.LLen(ctx, k)
				case "stream":
					lenCmds[i-start] = pipe.XLen(ctx, k)
				}
			}
			_, _ = pipe.Exec(ctx)
			for i := start; i < end; i++ {
				if lenCmds[i-start] != nil {
					if n, err := lenCmds[i-start].Result(); err == nil {
						lens[i] = n
					}
				}
			}
		}(start, end)
	}
	wg.Wait()

	for i := range metas {
		metas[i].Encoding = encs[i]
		metas[i].Size = sizes[i]
		metas[i].Len = lens[i]
		if types[i] != "" {
			metas[i].Type = types[i]
		}
	}
	return metas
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

// CompleteKeys 命令台 key 前缀补全：按前缀扫一批键名，不采类型/TTL 等元数据，轻量。
// 走短超时、不占用在途长请求的取消句柄，避免一次按键打断正在跑的扫描/分析。
func (a *App) CompleteKeys(prefix string, limit int64) ([]string, error) {
	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	pattern := strings.TrimSpace(prefix)
	if pattern == "" {
		pattern = "*"
	} else if !strings.ContainsAny(pattern, "*?[") {
		pattern = pattern + "*"
	}

	ctx, cancel := context.WithTimeout(a.baseCtx(), 2*time.Second)
	defer cancel()

	seen := make(map[string]struct{}, limit)
	out := make([]string, 0, limit)
	token := ""
	done := false
	start := time.Now()
	for {
		keys, next, d, err := a.scanWith(ctx, rdb, pattern, token, limit)
		if err != nil {
			if len(out) == 0 {
				return nil, err
			}
			break
		}
		for _, k := range keys {
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			out = append(out, k)
			if int64(len(out)) >= limit {
				break
			}
		}
		done = d
		token = next
		if done || int64(len(out)) >= limit || next == "" || time.Since(start) > 1500*time.Millisecond {
			break
		}
	}
	sort.Strings(out)
	if int64(len(out)) > limit {
		out = out[:limit]
	}
	return out, nil
}

// RunCommand 执行一条命令台命令，并把输入/输出落到请求快照里（成功失败都记）。
// 落盘在内部执行之后统一收口，敏感命令由 recordReqLog 过滤。
func (a *App) RunCommand(line string) (*CmdResult, error) {
	res, err := a.runCommand(line)
	a.recordReqLog(line, res, err)
	return res, err
}

func (a *App) runCommand(line string) (*CmdResult, error) {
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
	// 写命令执行前留快照，执行成功后再落成历史记录
	var snap *cmdSnapshot
	if isWriteCmd(cmd) {
		snap = takeCmdSnapshot(ctx, rdb, cmd, args)
	}
	start := time.Now()
	res, derr := rdb.Do(ctx, args...).Result()
	elapsed := float64(time.Since(start).Microseconds()) / 1000.0
	if derr != nil && derr != redis.Nil {
		return &CmdResult{Kind: "error", Value: derr.Error(), Raw: derr.Error(), ElapsedMS: elapsed}, nil
	}
	if snap != nil && derr == nil {
		a.commitCmdSnapshot(snap, line)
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
	return &CmdResult{Kind: kind, Value: val, Raw: raw, ElapsedMS: elapsed, Wrote: isWriteCmd(cmd) && derr == nil}, nil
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
