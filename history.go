package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// ---------- 操作历史 ----------
//
// 设计目标是「留证据 + 能回退」，不是把整库复制到本地：
//
//	· 每条记录保存操作前的值（或键快照），回退时按 Kind 反向执行
//	· 值超过阈值就不记录可回退（宁可不回退，也不拿截断的值去覆盖线上数据）
//	· 最近 200 条、总快照 2MB 封顶，避免历史文件无限膨胀
const (
	historyMax       = 200
	historyBeforeMax = 64 * 1024 // 可回退的原值上限
	historyAfterMax  = 2048      // 展示用的新值上限
	historyDumpMax   = 16 * 1024 // 单个键的 DUMP 快照上限
	historyDumpTotal = 2 * 1024 * 1024
)

// OpRecord 是一条可审计、可回退的操作记录。
type OpRecord struct {
	ID      string   `json:"id"`
	Seq     int64    `json:"seq"`
	Time    int64    `json:"time"`
	Addr    string   `json:"addr"`
	DB      int      `json:"db"`
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	Key     string   `json:"key"`
	Keys    []string `json:"keys,omitempty"`
	Field   string   `json:"field,omitempty"`
	Before  string   `json:"before"`
	After   string   `json:"after"`
	Existed bool     `json:"existed"`
	TTL     int64    `json:"ttl"`

	TTLs  map[string]int64  `json:"ttls,omitempty"`
	Dumps map[string]string `json:"dumps,omitempty"` // key -> base64(DUMP)
	Types map[string]string `json:"types,omitempty"`

	Undoable bool   `json:"undoable"`
	UndoHint string `json:"undoHint"`
	Note     string `json:"note"`
	Command  string `json:"command"`

	Reverted   bool   `json:"reverted"`
	RevertedAt int64  `json:"revertedAt"`
	RevertOf   string `json:"revertOf"`
	RevertInfo string `json:"revertInfo"`
}

type historyFile struct {
	Seq   int64      `json:"seq"`
	Items []OpRecord `json:"items"`
}

func (a *App) historyPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	dir = filepath.Join(dir, "RedisScope")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "history.json")
}

// ensureHistoryLocked 只从磁盘读一次；调用方必须持有 histMu。
func (a *App) ensureHistoryLocked() {
	if a.histLoaded {
		return
	}
	a.histLoaded = true
	buf, err := os.ReadFile(a.historyPath())
	if err != nil {
		return
	}
	var f historyFile
	if json.Unmarshal(buf, &f) != nil {
		return
	}
	a.hist = f.Items
	if f.Seq > a.histSeq {
		a.histSeq = f.Seq
	}
}

