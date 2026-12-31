# RedisScope 代码导读

这份文档的目标是：你打开任意一个文件时，知道它在整体里负责什么、为什这么写、改东西该动哪。

不按文件顺序讲，按「一个请求怎么流过系统」讲。读完你应该能自己回答：为什么采样上不去、为什么改完值没生效、为什么集群只看到 5000 个键。

---

## 1. 规模与文件地图

| 层 | 文件 | 行数 | 职责 | 什么时候会翻它 |
|---|---|---|---|---|
| 入口 | `main.go` | 41 | 窗口参数、资源嵌入、绑定 App | 改标题/尺寸/图标 |
| 连接与概览 | `app.go` | 1059 | 连接探测、集群适配、心跳探活、在途请求取消、INFO 解析、连配置持久化、MONITOR 会话收口 | 概览页数字不对、连接连不上、掉线事件、取消不生效 |
| 键与命令 | `keys.go` | 1338 | SCAN/搜索/详情/写入/分析/慢日志/命令台/key 补全/导出补采元数据 | 键浏览、分析页、命令台、导出 |
| 实时监听 | `profiler.go` | 234 | 裸 TCP MONITOR 订阅（AUTH/SELECT/握手）、命令行解析、事件推送、停止/断开收口 | Profiler 收不到命令、会话泄漏、停止不掉 |
| 操作历史 | `history.go` | 841 | 快照、记录、回退 | 回退不生效、历史没记录 |
| 命令历史 | `console.go` | 81 | 命令台历史读取、落盘、敏感命令过滤 | 命令历史丢了、敏感命令想放行 |
| 请求快照 | `reqlog.go` | 180 | 命令台输入/输出留痕，独立落盘，上限 10000 条、输出截断 16KB、敏感命令过滤 | 快照没记录、输出截断/上限想调整 |
| 应用内更新 | `update.go` | 631 | 三级回退查版本（跳转 → latest.json → API）、semver 比较、流式下载 + sha256/大小校验、进度事件、自替换入口 | 检查不到新版本、进度不动、更新包校验失败 |
| 自替换（Win） | `update_windows.go` | 80 | 生成改名 → 覆盖 → 拉起 → 清理的批处理，并以无窗口方式启动 | 更新后没重启、覆盖失败、残留 .old |
| 自替换占位 | `update_other.go` | 14 | 非 Windows 提示手动替换 | 其它平台编译 |
| 命令收藏 | `favorites.go` | 79 | 收藏读取/新增/移除，独立落盘，上限 100 条 | 收藏丢了、收藏想放行 |
| 键导出 | `export.go` | 77 | 列表导出 CSV/JSON，保存对话框落盘；导出前补采编码/大小/长度 | 导出格式、文件名、编码、补采口径 |
| 集群拓扑 | `topology.go` | 85 | 解析 `CLUSTER NODES`，主从角色/槽位/在线状态 | 拓扑节点不对、单机降级 |
| 密码加解密 | `secrets_windows.go` | 115 | DPAPI（crypt32）加解密、密文前缀、旧明文兼容 | 密码落盘明文、解密失败 |
| 密码占位 | `secrets_other.go` | 11 | 非 Windows 编译占位，明文透传 | 其它平台编译 |
| 测试 | `history_test.go` / `secrets_test.go` / `profiler_test.go` / `profiler_monitor_test.go` / `reqlog_test.go` / `update_test.go` | 344 / 27 / 71 / 63 / 86 / 115 | 历史回退 13 例 + DPAPI 往返 + MONITOR 行解析 + 裸订阅真连收命令 + 快照落盘纯本地用例 + 版本比较/百分比/文件名清洗（另有两个需 `REDISSCOPE_LIVE=1` 的联网用例）；历史/订阅用例真连本地 Redis | 改写入/加密/解析/快照/更新逻辑后先跑它 |
| 前端外壳 | `App.tsx` | 599 | 路由、主题、轮询、连接管理、断线事件、错误边界挂载、只读免重连、写操作/回退后刷新通知、启动静默查更新 | 加页面、改轮询节奏、改掉线表现 |
| 前端 API | `api.ts` | 109 | 把 Go 方法包成类型化函数；事件监听封装 | 加一个后端调用 |
| 前端类型 | `types.ts` | 260 | Go 结构体的镜像 | 改了 Go 字段就要改它 |
| 更新弹窗 | `UpdateModal.tsx` | 252 | 检查/说明/进度/重启四态弹窗，进度态不可关闭 | 改更新交互、文案、进度表现 |
| 错误边界 | `ErrorBoundary.tsx` | 54 | class 组件，接住页面渲染异常，兜底白屏 | 加全局兜底、改错误页文案 |
| 通用组件 | `ui.tsx` | 377 | 卡片、折线、环形、热力块、图标 | 调整图表外观 |
| 键浏览 | `pages/KeyBrowser.tsx` | 1031 | 全项目最复杂的页面 | 大 Key、编辑、多格式值视图、分页、导出、刷新 |
| 其余页面 | `Dashboard/Analysis/SlowLog/Console/History/Topology/Profiler.tsx` | 135/204/100/404/320/113/167 | 各自独立，靠 api 取数；Profiler 走事件推送 | 单独看即可 |
| 样式 | `style.css` | 1712 | 两套主题变量 + 全部布局 | 调间距、配色 |

Go 侧文件都属 `package main`，没有内部分层目录——这是刻意的：界面只有六个，抽象成 service/repository 只会让追踪一次调用多跳三层。

---

## 2. 启动链路：双击 exe 之后发生了什么

`main.go` 只做五件事：

```go
//go:embed all:frontend/dist   // 把前端构建产物打进二进制
var assets embed.FS

app := NewApp()
wails.Run(&options.App{
    OnStartup: app.startup, OnShutdown: app.shutdown,
    Bind: []interface{}{app},                  // 把 *App 的方法暴露给 JS
    AssetServer: &assetserver.Options{Assets: assets},
})
```

`all:` 前缀不能省。默认的 `frontend/dist` 会跳过以 `.` 和 `_` 开头的文件，Vite 产物里没有这类文件，但加上 `all:` 后规则统一、不会因为某天多出一个 `.well-known` 目录而静默丢文件。

`Bind` 里的 `app` 是 `*App`。Wails 用反射扫它的方法集，只收**导出方法**（大写开头），路径按「包名.类型名.方法名」拼成 `main.App.Connect` 这样的字符串，塞进 `window.go` 对象树。所以：

