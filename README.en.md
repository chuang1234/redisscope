# RedisScope

<p align="center">
  <img src="build/appicon.png" width="116" alt="RedisScope logo">
</p>

<p align="center">
  <b>A Redis desktop client that focuses on instance health and where memory goes</b>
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
  Language: <a href="README.md">中文</a> · <b>English</b>
</p>

<p align="center">
  <a href="https://github.com/chuang1234/redisscope/releases/latest">⬇ Download the Windows single-file build</a>
</p>

Built with Wails + Go + React. A single ~17.8 MB executable: no installer, no registry entries, no background service — just double-click to run. The only runtime dependency is the system-bundled WebView2.

![Overview](docs/screenshots/overview.png)

- **Runtime state at a glance**: memory / key count / hit ratio / QPS cards plus a 2-second-sampled throughput curve
- **Memory distribution visualized**: prefix heatmap, top-20 big keys, TTL breakdown, memory composition donut
- **Smooth key browsing**: SCAN cursor pagination, server-side cursor paging for big keys, whole-database pattern search, type filtering; string values switch between Text / JSON / Hex / ASCII views; the current list can be exported to CSV / JSON (metadata only, no values read back)
- **Revert mistakes**: every write snapshots the previous value, with one-click revert (including deleted keys)
- **Cluster topology at a glance**: master/replica roles, slot ranges, online state from live `CLUSTER NODES`
- **Profiler live command stream**: MONITOR subscribes to every command hitting the instance; pause / filter / auto-scroll, read vs write color-coded; a dedicated connection that closes on stop
- **Request snapshot history**: every console command's input and output is persisted and reviewable after restart in the "Request Log" page; filter by success/failure, copy commands; sensitive commands are excluded
- **Upgrade in place**: checks for a new version on startup, shows release notes in a dialog, downloads with a progress bar, verifies and self-replaces, then restarts — no more manual exe shuffling
- **Production-friendly**: backend blocking of dangerous commands, read-only mode, default light theme

## How it differs from traditional GUI clients

| | Traditional key-value browser (key tree + table) | RedisScope |
| --- | --- | --- |
| Main lens | Key tree + value table | Runtime state + memory distribution + key detail |
| Live metrics | None | Memory / keys / hit ratio / QPS, 2s sampled curve |
| Memory analysis | None | Prefix heatmap, top-20 big keys, TTL breakdown, composition donut |
| Slow log | None | SLOWLOG parsing + latency bars + threshold tuning hint |
| Dangerous commands | No guard | Hard-blocked FLUSHALL/FLUSHDB/DEBUG/SHUTDOWN etc. + read-only mode |
| Big keys | Pull everything at once, freezes | HSCAN/SSCAN/ZSCAN server-side cursor paging |
| Theme | Fixed dark/light | Light (default) / dark, title bar synced |
| Size | Dozens of MB installer + GUI framework runtime | Single exe ~17.8 MB + WebView2 |

## Interface

### Overview

Connect and data is there immediately. Four cards: memory usage (with peak reference line), total key count (including expired), cache hit ratio (hits/misses), and real-time QPS (with cumulative command count and client count). Below is the throughput curve sampled every 2 seconds and kept for the last 2 minutes; the donut on the right breaks down data / startup / client / Lua functions / other overhead.

The bottom area shows key-type distribution, per-database key counts, and server info (version, role, uptime, fragmentation ratio, slow-log length).

### Key Browser

![Key Browser](docs/screenshots/keys.png)

- `SCAN` cursor pagination; key names are colored by type (STR / HASH / ZSET / LIST / SET / STREAM / REJS), remaining TTL shown on the right
- **Pattern search is a whole-database search**: after entering a pattern like `app:user:*`, the backend keeps advancing the cursor until the space is scanned — it does not just filter the "already loaded 1000" keys, so keys you never scrolled to still surface
  - This matches raw Redis `SCAN ... MATCH` semantics: `MATCH` only applies to the scanned window, and one `SCAN` is not equivalent to a full-database lookup
  - The result area states the status explicitly: `whole database scanned` (only then are 0 results truly missing) / `hit limit, more may remain` (max 5000 per call) / `large database, partial scan` (returns after a 6-second soft budget)
