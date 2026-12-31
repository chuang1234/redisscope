# RedisScope

<p align="center">
  <img src="build/appicon.png" width="116" alt="RedisScope 图标">
</p>

<p align="center">
  <b>一个把「实例现在什么状态」和「内存到底花在哪」做透的 Redis 桌面客户端</b>
</p>

<p align="center">
  <a href="https://github.com/chuang1234/redisscope/releases/latest"><img src="https://img.shields.io/badge/Release-v0.2.0-green.svg" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License"></a>
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8.svg" alt="Go">
  <img src="https://img.shields.io/badge/React-19-61DAFB.svg" alt="React">
  <img src="https://img.shields.io/badge/Wails-v2.17-ff6e60.svg" alt="Wails">
  <img src="https://img.shields.io/badge/Platform-Windows-0078D6.svg" alt="Platform">
</p>

<p align="center">
  语言：<b>中文</b> · <a href="README.en.md">English</a>
</p>

<p align="center">
  <a href="https://github.com/chuang1234/redisscope/releases/latest">⬇ 下载 Windows 单文件版</a>
</p>

用 Wails + Go + React 编写，单文件约 17.8MB，免安装、不写注册表、不装服务，双击即用；除系统自带的 WebView2 外没有运行时依赖。

![概览](docs/screenshots/overview.png)

- **运行态一屏看完**：内存 / 键数 / 命中率 / QPS 四张指标卡 + 2 秒采样的吞吐曲线
- **内存分布可视化**：前缀热力图、大 key Top20、TTL 分布、内存构成环形图
- **键浏览不卡死**：SCAN 游标分页、大 key 走服务端游标翻页、跨全库的模式搜索、按类型过滤；string 值可在 文本 / JSON / Hex / ASCII 四种视图间切换；当前列表可导出 CSV / JSON（只导元数据，不回读值）
- **改坏了能退回去**：写操作自动留快照，记下改前的值，一键回退（含删除的键）
- **集群拓扑一眼看清**：主从角色、槽位区间、在线状态，来自实时 `CLUSTER NODES`
- **Profiler 实时命令流水**：MONITOR 订阅当前实例经过的每条命令，可暂停 / 过滤 / 自动滚动，读写命令分色；独立连接、停止即收口，排查完及时关闭
- **请求快照留痕**：命令台每次执行的输入与输出自动落盘，重启后在「请求日志」页回看，可过滤成败、复制命令；敏感命令不落盘
- **软件内直接升级**：启动后自动检查新版本，弹窗里看更新说明、带进度下载、校验后自动替换重启，不用再手动去 GitHub 拖 exe
- **对生产环境友好**：危险命令后端拦截、只读模式、默认日间主题

## 和传统图形客户端的差别

| | 传统键值浏览器（键树 + 表格） | RedisScope |
| --- | --- | --- |
| 主要视角 | 键树 + 值表格 | 运行状态 + 内存分布 + 键详情 |
| 实时指标 | 无 | 内存/键数/命中率/QPS，2 秒采样曲线 |
| 内存分析 | 无 | 前缀热力图、大 key Top20、TTL 分布、内存构成环形图 |
| 慢查询 | 无 | SLOWLOG 解析 + 耗时条 + 调阈值提示 |
| 危险命令 | 无拦截 | FLUSHALL/FLUSHDB/DEBUG/SHUTDOWN 等硬拦截 + 只读模式 |
| 大 key | 一次性拉全量，卡死 | HSCAN/SSCAN/ZSCAN 服务端游标翻页 |
| 主题 | 固定深色/浅色 | 日间（默认）/ 夜间，标题栏同步 |
| 体积 | 安装包几十 MB + GUI 框架依赖 | 单 exe 约 17.8MB + WebView2 |

## 界面

### 概览

打开就连、连上就有数据。四张指标卡分别是内存占用（带峰值参考线）、键总数（含过期数）、缓存命中率（命中/未命中）、实时 QPS（含累计命令数与客户端数）；
下面是每 2 秒采样、保留最近 2 分钟的吞吐曲线，右侧内存构成环形图直接拆出"数据 / 启动 / 客户端 / Lua 函数 / 其他开销"。

底部还有键类型分布、各数据库键数、服务信息（版本、角色、运行时长、碎片率、慢日志条数）。

### 键浏览