- 方法名小写 → 前端看不到
- 接收者不是 `*App`（比如写成普通函数）→ 不会被绑定
- 改完 Go 方法必须 `wails build` 或 `wails dev` 重新生成 `frontend/wailsjs/go/main/App.js`，否则 TS 侧还是旧的签名

`startup(ctx)` 拿到的是 Wails 的上下文，后面所有需要「跟窗口打交道」的地方（弹框、设标题栏主题）都要它。`shutdown` 只做一件事：关连接池。

启动后 React 挂载，`App.init()` 会：

1. `ListConnections()` 读 `%APPDATA%\RedisScope\connections.json`
2. **取列表第一个**（不是弹窗让用户选）去 `Connect()` ——「最近使用的排最前」这个排序规则就是为这一步服务的
3. 失败才弹连接框

---

## 3. 前后端通信：一次调用的完整路径

前端不直接发 HTTP，走的是 Wails 的绑定通道：

```ts
// api.ts
function call<T>(method: string, ...args: unknown[]): Promise<T> {
  const app = window.go?.main?.App
  if (!app || typeof app[method] !== 'function') {
    return Promise.reject(new Error('Wails 运行时未就绪'))
  }
  return app[method](...args) as Promise<T>
}
```

底下是：`window.go.main.App.KeyDetail(...)` → 序列化成 JSON 消息 postMessage 给 Go → Go 侧按方法名查表 → 用 `reflect` 把每个参数按形参类型 Unmarshal → 调方法 → 两个返回值时第二个断言成 `error`，非 nil 就变成 JS 侧的 reject。

三个由此而来的约定：

- **参数只能是 JSON 能表达的类型**。`[]byte`、`time.Time` 都会出问题，所以 `KeyDetail` 的游标统一用 `string` 传，不用 `uint64`（集群游标是拼出来的，见第 6 节）。
- **错误靠返回 `error`，不要 panic**。panic 在 Go 协程里会杀掉整个进程，用户看到的是窗口直接没了。
- **大对象会被完整序列化**。`KeyDetail` 一页 100 条、`SearchKeys` 一次 5000 条，都是在控制这个体积。

`frontend/wailsjs/` 整个目录是生成物，不要手改。它被**特意保留在 git 里**（`.gitignore` 有注释说明），目的是让 IDE 有类型提示；但内容仍然由构建时的 Go 方法集决定，所以手工改它没有意义。

---

## 4. 后端第一层：连接

`Connect(cfg)` 是这个项目最有信息量的函数之一，它处理的是「我不知道对面是什么」：

```
probe := redis.NewClient(单机配置)
probe.Ping()                        // 隧道/密码错误在这里暴露
  └─ CLUSTER INFO 返回 cluster_enabled:1 ?
       ├─ 是 → NewClusterClient(同一个地址) → cc.Ping() 成功才替换
       │        └─ 失败 → 关闭 cc，保留单机客户端
       └─ 否 → 保持单机客户端
```

为什么要「先单机再集群」：集群客户端启动时会向节点要拓扑（`CLUSTER SLOTS`），如果对面是代理、只暴露一个节点、或者其余分片地址在当前网络不可达，`NewClusterClient` 会直接卡到超时。先用单机握手，能连上再说，比一上来就按集群连成功率高。

`Ping` 失败但集群成功的情况也有：某些代理对 `PING` 的处理和真实节点不一样。代码里是先 Ping 单机再试集群，理由是「绝大多数场景是单机或可直连集群」。

`readonly` 不在连接层生效，而是在写函数的入口 `guardWrite()` 里查 `a.cfg.ReadOnly`。后端 `SetReadonly(bool)` 只翻转内存里的 `a.cfg.ReadOnly` 并持久化到连接记录，**不重建连接池、不重连**；`guardWrite` 每次写操作实时读这个标志，翻转后立即生效。前端 `toggleReadonly` 调 `SetReadonly` 后同步本地 `cfg` 与 `conn` 显示，不再走 `doConnect`。

**连接持久化有个细节值得记**：`saveConnLocked` 的匹配顺序是「同 ID 且同地址」→「同地址」→ 新建。如果只按地址匹配，从 A 切到 B 时 A 的记录会被 B 顶掉，列表永远只剩一条。这个 bug 修过，注释也留在代码里了。

### 4.1 心跳探活与断线事件

`Connect` 成功后 `startHeartbeat()`；`Disconnect` 和 `shutdown` 都先 `stopHeartbeat()`。心跳 goroutine 每 10 秒 tick 一次，用 5 秒独立超时 context 调 `rdbPing`：

- `rdbPing` 加锁取当前 `rdb` 快照后立刻放锁，再 `Ping(ctx)`，**心跳不持有 `mu`**，不会和业务调用互相阻塞；周期内 `Connect/Disconnect` 换掉客户端，下一次心跳取到的就是新快照。
- 失败计数：**连续 2 次**才判定失联，一次慢查询或网络抖动不误判。
- 判定失联后：加锁关闭客户端、置 `rdb = nil`，再 `runtime.EventsEmit(a.ctx, "conn.lost", 错误信息)` 推给前端，goroutine 退出。
- `stopHeartbeat` 幂等（通道关闭后置 nil）；重连前先停旧心跳再启新的，避免两个 ticker 并存。

前端收到 `conn.lost` 只置 `connected: false`，**不自动重连**——对着死连接反复打只会加重远端负担。断开态保留上次配置（`cfg`），界面提供「重连上次实例」按钮，由用户决定何时再连。

注意：Wails v2 的 `EventsEmit` **没有返回值**，不要写成 `_ = runtime.EventsEmit(...)`，否则编译报 "no value used as value"。

### 4.2 在途长请求取消

扫描 / 分析这类重操作可能跑几十秒，需要在「重复发起、切换实例、断开连接」时尽快收口，而不是等超时：

- `App.reqCancel` 存当前在途长请求的 `CancelFunc`。`trackCancel(timeout)` 派生带超时上下文：存入新句柄前**先取消上一个**，所以重复发起时旧 goroutine 立刻收到取消信号。`ScanKeys` / `SearchKeys` / `Analyze` 走这里；短读写命令仍用 `opCtx`，两套互不影响。
- `CancelActive()` 是导出方法，供前端主动取消；`Disconnect` / `shutdown` 已持有 `mu`，走内部 `cancelLocked()` 直接取句柄取消（不能调 `CancelActive`，那会二次抢 `mu` 自死锁）。
- `fetchMetaSized` 的 worker 取到批次后、主循环投递批次前都检查 `ctx.Err()`，被取消就退出，不再继续往远端发命令。
- 前端：`doConnect` 开头与 `conn.lost` 回调里调 `api.cancelActive()`；后端 `trackCancel` 在新请求开始时已自动取消上一个，切页离开不强制取消（保留隐藏页已拿到的结果）。

