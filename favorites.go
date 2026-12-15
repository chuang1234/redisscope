package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// 命令收藏：用户主动存下来的常用命令，和命令台历史分开落盘。
// 历史是"敲过什么"，收藏是"常敲什么"；敏感命令同样不进收藏，避免落凭据。
const favoriteMax = 100

func (a *App) favoritePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	dir = filepath.Join(dir, "RedisScope")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "favorites.json")
}

// FavoriteCommands 返回收藏列表（最新在前、去重）。读不到返回空列表。
func (a *App) FavoriteCommands() []string {
	buf, err := os.ReadFile(a.favoritePath())
	if err != nil {
		return []string{}
	}
	var list []string
	if json.Unmarshal(buf, &list) != nil {
		return []string{}
	}
	if list == nil {
		list = []string{}
	}
	return list
}

// AddFavorite 收藏一条命令。敏感命令跳过；新命令置顶、去重，超上限截断。
// 返回更新后的完整列表，前端据此刷新 chips。
func (a *App) AddFavorite(line string) ([]string, error) {
	line = strings.TrimSpace(line)
	if line == "" || isSensitiveConsoleCommand(line) {
		return a.FavoriteCommands(), nil
	}
	list := a.FavoriteCommands()
	out := make([]string, 0, len(list)+1)
	out = append(out, line)
	for _, x := range list {
		if x != line {
			out = append(out, x)
		}
	}
	if len(out) > favoriteMax {
		out = out[:favoriteMax]
	}
	buf, _ := json.MarshalIndent(out, "", "  ")
	if err := os.WriteFile(a.favoritePath(), buf, 0o600); err != nil {
		return out, err
	}
	return out, nil
}

// RemoveFavorite 移除一条收藏，返回更新后的列表。
func (a *App) RemoveFavorite(line string) ([]string, error) {
	list := a.FavoriteCommands()
	out := make([]string, 0, len(list))
	for _, x := range list {
		if x != line {
			out = append(out, x)
		}
	}
	buf, _ := json.MarshalIndent(out, "", "  ")
	if err := os.WriteFile(a.favoritePath(), buf, 0o600); err != nil {
		return out, err
	}
	return out, nil
}