// saveHistoryLocked 先写临时文件再改名，避免进程被杀时留下半个 JSON。
func (a *App) saveHistoryLocked() {
	data, err := json.MarshalIndent(historyFile{Seq: a.histSeq, Items: a.hist}, "", "  ")
	if err != nil {
		return
	}
	path := a.historyPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (a *App) dumpBudgetUsedLocked() int {
	used := 0
	for i := range a.hist {
		for _, d := range a.hist[i].Dumps {
			used += len(d)
		}
	}
	return used
}

// recordOp 把一条记录插到最前面，裁剪到 historyMax，并落盘。
// 注意：调用方不能持有 a.mu，这里会短暂加锁读取当前连接信息。
func (a *App) recordOp(rec OpRecord) *OpRecord {
	a.histMu.Lock()
	defer a.histMu.Unlock()
	a.ensureHistoryLocked()

	// 快照预算：超了就丢掉本次键快照，并明确告知无法回退
	if len(rec.Dumps) > 0 {
		size := 0
		for _, d := range rec.Dumps {
			size += len(d)
		}
		if size > historyDumpTotal || a.dumpBudgetUsedLocked()+size > historyDumpTotal {
			rec.Dumps = nil
			rec.Undoable = false
			rec.UndoHint = ""
			rec.Note = strings.TrimSpace(rec.Note + " 历史里保存的键快照已达上限，这次没有备份，需要手工恢复。")
		}
	}

	a.histSeq++
	rec.Seq = a.histSeq
	rec.ID = fmt.Sprintf("op-%d", a.histSeq)
	rec.Time = time.Now().UnixMilli()

	a.mu.Lock()
	rec.Addr, rec.DB = a.cfg.Addr, a.cfg.DB
	a.mu.Unlock()

	a.hist = append([]OpRecord{rec}, a.hist...)
	if len(a.hist) > historyMax {
		a.hist = a.hist[:historyMax]
	}
	a.saveHistoryLocked()

	out := rec
	return &out
}

func (a *App) markRevertedLocked(id, info string) {
	for i := range a.hist {
		if a.hist[i].ID == id {
			a.hist[i].Reverted = true
			a.hist[i].RevertedAt = time.Now().UnixMilli()
			a.hist[i].RevertInfo = info
			return
		}
	}
}

// ---------- 记录辅助 ----------

func clampVal(s string) string {
	r := []rune(s)
	if len(r) <= historyAfterMax {
		return s
	}
	return string(r[:historyAfterMax])
}

func humanBytes(n int) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// quoteArg 给命令里带空格 / 引号 / 空串的参数补上引号。
func quoteArg(s string) string {
	if s == "" {
		return `""`
	}
	if strings.ContainsAny(s, " \t\r\n\"'\\") {
		return strconv.Quote(s)
	}
	return s
}

// noteStringOp 记录 STRING 键的整值修改。ttl 传 -2 表示原键类型不是 string，
// 这种覆盖无法还原，只留痕。
func (a *App) noteStringOp(key, before, after string, existed bool, ttl int64, command string) {
	rec := OpRecord{
		Kind: "string", Title: "修改字符串", Key: key,
		Before: clampVal(before), After: clampVal(after),
		Existed: existed, TTL: ttl, Command: command,
	}
	switch {
	case ttl == -2:
		rec.Undoable = false
		rec.Note = "这个键原本不是字符串类型，被 SET 覆盖后无法自动还原。"
	case !existed:
		rec.Undoable = true
		rec.UndoHint = "DEL " + quoteArg(key)
	case len(before) > historyBeforeMax:
		rec.Undoable = false
		rec.Note = fmt.Sprintf("原值 %s 超过 %s，只保留了开头部分，无法自动回退。",
			humanBytes(len(before)), humanBytes(historyBeforeMax))
	default:
		rec.Undoable = true
		hint := "SET " + quoteArg(key) + " " + quoteArg(before)
		if ttl > 0 {
			hint += fmt.Sprintf(" EX %d", ttl)
		}
		rec.UndoHint = clampVal(hint)
	}
	a.recordOp(rec)
}

// noteFieldOp 记录 hash / set / zset / list 的字段级修改。
// kind 取值：hash-field / set-member / zset-member / list-append / list-remove
func (a *App) noteFieldOp(kind, title, key, field, before, after string, existed bool, command string) {
	rec := OpRecord{
		Kind: kind, Title: title, Key: key, Field: field,
		Before: clampVal(before), After: clampVal(after),
		Existed: existed, Command: command, TTL: -1,
	}
	switch kind {
	case "hash-field":
		rec.Undoable = true
		if existed {
			rec.UndoHint = fmt.Sprintf("HSET %s %s %s", quoteArg(key), quoteArg(field), quoteArg(before))
		} else {
			rec.UndoHint = fmt.Sprintf("HDEL %s %s", quoteArg(key), quoteArg(field))
		}
		if len(before) > historyBeforeMax {
			rec.Undoable = false
			rec.Note = "原字段值过大，没有保存完整内容，无法自动回退。"
		}
	case "set-member":
		rec.Undoable = true
		if existed {
			rec.UndoHint = fmt.Sprintf("SADD %s %s", quoteArg(key), quoteArg(field))
		} else {
			rec.UndoHint = fmt.Sprintf("SREM %s %s", quoteArg(key), quoteArg(field))
		}
	case "zset-member":
		rec.Undoable = true
		if existed {
			rec.UndoHint = fmt.Sprintf("ZADD %s %s %s", quoteArg(key), before, quoteArg(field))
		} else {
			rec.UndoHint = fmt.Sprintf("ZREM %s %s", quoteArg(key), quoteArg(field))
		}
	case "list-append", "list-remove":
		rec.Undoable = false
		rec.Note = "列表是按位置操作的，同样的值可能重复出现，无法确定该从哪一位还原，建议手工核对。"
	}
	a.recordOp(rec)
}

// noteDeleteOp 记录批量删除。snapshot 里带每个键的 DUMP（小键才有）。
func (a *App) noteDeleteOp(keys []string, typ map[string]string, dumps map[string]string, ttls map[string]int64, deleted int64) {
	rec := OpRecord{
		Kind: "delete-keys", Title: fmt.Sprintf("删除 %d 个键", deleted),
		Key: keys[0], Keys: keys, Types: typ, Dumps: dumps, TTLs: ttls,
		Existed: true, TTL: -1, Undoable: len(dumps) > 0,
	}
	if len(dumps) == 0 {
		rec.Note = "没有保存键快照（键体积超过 16KB），删除后无法自动恢复。"
	} else {
		rec.UndoHint = "RESTORE " + quoteArg(keys[0]) + " 0 <DUMP 数据> REPLACE"
		if len(dumps) < len(keys) {
			rec.Note = fmt.Sprintf("%d 个键超出了快照大小上限，回退时只能恢复其余 %d 个。", len(keys)-len(dumps), len(dumps))
		}
	}
	a.recordOp(rec)
}

func fmtScore(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// noteListSetOp 记录按索引改写列表元素。
func (a *App) noteListSetOp(key, index, before, after string) {
	rec := OpRecord{
		Kind: "list-item", Title: "修改列表元素", Key: key, Field: index,
		Before: clampVal(before), After: clampVal(after), Existed: true, TTL: -1,
	}
	if len(before) > historyBeforeMax {
		rec.Note = "原元素过长，没有保存完整内容，无法自动回退。"
	} else {
		rec.Undoable = true
		rec.UndoHint = fmt.Sprintf("LSET %s %s %s", quoteArg(key), index, quoteArg(before))
	}
	a.recordOp(rec)
}

// noteSetRenameOp 记录集合成员的替换（集合成员本身就是值）。
func (a *App) noteSetRenameOp(key, oldMember, newMember string) {
	rec := OpRecord{
		Kind: "set-rename", Title: "重命名集合成员", Key: key, Field: oldMember,
		Before: clampVal(oldMember), After: clampVal(newMember), Existed: true, TTL: -1, Undoable: true,
		UndoHint: fmt.Sprintf("SREM %s %s && SADD %s %s",
			quoteArg(key), quoteArg(newMember), quoteArg(key), quoteArg(oldMember)),
	}
	a.recordOp(rec)
}

func (a *App) noteZSetScoreOp(key, member string, before, after float64) {
	rec := OpRecord{
		Kind: "zset-score", Title: "修改有序集合分值", Key: key, Field: member,
		Before: fmtScore(before), After: fmtScore(after), Existed: true, TTL: -1, Undoable: true,
		UndoHint: fmt.Sprintf("ZADD %s %s %s", quoteArg(key), fmtScore(before), quoteArg(member)),
	}
	a.recordOp(rec)
}

func (a *App) noteZSetRenameOp(key, oldMember, newMember string, before, after float64) {
	rec := OpRecord{
		Kind: "zset-rename", Title: "重命名有序集合成员", Key: key, Field: oldMember,
		Before: fmtScore(before), After: clampVal(newMember), Existed: true, TTL: -1, Undoable: true,
		UndoHint: fmt.Sprintf("ZREM %s %s && ZADD %s %s %s",
			quoteArg(key), quoteArg(newMember), quoteArg(key), fmtScore(before), quoteArg(oldMember)),
	}
	a.recordOp(rec)
}

func (a *App) noteExpireOp(key string, oldTTL, newSeconds int64, command string) {
	rec := OpRecord{
		Kind: "expire", Title: "修改 TTL", Key: key,
		Before: fmt.Sprint(oldTTL), After: fmt.Sprint(newSeconds),
		Existed: true, TTL: oldTTL, Undoable: true, Command: command,
	}
	if oldTTL > 0 {
		rec.UndoHint = fmt.Sprintf("EXPIRE %s %d", quoteArg(key), oldTTL)
	} else {
		rec.UndoHint = "PERSIST " + quoteArg(key)
	}
	a.recordOp(rec)
}

func (a *App) noteRenameOp(oldKey, newKey, command string) {
	rec := OpRecord{
		Kind: "rename", Title: "重命名键", Key: oldKey, After: newKey,
		Existed: true, TTL: -1, Undoable: true, Command: command,
		UndoHint: fmt.Sprintf("RENAME %s %s", quoteArg(newKey), quoteArg(oldKey)),
	}
	a.recordOp(rec)
}

// noteOtherOp 只留痕，不回退（复杂命令、批量字段操作等）。
func (a *App) noteOtherOp(title, key, command, note string) {
	rec := OpRecord{
		Kind: "other", Title: title, Key: key, Command: command,
		TTL: -1, Undoable: false, Note: note,
	}
	a.recordOp(rec)
}

// ---------- 命令台 ----------

// cmdSnapshot 是命令台执行写命令前的快照，执行成功后再转成历史记录。
type cmdSnapshot struct {
	kind    string
	key     string
	field   string
	before  string
	after   string
	existed bool
	ttl     int64
	keys    []string
	dumps   map[string]string
	ttls    map[string]int64
	types   map[string]string
	note    string
}

func cmdArg(args []any, i int) string {
	if i < len(args) && args[i] != nil {
		return fmt.Sprint(args[i])
	}
	return ""
}

// takeCmdSnapshot 只对能明确还原的命令做快照；复杂命令返回 other 快照，仅留痕。
func takeCmdSnapshot(ctx context.Context, rdb redis.UniversalClient, cmd string, args []any) *cmdSnapshot {
	switch cmd {
	case "set", "setex", "psetex", "getset", "setnx":
		key := cmdArg(args, 1)
		if key == "" {
			return nil
		}
		before, ttl, existed := snapshotStringPrev(ctx, rdb, key)
		return &cmdSnapshot{kind: "string", key: key, before: before, after: cmdArg(args, 2), existed: existed, ttl: ttl}
	case "del", "unlink":
		keys := make([]string, 0, len(args)-1)
		for i := 1; i < len(args); i++ {
			if k := cmdArg(args, i); k != "" {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			return nil
		}
		dumps, ttls, types := snapshotDelete(ctx, rdb, keys)
		return &cmdSnapshot{kind: "delete-keys", keys: keys, dumps: dumps, ttls: ttls, types: types}
	case "expire", "pexpire", "expireat", "pexpireat", "persist":
		key := cmdArg(args, 1)
		if key == "" {
			return nil
		}
		old := int64(-1)
		if d, e := rdb.TTL(ctx, key).Result(); e == nil && d > 0 {
			old = int64(d.Seconds())
		}
		return &cmdSnapshot{kind: "expire", key: key, before: fmt.Sprint(old), ttl: old, after: cmdArg(args, 2)}
	case "rename", "renamenx":
		oldK, newK := cmdArg(args, 1), cmdArg(args, 2)
		if oldK == "" || newK == "" {
			return nil
		}
		return &cmdSnapshot{kind: "rename", key: oldK, after: newK}
	case "hset", "hmset":
		key := cmdArg(args, 1)
		if key == "" {
			return nil
		}
		if len(args) != 4 {
			return &cmdSnapshot{kind: "other", key: key, note: "一次写入多个哈希字段，没有逐字段快照，无法自动回退。"}
		}
		field := cmdArg(args, 2)
		before, existed := "", false
		if v, e := rdb.HGet(ctx, key, field).Result(); e == nil {
			before, existed = v, true
		}
		return &cmdSnapshot{kind: "hash-field", key: key, field: field, before: before, after: cmdArg(args, 3), existed: existed}
	case "hdel":
		key := cmdArg(args, 1)
		if key == "" {
			return nil
		}
		if len(args) != 3 {
			return &cmdSnapshot{kind: "other", key: key, note: "一次删除多个哈希字段，没有逐字段快照，无法自动回退。"}
		}
		field := cmdArg(args, 2)
		before, existed := "", false
		if v, e := rdb.HGet(ctx, key, field).Result(); e == nil {
			before, existed = v, true
		}
		return &cmdSnapshot{kind: "hash-field", key: key, field: field, before: before, existed: existed}
	case "sadd", "srem":
		key := cmdArg(args, 1)
		if key == "" {
			return nil
		}
		if len(args) != 3 {
			return &cmdSnapshot{kind: "other", key: key, note: "一次操作多个集合成员，没有逐项快照，无法自动回退。"}
		}
		member := cmdArg(args, 2)
		existed, _ := rdb.SIsMember(ctx, key, member).Result()
		return &cmdSnapshot{kind: "set-member", key: key, field: member, existed: existed}
	case "zadd", "zrem":
		key := cmdArg(args, 1)
		if key == "" {
			return nil
		}
		var member string
		if cmd == "zadd" {
			if len(args) != 4 {
				return &cmdSnapshot{kind: "other", key: key, note: "一次写入多个有序集合成员，没有逐项快照，无法自动回退。"}
			}
			member = cmdArg(args, 3)
		} else {
			if len(args) != 3 {
				return &cmdSnapshot{kind: "other", key: key, note: "一次移除多个有序集合成员，没有逐项快照，无法自动回退。"}
			}
			member = cmdArg(args, 2)
		}
		before, existed := "", false
		if sc, e := rdb.ZScore(ctx, key, member).Result(); e == nil {
			before, existed = strconv.FormatFloat(sc, 'g', -1, 64), true
		}
		return &cmdSnapshot{kind: "zset-member", key: key, field: member, before: before, existed: existed}
	}
	return &cmdSnapshot{kind: "other", key: cmdArg(args, 1), note: "命令台的这类写入无法推断出确定的反向操作，只留痕不回退。"}
}

func (a *App) commitCmdSnapshot(s *cmdSnapshot, line string) {
	if s == nil {
		return
	}
	switch s.kind {
	case "string":
		a.noteStringOp(s.key, s.before, s.after, s.existed, s.ttl, line)
	case "delete-keys":
		a.noteDeleteOp(s.keys, s.types, s.dumps, s.ttls, int64(len(s.keys)))
	case "expire":
		a.noteExpireOp(s.key, s.ttl, int64(0), line)
	case "rename":
		a.noteRenameOp(s.key, s.after, line)
	case "hash-field":
		title := "命令台 修改哈希字段"
		a.noteFieldOp("hash-field", title, s.key, s.field, s.before, s.after, s.existed, line)
	case "set-member":
		a.noteFieldOp("set-member", "命令台 集合成员", s.key, s.field, "", "", s.existed, line)
	case "zset-member":
		a.noteFieldOp("zset-member", "命令台 有序集合成员", s.key, s.field, s.before, "", s.existed, line)
	default:
		a.noteOtherOp("命令台写入", s.key, line, s.note)
	}
}

// ---------- 快照 ----------

// snapshotStringPrev 取字符串键的原值与剩余 TTL。
// existed=false 表示键不存在；ttl=-2 表示键存在但不是 string。
func snapshotStringPrev(ctx context.Context, rdb redis.UniversalClient, key string) (string, int64, bool) {
	typ, err := rdb.Type(ctx, key).Result()
	if err != nil || typ == "none" {
		return "", -1, false
	}
	if typ != "string" {
		return "", -2, true
	}
	v, err := rdb.Get(ctx, key).Result()
	if err != nil && err != redis.Nil {
		return "", -2, true
	}
	ttl, _ := rdb.TTL(ctx, key).Result()
	sec := int64(-1)
	if ttl > 0 {
		sec = int64(ttl.Seconds())
	}
	return v, sec, true
}

// dumpKey 取键的 DUMP 二进制内容。go-redis 把 bulk string 交回来时可能是
// string 或 []byte，两种都兼容；DUMP 是二进制安全的，转成 string 再转回来没问题。
func dumpKey(ctx context.Context, rdb redis.UniversalClient, key string) ([]byte, error) {
	res, err := rdb.Do(ctx, "DUMP", key).Result()
	if err != nil {
		return nil, err
	}
	switch v := res.(type) {
	case string:
		return []byte(v), nil
	case []byte:
		return v, nil
	}
	return nil, fmt.Errorf("DUMP 返回了意外的类型 %T", res)
}

// snapshotDelete 为批量删除准备快照：小键存 DUMP，全部存 TTL 与类型。
func snapshotDelete(ctx context.Context, rdb redis.UniversalClient, keys []string) (map[string]string, map[string]int64, map[string]string) {
	types := make(map[string]string, len(keys))
	ttls := make(map[string]int64, len(keys))
	dumps := make(map[string]string, len(keys))
	for _, k := range keys {
		typ, err := rdb.Type(ctx, k).Result()
		if err != nil || typ == "none" {
			continue
		}
		types[k] = typ
		ttl, _ := rdb.TTL(ctx, k).Result()
		if ttl > 0 {
			ttls[k] = int64(ttl.Seconds())
		} else {
			ttls[k] = -1
		}
		size, _ := rdb.MemoryUsage(ctx, k).Result()
		if size > 0 && size > historyDumpMax {
			continue // 大键不整键读取，避免把历史撑爆、也避免拉爆网络
		}
		raw, derr := dumpKey(ctx, rdb, k)
		if derr != nil || len(raw) == 0 || len(raw) > historyDumpMax {
			continue
		}
		dumps[k] = base64.StdEncoding.EncodeToString(raw)
	}
	return dumps, ttls, types
}

// ---------- 对外绑定 ----------

func (a *App) OpHistory(limit int64) []OpRecord {
	a.histMu.Lock()
	defer a.histMu.Unlock()
	a.ensureHistoryLocked()
	if limit <= 0 || limit > historyMax {
		limit = historyMax
	}
	n := len(a.hist)
	if int64(n) > limit {
		n = int(limit)
	}
	out := make([]OpRecord, n)
	copy(out, a.hist[:n])
	return out
}

func (a *App) HistoryPath() string { return a.historyPath() }

func (a *App) ClearHistory() error {
	a.histMu.Lock()
	defer a.histMu.Unlock()
	a.ensureHistoryLocked()
	a.hist = nil
	a.saveHistoryLocked()
	return nil
}

// RevertOp 按记录反向执行一次写操作，并把原记录标记为已回退。
// 连接不一致时拒绝执行，避免在错误的实例上"回退"出事故。
func (a *App) RevertOp(id string) (*OpRecord, error) {
	a.histMu.Lock()
	a.ensureHistoryLocked()
	var rec OpRecord
	found := false
	for i := range a.hist {
		if a.hist[i].ID == id {
			rec = a.hist[i]
			found = true
			break
		}
	}
	a.histMu.Unlock()

	if !found {
		return nil, errors.New("找不到这条操作记录")
	}
	if rec.Reverted {
		return nil, errors.New("这条操作已经回退过了")
	}
	if !rec.Undoable {
		msg := "这条操作没有可自动回退的动作"
		if rec.Note != "" {
			msg += "：" + rec.Note
		}
		return nil, errors.New(msg)
	}

	a.mu.Lock()
	rdb := a.rdb
	addr, db, readonly := a.cfg.Addr, a.cfg.DB, a.cfg.ReadOnly
	a.mu.Unlock()

	if rdb == nil {
		return nil, errors.New("尚未连接")
	}
	if readonly {
		return nil, errors.New("当前连接处于只读模式，无法回退")
	}
	if addr != rec.Addr || db != rec.DB {
		return nil, fmt.Errorf("这条记录来自 %s / db%d，请先切换回该连接再回退", rec.Addr, rec.DB)
	}

	ctx, cancel := a.opCtx()
	defer cancel()

	detail := ""
	switch rec.Kind {
	case "string":
		if rec.Existed {
			ttl := time.Duration(0)
			if rec.TTL > 0 {
				ttl = time.Duration(rec.TTL) * time.Second
			}
			if err := rdb.Set(ctx, rec.Key, rec.Before, ttl).Err(); err != nil {
				return nil, err
			}
			detail = "原值已写回"
			if rec.TTL > 0 {
				detail += fmt.Sprintf("，TTL 恢复为 %d 秒", rec.TTL)
			}
		} else {
			if err := rdb.Del(ctx, rec.Key).Err(); err != nil {
				return nil, err
			}
			detail = "这个键原本不存在，已删除"
		}
	case "hash-field":
		if rec.Existed {
			if err := rdb.HSet(ctx, rec.Key, rec.Field, rec.Before).Err(); err != nil {
				return nil, err
			}
			detail = fmt.Sprintf("字段 %s 已恢复", rec.Field)
		} else {
			if err := rdb.HDel(ctx, rec.Key, rec.Field).Err(); err != nil {
				return nil, err
			}
			detail = fmt.Sprintf("字段 %s 原本不存在，已删除", rec.Field)
		}
	case "set-member":
		if rec.Existed {
			if err := rdb.SAdd(ctx, rec.Key, rec.Field).Err(); err != nil {
				return nil, err
			}
			detail = fmt.Sprintf("成员 %s 已恢复", rec.Field)
		} else {
			if err := rdb.SRem(ctx, rec.Key, rec.Field).Err(); err != nil {
				return nil, err
			}
			detail = fmt.Sprintf("成员 %s 原本不存在，已移除", rec.Field)
		}
	case "zset-member":
		if rec.Existed {
			score, _ := strconv.ParseFloat(rec.Before, 64)
			if err := rdb.ZAdd(ctx, rec.Key, redis.Z{Score: score, Member: rec.Field}).Err(); err != nil {
				return nil, err
			}
			detail = fmt.Sprintf("成员 %s 与分值 %s 已恢复", rec.Field, rec.Before)
		} else {
			if err := rdb.ZRem(ctx, rec.Key, rec.Field).Err(); err != nil {
				return nil, err
			}
			detail = fmt.Sprintf("成员 %s 原本不存在，已移除", rec.Field)
		}
	case "list-item":
		idx, perr := strconv.ParseInt(rec.Field, 10, 64)
		if perr != nil {
			return nil, fmt.Errorf("记录里的索引 %q 不可用", rec.Field)
		}
		if err := rdb.LSet(ctx, rec.Key, idx, rec.Before).Err(); err != nil {
			return nil, err
		}
		detail = fmt.Sprintf("第 %s 项已还原", rec.Field)
	case "set-rename":
		pipe := rdb.TxPipeline()
		pipe.SRem(ctx, rec.Key, rec.After)
		pipe.SAdd(ctx, rec.Key, rec.Before)
		if _, err := pipe.Exec(ctx); err != nil {
			return nil, err
		}
		detail = fmt.Sprintf("成员已从 %s 改回 %s", rec.After, rec.Before)
	case "zset-score":
		sc, _ := strconv.ParseFloat(rec.Before, 64)
		if err := rdb.ZAdd(ctx, rec.Key, redis.Z{Score: sc, Member: rec.Field}).Err(); err != nil {
			return nil, err
		}
		detail = fmt.Sprintf("分值已恢复为 %s", rec.Before)
	case "zset-rename":
		sc, _ := strconv.ParseFloat(rec.Before, 64)
		pipe := rdb.TxPipeline()
		pipe.ZRem(ctx, rec.Key, rec.After)
		pipe.ZAdd(ctx, rec.Key, redis.Z{Score: sc, Member: rec.Field})
		if _, err := pipe.Exec(ctx); err != nil {
			return nil, err
		}
		detail = fmt.Sprintf("成员已从 %s 改回 %s", rec.After, rec.Field)
	case "delete-keys":
		var okN, skip int
		var firstErr error
		for _, k := range rec.Keys {
			dump, ok := rec.Dumps[k]
			if !ok {
				skip++
				continue
			}
			raw, derr := base64.StdEncoding.DecodeString(dump)
			if derr != nil {
				skip++
				continue
			}
			ttlms := rec.TTLs[k] * 1000
			if ttlms < 0 {
				ttlms = 0
			}
			if err := rdb.Do(ctx, "RESTORE", k, ttlms, raw, "REPLACE").Err(); err != nil {
				skip++
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			okN++
		}
		if okN == 0 {
			if firstErr != nil {
				return nil, fmt.Errorf("回退失败：%w", firstErr)
			}
			return nil, errors.New("这些键没有保存快照，无法自动恢复")
		}
		detail = fmt.Sprintf("已恢复 %d 个键", okN)
		if skip > 0 {
			detail += fmt.Sprintf("，%d 个键没有快照，需要手工恢复", skip)
		}
	case "expire":
		if rec.TTL > 0 {
			if err := rdb.Expire(ctx, rec.Key, time.Duration(rec.TTL)*time.Second).Err(); err != nil {
				return nil, err
			}
			detail = fmt.Sprintf("TTL 已恢复为 %d 秒", rec.TTL)
		} else {
			if err := rdb.Persist(ctx, rec.Key).Err(); err != nil {
				return nil, err
			}
			detail = "已恢复为永久"
		}
	case "rename":
		if err := rdb.RenameNX(ctx, rec.After, rec.Key).Err(); err != nil {
			return nil, fmt.Errorf("改不回去：%s 可能已被占用（%w）", rec.Key, err)
		}
		detail = fmt.Sprintf("已从 %s 改回 %s", rec.After, rec.Key)
	default:
		return nil, errors.New("这类操作不支持自动回退")
	}

	a.histMu.Lock()
	a.markRevertedLocked(rec.ID, detail)
	a.saveHistoryLocked()
	a.histMu.Unlock()

	// 回退本身也留一条记录，和原记录串起来，方便二次审计。
	// 复制原记录的前后值 / 存在标记，避免审计链上出现"键原本不存在"之类的误判。
	out := a.recordOp(OpRecord{
		Kind: "revert", Title: "回退操作", Key: rec.Key, Field: rec.Field,
		Command: rec.Command, RevertOf: rec.ID, RevertInfo: detail,
		Before: rec.Before, After: rec.After, Existed: rec.Existed, TTL: rec.TTL,
		Note: detail, Undoable: false,
	})
	return out, nil
}
