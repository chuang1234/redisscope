package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ExportKeys 把当前已加载的键元数据导出为 CSV 或 JSON，弹保存对话框落盘。
// 列表缓存里只有键名/类型/TTL，导出前批量补采编码、占用字节与长度；
// 只发元数据命令（OBJECT ENCODING / MEMORY USAGE / 类型长度），不整键读值。
func (a *App) ExportKeys(keys []KeyMeta, format string) (string, error) {
	if len(keys) == 0 {
		return "", errors.New("当前没有可导出的键")
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format != "csv" && format != "json" {
		format = "csv"
	}

	a.mu.Lock()
	rdb := a.rdb
	a.mu.Unlock()
	if rdb == nil {
		return "", errors.New("尚未连接")
	}
	ctx, cancel := a.trackCancel(60 * time.Second)
	defer cancel()
	keys = fetchMetaFull(ctx, rdb, keys, 6)

	var content, ext string
	if format == "json" {
		buf, err := json.MarshalIndent(keys, "", "  ")
		if err != nil {
			return "", err
		}
		content, ext = string(buf), "json"
	} else {
		var sb strings.Builder
		w := csv.NewWriter(&sb)
		_ = w.Write([]string{"key", "type", "ttl", "encoding", "size", "length"})
		for _, k := range keys {
			_ = w.Write([]string{
				k.Key, k.Type, fmt.Sprint(k.TTL), k.Encoding,
				fmt.Sprint(k.Size), fmt.Sprint(k.Len),
			})
		}
		w.Flush()
		// UTF-8 BOM：Excel 直接打开中文键名不乱码
		content, ext = "\ufeff"+sb.String(), "csv"
	}

	stamp := time.Now().Format("20060102-150405")
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出键列表",
		DefaultFilename: fmt.Sprintf("redisscope-keys-%s.%s", stamp, ext),
		Filters: []runtime.FileFilter{
			{DisplayName: strings.ToUpper(ext) + " 文件", Pattern: "*." + ext},
		},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", errors.New("已取消保存")
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", err
	}
	return path, nil
}