- **Type filtering**: a row of pills below the search box (All / STRING / HASH / SET / ZSET / LIST / STREAM), multi-selectable, re-queried on click
  - Filtering happens server-side: scanned keys are batch-`TYPE`'d (pipeline) then filtered, not "filtered in the current list", so unseen big keys still surface by type
  - In browse mode, once a type is selected it keeps scanning forward until 500 keys of that type are collected or the space is done — you never get an empty hash list
- Any key opens automatically; **big keys use server-side cursor paging**: Hash `HSCAN`, Set `SSCAN`, ZSet `ZSCAN`, List `LRANGE`, Stream `XRANGE`, 100 entries per page — 20k fields are never pulled into memory at once
  - The Stream paging cursor is the **message ID** (last entry on the previous page); the next page starts from `XRANGE (id +`, so page 2 begins after entry 101 and never repeats page 1. Other types use numeric cursors
- **Multi-format string inspection**: switch Text / JSON / Hex / ASCII at the top of the detail panel. Text is editable; JSON is pretty-printed and falls back to raw text if it fails to parse; Hex / ASCII reconstruct the raw bytes (no UTF-8 round-trip, so binary bytes are preserved) and preview only the first 8KB to avoid flooding the view
- Field-level editing: double-click to change and write back; supports add, delete, change TTL, rename key, delete key. The "edit" semantics differ by structure, and the UI gives a per-type hint:

  | Type | Double-click | Action | Underlying command |
  | --- | --- | --- | --- |
  | HASH | value column | Change field value | `HSET key field newValue` |
  | LIST | value column | Change Nth item | `LSET key N newValue` |
  | SET | member or value column | Rename member (remove old, add new, same transaction) | `SREM key old` + `SADD key new` |
  | ZSET | value column | Change score; member name itself is not editable | `ZADD key newScore member` |

  In Redis a ZSET member name is the member identifier; unlike a hash field it cannot be "renamed" — renaming means deleting one and adding another, which can scramble the score relationship between two members, so the UI only exposes score editing. SET member renaming has a guard: if the new name already exists it does not silently merge, it errors out.
- A top row shows `size / TTL / encoding / length` directly; keys over threshold are flagged red as "big key, loaded by page"
- **Export current list**: below the type filter row, "Export CSV / Export JSON" writes only loaded key metadata (name / type / TTL / encoding / size / length); no remote value is fetched, no big key is read whole. CSV carries a UTF-8 BOM so Chinese renders correctly in Excel
- **Manual refresh**: the list header "Refresh all" clears the detail cache, rescans the list in the current mode, and refreshes overview metrics; the detail header "Refresh" drops that key's cache and re-reads from page 1. After a successful revert from the history page, the key browser automatically clears the cache and reloads the current key
- The paging bar stays pinned at the table bottom (`sticky`) and does not scroll away

### Analysis

![Analysis](docs/screenshots/analysis.png)

This page answers "who is eating the memory":

- **Prefix memory heatmap**: aggregated by the first two key segments (e.g. `app:order`); cell color depth = average usage of that prefix, size written in the cell, so the leader is obvious at a glance
- **Top 20 big keys**: sorted by `MEMORY USAGE`, with key type and size
- **TTL distribution**: permanent / <1 hour / 1–24 hours / >1 day, four horizontal bars compared
- **Adjustable sample size**: 1000 / 3000 / 8000 / 20000; more samples are more accurate but slower, default 3000; a million-key database still returns in seconds

### Slow Log

![Slow Log](docs/screenshots/slowlog.png)

Parses `SLOWLOG GET`, listing time, command, arguments, and latency in descending order; the longer the latency, the redder the bar. The threshold rule (`slowlog-log-slower-than`, default 10000 microseconds) is annotated at the top, and the command to tune it is given at the bottom, ready to copy.