### 4.3 连接密码的 DPAPI 落盘

`connections.json` 不能存明文密码，加密在序列化到文件这一层做，内存里的 `a.cfg.Password` 仍是明文（go-redis 连接所需）：

- `secrets_windows.go` 直接 syscall `crypt32.dll` 的 `CryptProtectData` / `CryptUnprotectData`（注意：DPAPI 在 **crypt32** 而不是 advapi32，后者只有旧 CryptoAPI 接口）。密文格式 `dpapi:` 前缀 + base64。
- 一个踩过的坑：DPAPI 返回的缓冲是 `LocalAlloc` 持有，`defer LocalFree` 之前必须把数据 `copy` 进 Go 切片；直接返回 `unsafe.Slice` 会拿到悬垂指针，解密时报 `ERROR_INVALID_DATA`。
- 写盘：`saveConnLocked` 落盘前加密每条非空密码；读盘：`loadConnLocked` 逐条解密，无前缀视为旧版明文原样保留（兼容迁移，下次保存时加密）；解密失败（换用户/换机器、密文损坏）降级为空密码，**不把密文当密码发去 AUTH**。
- `secrets_other.go` 是 `!windows` 占位，明文透传，只保证其它平台能编译；`secrets_test.go` 覆盖加解密往返、密文前缀、旧明文兼容。
- DPAPI 绑定当前 Windows 用户与本机：配置文件拷到别的用户/机器后解不开，需重新填写。

---

## 5. 后端第二层：读

### 5.1 SCAN 为什么需要包装

原始 `SCAN` 是「推一批游标返回一批键」，它有三个坑，`scanWith` 全部接住：

- 单机游标是 `uint64`，集群要扫多个 master，游标得同时记住「第几个节点」和「节点内游标」。编码方式是把节点序号放高 8 位：`节点序号 << 56 | 节点内游标`，序列化成 `"2:8192"` 这样的字符串传给前端。前端只当不透明令牌原样回传。
- 集群下一个节点的游标扫完后要自动跳到下一个节点，否则「继续加载」永远停在第一个分片——这就是「集群只看到 5000 个键」的根因之一。
- 节点出错要能容错：`resetMasters()` 清掉拓扑缓存，本次已拿到的键照常返回，别整页失败。

### 5.2 `ScanKeys` 与 `SearchKeys` 是两种语义

这是最容易被误解的地方，两个函数长得像但目的完全不同：

- `ScanKeys(pattern, cursor, count, types)` —— **翻页浏览**。推一次游标，返回这一小段里的键。带类型过滤时会往前多扫几轮凑够 `count`（最多 3 秒），否则「选了 hash 结果列表空空」。
- `SearchKeys(pattern, limit, types)` —— **全库搜索**。从游标 0 一路推到扫完或命中达到 `limit`（默认上限 5000），带 6 秒软预算。它的返回值里 `exhausted` 表示「整个键空间真的扫完了」，只有它为 true 才能对用户说「这个 key 不存在」。

前端用一条规则切换两者：

```ts
const isSearchPattern = (p: string) => p.trim() !== '' && p.trim() !== '*'
```

输入 `*` 或留空 = 浏览；输入 `user:*` = 搜索。

这个区分是修 bug 修出来的：如果把搜索做成「在当前已加载的列表里 filter」，那么没加载出来的键永远搜不到，用户会看到「key 明明存在却查不到」。

### 5.3 详情：一次往返拿四样东西

```go
pipe := rdb.Pipeline()
typeCmd := pipe.Type(ctx, key)
encCmd  := pipe.ObjectEncoding(ctx, key)
sizeCmd := pipe.MemoryUsage(ctx, key, 0)
ttlCmd  := pipe.TTL(ctx, key)
pipe.Exec(ctx)
```

四个命令一条 pipeline，省三次往返。然后按类型走不同分支取一页数据：

| 类型 | 分页命令 | 游标语义 | 每行的 field / value |
|---|---|---|---|
| string | `STRLEN` + `GET`/`GETRANGE` | 无（超 256KB 截断） | 整值 |
| hash | `HLEN` + `HSCAN` | 数字游标 | 字段名 / 字段值 |
| set | `SCARD` + `SSCAN` | 数字游标 | 成员 / 成员（同值，方便统一渲染） |
| zset | `ZCARD` + `ZSCAN` | 数字游标 | 成员 / 分值字符串 + `Score` |
| list | `LLEN` + `LRANGE` | **元素下标** | 下标字符串 / 元素值 |
| stream | `XLEN` + `XRANGE` | **消息 ID** | 消息 ID / 值的 JSON |

Stream 是唯一用消息 ID 当游标的：`XRANGE key (1700000000-0 + COUNT n`，左括号表示「从这条之后」，这样翻页是接着上一页往下读，而不是每页都从头取。

string 分支同时回传两份内容：`Value` 是按 UTF-8 解出的字符串（文本/JSON 视图用），`RawB64` 是原始字节的 base64（Hex/ASCII 视图用）。二进制字节（`0x00`/`0xff`/非法 UTF-8 序列）若只走字符串往返会被替换成乱码，所以 Hex/ASCII 一律从 `RawB64` 解码，不经过字符串层。前端 Hex/ASCII 只预览前 8KB（`PREVIEW_BYTES`），避免大键一次铺出上万行；JSON 解析失败时回退原文并标注「不是合法 JSON」。

### 5.4 三个元数据采集函数的分工

| 函数 | 采集字段 | 用在哪 | 为什么 |
|---|---|---|---|
| `fetchMeta` | Type、TTL | 浏览列表 `ScanKeys`/`SearchKeys` | 列表保持轻量，不每个键都打 `OBJECT ENCODING`/`MEMORY USAGE` |
| `fetchMetaSized` | Type、TTL、Size | 分析页 `Analyze` | 排序算内存占用需要体积，但不查编码和长度 |
| `fetchMetaFull` | Type、TTL、Encoding、Size、Len | 导出 `ExportKeys` | 导出是一次性操作，补全编码/字节/长度；只发元数据命令，不整键读值 |