![键浏览](docs/screenshots/keys.png)

- `SCAN` 游标分页扫描，键名按类型上色（STR / HASH / ZSET / LIST / SET / STREAM / REJS），右侧显示剩余 TTL
- **模式搜索是全库搜索**：输入 `app:user:*` 这类具体模式后，后端会把游标一直推到扫完为止，而不是只在"已经加载出来的那 1000 条"里过滤——所以没被翻到过的键也能搜出来
  - 这一点和裸 Redis 的 `SCAN ... MATCH` 语义一致：`MATCH` 只作用于扫过的窗口，一次 `SCAN` 不等价于全库检索
  - 结果区会明确标注状态：`已扫完整库`（此时 0 结果才是真的不存在）/ `命中达上限，可能还有`（一次最多返回 5000 个）/ `大库较大，仅扫了一部分`（超 6 秒软预算先返回）
- **类型过滤**：搜索框下面一排胶囊（全部 / STRING / HASH / SET / ZSET / LIST / STREAM），可多选，点一下立刻重查
  - 过滤在服务端做：对扫描到的键批量 `TYPE`（pipeline）再筛，不是"在当前列表里过滤"，所以没见过的大 key 也能按类型捞出来
  - 浏览模式下选了类型会连续往前扫，直到凑够 500 个该类型键或扫完，不会出现"选了 hash 列表却空着"
- 点开任意键自动加载，**大 key 走服务端游标分页**：Hash 用 `HSCAN`、Set 用 `SSCAN`、ZSet 用 `ZSCAN`、List 用 `LRANGE`、Stream 用 `XRANGE`，每页 100 条，不会把 2 万字段一次拉进内存
  - Stream 的翻页游标是**消息 ID**（上一页最后一条），下一页从 `XRANGE (id +` 开始，翻到第 2 页看到的是 101 条往后，不会重复第一页；其它类型用的是数字游标
- **string 值多格式查看**：详情区顶部切换 文本 / JSON / Hex / ASCII。文本可直接编辑保存；JSON 自动缩进美化，解析失败回退原文；Hex / ASCII 从原始字节还原（不经 UTF-8 字符串往返，二进制字节不丢），只预览前 8KB 防止大键铺满
- 字段级编辑：双击直接改并回写；支持新增、删除、改 TTL、重命名键、删除键。四种结构的「改」语义不同，界面按类型给出对应提示：

  | 类型 | 双击哪里 | 动作 | 底层命令 |
  | --- | --- | --- | --- |
  | HASH | value 列 | 改字段值 | `HSET key field newValue` |
  | LIST | value 列 | 改第 N 项 | `LSET key N newValue` |
  | SET | member 或 value 列 | 换成员名（旧的删除、新的加入，同一事务） | `SREM key old` + `SADD key new` |
  | ZSET | value 列 | 改分值；成员名本身不可改 | `ZADD key newScore member` |

  ZSET 的成员名在 Redis 里就是成员标识，不像 hash 的 field 可以「改名」——它的重命名等于删一个再加一个，容易把两个成员的分数关系搞乱，所以界面上只开放改分值。SET 改成员自带一个保护：新名字已经存在时不会静默合并，会直接报错。
- 顶部一行直接给出 `大小 / TTL / 编码 / 长度`，超过阈值的键标红提示「大 key，已按页加载」
- **导出当前列表**：类型过滤行下方提供「导出 CSV / 导出 JSON」，只把已加载的键元数据（键名 / 类型 / TTL / 编码 / 大小 / 长度）落盘，不回远端取值、不会把大键整键读出来；CSV 带 UTF-8 BOM，Excel 打开中文不乱码
- **手动刷新**：列表头部「刷新全部」清空详情缓存、按当前模式重扫列表并刷新概览指标；右侧详情头部「刷新」丢弃该键缓存、回第一页重新读取。从历史页回退成功后，键浏览页会自动清缓存并重拉当前键
- 表格底部常驻翻页条（`sticky` 定位），滚动时也不会跑掉

### 分析

![分析](docs/screenshots/analysis.png)

这一页是想回答"内存被谁吃了"：

