package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 缓存读写与过期判定。APPDATA 指向临时目录，避免碰真实配置。
func TestUpdateCacheRoundTrip(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	writeUpdateCache(&UpdateInfo{
		Current:   appVersion,
		Latest:    "9.9.9",
		HasUpdate: true,
		Notes:     "示例说明",
		AssetName: updateAssetName,
	})

	c := readUpdateCache()
	if c == nil {
		t.Fatal("缓存读不回来")
	}
	if c.Info == nil || c.Info.Latest != "9.9.9" {
		t.Fatalf("缓存内容不对：%+v", c.Info)
	}
	if time.Since(time.Unix(c.At, 0)) > time.Minute {
		t.Errorf("写入时间不对：%d", c.At)
	}

	hit := cacheHitInfo(c)
	if hit == nil {
		t.Fatal("刚写入的缓存应当命中")
	}
	if hit.Current != appVersion {
		t.Errorf("Current 应重置为当前版本 %q，实际 %q", appVersion, hit.Current)
	}
	if !hit.HasUpdate {
		t.Error("9.9.9 高于当前版本，HasUpdate 应为 true")
	}
}

func TestUpdateCacheExpired(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	writeUpdateCache(&UpdateInfo{Current: appVersion, Latest: "9.9.9", HasUpdate: true})

	c := readUpdateCache()
	if c == nil {
		t.Fatal("缓存读不回来")
	}
	// 手动把时间往前拨 2 小时
	c.At = time.Now().Add(-2 * time.Hour).Unix()
	if hit := cacheHitInfo(c); hit != nil {
		t.Error("过期缓存不应命中")
	}
	if hit := cacheHitInfo(nil); hit != nil {
		t.Error("nil 缓存不应命中")
	}
}

// 用户手动升级后，旧缓存里仍写着「有新版本」，必须按当前版本重算，
// 否则界面会一直提示升级。
func TestCacheRecomputesHasUpdate(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	// 模拟旧版本留下的缓存：当时 0.2.2 发现 0.3.1
	writeUpdateCache(&UpdateInfo{Current: "0.2.2", Latest: "0.3.1", HasUpdate: true})
	c := readUpdateCache()
	if c == nil {
		t.Fatal("缓存读不回来")
	}
	hit := cacheHitInfo(c)
	if hit == nil {
		t.Fatal("未过期缓存应命中")
	}
	want := compareSemver("0.3.1", appVersion) > 0
	if hit.HasUpdate != want {
		t.Errorf("按当前版本 %s 重算后 HasUpdate 应为 %v，实际 %v", appVersion, want, hit.HasUpdate)
	}
}

func TestCacheBrokenFileIgnored(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	if err := os.MkdirAll(filepath.Join(dir, "RedisScope"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "RedisScope", "update-check.json"), []byte("{坏掉的 json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if readUpdateCache() != nil {
		t.Error("损坏的缓存文件应被忽略，而不是让检查更新失败")
	}
}

// 校验 scripts/make-latest-json.ps1 产出的清单能被 Go 侧结构体完整解析，
// 避免脚本改了字段名、客户端却读不到。
func TestManifestFileParses(t *testing.T) {
	path := filepath.Join("build", "bin", "latest.json")
	if _, err := os.Stat(path); err != nil {
		t.Skip("还没有 build/bin/latest.json，先跑 scripts/make-latest-json.ps1")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s: %v", path, err)
	}
	var m LatestManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("解析 latest.json: %v", err)
	}
	if m.Version == "" {
		t.Error("version 为空")
	}
	if m.SHA256 == "" || len(m.SHA256) != 64 {
		t.Errorf("sha256 不像 64 位十六进制：%q", m.SHA256)
	}
	if m.Size <= 0 {
		t.Errorf("size = %d", m.Size)
	}
	if m.URL == "" {
		t.Error("url 为空")
	}
	t.Logf("manifest: v%s size=%d sha256=%.12s… notes=%d 字", m.Version, m.Size, m.SHA256, len([]rune(m.Notes)))
}

// 以下两个用例会访问 github.com，默认跳过；需要实测时：
//   $env:REDISSCOPE_LIVE="1"; go test -run TestLive -v -count=1 .
func TestLiveLatestTag(t *testing.T) {
	if os.Getenv("REDISSCOPE_LIVE") == "" {
		t.Skip("设置 REDISSCOPE_LIVE=1 才跑联网检查")
	}
	tag, err := latestTagByRedirect()
	if err != nil {
		t.Fatalf("latestTagByRedirect: %v", err)
	}
	if tag == "" {
		t.Fatal("tag 为空")
	}
	t.Logf("latest tag = %q, 解析版本 = %q", tag, normVersion(tag))
	if normVersion(tag) == "" {
		t.Fatalf("normVersion(%q) 为空", tag)
	}
}