`fetchMetaFull` 分两批：先 pipeline 取 `Type`/`OBJECT ENCODING`/`MEMORY USAGE`，再按类型取长度（`STRLEN/HLEN/SCARD/ZCARD/LLEN/XLEN`）；`ReJSON-RL` 不采长度。列表缓存里没有编码/大小/长度，所以导出前必须走它补采，直接序列化列表会得到空编码、0 体积、0 长度。

---

## 6. 后端第三层：写

所有写函数开头都是同一个模板：

```go
a.mu.Lock()
rdb, err := a.rdb, a.guardWrite()
a.mu.Unlock()          // 立刻放锁，网络 IO 不能拿着全局锁做

if rdb == nil { return errors.New("尚未连接") }
if err != nil { return err }
ctx, cancel := a.opCtx()   // 20 秒超时
defer cancel()
```

锁只保护「取指针 + 校验」这几行。拿 `sync.Mutex` 跨网络请求会导致概览轮询和页面操作互相等待。

### 6.1 `UpsertField` 和 `UpdateEntry` 的分工

名字很直白，但语义差别是踩过坑的：

- `UpsertField` —— **新增或覆盖一个条目**。set 走 `SADD(field)`（集合成员就是值本身，没有单独的 value），zset 走 `ZADD(score, field)`，list 走 `RPUSH(value)` 追加到尾部。
- `UpdateEntry` —— **只改已存在的条目**，按类型分流：

| 类型 | 改的是什么 | 底层命令 | 保护 |
|---|---|---|---|
| hash | field 的值 | `HSET` | 无（不存在就是新增，Redis 语义） |
| list | 第 `field` 项 | `LIndex` 先读 → `LSet` | 索引非法/读不到 → 报错，不静默 |
| set | 成员本身（换名） | `TxPipeline`: `SRem old` + `SAdd new` | 新名已存在 → 拒绝；旧成员不存在 → 报错 |
| zset | 分值 | `ZAdd(score, member)` 覆盖 | 成员不存在 → 报错 |
| zset | 成员重命名（`value` 非空且 ≠ field） | `TxPipeline`: `ZRem` + `ZAdd` | 目标名已存在 → 拒绝，防两个成员被合并 |

**为什么必须拆成两个函数**：`UpsertField` 的 set 分支只 `SAdd(field)`、zset 分支用的是行里原有的 `f.score`，用户输入的值被静默丢弃，但命令执行成功，前端就提示「已保存」。这就是「显示保存成功实际没成功」的完整来路。新函数把「用户输入的 value」真正当参数用，并且对不可能的修改明确报错——**宁可报错，也不假装成功**。

### 6.2 删除列表元素为什么要绕一下

Redis 没有「删第 n 项」，只有 `LREM key count value`（按值删）。所以：

```go
rdb.LSet(ctx, key, idx, "__REDISSCOPE_DELETED__")  // 占位
rdb.LRem(ctx, key, 1, "__REDISSCOPE_DELETED__")    // 按值删掉占位
```

缺陷是原值恰好等于占位串时会删错。代码接受这个风险（这个字符串不可能出现在业务数据里），但如果你的数据真的可能有，这里要改成读全表重写。

---

## 7. 操作历史：为什么必须"改之前"取快照

`SET key newvalue` 执行完，旧值就永久没了。所以每一个写函数的第一件事都是**先把旧值读出来**，写成功后再把快照转成一条历史记录。

```go
before, oldTTL, existed := snapshotStringPrev(ctx, rdb, key)  // 读
err = rdb.Set(ctx, key, value, ttl)                          // 写
if err == nil { a.noteStringOp(key, before, value, existed, oldTTL, "") }
```

`note*` 系列函数负责三件事：算出反向命令（`UndoHint`，给用户看的 `SET key oldvalue EX 300`）、判断能不能回退（`Undoable`）、写不清的操作明确写 `Note` 说明原因。

### 阈值与预算

| 常量 | 值 | 含义 |
|---|---|---|
| `historyMax` | 200 | 最多保留 200 条 |
| `historyBeforeMax` | 64 KB | 原值超过就不存，且标记不可回退 |
| `historyAfterMax` | 2 KB | 新值只存前 2KB 用于展示 |
| `historyDumpMax` | 16 KB | 单个键 DUMP 快照上限 |
| `historyDumpTotal` | 2 MB | 全部快照总预算 |

**超阈值时选择「不可回退」而不是「存截断值」**：拿半截数据去覆盖线上，比不能回退更危险。这个取舍在 `recordOp` 里有注释，也是设计里最重要的一条原则。

落盘用「先写 `.tmp` 再 `os.Rename`」。`os.Rename` 在 Windows 上走的是 `MoveFileEx(..., MOVEFILE_REPLACE_EXISTING)`，可以直接替换已有文件，所以这条路是通的。但要清楚它解决的是「进程被杀时不会留下半个 JSON」，**不解决持久性**——没有 `fsync`，断电仍可能丢掉最后一条记录。

### 回退

`RevertOp(id)` 执行前做三道校验，缺一不可：

1. 记录存在、没被回退过
2. `Undoable` 为 true
3. **`rec.Addr`/`rec.DB` 与当前连接一致** —— 否则在错误的实例上「回退」等于写坏数据

然后是 `switch rec.Kind` 的反向执行。`RevertOp` 里覆盖了 11 种可回退的 kind：`string`、`hash-field`、`set-member`、`zset-member`、`list-item`、`set-rename`、`zset-score`、`zset-rename`、`delete-keys`、`expire`、`rename`。剩下的 `list-append`、`list-remove`、`other`、`revert` 只留痕，走 `default` 返回明确错误。回退成功后原记录标 `Reverted`，同时**再写一条 `Kind: "revert"` 的记录**，`RevertOf` 指回原记录，形成审计链。

这条 revert 记录会复制原记录的 `Before/After/Existed/TTL`，避免审计链上出现"键原本不存在"之类的误判；前端 `History.tsx` 对 `kind === 'revert'` 单独渲染「回退结果」一栏，**不套用修改前/修改后模板**——否则空 `before` 配合 `existed` 零值，会被误显示成「这个键原本不存在」。

---

## 8. 集群适配层

集群相关代码集中在三处，都是「单机写法在集群下不成立」逼出来的：