- **前缀内存热力图**：按 key 前两段聚合（`app:order` 这种），格子颜色深浅 = 该前缀平均占用，尺寸信息写在格子里，一眼看出谁在领跑
- **大 key 排行 Top 20**：按 `MEMORY USAGE` 排序，附键类型与体积
- **TTL 分布**：永久 / <1 小时 / 1–24 小时 / >1 天，四段横向长度对比
- **采样量可调**：1000 / 3000 / 8000 / 20000，采样越多越准也越慢，默认 3000，百万级键的库也能在几秒内出结果

### 慢日志

![慢日志](docs/screenshots/slowlog.png)

解析 `SLOWLOG GET`，按耗时倒序列出时间、命令、参数、耗时，耗时越长条越红。
顶部标注阈值规则（`slowlog-log-slower-than`，默认 10000 微秒），底部直接给出调阈值的命令，复制就能用。

### 命令台

![命令台](docs/screenshots/console.png)

- 输入整条命令回车执行，大小写随意；含空格的值用双引号包住
- 返回值格式化展示（含 JSON 美化），每条结果右上角显示耗时，报错行整行标红
- `↑` / `↓` 回溯历史，历史随程序落盘（`%AppData%\RedisScope\console-history.json`，上限 200 条），重启后仍在；输入框上方 chips 一键执行常用诊断命令（`INFO stats`、`DBSIZE`、`MEMORY STATS`、`SLOWLOG GET 10`、`CLIENT LIST`、`SCAN 0 COUNT 10`、`TYPE app:big:hash`）
- **输入补全**：第一个词按命令名词典前缀提示（带用途说明），第二个词起按已扫描到的键名前缀补全；`↑/↓` 选择候选、`Tab` 或 `Enter` 接受，下拉关闭后 `↑/↓` 才回溯历史
- **命令收藏**：点输入框旁的 `☆` 把当前命令存进收藏（`%AppData%\RedisScope\favorites.json`，上限 100 条），收藏 chips 一键重跑、可逐条移除；收藏与历史分开存，敏感命令同样不进收藏
- `AUTH`、`CONFIG SET` 等涉及凭据或修改访问控制的命令不写入历史；危险命令硬拦截，只读模式下所有写命令一律拒绝

> 遇到 `WRONGTYPE` 通常是命令和键类型不匹配，比如对着 Hash 敲 `GET`。先 `TYPE key` 看类型，再换对应命令：
> String `GET` / List `LRANGE key 0 -1` / Set `SMEMBERS` / ZSet `ZRANGE key 0 -1 WITHSCORES` / Stream `XRANGE key - +` / Hash `HGETALL`。
> 只是想看某个键，直接在「键浏览」里点它更省事。

### 操作历史

![操作历史](docs/screenshots/history.png)

在键浏览里改值、删字段、改 TTL、重命名、删键，或者在命令台执行写命令，都会自动记一条，**记的是操作前的状态**，所以能退回去：

- 每条记录包含：时间、连接与 DB、操作类型、键（含字段）、**修改前**、**修改后**、等价的反向命令
- 可回退的会标「可回退」，点开右侧详情就能看到完整的前后值，以及一条可以直接复制走的反向命令（例如 `SET key "旧值" EX 3600`、`HSET key field 旧值`、`PERSIST key`）
- 点「回退这次修改」立即反向执行，成功后原记录标「已回退」，同时追加一条「回退操作」记录，前后串起来能看出是谁把谁改回去的；回退成功会通知键浏览页清详情缓存、重拉当前键，并刷新概览指标
- **删除键也能回退**：删除前对小于 16KB 的键做了 `DUMP` 快照，回退时用 `RESTORE key ttl ... REPLACE` 原样还原（含剩余 TTL）；大键不整键读取，只留痕并明确告知需要手工恢复
- 回退是「按记录精确反向」，不是撤销栈：可以回退中间任意一条，不要求按顺序
- 保留最近 200 条，存在 `%AppData%\RedisScope\history.json`；可以按关键词过滤、只看可回退的、或整体清空

几条刻意的取舍：

- **值超过 64KB 就不算「可回退」**：宁可不回退，也不拿截断的值去覆盖线上数据。这类记录只留痕，并写明原因
- **列表元素删除不自动回退**：`LREM` 之后同样的值可能重复出现，无法确定该插回哪一位
- **回退前校验连接**：记录里带着 `addr` 和 `db`，当前连的不是同一个实例时按钮直接禁用，避免在错误的库上"回退"出第二次事故
- **只读模式下不能回退**：回退本身也是写操作，走同一套 `guardWrite`