func TestLiveDownload(t *testing.T) {
	if os.Getenv("REDISSCOPE_LIVE") == "" {
		t.Skip("设置 REDISSCOPE_LIVE=1 才跑联网下载")
	}
	tag, err := latestTagByRedirect()
	if err != nil {
		t.Skip("取不到 tag，跳过：" + err.Error())
	}
	a := &App{} // ctx 为 nil 时进度事件自动跳过，不影响落盘
	res, err := a.DownloadUpdate(UpdateInfo{
		Latest:    normVersion(tag),
		AssetName: updateAssetName,
		AssetURL:  releaseDownloadURL(tag),
	})
	if err != nil {
		t.Fatalf("DownloadUpdate: %v", err)
	}
	defer os.Remove(res.Path)
	if res.Bytes <= 0 {
		t.Fatalf("下载字节数为 %d", res.Bytes)
	}
	t.Logf("下载完成 path=%s bytes=%d verified=%s", res.Path, res.Bytes, res.Verified)
}

// 端到端验证线上发布：跳转拿 tag → latest.json 拿详情 → 与当前版本比较。
// 发布新版本后跑一次，确认线上链路没坏。
func TestLiveCheckUpdate(t *testing.T) {
	if os.Getenv("REDISSCOPE_LIVE") == "" {
		t.Skip("设置 REDISSCOPE_LIVE=1 才跑联网检查")
	}
	t.Setenv("APPDATA", t.TempDir()) // 隔离缓存文件，别写进真实配置目录
	a := &App{}
	info, err := a.CheckUpdate(true)
	if err != nil {
		t.Fatalf("CheckUpdate: %v", err)
	}
	t.Logf("线上最新 = %q，当前 = %q，hasUpdate=%v，asset=%q(%d)，verified_digest=%q",
		info.Latest, info.Current, info.HasUpdate, info.AssetName, info.AssetSize, info.Digest)
	if info.Latest == "" {
		t.Fatal("最新版本号为空")
	}
	if info.CanSelfUpdate && info.HasUpdate && info.AssetURL == "" {
		t.Error("声称可自更新却拿不到下载地址")
	}
	if info.HasUpdate && info.AssetSize <= 0 && info.Digest == "" {
		t.Log("注意：没有 size 也没有 digest，只能靠实际下载的大小校验")
	}
}

// 验证线上 latest.json 走 Release 下载通道能被解析，并且里面的下载地址真的存在。
func TestLiveManifest(t *testing.T) {
	if os.Getenv("REDISSCOPE_LIVE") == "" {
		t.Skip("设置 REDISSCOPE_LIVE=1 才跑联网检查")
	}
	m, err := fetchManifest()
	if err != nil {
		t.Fatalf("fetchManifest: %v", err)
	}
	t.Logf("线上 latest.json: version=%s size=%d sha256=%.12s… url=%s", m.Version, m.Size, m.SHA256, m.URL)
	if m.Version == "" || m.SHA256 == "" || m.Size <= 0 || m.URL == "" {
		t.Fatalf("清单字段不全：%+v", m)
	}
	// 只取响应头，确认资产地址有效（跟随 302 到 CDN）
	resp, err := http.Head(m.URL)
	if err != nil {
		t.Fatalf("HEAD %s: %v", m.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("下载地址返回 %s", resp.Status)
	}
	if resp.ContentLength > 0 && resp.ContentLength != m.Size {
		t.Errorf("线上实际大小 %d 与清单 %d 不一致", resp.ContentLength, m.Size)
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.4.0", "0.3.1", 1},
		{"0.3.1", "0.3.1", 0},
		{"v0.3.1", "0.3.1", 0},
		{"V0.3.1", "v0.3.1", 0},
		{"0.3", "0.3.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"1.0.0", "0.99.99", 1},
		{"0.3.0", "0.3", 0},
		{"0.4.0-beta.1", "0.3.1", 1},
		{"0.4.0-beta.1", "0.4.0", -1},
		{"0.4.0-beta.2", "0.4.0-beta.1", 1},
		{"0.4.0-rc1", "0.4.0", -1},
		{"", "0.1.0", -1},
	}
	for _, c := range cases {
		if got := compareSemver(c.a, c.b); got != c.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestPercentOf(t *testing.T) {
	cases := []struct {
		done, total int64
		want        int
	}{
		{0, 0, 0},
		{0, 100, 0},
		{50, 100, 50},
		{100, 100, 100},
		{200, 100, 100},
		{1, 3, 33},
	}
	for _, c := range cases {
		if got := percentOf(c.done, c.total); got != c.want {
			t.Errorf("percentOf(%d, %d) = %d, want %d", c.done, c.total, got, c.want)
		}
	}
}

func TestSanitizeVersion(t *testing.T) {
	cases := map[string]string{
		"0.4.0":        "0.4.0",
		" ":            "latest",
		"":             "latest",
		"0.4.0/beta":   "0.4.0_beta",
		"0.4.0 beta 1": "0.4.0_beta_1",
	}
	for in, want := range cases {
		if got := sanitizeVersion(in); got != want {
			t.Errorf("sanitizeVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppVersionNotBlank(t *testing.T) {
	if appVersion == "" {
		t.Fatal("appVersion 不能为空，检查页与更新提示都依赖它")
	}
}