| 问题 | 单机写法 | 集群写法 | 位置 |
|---|---|---|---|
| SCAN 只能扫一个节点 | `rdb.Scan` | 遍历 master，游标带节点序号 | `scanWith` |
| 拓扑每次都要发现 | 不需要 | `masterClients` 缓存 10 分钟 | `masterClients` |
| DBSIZE 只算一个节点 | `rdb.DBSize` | 逐 master 累加 | `overviewLocked` |
| 采样数上不去没人知道 | — | `Nodes` / `VisibleKeys` / `ReportedMasters` 三个诊断字段 | `Analyze` |
| 节点角色 / 槽位 / 在线状态 | 不展示 | 解析 `CLUSTER NODES` 行，主从分组挂在对应主节点下 | `topology.go` |

那个「采样设了 20000 实际只拿到 5001」的问题，就是这三个字段解释的：`Nodes=1` 说明只连到一个 master，`ReportedMasters=3` 说明集群自己认为有三个分片但其余地址不可达，`Exhausted=true` 说明这个分片已经扫完了。**不是采样被截断，是只能看到这些。**

`ClusterTopology()` 只做一次 `CLUSTER NODES`，不走采样扫描：先按 `rdb` 是否为 `*redis.ClusterClient` 判断模式，单机 / 哨兵直接返回 `mode=standalone`、空节点列表，前端给降级提示。NODES 每行按空格切分：`id` / `ip:port@cport`（去掉 `@cport`）/ `flags` / `masterId` / … / `link-state` / 槽位区间；`flags` 含 `slave` 判为从节点，`link-state` 为 `connected` 且不含 `handshake`/`fail` 才记为在线。拓扑是只读展示，不做故障转移或槽位迁移。

---

## 9. 前端

### 9.1 App.tsx 的七个 state 支柱

| state | 作用 | 谁在改 |
|---|---|---|
| `page` | 当前页 | 侧边栏、`Ctrl+1..7`、`REDISSCOPE_PAGE` |
| `epoch` | 连接代数 | `doConnect` 时 +1，作为 `<Pane key={...}>` 的 key 强制重建 |
| `histNonce` | 历史刷新 | 进历史页、写操作后 +1 |
| `writeNonce` | 缓存失效 | 命令台写命令、历史页回退成功后 +1，传给 KeyBrowser 当 `refreshToken`，触发清缓存重拉当前键 |
| `conn` | 连接态（connected + 连接信息） | `Connect`、`conn.lost` 事件、轮询 catch 分支、手动重连 |
| `overview` + `history` | 概览数据与 60 点曲线 | 轮询：概览页 2 秒一轮，停在别的页降到 12 秒 |
| `theme` | 明暗 | localStorage `redisscope.theme`，同时调 `api.setTheme` 改标题栏 |

`epoch` 的用法值得注意：不是清空各页面的数据，而是靠 React 的 key 变化**把整棵子树卸载重建**。这比在每个页面写「切连接时清空 state」可靠得多，也不容易漏。

轮询 effect 依赖 `[conn.connected, page]`：`conn.connected` 为 false 时根本不启定时器；切页时按目标页重建间隔。后端心跳探活失败会推 `conn.lost`，前端收到后置 `connected: false`，定时器随清理函数一起停掉，不会继续对着死连接打 `INFO`。事件监听在独立 effect 里注册，卸载时调解绑函数。

### 9.2 Pane：切页保活

```tsx
function Pane({ show, children }) {
  const [mounted, setMounted] = useState(show)
  useEffect(() => { if (show && !mounted) setMounted(true) }, [show, mounted])
  return <div className="pane" style={{ display: show ? 'flex' : 'none' }}>
    {mounted ? children : null}
  </div>
}
```

两件事：切走**只隐藏不卸载**（滚动位置、已加载的 5000 个键、命令台输入框内容都还在）；第一次可见才挂载（避免启动瞬间六个页面同时发请求）。

代价是内存驻留，以及「隐藏的页面收到后台事件也得自己处理」——所以写操作后要靠 `writeNonce` 显式通知，而不是指望重新挂载。

### 9.3 全局错误边界

任一页面渲染抛异常时，不能让整窗白屏。`App.tsx` 最外层用 `<ErrorBoundary onReset={...}>` 包住 `.shell` 全部内容；`ErrorBoundary.tsx` 是 class 组件：`getDerivedStateFromError` 把错误存进 state，`componentDidCatch` 打 `console.error('渲染异常：', error)`，fallback 渲染错误信息 `<pre>` + 「回到概览」（回调 `onReset`，置 `page=dash`）+「复制错误」（`navigator.clipboard.writeText`，剪贴板不可用时静默失败）。

注意边界范围：错误边界只接**渲染期**异常，事件回调、异步 Promise、后端 goroutine panic 都接不到；Go 侧的 panic 要按第 3 节约定直接返回 `error`，不要抛。

### 9.4 KeyBrowser 的三个性能手段

这是全项目唯一需要认真对待性能的页面，手段有三层：

**虚拟滚动**。`ROW_H = 34`（必须和 CSS 的 `.key-item` 行高严格一致），只渲染 `scrollTop / 34 ± 8` 区间的行，中间用两个撑高的 div 占位。5000 个键滚动时真实 DOM 只有 30 行左右。

**批量预取**。首屏一次拉 2 批（`BATCH = 500`）而不是 1 批，避免「打开就要点一次加载」。`mergeKeys` 用 Map 去重再排序，所以多次加载不会有重复键。

**详情缓存 + 请求序号**。两件事：

```ts
const detailCache = useRef(new Map<string, KeyDetail>())  // 看过的键回点秒开
const detailSeq = useRef(0)                               // 连点防护

async function loadDetail(k, c) {
  const seq = ++detailSeq.current               // 领号
  const d = await api.keyDetail(k, c, PAGE_SIZE)
  if (seq !== detailSeq.current) return         // 号码过期，丢弃结果
  ...
}
```

没有序号的话，快速点 A→B 时如果 A 的响应后到，详情区会显示 A 的数据但选中态是 B。这类竞态在本地 Redis 上几乎看不出来，连远端集群才明显。

**缓存什么时候失效**：改字段值、新增、删字段、重命名键、删键，都 `detailCache.current.delete(sel)` 再重载。注意第 2 页改的条目不会回写缓存，所以只能整键失效，不能局部更新——这是有意的简化。

**刷新的两条路径**：
- `refreshCurrent()`：详情头部「刷新」，只清当前键缓存、回第一页重拉。
- `refreshAll()`：列表头部「刷新全部」，清全部详情缓存、按当前模式重扫列表，并 `onChanged()` 通知上层刷新概览。
- 回退链路：`HistoryPage.doRevert` 成功后调 `onChanged()` → App 侧 `refresh()` 拉概览 + `writeNonce +1` → KeyBrowser 的 `refreshToken` effect 清缓存并重拉当前键。历史页在后台（Pane 保活），靠这个 nonce 显式通知，不会等重新挂载。