### 请求日志

命令台每次执行的命令都会自动留下一条快照，输入与输出都存下来，重启后仍可回看：

- 每条带时间、连接地址 / 库、耗时、成败标记与是否写操作；左侧列表按时间倒序，点开右侧看完整输入命令与输出
- 支持按命令 / 输出 / 地址关键词过滤、「仅失败」筛选、复制命令、整体清空
- 保留最近 10000 条，单条输出超 16KB 截断；存在 `%AppData%\RedisScope\req-log.json`；`AUTH`、`CONFIG SET` 等敏感命令不落盘
- 与命令台历史（只存命令文本用于回溯）、操作历史（只记写操作用于回退）分工不同，三套记录互不影响

### 集群

解析 `CLUSTER NODES` 实时给出拓扑：

- 每个**主节点**一行，下面缩进挂着它的**从节点**；圆点绿色为在线、灰色为离线，角色用「主 / 从」徽章标出
- 主节点显示负责的**槽位区间**（如 `0-5460`），从节点标注它跟随的主节点；`flags` 保留原始标记（`slave` / `fail` / `handshake` 等）
- 单机或哨兵连接下没有分片拓扑，页面给降级提示；拓扑只做只读展示，不提供故障转移、槽位迁移或重分片操作

### Profiler

通过 `MONITOR` 实时订阅当前实例经过的命令，用于排查「谁在什么时候改了哪个键」：

- 每条命令一行，带本地接收时间、数据库、来源地址；写命令暖色、读命令蓝色，支持按命令名或参数过滤
- 支持暂停（不被新流水冲掉历史）、清空、自动滚动到底；环形缓冲上限 10000 条
- 订阅走一条独立连接，停止、断开或切换连接都会自动收口；集群下只监听直连的那个节点
- 注意：MONITOR 会把每条命令复制一份推给订阅者，高 QPS 下有额外开销，排查完请及时停止；该通道只读观察，不改数据

### 检查更新

侧栏底部显示当前版本号，点它（或点顶栏的「可更新」徽标）打开更新弹窗：

- **启动自动检查**：启动 3 秒后静默查一次 GitHub 最新 Release，有新版才在顶栏亮出 `↑ vX 可更新`，查不到不打扰
- **一小时内的结果不重复查**：成功结果存在 `%AppData%\RedisScope\update-check.json`，同一小时内反复开窗直接复用；手动点开弹窗会强制联网刷新
- **弹窗内看清再装**：展示当前版本 → 最新版本、包大小、发布时间与更新说明正文；不想升就点「关闭」
- **带进度下载**：确认后进入进度态，实时显示已下载 / 总量 / 百分比，下载中不允许关窗口，避免留下半包
- **校验后自动替换**：优先按 `sha256` 校验（其次比对大小），校验通过才继续；然后由批处理把当前 exe 改名为 `.old`、把新 exe 移到原位、拉起新进程并清理残留，程序自动重启成新版本
- **失败有兜底**：拿不到包、校验失败、目录不可写（例如装在 `Program Files`）、开发模式下运行，都会说明原因并提供「打开下载页」手动下载

