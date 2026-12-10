package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// 历史与回退的端到端校验。需要本地 127.0.0.1:6379 可写；
// 不可达时跳过，不阻塞 CI。历史文件指向临时目录，不碰真实配置。
func newTestApp(t *testing.T) (*App, redis.UniversalClient) {
	t.Helper()
	os.Setenv("APPDATA", t.TempDir())
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379", DialTimeout: 2 * time.Second})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skip("本地 Redis 不可用，跳过")
	}
	a := &App{rdb: rdb, cfg: ConnConfig{Addr: "127.0.0.1:6379"}}
	return a, rdb
}

func TestHistoryStringRevert(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:str"
	defer rdb.Del(ctx, key)

	rdb.Set(ctx, key, "old-value", 0)
	if err := a.UpdateString(key, "new-value", 0); err != nil {
		t.Fatalf("UpdateString: %v", err)
	}
	if v, _ := rdb.Get(ctx, key).Result(); v != "new-value" {
		t.Fatalf("写入后应为 new-value，实际 %q", v)
	}

	hist := a.OpHistory(10)
	if len(hist) != 1 {
		t.Fatalf("应记录 1 条，实际 %d", len(hist))
	}
	rec := hist[0]
	if rec.Before != "old-value" || rec.After != "new-value" {
		t.Fatalf("前后值不符：before=%q after=%q", rec.Before, rec.After)
	}
	if !rec.Undoable {
		t.Fatalf("应当可回退，note=%q", rec.Note)
	}

	out, err := a.RevertOp(rec.ID)
	if err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if v, _ := rdb.Get(ctx, key).Result(); v != "old-value" {
		t.Fatalf("回退后应为 old-value，实际 %q", v)
	}
	if out == nil || out.Kind != "revert" {
		t.Fatal("回退本身应留一条记录")
	}
	if again := a.OpHistory(10)[0]; !again.Reverted {
		// 最前面现在是 revert 记录，原记录在第二条
		hist = a.OpHistory(10)
		if len(hist) < 2 || !hist[1].Reverted {
			t.Fatal("原记录应标记为已回退")
		}
	}
	if _, err := a.RevertOp(rec.ID); err == nil {
		t.Fatal("重复回退应当被拒绝")
	}
}