### 9.5 string 多格式值视图

string 详情区顶部有一组格式切换 chip：`文本 / JSON / Hex / ASCII`，由 `viewFmt` state 控制。只有 string 类型有这组切换；hash/set/zset/list/stream 仍走原有条目表。

- **文本**：保留原来的 `textarea` + 还原/保存按钮，是唯一可编辑的视图；其余三种都是只读预览。
- **JSON**：`tryPrettyJSON` 对 `detail.value` 做 `JSON.parse`，成功就 `JSON.stringify(v, null, 2)` 缩进美化；失败回退原文并标注「不是合法 JSON」。
- **Hex / ASCII**：从 `detail.rawB64` 经 `b64ToBytes`（`atob` 逐字节）还原原始字节；Hex 按 16 字节一行出偏移/十六进制/可打印字符，ASCII 只出可打印字符（其余替换为 `.`）。两者只渲染前 `PREVIEW_BYTES`（8KB），超出给截断提示。
- **切键重置**：打开新键（缓存命中或 `loadDetail` 成功）都把 `viewFmt` 复位为 `text`，避免上一个键留在 Hex 视图带到下一个键。

### 9.6 编辑的入口分流

`commitEdit(f: KV)` 按类型决定「输入框里的内容是什么」：

- zset → 当作**分值**，必须 `Number.isFinite`，然后 `saveEdit(f.field, '', n)`
- set → 当作**新成员名**，禁空，然后 `saveEdit(f.field, editValue, 0)`
- hash / list → 当作**新值**，然后 `saveEdit(f.field, editValue, 0)`

新增走 `saveNew`，修改走 `saveEdit`，两个函数提示文案不同（「已新增」/「已保存」）——因为底层是两个不同的 Go 方法，混用就会出现假成功。

### 9.7 命令台补全

命令台输入框带两级补全，下拉在输入框下方绝对定位：

- **命令位（第一个词）**：本地 `CMD_DICT` 词典前缀匹配，展示命令名 + 用途说明；词典是静态数组，不打远端。
- **key 位（第二个词起）**：调后端 `CompleteKeys(prefix, limit)` 做前缀扫描，只回键名、不采类型/TTL。前端 150ms 防抖，并用 `compSeq` 序号丢弃过期响应，避免快速敲键时旧结果覆盖新候选。
- **键盘协调**：下拉打开时 `↑/↓` 移动补全高亮，`Tab` 或 `Enter` 接受选中项；下拉关闭时 `↑/↓` 才回退到历史回溯。`Esc` 关闭下拉，点击外部也关闭。接受命令补全后自动补一个空格接着输 key；接受 key 补全后同样补空格。
- **后端口径**：`CompleteKeys` 走 2 秒短超时、不复用在途长请求的取消句柄（`trackCancel`），避免一次按键打断正在跑的扫描/分析；前缀不含 `*?[` 时自动拼成 `prefix*`，已带通配符则原样使用；最多返回 50 条（默认 20），1.5 秒软预算先返回已扫到的部分。
- 已知简化：分词按空格切，不处理引号内空格；多词命令（如 `OBJECT ENCODING`）的第二个词会被当成 key 位去补全，第一版不做命令参数感知。

### 9.8 Profiler：MONITOR 实时命令流水

Profiler 用一条**独立**的 MONITOR 连接监听当前实例上经过的命令，不走业务连接池，避免把业务连接占成订阅模式：

- **为什么用裸 TCP 而不是 go-redis**：实测 go-redis v9.17.2 的 `MonitorCmd` 在本机实例只回握手 `OK`，后续推送收不到（连接归还池时被判定「有未读数据且非 push 帧」摘除，订阅 reader 随之失效）。因此 profiler.go 不经过 go-redis 连接池，直接 `net.Dial` 一条裸 TCP：按 RESP2 依次发 `AUTH`（有密码时）、`SELECT <db>`、`MONITOR`，握手 `+OK` 后用 `bufio.Reader` 逐行读推送。
- **会话生命周期**：`StartMonitor` 建好连接并完成握手后，把 `net.Conn` 与停止通道存入 App，起 goroutine 逐行读取；`StopMonitor` 关闭通道并 `Close()` 连接，解除阻塞在 `ReadString` 上的 goroutine，幂等。
- **收口**：`Connect` / `Disconnect` / `shutdown` 开头都调 `StopMonitor()`；前端 Profiler 页面卸载时也调一次停止，避免后台一直挂着一条订阅。集群下这条独立连接直连配置的那个节点，只监听该节点（第一版边界）。
- **解析**：推送行形如 `<时间戳> [<db> <client-addr>] "<CMD>" "<arg>" ...`，首字节 `+` 去掉。后端用正则提取引号片段作为命令与参数，`db`/`client` 尽力解析，解析不出留空；整行 `Raw` 保留兜底。握手行 `OK` 直接跳过。
- **事件**：每条命令经 `monitor.message` 事件推前端；会话异常退出经 `monitor.stopped` 带原因推送。前端环形缓冲上限 10000 条，支持暂停/清空/命令或参数过滤/自动滚动，写命令暖色、读命令蓝色。
- **成本提示**：MONITOR 会让 Redis 把每条命令复制一份推给订阅者，高 QPS 下有额外网络与 CPU 开销，页面顶部有警示，排查完应及时停止；该通道只读观察，不改数据。

### 9.9 请求快照：命令台输入 / 输出留痕

命令台每次执行的命令都落一条快照，和另外两套历史刻意分开：

- **三套历史的分工**：`console-history.json` 只存命令文本，供 `↑/↓` 回溯；`history.json` 只记写操作的改前快照，用于一键回退；`req-log.json` 存命令台每次执行的输入命令与输出结果，用于重启后回看。三者文件、锁、上限各自独立，互不影响。
- **落盘点**：导出方法 `RunCommand` 先调内部 `runCommand` 执行，再统一 `recordReqLog(line, res, err)` 收口，成功与失败两条路径都会记录；敏感命令（`AUTH`、`CONFIG SET` 等）在 `recordReqLog` 里复用 `isSensitiveConsoleCommand` 过滤，不落盘。
- **字段与裁剪**：`ReqEntry` 带时间、地址 / 库、命令、成败、输出、耗时、是否写操作；输出按 rune 截断到 16KB 并附提示，列表保留最近 10000 条；写盘先写临时文件再改名，避免进程被杀留下半个 JSON。
- **前端**：`RequestLog.tsx` 复用历史页的两栏布局，支持关键词过滤、「仅失败」、复制命令、清空；进入页面时通过 `reqNonce` 重新拉取。