更新包落在 `%AppData%\RedisScope\update\`，安装成功后自动清掉旧的 `.old` 文件。

## 主题

默认**日间模式**，右上角「☀ 日间 / ☾ 夜间」随时切换，选择存在 `localStorage`（`redisscope.theme`），下次启动沿用，Windows 标题栏跟着一起变明暗。

![夜间模式](docs/screenshots/theme-dark.png)

想绕过本地偏好强制指定（演示、录屏、截图用）：

```
set REDISSCOPE_THEME=dark && build\bin\RedisScope.exe
set REDISSCOPE_THEME=light && build\bin\RedisScope.exe
```

两套配色都在 `frontend/src/style.css` 顶部的 `:root[data-theme='light']` 与 `:root[data-theme='dark']` 里，
全站颜色走语义变量（`--bg` / `--panel` / `--text` / `--accent` / `--grid` / `--hover-bg` / `--code-bg` …），换配色只改这两段。

## 快捷键

| 组合 | 页面 |
| --- | --- |
| Ctrl+1 | 概览 |
| Ctrl+2 | 键浏览 |
| Ctrl+3 | 分析 |
| Ctrl+4 | 慢日志 |
| Ctrl+5 | 命令台 |
| Ctrl+6 | 操作历史 |
| Ctrl+7 | 请求日志 |
| Ctrl+8 | 集群 |
| Ctrl+9 | Profiler |

命令台的 `↑` / `↓` 用于回溯历史命令。

## 运行

```
build\bin\RedisScope.exe
```

- **单文件绿色版**：整个程序只有 `RedisScope.exe` 一个文件，复制到任何目录都能跑，不写注册表、不装服务
- 唯一依赖是 **WebView2 Runtime**（Win10 1803+ / Win11 自带；老系统装一次 Evergreen 运行时即可）
- 首次启动自动连最近使用过的连接（没有记录时回落到 `127.0.0.1:6379`），连不上会弹连接框
- 连接信息保存在 `%AppData%\RedisScope\connections.json`，每次连上一个地址都会自动存下来；**这个文件不跟着 exe 走**，拷给别人的是干净配置。文件里的密码是 DPAPI 密文（`dpapi:` 前缀），不是明文
- 「切换连接」弹窗里列出所有保存过的连接，**点一行就切过去**，不用再填地址和密码；地址不同的新连接是新增记录，不会覆盖旧的（最近用的排最前）
- 切换成功后会提示并重置各页面数据，键列表、分析结果、慢日志都按新实例重新加载
- 左下角连接卡片里的「已连接 m:ss」是**本次会话的连接时长**，每秒走一格（超过 1 小时变 `h:mm:ss`），鼠标悬停可看连接建立的具体时刻；后端返回的是连接时间戳 `sinceMs`，前端用本地时间差计算，所以休眠唤醒、最小化节流后回来会自动校正，不会漂
- 指定启动页（演示 / 自动化截图用，可选 `dash` / `keys` / `analysis` / `slow` / `console` / `history` / `reqlog` / `cluster` / `profiler`）：

```
set REDISSCOPE_PAGE=analysis && build\bin\RedisScope.exe
```

- 指定分析页默认采样量（100–20000，默认 3000；调大能扫更多键，代价是分析更慢）：

```
set REDISSCOPE_SAMPLE=20000 && build\bin\RedisScope.exe
```

> 采样数停在 5001 之类的整数不是 bug：那说明这个入口能看见的键就这么多（键浏览会显示「已扫描完」）。
> 分析页扫完时会给出提示条，区分「其余分片地址不可达」和「入口只暴露 1 个节点」两种情况。

- 键浏览页一打开就带着搜索词（演示 / 自动化截图用）：

```
set REDISSCOPE_PAGE=keys && set REDISSCOPE_PATTERN=app:order:* && build\bin\RedisScope.exe
```

- 键浏览页默认带上类型过滤（逗号分隔，可多个）：

```
set REDISSCOPE_PAGE=keys && set REDISSCOPE_TYPES=hash,zset && build\bin\RedisScope.exe
```

## 图标

图标是脚本画出来的，不依赖任何设计工具，改完重跑即可：

```
python build\make_icon.py
```

- 造型：红色圆角方块（`#ff6e60` → `#b02822` 对角渐变）+ 白色 R + 底部三根递增数据柱，分别对应「Redis」与「指标可视化」两件事
- 2048px 超采样绘制再缩到 1024px，圆角边缘干净；渐变带轻微抖动，避免大面积纯色出现色带
- 一次生成全部产物：

| 产物 | 用途 |
| --- | --- |
| `build/appicon.png`（1024） | 源图标，也是 README 顶部的品牌图 |
| `build/windows/icon.ico`（16/20/24/32/40/48/64/96/128/256） | exe 文件图标 + 窗口/任务栏图标 |
| `frontend/public/icon.png`（512） | 侧边栏品牌标记、网页 favicon |
| `build/icon-preview-light.png` / `icon-preview-dark.png` | 深浅两种底色下的预览，用来检查小尺寸可读性 |

16px 下 R 与柱子依然能分辨，这也是柱状收在 R 下方而不是并排的原因。

## 从源码构建

```
cd redisscope
wails build
```

注意别加 `-s`，那个参数会跳过前端构建，改了 React / CSS 也不会生效。

依赖：Go 1.26+、Node 22+、Wails CLI v2.17+。