### Console

![Console](docs/screenshots/console.png)

- Type a whole command and press Enter; case insensitive; wrap values containing spaces in double quotes
- Replies are formatted (including pretty-printed JSON); each result shows elapsed time in the top-right; error rows are highlighted red
- `↑` / `↓` browse history, persisted to disk (`%AppData%\RedisScope\console-history.json`, max 200 entries) and kept across restarts; chips above the input run common diagnostics in one click (`INFO stats`, `DBSIZE`, `MEMORY STATS`, `SLOWLOG GET 10`, `CLIENT LIST`, `SCAN 0 COUNT 10`, `TYPE app:big:hash`)
- **Input completion**: the first word suggests commands from a built-in dictionary (with a short purpose note); from the second word onward, scanned key names are completed by prefix. `↑/↓` move the highlight, `Tab` or `Enter` accepts; history recall on `↑/↓` only applies when the dropdown is closed
- **Favorites**: click `☆` next to the input to save the current command (`%AppData%\RedisScope\favorites.json`, max 100); favorite chips re-run in one click and can be removed one by one. Favorites are stored separately from history; sensitive commands are excluded there too
- Commands involving credentials or access control such as `AUTH`, `CONFIG SET` are not written to history; dangerous commands are hard-blocked, and all write commands are rejected in read-only mode

> A `WRONGTYPE` usually means the command does not match the key type, e.g. running `GET` against a Hash. Run `TYPE key` first, then use the matching command:
> String `GET` / List `LRANGE key 0 -1` / Set `SMEMBERS` / ZSet `ZRANGE key 0 -1 WITHSCORES` / Stream `XRANGE key - +` / Hash `HGETALL`.
> Just to inspect a key, clicking it in the Key Browser is easier.

### History

![History](docs/screenshots/history.png)

Editing values, deleting fields, changing TTL, renaming, deleting keys in the Key Browser, or running write commands in the Console, each records an entry automatically — **recorded as the pre-operation state**, so it can be reverted:

- Each entry contains: time, connection and DB, operation type, key (with field), **before**, **after**, and an equivalent reverse command
- Revertable entries are marked "revertable"; opening the detail on the right shows the full before/after values and a reverse command you can copy directly (e.g. `SET key "old" EX 3600`, `HSET key field old`, `PERSIST key`)
- Click "Revert this change" to execute the reverse immediately; on success the original entry is marked "reverted" and a "revert operation" entry is appended, so the chain shows who reverted what. A successful revert notifies the key browser to clear the detail cache, reload the current key, and refresh overview metrics
- **Deleted keys can be reverted too**: a `DUMP` snapshot is taken for keys under 16 KB before deletion; on revert `RESTORE key ttl ... REPLACE` restores it as-is (including remaining TTL). Big keys are not read whole, only recorded with an explicit note that manual recovery is needed
- Revert is "precise reverse by record", not an undo stack: any middle entry can be reverted, in any order
- The latest 200 entries are kept in `%AppData%\RedisScope\history.json`; you can filter by keyword, show only revertable ones, or clear all

A few deliberate trade-offs:

- **Values over 64 KB are not revertable**: rather than covering online data with a truncated value, the entry is only recorded with the reason noted
- **List item deletion is not auto-revertable**: after `LREM`, identical values may recur, and the insertion position cannot be determined
- **Connection checked before revert**: the record carries `addr` and `db`; if the current connection is not the same instance, the button is disabled to avoid a second incident on the wrong database
- **No revert in read-only mode**: revert is itself a write and goes through the same `guardWrite`

### Request Log

Every command run from the Console leaves a snapshot with its input and output, persisted for review after restart:

- Each entry carries time, address / DB, latency, success flag, and whether it was a write; the left list is newest-first, and the detail pane shows the full command and output
- Filter by command / output / address keyword, toggle "errors only", copy the command, or clear all
- Keeps the latest 10000 entries; outputs over 16 KB are truncated; stored in `%AppData%\RedisScope\req-log.json`; sensitive commands such as `AUTH`, `CONFIG SET` are excluded
- This is separate from console history (command text only, for recall) and operation history (write snapshots for revert); the three stores do not interfere