### 9.10 应用内更新：Wails 没有 updater，得自己写

Tauri 项目有 `plugin-updater` 现成接口，Wails 没有，所以这条链路全部落在 `update.go` + `update_windows.go` + `UpdateModal.tsx`。

- **为什么版本判断要三级回退**：最初只读 `api.github.com/.../releases/latest`，实测在本机直接撞上 `403 rate limit exceeded`——未认证配额 60 次/小时且按出口 IP 计算，国内共享出口很容易打满，只靠 API 会让「检查更新」整段不可用。最终顺序是：
  1. `GET github.com/…/releases/latest` 不跟随跳转，读 `Location` 里的 `/tag/<tag>` 拿版本号。这是网页通道，不消耗 API 配额，永远反映真实最新 tag（实测 0.6 秒返回）。
  2. `latest.json`（随 Release 上传，走 Release 下载通道）拿说明、大小、sha256。
  3. GitHub API 拿完整说明与 `asset.digest`。
  三者任意可用即可完成更新；详情都拿不到时仍按 tag 约定拼出下载地址，只是没有说明与摘要。
- **下载**：不设 `Client.Timeout`（17MB 在慢网下实测 114 秒），改为在 `http.Transport` 上限定拨号、TLS、响应头超时，否则网络挂住时进度条会永远停在原地；边写边算 sha256，每 150ms 或进度变化才 `EventsEmit("update.progress", …)`，避免事件风暴把 WebView 压住。
- **校验顺序**：`latest.json` 的 `sha256`（转成 `sha256:` 前缀）→ GitHub `asset.digest` → 退化为大小比对。任何一种不通过都删掉临时 `.part` 文件，不留半包。
- **自替换为什么必须走批处理**：Windows 上运行中的 exe 不能被覆盖、也不能删除，但**可以重命名**（已用独立实验验证：`ping.exe` 运行中 `Rename-Item` 成功）。所以脚本的顺序固定为 `ren 自身 → .old`（失败就每秒重试，最多 60 次，等进程真正退出）、`move 新包 → 原位`、`start 新 exe`、`del .old`、`del 脚本自己`；覆盖失败时反向 `ren .old → 原名` 回滚，不会留下「目录里没有程序」的残局。脚本由 `cmd /c` 以 `CREATE_NO_WINDOW` 启动，不闪黑框；`chcp 65001` 保证含中文的路径可用。
- **前置判断 `selfUpdateSupport()`**：非 Windows、exe 名字不是 `RedisScope*`（`wails dev` 的临时产物）、所在目录不可写（试写一个探针文件），都直接降级为「打开下载页」，而不是让用户点下去失败。
- **前端复用现成的弹窗基建**：`.modal-mask` / `.modal` / `.modal-actions` 与 `notify()` 都是 App.tsx 已有的，弹窗只在两处新增状态：`updateOpen`（是否打开）与 `newVer`（启动静默检查的结果，用于顶栏徽标）。进度监听用 `window.runtime.EventsOn('update.progress')`，卸载时 `off()`。
- **进度态不可关闭**：`closeAllowed` 只在 checking / uptodate / available / error 四态为 true，下载中与重启中既不能点遮罩也不能点关闭，避免留下半包或打断替换。
- **启动静默检查**：`App` 的一个 effect 延迟 3 秒调 `api.checkUpdate(false)`，任何异常都吞掉；只有 `hasUpdate` 为真才设置 `newVer` 并弹 toast，符合「查不到别打扰」。
- **结果缓存（`update-check.json`）**：`CheckUpdate(force bool)` 是唯一入口，`force=false`（启动静默检查）时先看 `cacheHitInfo()`，命中就直接返回、完全不联网；`force=true`（用户点开弹窗、点「重新检查」）绕过缓存强制联网，否则用户会以为按钮没反应。缓存 TTL 是 `updateCacheTTL = time.Hour`，写盘同样是 `.tmp` → `os.Rename` 并且 `0600`。
- **缓存命中必须重算三个字段**：`Current` 取自当前 `appVersion`、`HasUpdate` 由 `compareSemver(Latest, appVersion)` 重算、`CanSelfUpdate` 重新做目录可写探测。原因很实际：缓存跨版本存在，用户手动升级后若沿用旧值，界面会一直提示「有新版本」。

经过这条链路的实测记录：跳转解析 630ms 返回 `v0.2.2` → `0.2.2`；完整下载 17,853,440 字节、114 秒、`verified=size`（当时线上 Release 没有 `latest.json` 与 digest）。

---

## 10. 样式体系

`style.css` 顶部是两套变量：

```css
:root, :root[data-theme='light'] { --bg: #f4f6fa; --accent: #e8463a; ... }
:root[data-theme='dark']        { --bg: #0f141b; ... }
```

切换靠 `<html data-theme="dark">`，由 `App.tsx` 的 effect 设置，同时写 localStorage 并通知 Go 改标题栏。**默认日间**，因为 `readTheme()` 只在值为 `'dark'` 时返回暗色。

三个布局约定：

- `.shell` 是 `grid: 236px 1fr`，左边栏固定，`height: 100vh`
- `.content` 是可滚动的常规页面；`.content.is-fill` 把 padding 清零、改成 `position: relative`，里面套绝对定位的 `.pane`
- 「填充式页面」（键浏览、命令台、操作历史）自己负责内边距；`.console` 的 `padding: 20px 22px 18px` 就是补这一课的

类名是 BEM 风格但没严格遵循，`keys-panel` / `detail-panel` / `panel-head` 这些是语义化命名而非层级命名。

---

## 11. 我想改 X，去哪改

