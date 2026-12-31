package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// ---------- 应用内更新 ----------
//
// 流程与 RestLite 一致：检查 → 自定义弹窗确认 → 可关闭的进度 → 替换重启。
// 差别是 Wails 没有内置 updater，全部自己实现：
//   · 检查：读 GitHub Releases API 的 latest，比较 semver
//   · 下载：流式落盘到 %AppData%\RedisScope\update\，按 asset.digest 校验 sha256
//   · 安装：Windows 上用批处理把自身改名 → 覆盖 → 拉起新进程（运行中的 exe 不能直接覆盖）
//
// 版本号可用 -ldflags "-X main.appVersion=x.y.z" 注入，默认值即当前发布版本。
var appVersion = "0.3.1"

const (
	updateOwner   = "chuang1234"
	updateRepo    = "redisscope"
	updateAPIURL  = "https://api.github.com/repos/" + updateOwner + "/" + updateRepo + "/releases/latest"
	updatePageURL = "https://github.com/" + updateOwner + "/" + updateRepo + "/releases/latest"
	// latest.json 走 Release 下载通道，不消耗 API 配额，可携带说明、大小与 sha256
	updateManifestURL = "https://github.com/" + updateOwner + "/" + updateRepo + "/releases/latest/download/latest.json"
	updateTimeout     = 20 * time.Second
	// 目录名里约定的可执行文件名，拼下载地址时用
	updateAssetName = "RedisScope.exe"
)

// UpdateInfo 是一次检查更新的结果。
type UpdateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	HasUpdate bool   `json:"hasUpdate"`
	Notes     string `json:"notes"`
	Published string `json:"published"`
	AssetName string `json:"assetName"`
	AssetURL  string `json:"assetUrl"`
	AssetSize int64  `json:"assetSize"`
	Digest    string `json:"digest"`
	PageURL   string `json:"pageUrl"`
	// CanSelfUpdate 为 false 时前端只提供「打开下载页」，不自替换
	CanSelfUpdate bool   `json:"canSelfUpdate"`
	SkipReason    string `json:"skipReason"`
}

// UpdateProgress 通过 update.progress 事件推给前端。
type UpdateProgress struct {
	Phase      string `json:"phase"` // downloading / verifying / done / installing
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Percent    int    `json:"percent"`
	Message    string `json:"message"`
}

// UpdateDownloadResult 下载完成后的结果。
type UpdateDownloadResult struct {
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Verified string `json:"verified"` // digest / size / none
}

type releaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type releasePayload struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	Body        string         `json:"body"`
	PublishedAt string         `json:"published_at"`
	HTMLURL     string         `json:"html_url"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	Assets      []releaseAsset `json:"assets"`
}

// AppVersion 返回当前编译进程序的版本号。
func (a *App) AppVersion() string { return appVersion }

// LatestManifest 对应随 Release 上传的 latest.json（可选，但与 RestLite 做法一致）。
// 有它就能在 GitHub API 限流时依然拿到更新说明、包大小与 sha256。
type LatestManifest struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	PubDate string `json:"pub_date"`
	Asset   string `json:"asset"`
	URL     string `json:"url"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

// CheckUpdate 检查是否有新版本。force=false 时优先返回本地缓存（1 小时内有效），
// 供启动静默检查使用；用户主动点开弹窗时传 force=true 强制联网。
func (a *App) CheckUpdate(force bool) (*UpdateInfo, error) {
	if !force {
		if info := cacheHitInfo(readUpdateCache()); info != nil {
			return info, nil
		}
	}
	info, err := a.checkUpdateRemote()
	if err != nil {
		return nil, err
	}
	writeUpdateCache(info)
	return info, nil
}