版本号写在 `update.go` 的 `var appVersion`，也可以在构建时注入，避免每次改代码：

```
wails build -ldflags "-X main.appVersion=0.3.1"
```

### 平台支持

- **Windows（已验证并发布）**：产物 `build/bin/RedisScope.exe`，依赖系统自带的 WebView2 Runtime。
- **macOS / Linux（源码可构建，暂未发布产物）**：Wails 框架本身支持这两个平台。macOS 需要 Xcode 命令行工具；Linux 需要 WebKitGTK 开发库（如 Debian/Ubuntu 的 `libwebkit2gtk-4.1-dev` 及 `pkg-config`、`libgtk-3-dev` 等）。在对应系统装好依赖后执行 `wails build` 即可。
- **非 Windows 的密码加密为占位实现**：连接密码在 Windows 走 DPAPI 加密落盘；`secrets_other.go` 在非 Windows 下是明文透传占位，跨端使用前需要自行替换为系统钥匙串 / Secret Service 方案。

历史与回退这块有端到端测试，跑之前先起一个可写的本地 Redis（`127.0.0.1:6379`），不可达会自动跳过：

```
go test -run TestHistory -v ./...
```

覆盖：改值回退、新建键回退后消失、删键 `RESTORE` 还原、TTL 回退、命令台 `SET` 回退、连接不一致时拒绝回退。

## 实现要点

**技术栈**：Wails v2.17.1 外壳 + Go 1.26 后端 + React 19 / Vite 前端 + go-redis v9。前端不走 wailsjs 生成物，统一 `window.go.main.App.<Method>` 调用，换生成器版本不会炸。

**几个踩过的坑，记下来免得重犯：**

- `wails build -s` 只重编 Go 不重建前端，改样式后看到旧界面会误判"CSS 没生效"，一律用完整 `wails build`
- 慢日志原本用 go-redis 的 `SlowLogGet` 类型化解码，在 RESP3 下对嵌套数组字段判断有偏差，报 `can't parse array/set/push reply: ":5"`。改成 `Do("SLOWLOG","GET",n)` 拿原始 `[]interface{}` 自己解析，稳
- 窗口尺寸在 150% DPI 下会被放大，1500×940 换成物理像素 2250×1410 超出 2560×1600 屏幕，底栏被裁。默认改成 1120×668（Min 960×600），四周留白刚好
- 日间主题下容易踩的对比度问题：环形图中心数值、导航选中态、chip 选中态原先是纯白字，浅底上直接消失；热力图深红格子上的黑字也改成了按亮度自动转白
- 快照必须在写之前取：`SET` 之后再 `GET` 拿到的已经是新值。所有写方法统一成「先快照 → 再执行 → 成功后记录」，失败不记，避免历史里出现没发生过的操作
- 历史里不能存截断值：一开始想节省空间只存前 2KB，回退时会把半截 JSON 写回去。改成「超过 64KB 就判定不可回退」，只留痕不写入

**架构分工**：`app.go` 管连接生命周期、心跳探活、在途请求取消、INFO 解析、指标采样与配置持久化；`keys.go` 管键操作、采样分析、慢日志和命令分词；`history.go` 管操作快照、历史落盘与回退执行；`console.go` 管命令台历史的读取与落盘；`reqlog.go` 管命令台请求快照（输入 / 输出）的读取与落盘；`favorites.go` 管命令收藏的读写；`export.go` 管键列表导出 CSV / JSON；`topology.go` 管集群拓扑解析；`secrets_windows.go` 管连接密码的 DPAPI 加解密；前端 `ui.tsx` 里的 Sparkline / LineChart / Donut / Bars / HeatTiles 全是手写 SVG，没引图表库——体积小、颜色能直接吃 CSS 变量。

## 安全设计