| 需求 | 动这里 |
|---|---|
| 加一个后端方法 | `keys.go` 或 `app.go` 加导出方法 → `wails build` → `api.ts` 加包装 → `types.ts` 加类型 |
| 加一个页面 | `App.tsx` 的 `PAGES` + `PAGE_META` + `<Pane>` + 侧边栏 → `pages/` 新建文件 |
| 改轮询频率 | `App.tsx` 轮询 effect：概览页 `2000`、其余页 `12000`，依赖 `[conn.connected, page]` |
| 改长请求超时 / 取消口径 | `app.go` 的 `trackCancel`（扫描/分析句柄）；`keys.go` 三处调用点传超时；前端 `api.cancelActive` |
| 改概览数字口径 | `app.go` 的 `overviewLocked` |
| 支持新的 Redis 类型（如 bitmap/HLL） | `keys.go` 的 `KeyDetail` switch 加分支 + `KeyBrowser` 渲染分支 |
| 改搜索上限 | `KeyBrowser` 的 `SEARCH_LIMIT` + `keys.go` `SearchKeys` 的 `limit > 5000` 校验（两处都要改） |
| 改行高 | `KeyBrowser` 的 `ROW_H` + `style.css` `.key-item`（必须同步，否则虚拟滚动错位） |
| 加历史回退类型 | `history.go` 加 `note*` + `RevertOp` 加 case + `types.ts` 的 `kind` 注释 |
| 改请求快照上限 / 输出截断 | `reqlog.go` 的 `reqLogMax` / `reqOutputMax`；敏感命令口径复用 `console.go` 的 `isSensitiveConsoleCommand` |
| 改版本号 / 换更新源仓库 | `update.go` 的 `appVersion` 与 `updateOwner` / `updateRepo`；也可 `wails build -ldflags "-X main.appVersion=x.y.z"` 注入 |
| 改更新包校验强度 | `update.go` 的 `DownloadUpdate`：`latest.json` 的 `sha256` → `asset.digest` → 大小；比对处 `verified` 字段记录实际用了哪一种 |
| 改自替换脚本顺序 | `update_windows.go` 的 `writeUpdateScript`（ren → move → start → 清理，失败回滚） |
| 让非 Windows 也能自更新 | `update_other.go` 里补平台实现（macOS 换 app bundle 内 exe，Linux 换 AppImage/二进制） |
| 改图标 | `python build\make_icon.py` 重新生成 ico |

---

## 12. 构建、运行、测试

```powershell
# 开发（热重载，前端改完立即生效）
wails dev

# 打包（不要加 -s，那会跳过前端重建）
wails build
# 产物：build\bin\RedisScope.exe

# 后端测试（需要本地 6379 可写）
go test ./... -v

# 只跑更新的纯本地用例（不联网）
go test -run "TestCompareSemver|TestPercentOf|TestSanitizeVersion" -v -count=1 .

# 联网实测更新链路（版本跳转 + 真下载 17MB）
$env:REDISSCOPE_LIVE="1"; go test -run TestLive -v -count=1 .
```

测试用例真连 Redis，不是 mock：写进去、读回来、再回退，验证值一致。跑之前确保本地 Redis 在跑；`APPDATA` 指向临时目录以隔离历史文件。`secrets_test.go` 的 DPAPI 往返不依赖 Redis，在当前 Windows 用户下即可跑。

**环境变量**（全是为了自动化截图和演示）：

| 变量 | 取值 | 作用 |
|---|---|---|
| `REDISSCOPE_PAGE` | dash/keys/analysis/slow/console/history/cluster | 启动直达某页 |
| `REDISSCOPE_THEME` | light/dark | 覆盖主题（优先级高于 localStorage） |
| `REDISSCOPE_SAMPLE` | 100–20000 | 分析页默认采样量 |
| `REDISSCOPE_PATTERN` | 任意 | 键浏览页开机就搜索这个模式 |
| `REDISSCOPE_TYPES` | hash,string | 开机默认类型过滤 |

**数据文件**（都在 `%APPDATA%\RedisScope\`）：

- `connections.json` —— 连接列表，`0600` 权限，最近使用的排第一；密码字段是 DPAPI 密文（`dpapi:` 前缀 + base64），不是明文
- `history.json` —— 操作历史，含 base64 的 DUMP 快照
- `console-history.json` —— 命令台历史（命令文本，最新在前、上限 200 条）；`AUTH`、`CONFIG SET` 等敏感命令不落盘，`0600` 权限
- `favorites.json` —— 命令收藏（命令文本，最新在前、上限 100 条），与历史分开存；敏感命令同样不进收藏，`0600` 权限

---

## 13. 代码里"故意不做"的事

读代码时容易以为是遗漏，其实是有意的：

- **不做键名树形分组**。`grouped` 变量名还在，但已经是直通。树形分组要维护折叠状态、要处理 `user:1:name` 这类深层键，虚拟滚动的区间计算会失效。现在是「前缀过滤 + 搜索」，够用。
- **不做列表中间插入**。只有追加和删除，`LINSERT` 需要知道「插在谁前面」，UI 表达成本高。
- **不做 ZSET 成员重命名的前端入口**。后端 `UpdateEntry` 支持，但双击只改分值。原因是重命名会让排序位置跳变，用户容易以为数据错了。
- **不做整库值导出**。键列表可以导出 CSV/JSON，但只导已加载的元数据（键名/类型/TTL/编码/大小/长度），不回远端取值；整库导出要么走 DUMP（二进制，用户没法看），要么走批量命令回放（大库会打爆连接），都不做。
- **命令台不解析二进制回复**。`DUMP`、`GET` 一个图片键，命令台显示的仍是乱码字符串。键详情页的 string 已提供 Hex/ASCII 视图（见 9.5），但命令台回复通道还没接同样的格式切换。
- **Profiler 在集群下只盯直连节点**。MONITOR 独立连接直连配置地址，集群多节点不会逐节点订阅；第一版面向单机排查。MONITOR 也不做命令耗时聚合/慢命令统计，那是 SLOWLOG 与 INFO 的职责。
- **只在脚本里做 GUI 自动化验证**。`REDISSCOPE_*` 这套环境变量就是为了「启动 → 截图 → 退出」这个流程，没有内建截图功能。

---

## 14. 建议的阅读顺序

**15 分钟版**：`main.go` → `api.ts` → `App.tsx`（前 175 行）→ `Console.tsx`。这条线把「Go 方法怎么变成 JS 函数」和「一个简单页面的完整写法」串起来了。

**要改键浏览**：`App.tsx` 的 `writeNonce`/`epoch` → `KeyBrowser.tsx` 的 1–300 行（state + 逻辑）→ 300–805 行（渲染）→ `keys.go` 的 `ScanKeys`/`KeyDetail`/`UpdateEntry`。

**要改写入或历史**：`history.go` 的常量与 `note*` → `RevertOp` → `history_test.go`。先读测试比读实现快，测试里把每种 kind 的前后状态都写清楚了。

**要调性能**：`app.go` 的 `scanWith`/`fetchMeta`/`overviewLocked`（三处缓存）→ `KeyBrowser.tsx` 的虚拟滚动与 `detailCache`。