// checkUpdateRemote 真正联网查一次。
//
// 版本号判断走三级回退。原因很实际：GitHub REST API 未认证时按出口 IP 限流
// 60 次/小时，国内共享出口很容易打满，一旦只依赖 API，检查更新就会整段不可用。
//   1. releases/latest 的 302 跳转 —— 纯网页通道，不消耗 API 配额，永远反映真实最新 tag
//   2. latest.json —— 随 Release 上传，可携带说明、大小、sha256
//   3. GitHub REST API —— 信息最全（说明正文、assets、digest）
func (a *App) checkUpdateRemote() (*UpdateInfo, error) {
	info := &UpdateInfo{Current: appVersion, PageURL: updatePageURL}
	info.CanSelfUpdate, info.SkipReason = selfUpdateSupport()

	tag, tagErr := latestTagByRedirect()
	var apiRel *releasePayload
	if tagErr != nil {
		// 连跳转都拿不到时才把 API 当主通道；API 也失败就把错误抛给前端
		rel, err := fetchLatestRelease()
		if err != nil {
			if tagErr != nil {
				return nil, fmt.Errorf("无法确认最新版本：%v", err)
			}
			return nil, err
		}
		apiRel = rel
		tag = rel.TagName
	}
	if strings.TrimSpace(tag) == "" {
		return nil, errors.New("无法确认最新版本号")
	}

	info.Latest = normVersion(tag)
	info.HasUpdate = compareSemver(info.Latest, appVersion) > 0
	if !info.HasUpdate {
		return info, nil
	}

	// 确认有更新才去取详情：latest.json 优先，其次 API
	filled := false
	if m, err := fetchManifest(); err == nil && m != nil && normVersion(m.Version) == info.Latest {
		info.Notes = strings.TrimSpace(m.Notes)
		info.Published = strings.TrimSpace(m.PubDate)
		if m.Size > 0 {
			info.AssetSize = m.Size
		}
		if s := strings.TrimSpace(m.SHA256); s != "" {
			info.Digest = "sha256:" + strings.ToLower(strings.TrimPrefix(strings.ToLower(s), "sha256:"))
		}
		if u := strings.TrimSpace(m.URL); u != "" {
			info.AssetURL = u
		}
		if n := strings.TrimSpace(m.Asset); n != "" {
			info.AssetName = n
		}
		filled = true
	}
	if !filled {
		if apiRel == nil {
			apiRel, _ = fetchLatestRelease()
		}
		if apiRel != nil {
			info.Notes = strings.TrimSpace(apiRel.Body)
			info.Published = apiRel.PublishedAt
			if apiRel.HTMLURL != "" {
				info.PageURL = apiRel.HTMLURL
			}
			if picked := pickExeAsset(apiRel); picked != nil {
				info.AssetName = picked.Name
				info.AssetURL = picked.BrowserDownloadURL
				info.AssetSize = picked.Size
				info.Digest = picked.Digest
			}
		}
	}
	// 详情全拿不到也还能自更新：Release 资产路径是按 tag 约定拼出来的
	if info.AssetURL == "" {
		info.AssetName = updateAssetName
		info.AssetURL = releaseDownloadURL(tag)
	}
	if info.Notes == "" {
		info.Notes = "（本次没能取到更新说明，完整内容请看下载页）"
	}
	return info, nil
}

// latestTagByRedirect 读 releases/latest 的 302 目标拿到最新 tag。
func latestTagByRedirect() (string, error) {
	client := &http.Client{
		Timeout: updateTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest(http.MethodGet, updatePageURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "RedisScope/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<10))

	if resp.StatusCode == http.StatusNotFound {
		return "", errors.New("仓库还没有发布任何 Release")
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", fmt.Errorf("没有取到 Release 跳转地址（HTTP %s）", resp.Status)
	}
	// Location 形如 https://github.com/owner/repo/releases/tag/v0.2.2
	i := strings.LastIndex(loc, "/tag/")
	if i < 0 {
		return "", errors.New("Release 跳转地址里没有 tag")
	}
	tag := loc[i+len("/tag/"):]
	if j := strings.IndexAny(tag, "?#"); j >= 0 {
		tag = tag[:j]
	}
	if strings.TrimSpace(tag) == "" {
		return "", errors.New("Release 跳转地址里没有 tag")
	}
	return tag, nil
}

// fetchLatestRelease 请求 GitHub REST API 的 latest release。
func fetchLatestRelease() (*releasePayload, error) {
	client := &http.Client{Timeout: updateTimeout}
	req, err := http.NewRequest(http.MethodGet, updateAPIURL, nil)
	if err != nil {
		return nil, err
	}
	// GitHub API 强制要求 User-Agent，并建议带 Accept
	req.Header.Set("User-Agent", "RedisScope/"+appVersion)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub 接口：%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, errors.New("仓库还没有发布任何 Release")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, errors.New("GitHub 接口访问受限（未认证配额按出口 IP 计算，容易被打满），不影响下载，可稍后再试或直接打开下载页")
	default:
		return nil, fmt.Errorf("GitHub 接口返回 %s", resp.Status)
	}

	var rel releasePayload
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("解析 Release 信息失败：%v", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return nil, errors.New("Release 缺少版本号标签")
	}
	return &rel, nil
}

// fetchManifest 拉 latest.json；没有上传时返回错误，由调用方回退。
func fetchManifest() (*LatestManifest, error) {
	client := &http.Client{Timeout: updateTimeout}
	req, err := http.NewRequest(http.MethodGet, updateManifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RedisScope/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("latest.json 返回 %s", resp.Status)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	var m LatestManifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("latest.json 解析失败：%v", err)
	}
	if strings.TrimSpace(m.Version) == "" {
		return nil, errors.New("latest.json 缺少 version")
	}
	return &m, nil
}

// pickExeAsset 从 assets 里挑出 exe，优先名字正好是 RedisScope.exe 的那个。
func pickExeAsset(rel *releasePayload) *releaseAsset {
	for i := range rel.Assets {
		if strings.EqualFold(rel.Assets[i].Name, updateAssetName) {
			return &rel.Assets[i]
		}
	}
	for i := range rel.Assets {
		if strings.HasSuffix(strings.ToLower(rel.Assets[i].Name), ".exe") {
			return &rel.Assets[i]
		}
	}
	return nil
}

// releaseDownloadURL 按 tag 约定拼出资产下载地址（非 API 通道，不受限流影响）。
func releaseDownloadURL(tag string) string {
	return "https://github.com/" + updateOwner + "/" + updateRepo + "/releases/download/" + strings.TrimSpace(tag) + "/" + updateAssetName
}

func normVersion(tag string) string {
	return strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(tag), "v"), "V")
}