- 命令级拦截：`FLUSHALL`、`FLUSHDB`、`DEBUG`、`SHUTDOWN`、`MONITOR`、`SWAPDB` 在后端就被拒绝，不发给服务端
- 只读模式：右上角「可写模式」关掉后，`SET`/`DEL`/`HSET`/`EXPIRE` 等写命令全部拒绝，回退操作同样被拦；切换只读标志不重建连接、不重连，`guardWrite` 每次写操作实时读取
- 大 key 永不整键读取：一律服务端游标分页，避免一条命令把生产实例内存打满
- 操作历史只存「够回退的局部」：值上限 64KB、单键 DUMP 上限 16KB、快照总量上限 2MB，历史文件不会因此变成一份数据库副本；密码从不写入历史
- 连接密码 DPAPI 加密落盘：`connections.json` 里的密码用当前 Windows 用户凭据加密（`dpapi:` 前缀 + base64），不存明文；旧明文记录首次保存时自动迁移。解密绑定当前用户与本机，换机/换用户后解不开会降级为空密码，不会把密文当密码发去 `AUTH`
- 命令台历史只留命令文本：`AUTH`、`CONFIG SET` 等涉及凭据或修改访问控制的命令不落盘，也不存任何返回值
- 请求快照单独存输入与输出：只记命令台手动执行的命令，后台自动请求不入快照；输出超 16KB 截断，避免大 `GET` 把快照文件撑成数据库副本，敏感命令同样不落盘
- 回退自带连接校验与写权限校验，且每条回退都会再留一条记录，不会出现"悄悄改回去"

## 性能

远端实例（尤其是跨机房或集群）最容易踩的坑是「一条命令一次往返」，这一版针对性做了几件事：

- **概览轮询不再逐键查类型**：原来每 2 秒要串行发 2000 次 `TYPE`，现在改成批量 `SCAN` + pipeline，采样降到 500 个键，并缓存 60 秒；`MEMORY STATS`、`SLOWLOG LEN` 同样做 30 秒缓存，2 秒轮询只剩 `INFO` + `DBSIZE`
- **轮询按页面降频**：停在概览页 2 秒一轮；切到键浏览 / 分析 / 慢日志 / 命令台 / 历史页时降到 12 秒，避免后台一直打 `INFO` 轮询。后端另有心跳探活：每 10 秒 `PING` 一次，连续 2 次失败才判定掉线（一次慢查询不误判），关闭客户端并通过 `conn.lost` 事件通知前端，前端进入断开态等待手动重连
- **集群感知扫描**：连的是集群时，`SCAN` 会逐个 master 遍历，游标里带节点序号，点「继续加载」能把整个集群扫完，而不是只看连上的那个节点；集群总键数按各 master 累加
- **分析采样分块并发**：3000 个键拆成 30 个批次、每批 300 条命令，8 个并发跑，替代原来一次性 9000 条命令的单管道；超时也从 20 秒放宽到 120 秒，百万级实例不再卡在「正在采样键空间」
- **批量取元数据**：`TYPE` / `TTL` / `OBJECT ENCODING` / `MEMORY USAGE` 合并成一次 pipeline，打开一个键从 4 次往返降到 1 次
- **在途扫描/分析可取消**：重复发起、切换实例或断开连接时，上一个长请求的 ctx 被取消，并发批次尽快退出，不再继续往远端打命令；短读写命令仍走独立超时，不受影响

界面侧：

- **切页不重载**：五个页面常驻，切换只是隐藏，已加载的键列表、滚动位置、命令台历史、分析结果都保留（首次可见才挂载，不会启动就发重请求）
- **虚拟滚动**：键列表只渲染视口附近的行，几千条也不掉帧
- **首屏预取 1000 条**：一次拉两批，不用点十几次「继续加载」；每批 500 条
- **键详情缓存**：看过的键点回去秒开，不再重复请求
  - 缓存会在这些时刻失效：改字段值 / 新增 / 删除字段、重命名键、删除键、切换连接（页面整体重建）、命令台执行了写命令
  - 命令台那一条靠后端在 `CmdResult.wrote` 上标注「这条命令是否真的改了数据」，读命令不会无谓清空缓存
- **连点不串行、不串数据**：键详情请求带自增序号，快速连点多个键时，先发后到的旧响应会被丢弃，不会出现「选中的是 B，显示的是 A」

## 已知边界