### Cluster

Parses `CLUSTER NODES` for a live topology:

- Each **master** is a row; its **replicas** are indented underneath. A green dot is online, gray offline; role is labeled with a "Master / Replica" badge
- Masters show the **slot range** they own (e.g. `0-5460`); replicas note the master they follow. `flags` keep the raw marks (`slave` / `fail` / `handshake`, etc.)
- Under standalone or sentinel connections there is no shard topology; the page shows a degraded hint. Topology is read-only: no failover, slot migration, or resharding is offered

### Profiler

Subscribes to commands hitting the instance over `MONITOR`, to trace "who changed which key and when":

- One row per command with local receive time, database, and source address; writes in warm color, reads in blue; filter by command or argument
- Pause (so history isn't swept away), clear, and auto-scroll to bottom; ring buffer capped at 10000 entries
- The subscription uses a dedicated connection that closes on stop, disconnect, or connection switch. In a cluster it only watches the directly connected node
- Note: MONITOR mirrors every command to the subscriber, adding network and CPU overhead under high QPS; stop it once you're done. The channel observes only and never mutates data

### Check for Updates

The current version is shown at the bottom of the sidebar; click it (or the `↑ up to date` badge in the top bar) to open the update dialog:

- **Automatic check on startup**: three seconds after launch a quiet check runs against the latest GitHub Release; only when something newer exists does the top bar show `↑ vX available`, so a failed check never nags
- **No repeat queries within an hour**: a successful result is cached in `%AppData%\RedisScope\update-check.json` and reused for an hour; opening the dialog goes to the network on purpose
- **Review before installing**: the dialog shows current → latest version, package size, publish date, and the full release notes; "Close" leaves everything untouched
- **Download with progress**: confirming switches to a progress state with live downloaded / total / percentage; the window cannot be closed mid-download, so no half package is left behind
- **Verified then self-replaced**: `sha256` is checked first (size comparison as fallback), and only a passing package proceeds; a batch file then renames the running exe to `.old`, moves the new one into place, restarts it, and cleans up — the app comes back as the new version
- **Fallbacks**: a missing asset, failed verification, an unwritable directory (e.g. `Program Files`), or running in dev mode all explain the reason and offer "Open download page"

Packages land in `%AppData%\RedisScope\update\` and the stale `.old` file is removed after a successful install.

## Theme

**Light mode** by default; toggle "☀ Light / ☾ Dark" in the top-right anytime. The choice is stored in `localStorage` (`redisscope.theme`) and reused on next launch; the Windows title bar switches light/dark along with it.

![Dark mode](docs/screenshots/theme-dark.png)

To force a theme regardless of local preference (for demos, screen recording, screenshots):

```
set REDISSCOPE_THEME=dark && build\bin\RedisScope.exe
set REDISSCOPE_THEME=light && build\bin\RedisScope.exe
```

Both palettes live at the top of `frontend/src/style.css` in `:root[data-theme='light']` and `:root[data-theme='dark']`; all colors go through semantic variables (`--bg` / `--panel` / `--text` / `--accent` / `--grid` / `--hover-bg` / `--code-bg` …), so retheming only touches these two blocks.

## Shortcuts

| Combo | Page |
| --- | --- |
| Ctrl+1 | Overview |
| Ctrl+2 | Key Browser |
| Ctrl+3 | Analysis |
| Ctrl+4 | Slow Log |
| Ctrl+5 | Console |
| Ctrl+6 | History |
| Ctrl+7 | Request Log |
| Ctrl+8 | Cluster |
| Ctrl+9 | Profiler |

`↑` / `↓` in the Console browse command history.

## Running

```
build\bin\RedisScope.exe
```

- **Single-file portable build**: the program is one `RedisScope.exe`; copy it to any directory and it runs, without registry entries or a service
- The only dependency is the **WebView2 Runtime** (bundled with Win10 1803+ / Win11; on older systems install the Evergreen runtime once)
- First launch auto-connects the most recently used connection (falls back to `127.0.0.1:6379` if none); a connection dialog appears on failure
- Connection info is saved in `%AppData%\RedisScope\connections.json`, stored automatically every time an address is connected; **this file does not travel with the exe**, so what you hand to others is a clean config. Passwords in the file are DPAPI ciphertext (prefixed `dpapi:`), not plaintext
- The "switch connection" dialog lists all saved connections; **click a row to switch**, no need to re-enter address and password. A new connection with a different address is a new record and does not overwrite the old one (most recently used first)
- After a successful switch, the app prompts and resets each page's data; key list, analysis results, and slow log reload for the new instance
- The "connected m:ss" badge in the bottom-left is the **current session uptime**, ticking every second (turns to `h:mm:ss` after 1 hour); hovering shows the exact connect time. The backend returns a connect timestamp `sinceMs`, and the frontend computes the local time difference, so it self-corrects after sleep/wake or minimize throttling and does not drift
- Force the startup page (for demos / automated screenshots; `dash` / `keys` / `analysis` / `slow` / `console` / `history` / `reqlog` / `cluster` / `profiler`):

```
set REDISSCOPE_PAGE=analysis && build\bin\RedisScope.exe
```

- Force the Analysis default sample size (100–20000, default 3000; larger scans more keys at the cost of slower analysis):

```
set REDISSCOPE_SAMPLE=20000 && build\bin\RedisScope.exe
```

> A sample count stuck at an integer like 5001 is not a bug: it means that entry point can only see this many keys (the Key Browser shows "scan complete").
> When Analysis finishes, a hint bar distinguishes "other shard addresses unreachable" from "entry exposes only 1 node".

- Open the Key Browser with a search term pre-filled (demos / screenshots):

```
set REDISSCOPE_PAGE=keys && set REDISSCOPE_PATTERN=app:order:* && build\bin\RedisScope.exe
```

- Pre-apply a type filter on the Key Browser (comma-separated, multiple allowed):

```
set REDISSCOPE_PAGE=keys && set REDISSCOPE_TYPES=hash,zset && build\bin\RedisScope.exe
```

## Icon

The icon is drawn by script, no design tooling dependency; re-run after changes:

```
python build\make_icon.py
```

- Shape: red rounded square (`#ff6e60` → `#b02822` diagonal gradient) + white R + three rising data bars at the bottom, standing for "Redis" and "metrics visualization"
- Rendered at 2048px supersampling then downscaled to 1024px for clean rounded edges; the gradient has slight dithering to avoid banding over large flat areas
- One run produces all assets:

| Asset | Use |
| --- | --- |
| `build/appicon.png` (1024) | Source icon, also the brand image at the top of this README |
| `build/windows/icon.ico` (16/20/24/32/40/48/64/96/128/256) | exe file icon + window / taskbar icon |
| `frontend/public/icon.png` (512) | Sidebar brand mark, web favicon |
| `build/icon-preview-light.png` / `icon-preview-dark.png` | Preview on light and dark backgrounds to check small-size legibility |

The R and bars stay distinguishable at 16px, which is why the bars sit below the R rather than beside it.

## Building from Source
```
cd redisscope
wails build
```

Do not add `-s`: it skips the frontend build, so React / CSS changes will not take effect.

Requirements: Go 1.26+, Node 22+, Wails CLI v2.17+.

The version string lives in `var appVersion` in `update.go`, or inject it at build time instead of editing code:

```
wails build -ldflags "-X main.appVersion=0.3.1"
```

### Platform support

- **Windows (verified and released)**: output `build/bin/RedisScope.exe`, depends on the system-bundled WebView2 Runtime.
- **macOS / Linux (buildable from source, no released binaries yet)**: the Wails framework supports both. macOS needs the Xcode command line tools; Linux needs WebKitGTK dev libraries (e.g. Debian/Ubuntu `libwebkit2gtk-4.1-dev` plus `pkg-config`, `libgtk-3-dev`). Install the dependencies on that system and run `wails build`.
- **Password encryption is a placeholder off Windows**: connection passwords are DPAPI-encrypted on Windows; `secrets_other.go` is a plaintext passthrough placeholder on non-Windows. Before cross-platform use, replace it with the system keychain / Secret Service solution.

The history and revert flow has end-to-end tests; start a writable local Redis (`127.0.0.1:6379`) first, it skips automatically if unreachable:

```
go test -run TestHistory -v ./...
```

Covered: value-change revert, new-key revert then disappearance, deleted-key `RESTORE` restore, TTL revert, Console `SET` revert, and rejecting revert on a mismatched connection.

## Implementation Notes

**Stack**: Wails v2.17.1 shell + Go 1.26 backend + React 19 / Vite frontend + go-redis v9. The frontend does not rely on wailsjs generated bindings; calls go through a unified `window.go.main.App.<Method>`, so swapping generator versions will not break it.

**A few pitfalls worth recording so they are not repeated:**

- `wails build -s` recompiles Go only and does not rebuild the frontend; after a style change you may misread the old UI as "CSS not applied". Always use a full `wails build`
- Slow log originally used go-redis's typed `SlowLogGet` decoding; under RESP3 the nested-array field detection was off, raising `can't parse array/set/push reply: ":5"`. Switching to `Do("SLOWLOG","GET",n)` and parsing the raw `[]interface{}` manually is stable
- Window size scales up at 150% DPI: 1500×940 becomes physical 2250×1410, exceeding a 2560×1600 screen and clipping the bottom bar. Default was changed to 1120×668 (min 960×600) with comfortable margins
- Contrast issues in the light theme: donut center values, nav selected state, and chip selected state were pure white text and vanished on a light background; black text on deep-red heatmap cells was switched to auto-white by luminance
- The snapshot must be taken before the write: after `SET`, a `GET` already returns the new value. Every write method follows "snapshot first → execute → record on success"; failures are not recorded, so history never shows an operation that did not happen
- History must not store truncated values: an early idea to save only the first 2 KB to save space would write back half a JSON on revert. Changed to "over 64 KB is judged non-revertable", recorded only

**Architecture split**: `app.go` owns connection lifecycle, heartbeat liveness, in-flight request cancellation, INFO parsing, metric sampling, and config persistence; `keys.go` owns key operations, sampling analysis, slow log, and command tokenization; `history.go` owns operation snapshots, history persistence, and revert execution; `console.go` owns console history read and persistence; `reqlog.go` owns request snapshot (input/output) read and persistence; `favorites.go` owns favorite command read/write; `export.go` owns key-list CSV / JSON export; `topology.go` owns cluster topology parsing; `secrets_windows.go` owns DPAPI password encryption. The frontend Sparkline / LineChart / Donut / Bars / HeatTiles in `ui.tsx` are all hand-written SVG with no chart library — small size, colors can consume CSS variables directly.

## Security Design

- Command-level blocking: `FLUSHALL`, `FLUSHDB`, `DEBUG`, `SHUTDOWN`, `MONITOR`, `SWAPDB` are rejected at the backend and never sent to the server
- Read-only mode: after turning off "writable mode" in the top-right, write commands such as `SET`/`DEL`/`HSET`/`EXPIRE` are all rejected, and revert is blocked too. Toggling the read-only flag does not rebuild the connection or reconnect; `guardWrite` reads the flag live on every write
- Big keys are never read whole: always server-side cursor paging, so a single command cannot flood a production instance's memory
- History stores only "the local snapshot needed to revert": value cap 64 KB, per-key DUMP cap 16 KB, total snapshot cap 2 MB; the history file never becomes a database copy, and passwords are never written to history
- Connection passwords are DPAPI-encrypted on disk: passwords in `connections.json` are encrypted with the current Windows user credentials (`dpapi:` prefix + base64), no plaintext; old plaintext records are migrated on first save. Decryption is bound to the current user and machine; on another machine/user it falls back to an empty password rather than sending ciphertext to `AUTH`
- Console history keeps command text only: commands involving credentials or access control such as `AUTH`, `CONFIG SET` are not persisted, and no reply values are stored
- Request snapshots store input and output separately: only console commands run manually are recorded; background automatic requests are not; outputs over 16 KB are truncated so a large `GET` cannot bloat the snapshot file into a database copy; sensitive commands are excluded
- Revert carries connection and write-permission checks, and every revert leaves another record; there is no "quietly changed back"

## Performance

The biggest pitfall against remote instances (especially cross-DC or cluster) is "one round trip per command". This release addresses it:

- **Overview polling no longer queries type per key**: previously 2000 serial `TYPE` calls every 2 seconds; now batch `SCAN` + pipeline, sampling down to 500 keys with a 60-second cache. `MEMORY STATS` and `SLOWLOG LEN` are also cached 30 seconds, so the 2-second polling is just `INFO` + `DBSIZE`
- **Polling throttled by page**: 2 seconds on the Overview page; down to 12 seconds on Key Browser / Analysis / Slow Log / Console / History, avoiding background `INFO` polling. The backend also has heartbeat liveness: `PING` every 10 seconds, only judging disconnect after 2 consecutive failures (a slow query does not misfire); it closes the client and notifies the frontend via a `conn.lost` event, which enters a disconnected state waiting for manual reconnect
- **Cluster-aware scanning**: when connected to a cluster, `SCAN` walks masters one by one; the cursor carries the node index, and "load more" scans the whole cluster rather than only the connected node; cluster total key count sums across masters
- **Analysis sampling in concurrent batches**: 3000 keys split into 30 batches of 300 commands, run 8 concurrently, replacing a single pipeline of 9000 commands; timeout relaxed from 20s to 120s, so million-key instances no longer stall at "sampling key space"
- **Batch metadata**: `TYPE` / `TTL` / `OBJECT ENCODING` / `MEMORY USAGE` merged into one pipeline; opening a key drops from 4 round trips to 1
- **In-flight scan/analysis cancellable**: on duplicate start, instance switch, or disconnect, the previous long request's ctx is cancelled; concurrent batches exit as soon as possible instead of continuing to hit the remote. Short read/write commands still use an independent timeout and are unaffected

On the UI side:

- **No reload on page switch**: five pages stay mounted, switching only hides them; loaded key lists, scroll positions, console history, and analysis results are kept (first visible mount only, so no burst of requests at startup)
- **Virtual scrolling**: the key list renders only rows near the viewport; thousands of keys stay at frame rate
- **First screen prefetch 1000**: two batches at once, no need to click "load more" a dozen times; 500 per batch
- **Key detail cache**: revisiting a key opens instantly, no repeated request
  - Cache invalidates on: field value change / add / field delete, key rename, key delete, connection switch (whole page rebuild), and a write command run from the Console
  - The Console entry relies on the backend marking `CmdResult.wrote` ("whether this command actually changed data"), so read commands do not needlessly clear the cache
- **Rapid clicks do not race or mix data**: key detail requests carry an auto-increment sequence; when quickly clicking several keys, an older response that arrives late is discarded, so you never see "selected B but showing A"

## Known Limits

- Single active connection: one instance at a time; the multi-connection panel can switch but not run in parallel
- Cluster topology is read-only: parses `CLUSTER NODES` for role / slots / online state, no failover, slot migration, or resharding; sentinel mode does not show a master-replica topology
- History keeps only the latest 200 entries; values over 64 KB and keys over 16 KB offer no automatic revert (recorded only)
- Request snapshots keep only the latest 10000 entries; outputs over 16 KB are truncated; only manually run console commands are recorded, background automatic requests are not
- Complex write commands (`INCR`, `LPUSH`, multi-field `HSET`, `EVAL`, etc.) are recorded without one-click revert; handle manually via the reverse command in the record
- No offline RDB analysis, no audit log export
- The Profiler (MONITOR) only watches the directly connected node in a cluster, not every node; it does not aggregate command latency or slow-command statistics
- The key list is a `SCAN` sample, not a full snapshot (when keys are extremely many, the scanned set prevails)
- ZSET member names cannot be renamed in the UI (score only); LIST supports editing existing items only, no middle insertion
- DPAPI ciphertext is bound to the current Windows user and machine: copying the config file to another user/machine cannot decrypt it and falls back to an empty password that must be re-entered
- In-flight long requests are currently auto-cancelled only on "duplicate start / instance switch / disconnect"; there is no standalone "cancel" button on the page
- In-app update only self-replaces on Windows; other platforms (or an unwritable install directory such as `Program Files`, or `wails dev`) fall back to "Open download page" manual update
- Version detection prefers the `releases/latest` web redirect (no GitHub API quota used), so it keeps working from mainland China and shared egress IPs; release notes and `sha256` come from the `latest.json` shipped with the Release, then from the GitHub API. If neither is reachable the download still works, just without notes or digest verification

## Directory

```
redisscope/
├── main.go              Window and startup (1120×668, light background)
├── app.go               Connection management, heartbeat liveness, overview metrics, INFO parsing, persistence, theme sync
├── keys.go              Key operations, sampling analysis, slow log, console and tokenization
├── history.go            Operation history: pre-write snapshot, persistence, reverse revert
├── console.go           Console history persistence: sensitive command filter, dedupe/pin, 200 cap
├── reqlog.go            Request snapshot: console input/output history, persisted separately, 10000 cap, 16KB output truncation
├── favorites.go         Favorite commands: read / add / remove, persisted separately, 100 cap
├── export.go            Key-list CSV / JSON export: save dialog on disk, metadata only
├── topology.go          Cluster topology: parse CLUSTER NODES, master/replica role / slots / online state
├── profiler.go          MONITOR live watch: raw TCP subscription, command-line parsing, event push and teardown
├── update.go            In-app update: three-tier version check, streaming download + verification, progress events, self-replace entry
├── update_windows.go    Windows self-replace: generate the batch (rename → overwrite → relaunch → cleanup) and launch it windowless
├── update_other.go      Non-Windows placeholder: instructs manual replacement
├── update_test.go       Version compare / percentage / filename sanitize / live network checks (REDISSCOPE_LIVE=1)
├── secrets_windows.go    Connection password DPAPI encrypt/decrypt (crypt32, bound to current user/machine)
├── secrets_other.go     Non-Windows build placeholder (plaintext passthrough)
├── secrets_test.go      DPAPI round-trip and old-plaintext compatibility tests
├── history_test.go      History and revert end-to-end tests (needs local Redis)
├── reqlog_test.go       Request snapshot persistence: record / sensitive filter / truncation / cap / clear (local only)
├── frontend/src/
│   ├── App.tsx          Shell, nav, connection dialog, theme switch, disconnect events and polling throttle
│   ├── UpdateModal.tsx  Update dialog: check / notes / progress / restart-install, not closable while downloading
│   ├── ErrorBoundary.tsx Global error boundary: catches page render errors, no full-window white screen
│   ├── api.ts           Binding call wrapper
│   ├── ui.tsx           SVG charts (Sparkline / LineChart / Donut / Bars / HeatTiles)
│   ├── style.css        Theme variables and full-site styles
│   └── pages/           Dashboard / KeyBrowser / Analysis / SlowLog / Console / History / RequestLog / Topology / Profiler
├── docs/screenshots/     Screenshots used in this document
├── build/
│   ├── make_icon.py     Icon generation script (Pillow)
│   ├── appicon.png      1024 source icon
│   └── windows/icon.ico exe / taskbar icon
└── build/bin/RedisScope.exe
```