// DownloadUpdate 下载最新 exe 到配置目录，过程中用 update.progress 推送进度。
func (a *App) DownloadUpdate(info UpdateInfo) (*UpdateDownloadResult, error) {
	if strings.TrimSpace(info.AssetURL) == "" {
		return nil, errors.New("没有可下载的更新包地址，请打开下载页手动更新")
	}

	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	dir = filepath.Join(dir, "RedisScope", "update")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建更新目录：%v", err)
	}
	target := filepath.Join(dir, "RedisScope-"+sanitizeVersion(info.Latest)+".exe")
	tmp := target + ".part"

	// 大文件不设整体超时（几个 MB 在慢网下可能几十秒），但连接/响应头仍要有上限，
	// 否则网络挂住时进度条会永远停在原地
	client := &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}}
	req, err := http.NewRequest(http.MethodGet, info.AssetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RedisScope/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载失败，HTTP %s", resp.Status)
	}

	total := info.AssetSize
	if total <= 0 {
		total = resp.ContentLength
	}

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return nil, fmt.Errorf("无法写入更新文件：%v", err)
	}

	hasher := sha256.New()
	written := int64(0)
	lastEmit := time.Time{}
	buf := make([]byte, 64*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(tmp)
				return nil, fmt.Errorf("写入更新文件失败：%v", werr)
			}
			hasher.Write(buf[:n])
			written += int64(n)
			// 节流：每 150ms 或进度变化才推一次，避免事件风暴
			if time.Since(lastEmit) > 150*time.Millisecond {
				a.emitUpdateProgress(UpdateProgress{
					Phase:      "downloading",
					Downloaded: written,
					Total:      total,
					Percent:    percentOf(written, total),
					Message:    "正在下载更新包…",
				})
				lastEmit = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(tmp)
			return nil, fmt.Errorf("下载中断：%v", rerr)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return nil, fmt.Errorf("写入更新文件失败：%v", err)
	}

	a.emitUpdateProgress(UpdateProgress{
		Phase: "verifying", Downloaded: written, Total: total, Percent: 100, Message: "正在校验更新包…",
	})

	verified := "none"
	if strings.HasPrefix(strings.ToLower(info.Digest), "sha256:") {
		want := strings.ToLower(strings.TrimPrefix(strings.ToLower(info.Digest), "sha256:"))
		got := hex.EncodeToString(hasher.Sum(nil))
		if want != got {
			os.Remove(tmp)
			return nil, fmt.Errorf("更新包校验失败（sha256 不匹配），已删除下载内容，请重试或手动下载")
		}
		verified = "digest"
	} else if total > 0 {
		if written != total {
			os.Remove(tmp)
			return nil, fmt.Errorf("更新包不完整（%d / %d 字节），已删除，请重试", written, total)
		}
		verified = "size"
	}

	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return nil, fmt.Errorf("保存更新包失败：%v", err)
	}

	a.updateMu.Lock()
	a.updatePath = target
	a.updateVersion = info.Latest
	a.updateMu.Unlock()

	a.emitUpdateProgress(UpdateProgress{
		Phase: "done", Downloaded: written, Total: total, Percent: 100, Message: "下载完成",
	})
	return &UpdateDownloadResult{Path: target, Bytes: written, Verified: verified}, nil
}

// ApplyUpdate 启动替换脚本并退出当前进程，由脚本完成覆盖与重启。
func (a *App) ApplyUpdate() error {
	a.updateMu.Lock()
	newPath := a.updatePath
	a.updateMu.Unlock()
	if newPath == "" {
		return errors.New("还没有下载好的更新包")
	}
	if _, err := os.Stat(newPath); err != nil {
		return errors.New("更新包已不存在，请重新下载")
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前程序：%v", err)
	}

	if runtime.GOOS != "windows" {
		return errors.New("当前平台需要手动替换程序文件")
	}

	script, err := writeUpdateScript(exe, newPath)
	if err != nil {
		return err
	}
	if err := launchUpdateScript(script); err != nil {
		return fmt.Errorf("启动更新程序失败：%v", err)
	}

	// 给前端留出显示「正在重启」的时间，再退出
	go func() {
		time.Sleep(900 * time.Millisecond)
		wruntime.Quit(a.ctx)
	}()
	return nil
}