func TestHistoryNewKeyRevert(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:newkey"
	rdb.Del(ctx, key)

	if err := a.UpdateString(key, "brand-new", 0); err != nil {
		t.Fatalf("UpdateString: %v", err)
	}
	rec := a.OpHistory(1)[0]
	if rec.Existed {
		t.Fatal("原本不存在，existed 应为 false")
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if n, _ := rdb.Exists(ctx, key).Result(); n != 0 {
		t.Fatal("回退后新建的键应当被删除")
	}
}

func TestHistoryDeleteRevert(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:del"
	rdb.Del(ctx, key)
	rdb.HSet(ctx, key, "f1", "v1")

	n, err := a.DeleteKeys([]string{key})
	if err != nil || n != 1 {
		t.Fatalf("DeleteKeys: n=%d err=%v", n, err)
	}
	rec := a.OpHistory(1)[0]
	if rec.Kind != "delete-keys" || !rec.Undoable {
		t.Fatalf("删除记录应带快照：kind=%s undoable=%v note=%s", rec.Kind, rec.Undoable, rec.Note)
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if v, _ := rdb.HGet(ctx, key, "f1").Result(); v != "v1" {
		t.Fatalf("恢复后字段应为 v1，实际 %q", v)
	}
	rdb.Del(ctx, key)
}

func TestHistoryExpireRevert(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:ttl"
	rdb.Set(ctx, key, "x", 0)
	rdb.Persist(ctx, key)

	if _, err := a.ExpireKey(key, 600); err != nil {
		t.Fatalf("ExpireKey: %v", err)
	}
	rec := a.OpHistory(1)[0]
	if rec.Kind != "expire" || !rec.Undoable {
		t.Fatalf("TTL 记录异常：%+v", rec)
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if ttl, _ := rdb.TTL(ctx, key).Result(); ttl != -1 {
		t.Fatalf("回退后 TTL 应为永久(-1)，实际 %v", ttl)
	}
	rdb.Del(ctx, key)
}

func TestHistoryCommandRevert(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:cmd"
	rdb.Set(ctx, key, "before-cmd", 0)

	if _, err := a.RunCommand("SET " + key + " after-cmd"); err != nil {
		t.Fatalf("RunCommand: %v", err)
	}
	rec := a.OpHistory(1)[0]
	if rec.Kind != "string" || rec.Command == "" {
		t.Fatalf("命令台写入应生成字符串记录：%+v", rec)
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if v, _ := rdb.Get(ctx, key).Result(); v != "before-cmd" {
		t.Fatalf("回退后应为 before-cmd，实际 %q", v)
	}
	rdb.Del(ctx, key)
}

func TestHistoryRejectOtherConnection(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:conn"
	rdb.Set(ctx, key, "v1", 0)
	defer rdb.Del(ctx, key)

	if err := a.UpdateString(key, "v2", 0); err != nil {
		t.Fatalf("UpdateString: %v", err)
	}
	rec := a.OpHistory(1)[0]

	// 换到另一个地址后回退必须被拒绝，避免在错误的实例上乱写
	a.cfg = ConnConfig{Addr: "10.0.0.1:6379"}
	if _, err := a.RevertOp(rec.ID); err == nil {
		t.Fatal("连接不一致时应当拒绝回退")
	}
}

// 复合结构的「修改已有条目」：list 按索引改值
func TestUpdateListEntry(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:list-edit"
	rdb.Del(ctx, key)
	rdb.RPush(ctx, key, "a", "b", "c")
	defer rdb.Del(ctx, key)

	if err := a.UpdateEntry(key, "1", "B2", 0); err != nil {
		t.Fatalf("UpdateEntry(list): %v", err)
	}
	if v, _ := rdb.LIndex(ctx, key, 1).Result(); v != "B2" {
		t.Fatalf("第 2 项应为 B2，实际 %q", v)
	}
	rec := a.OpHistory(1)[0]
	if rec.Kind != "list-item" || rec.Before != "b" || rec.After != "B2" {
		t.Fatalf("记录不符：kind=%s before=%q after=%q", rec.Kind, rec.Before, rec.After)
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if v, _ := rdb.LIndex(ctx, key, 1).Result(); v != "b" {
		t.Fatalf("回退后应为 b，实际 %q", v)
	}
}

// set 改成员 = 删旧加新，且能整体回退
func TestUpdateSetMember(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:set-edit"
	rdb.Del(ctx, key)
	rdb.SAdd(ctx, key, "old", "keep")
	defer rdb.Del(ctx, key)

	if err := a.UpdateEntry(key, "old", "new", 0); err != nil {
		t.Fatalf("UpdateEntry(set): %v", err)
	}
	if n, _ := rdb.SIsMember(ctx, key, "old").Result(); n {
		t.Fatal("旧成员应当被移除")
	}
	if n, _ := rdb.SIsMember(ctx, key, "new").Result(); !n {
		t.Fatal("新成员应当存在")
	}
	if n, _ := rdb.SCard(ctx, key).Result(); n != 2 {
		t.Fatalf("成员数应保持 2，实际 %d", n)
	}
	rec := a.OpHistory(1)[0]
	if rec.Kind != "set-rename" || rec.Before != "old" || rec.After != "new" {
		t.Fatalf("记录不符：%+v", rec)
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if n, _ := rdb.SIsMember(ctx, key, "old").Result(); !n {
		t.Fatal("回退后旧成员应回来")
	}
	if n, _ := rdb.SIsMember(ctx, key, "new").Result(); n {
		t.Fatal("回退后新成员应消失")
	}

	// 空成员名与不存在成员都应被拒绝，而不是静默成功
	if err := a.UpdateEntry(key, "old", "", 0); err == nil {
		t.Fatal("空成员名应当报错")
	}
	if err := a.UpdateEntry(key, "not-exist", "x", 0); err == nil {
		t.Fatal("不存在的成员应当报错")
	}
}

// zset 只改分值
func TestUpdateZSetScore(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:zset-score"
	rdb.Del(ctx, key)
	rdb.ZAdd(ctx, key, redis.Z{Score: 1, Member: "m1"}, redis.Z{Score: 2, Member: "m2"})
	defer rdb.Del(ctx, key)

	if err := a.UpdateEntry(key, "m1", "", 99.5); err != nil {
		t.Fatalf("UpdateEntry(zset score): %v", err)
	}
	if sc, _ := rdb.ZScore(ctx, key, "m1").Result(); sc != 99.5 {
		t.Fatalf("分值应为 99.5，实际 %v", sc)
	}
	rec := a.OpHistory(1)[0]
	if rec.Kind != "zset-score" || rec.Before != "1" {
		t.Fatalf("记录不符：kind=%s before=%q", rec.Kind, rec.Before)
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if sc, _ := rdb.ZScore(ctx, key, "m1").Result(); sc != 1 {
		t.Fatalf("回退后分值应为 1，实际 %v", sc)
	}
}

// zset 重命名成员，重名要拒绝
func TestUpdateZSetRename(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:zset-rename"
	rdb.Del(ctx, key)
	rdb.ZAdd(ctx, key, redis.Z{Score: 7, Member: "old"}, redis.Z{Score: 3, Member: "taken"})
	defer rdb.Del(ctx, key)

	if err := a.UpdateEntry(key, "old", "taken", 7); err == nil {
		t.Fatal("改到已存在的成员名应当报错")
	}
	if err := a.UpdateEntry(key, "old", "renamed", 8); err != nil {
		t.Fatalf("UpdateEntry(zset rename): %v", err)
	}
	if _, e := rdb.ZScore(ctx, key, "renamed").Result(); e != nil {
		t.Fatal("新成员名应当存在")
	}
	rec := a.OpHistory(1)[0]
	if rec.Kind != "zset-rename" || rec.Field != "old" || rec.After != "renamed" {
		t.Fatalf("记录不符：%+v", rec)
	}
	if _, err := a.RevertOp(rec.ID); err != nil {
		t.Fatalf("RevertOp: %v", err)
	}
	if sc, e := rdb.ZScore(ctx, key, "old").Result(); e != nil || sc != 7 {
		t.Fatalf("回退后 old 应恢复为分值 7，实际 %v err=%v", sc, e)
	}
}

// 命令台要告诉前端「这条命令改没改数据」，前端据此决定要不要丢掉键详情缓存
func TestRunCommandWroteFlag(t *testing.T) {
	a, rdb := newTestApp(t)
	ctx := context.Background()
	key := "redisscope:test:cmdfmt"
	rdb.Del(ctx, key)
	defer rdb.Del(ctx, key)

	read, err := a.RunCommand("PING")
	if err != nil {
		t.Fatalf("RunCommand(PING): %v", err)
	}
	if read.Wrote {
		t.Fatal("读命令不应标记为写")
	}

	write, err := a.RunCommand("SET " + key + " v1")
	if err != nil {
		t.Fatalf("RunCommand(SET): %v", err)
	}
	if !write.Wrote {
		t.Fatal("SET 成功应标记为写")
	}

	// 执行失败（这里故意用错类型）不应标记为写
	bad, err := a.RunCommand("LPUSH " + key + " x")
	if err != nil {
		t.Fatalf("RunCommand(LPUSH on string): %v", err)
	}
	if bad.Kind != "error" || bad.Wrote {
		t.Fatalf("失败命令应为 error 且不标记写：kind=%s wrote=%v", bad.Kind, bad.Wrote)
	}
}