- 单活动连接：同一时刻只连一个实例，多连接面板能切换但不能并行
- 集群拓扑为只读展示：只解析 `CLUSTER NODES` 呈现角色 / 槽位 / 在线状态，不做故障转移、槽位迁移或重分片；哨兵模式下不呈现主从拓扑
- 操作历史只保留最近 200 条；超过 64KB 的值、超过 16KB 的键不提供自动回退（只留痕）
- 请求快照只保留最近 10000 条，单条输出超 16KB 截断；仅记录命令台手动执行的命令，后台自动请求不入快照
- 复杂写命令（`INCR`、`LPUSH`、多字段 `HSET`、`EVAL` 等）只记录不提供一键回退，需要按记录里的反向命令手工处理
- 没有 RDB 离线分析、审计日志导出
- Profiler（MONITOR）在集群下只监听直连的那个节点，不逐节点订阅；不做命令耗时聚合与慢命令统计
- 键列表是 `SCAN` 采样结果，不是全量快照（键极多时以扫描到的为准）
- ZSET 成员名不支持在界面上重命名（只改分值）；LIST 只支持改已有项，不支持在中间插入
- 密码 DPAPI 密文绑定当前 Windows 用户与本机：拷贝配置文件到别的用户/机器后密码解不开，会降级为空密码，需要重新填写
- 在途长请求目前只在「重复发起 / 切换实例 / 断开连接」时自动取消，页面上没有独立的「取消」按钮
- 应用内更新只在 Windows 上做自替换；非 Windows 平台（或装在 `Program Files` 这类不可写目录、`wails dev` 开发模式）自动降级为「打开下载页」手动更新
- 检查更新的版本号判断优先走 `releases/latest` 网页跳转（不消耗 GitHub API 配额），因此在国内网络与共享出口 IP 下依然可用；更新说明与 `sha256` 优先读随 Release 上传的 `latest.json`，其次是 GitHub API，两者都取不到时仍可下载，只是没有说明正文与摘要校验

## 目录

```
redisscope/
├── main.go              窗口与启动（1120×668，日间背景）
├── app.go               连接管理、心跳探活、概览指标、INFO 解析、持久化、主题同步
├── keys.go              键操作、采样分析、慢日志、命令台与分词
├── history.go           操作历史：写前快照、持久化、反向回退
├── console.go           命令台历史落盘：敏感命令过滤、去重置顶、上限 200 条
├── reqlog.go            请求快照：命令台输入 / 输出留痕，独立落盘，上限 10000 条、输出截断 16KB
├── favorites.go         命令收藏：读取 / 新增 / 移除，独立落盘，上限 100 条
├── export.go            键列表导出 CSV / JSON：保存对话框落盘，只导元数据
├── topology.go          集群拓扑：解析 CLUSTER NODES，主从角色 / 槽位 / 在线状态
├── profiler.go          MONITOR 实时监听：裸 TCP 订阅、命令行解析、事件推送与收口
├── update.go            应用内更新：三级回退查版本、流式下载 + 校验、进度事件、自替换入口
├── update_windows.go    Windows 自替换：生成批处理（改名 → 覆盖 → 拉起 → 清理）并无窗口启动
├── update_other.go      非 Windows 占位：提示手动替换
├── update_test.go       版本比较 / 百分比 / 文件名清洗 / 联网实测（REDISSCOPE_LIVE=1）
├── secrets_windows.go   连接密码 DPAPI 加解密（crypt32，绑定当前用户本机）
├── secrets_other.go     非 Windows 编译占位（明文透传）
├── secrets_test.go      DPAPI 加解密往返与旧明文兼容测试
├── history_test.go      历史与回退的端到端测试（需要本地 Redis）
├── reqlog_test.go       请求快照落盘：记录 / 敏感过滤 / 截断 / 上限 / 清空（纯本地）
├── frontend/src/
│   ├── App.tsx          外壳、导航、连接弹窗、主题切换、断线事件与轮询降频
│   ├── UpdateModal.tsx  更新弹窗：检查 / 说明 / 进度 / 重启安装四态，进度态不可关闭
│   ├── ErrorBoundary.tsx 全局错误边界：任一页面渲染异常时兜底，不整窗白屏
│   ├── api.ts           绑定调用封装
│   ├── ui.tsx           SVG 图表（Sparkline / LineChart / Donut / Bars / HeatTiles）
│   ├── style.css        主题变量与全站样式
│   └── pages/           Dashboard / KeyBrowser / Analysis / SlowLog / Console / History / RequestLog / Topology / Profiler
├── docs/screenshots/    本文档所用截图
├── build/
│   ├── make_icon.py     图标生成脚本（Pillow）
│   ├── appicon.png      1024 源图标
│   └── windows/icon.ico exe / 任务栏图标
└── build/bin/RedisScope.exe
```