// OpenUpdatePage 在系统浏览器打开 Release 页面，作为自更新的兜底。
func (a *App) OpenUpdatePage() {
	if a.ctx != nil {
		wruntime.BrowserOpenURL(a.ctx, updatePageURL)
	}
}

func (a *App) emitUpdateProgress(p UpdateProgress) {
	if a.ctx == nil {
		return
	}
	wruntime.EventsEmit(a.ctx, "update.progress", p)
}

// selfUpdateSupport 判断当前能否自替换安装。
func selfUpdateSupport() (bool, string) {
	if runtime.GOOS != "windows" {
		return false, "当前平台暂不支持应用内替换，请手动下载覆盖"
	}
	exe, err := os.Executable()
	if err != nil {
		return false, "无法定位程序路径，请手动下载覆盖"
	}
	base := strings.ToLower(filepath.Base(exe))
	if !strings.HasPrefix(base, "redisscope") {
		return false, "开发模式（wails dev）不支持应用内更新，请手动下载"
	}
	probe := filepath.Join(filepath.Dir(exe), ".redisscope-write-probe")
	if err := os.WriteFile(probe, []byte("probe"), 0o600); err != nil {
		return false, "程序所在目录不可写（可能装在 Program Files），请手动下载覆盖"
	}
	_ = os.Remove(probe)
	return true, ""
}

// ---------- 检查结果的本地缓存 ----------
//
// GitHub 那两条通道虽然不吃 API 配额，但启动静默检查 + 用户点开弹窗会连着请求两次，
// 没必要每次都打网络。成功的结果在本地存 1 小时，命中就直接用来渲染徽标与弹窗；
// 用户主动点「检查更新」时传 force=true 绕过缓存，避免点了像没反应。

const updateCacheTTL = time.Hour

type updateCacheEntry struct {
	At   int64       `json:"at"` // 写入时刻（unix 秒）
	Info *UpdateInfo `json:"info"`
}

func updateCachePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "RedisScope", "update-check.json")
}

func readUpdateCache() *updateCacheEntry {
	path := updateCachePath()
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var c updateCacheEntry
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil
	}
	if c.Info == nil {
		return nil
	}
	return &c
}

func writeUpdateCache(info *UpdateInfo) {
	path := updateCachePath()
	if path == "" || info == nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	raw, err := json.Marshal(updateCacheEntry{At: time.Now().Unix(), Info: info})
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	// 先写临时文件再改名，避免进程被杀留下半个 JSON
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

// cacheHitInfo 把缓存条目还原成可用的检查结果；过期或无效返回 nil。
// 注意 Current / HasUpdate / CanSelfUpdate 必须按当前程序重算：缓存可能来自旧版本，
// 用户手动升级后若不重算，会一直显示「有新版本」。
func cacheHitInfo(c *updateCacheEntry) *UpdateInfo {
	if c == nil || c.Info == nil {
		return nil
	}
	if time.Since(time.Unix(c.At, 0)) > updateCacheTTL {
		return nil
	}
	info := *c.Info
	info.Current = appVersion
	info.HasUpdate = compareSemver(info.Latest, appVersion) > 0
	info.CanSelfUpdate, info.SkipReason = selfUpdateSupport()
	return &info
}

func percentOf(done, total int64) int {
	if total <= 0 {
		return 0
	}
	p := int(float64(done) / float64(total) * 100)
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return p
}

func sanitizeVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "latest"
	}
	var b strings.Builder
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		return "latest"
	}
	return out
}

// compareSemver 比较两个版本号，返回 -1 / 0 / 1。
// 支持 v 前缀与 -beta.1 之类的预发布后缀（预发布视为小于正式版）。
func compareSemver(a, b string) int {
	pa, preA := splitSemver(a)
	pb, preB := splitSemver(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	// 主体相同：带预发布后缀的更小
	switch {
	case preA == "" && preB == "":
		return 0
	case preA == "" && preB != "":
		return 1
	case preA != "" && preB == "":
		return -1
	case preA == preB:
		return 0
	case preA > preB:
		return 1
	}
	return -1
}

func splitSemver(v string) ([]int, string) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	pre := ""
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	nums := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			nums = append(nums, 0)
			continue
		}
		// 只取前导数字，"3rc1" 这类按 3 处理
		end := 0
		for end < len(p) && p[end] >= '0' && p[end] <= '9' {
			end++
		}
		if end == 0 {
			nums = append(nums, 0)
			continue
		}
		n, err := strconv.Atoi(p[:end])
		if err != nil {
			nums = append(nums, 0)
			continue
		}
		nums = append(nums, n)
	}
	return nums, pre
}
