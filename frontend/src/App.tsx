import { useEffect, useState, type ReactNode } from 'react'
import { api } from './api'
import ErrorBoundary from './ErrorBoundary'
import type { ConnConfig, ConnInfo, Overview, Page, UpdateInfo } from './types'
import { Icon } from './ui'
import UpdateModal from './UpdateModal'
import Dashboard from './pages/Dashboard'
import KeyBrowser from './pages/KeyBrowser'
import AnalysisPage from './pages/Analysis'
import SlowLogPage from './pages/SlowLog'
import ConsolePage from './pages/Console'
import HistoryPage from './pages/History'
import RequestLogPage from './pages/RequestLog'
import TopologyPage from './pages/Topology'
import ProfilerPage from './pages/Profiler'

interface Sample {
  t: number
  ops: number
  mem: number
  clients: number
  keys: number
}

const PAGE_META: Record<Page, { title: string; sub: string }> = {
  dash: { title: '概览', sub: '实时指标与键空间分布' },
  keys: { title: '键浏览', sub: '扫描、查看与编辑，大 key 分页加载' },
  analysis: { title: '分析', sub: '前缀热力图 · 大 key 排行 · TTL 分布' },
  slow: { title: '慢日志', sub: 'SLOWLOG 耗时排行' },
  console: { title: '命令台', sub: '直接执行 Redis 命令' },
  history: { title: '操作历史', sub: '改了什么 · 改前是什么 · 一键回退' },
  reqlog: { title: '请求日志', sub: '命令台输入与输出的留痕回看' },
  cluster: { title: '集群', sub: '主从角色 · 槽位区间 · 在线状态' },
  profiler: { title: 'Profiler', sub: 'MONITOR 实时命令流水' },
}

const PAGES: Page[] = ['dash', 'keys', 'analysis', 'slow', 'console', 'history', 'reqlog', 'cluster', 'profiler']

const THEME_KEY = 'redisscope.theme'
type Theme = 'light' | 'dark'

function readTheme(): Theme {
  const saved = localStorage.getItem(THEME_KEY)
  return saved === 'dark' ? 'dark' : 'light'
}

// 已连接时长：不足 1 小时显示 m:ss，超过 1 小时显示 h:mm:ss
function fmtUptime(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`
}

export default function App() {
  const [page, setPage] = useState<Page>('dash')
  const [theme, setTheme] = useState<Theme>(readTheme)
  const [conn, setConn] = useState<ConnInfo>({ connected: false })
  const [cfg, setCfg] = useState<ConnConfig | null>(null)
  const [overview, setOverview] = useState<Overview | null>(null)
  const [history, setHistory] = useState<Sample[]>([])
  const [conns, setConns] = useState<ConnConfig[]>([])
  const [modal, setModal] = useState(false)
  const [booting, setBooting] = useState(true)
  // 每次切换连接 +1，用 key 强制各页面重建，避免残留上一个实例的数据
  const [epoch, setEpoch] = useState(0)
  // 每次进入历史页或发生写操作 +1，让历史列表重新拉一次
  const [histNonce, setHistNonce] = useState(0)
  // 每次进入请求日志页 +1，让快照列表重新拉一次
  const [reqNonce, setReqNonce] = useState(0)
  // 命令台等外部写操作后 +1，让键浏览丢掉过期的详情缓存
  const [writeNonce, setWriteNonce] = useState(0)
  const [toast, setToast] = useState<{ msg: string; err?: boolean } | null>(null)
  // 每秒走一格，用来刷新"已连接多久"
  const [nowTick, setNowTick] = useState(() => Date.now())

  // 应用内更新：appVer 常驻侧栏，updateOpen 控制弹窗，
  // newVer 非空表示启动时静默检查发现新版本，用于顶栏徽标提示
  const [appVer, setAppVer] = useState('')
  const [updateOpen, setUpdateOpen] = useState(false)
  const [newVer, setNewVer] = useState<UpdateInfo | null>(null)

  useEffect(() => {
    const id = window.setInterval(() => setNowTick(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [])

  const notify = (msg: string, err = false) => {
    setToast({ msg, err })
    window.setTimeout(() => setToast(null), 2600)
  }

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    localStorage.setItem(THEME_KEY, theme)
    api.setTheme(theme === 'dark').catch(() => {})
  }, [theme])

  const toggleTheme = () => setTheme((t) => (t === 'light' ? 'dark' : 'light'))

  useEffect(() => {
    void init()
    api
      .initialPage()
      .then((p) => {
        if (p && p !== 'dash') setPage(p as Page)
      })
      .catch(() => {})
    // 仅在显式指定 REDISSCOPE_THEME 时覆盖本地偏好
    api
      .initialTheme()
      .then((t) => {
        if (t === 'dark' || t === 'light') setTheme(t as Theme)
      })
      .catch(() => {})
  }, [])

  // 启动 3 秒后静默检查一次更新：有新版本才在顶栏亮徽标，查不到就什么也不做。
  // 传 false 走本地缓存（1 小时内有效），避免每次开窗都打一次 GitHub。
  useEffect(() => {
    api.appVersion().then(setAppVer).catch(() => {})
    const id = window.setTimeout(() => {
      api
        .checkUpdate(false)
        .then((res) => {
          if (res && res.hasUpdate) {
            setNewVer(res)
            notify(`发现新版本 v${res.latest}，点右上角徽标可更新`)
          }
        })
        .catch(() => {})
    }, 3000)
    return () => window.clearTimeout(id)
  }, [])

  // 后端心跳探活失败会推 conn.lost：标记离线、取消在途扫描/分析，停止后续轮询，等用户手动重连
  useEffect(() => {
    const off = window.runtime?.EventsOn?.('conn.lost', () => {
      void api.cancelActive().catch(() => {})
      setConn({ connected: false })
    })
    return () => off?.()
  }, [])

  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key >= '1' && e.key <= '9') {
        e.preventDefault()
        go(PAGES[Number(e.key) - 1])
      }
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [])

  // 切页统一走 go()：进历史页时顺手刷新，才看得到刚在别的页面做的修改
  function go(p: Page) {
    setPage(p)
    if (p === 'history') setHistNonce((n) => n + 1)
    if (p === 'reqlog') setReqNonce((n) => n + 1)
  }

  async function init() {
    try {
      const list = await api.listConnections()
      setConns(list)
      const target: ConnConfig =
        list[0] ?? { id: '', name: '本地 Redis', addr: '127.0.0.1:6379', password: '', db: 0, readonly: false }
      const o = await api.connect(target)
      setCfg(target)
      setOverview(o)
      setConn(await api.connectionInfo())
      setHistory([{ t: o.timestamp, ops: o.opsPerSec, mem: o.usedMemory, clients: o.clients, keys: o.totalKeys }])
    } catch {
      setModal(true)
    } finally {
      setBooting(false)
    }
  }

  useEffect(() => {
    if (!conn.connected) return
    // 概览页 2 秒一轮；停在别的页面时降到 12 秒，避免后台一直打 INFO 轮询
    const interval = page === 'dash' ? 2000 : 12000
    const timer = window.setInterval(async () => {
      try {
        const o = await api.overview()
        setOverview(o)
        setHistory((h) => [...h.slice(-59), { t: o.timestamp, ops: o.opsPerSec, mem: o.usedMemory, clients: o.clients, keys: o.totalKeys }])
      } catch {
        setConn({ connected: false })
      }
    }, interval)
    return () => window.clearInterval(timer)
  }, [conn.connected, page])

  async function doConnect(c: ConnConfig) {
    void api.cancelActive().catch(() => {}) // 收口上一个实例的在途扫描/分析
    const o = await api.connect(c)
    setCfg(c)
    setOverview(o)
    setConn(await api.connectionInfo())
    setHistory([{ t: o.timestamp, ops: o.opsPerSec, mem: o.usedMemory, clients: o.clients, keys: o.totalKeys }])
    setConns(await api.listConnections())
    setEpoch((e) => e + 1) // 让各页面按新连接重新加载
    setModal(false)
    notify(`已连接 ${c.addr}`)
  }

  // 只读切换不重连：后端只翻转内存标志，guardWrite 实时读取，立即生效
  async function toggleReadonly() {
    if (!cfg) return
    const next = !cfg.readonly
    try {
      await api.setReadonly(next)
      setCfg({ ...cfg, readonly: next })
      setConn((c) => ({ ...c, readonly: next }))
    } catch (e) {
      notify(String(e), true)
    }
  }

  const connected = conn.connected
  const isFill = page === 'keys' || page === 'console' || page === 'history' || page === 'reqlog' || page === 'profiler'
  const meta = PAGE_META[page]

  return (
    <ErrorBoundary onReset={() => setPage('dash')}>
      <div className="shell">
      <aside className="sidebar">
        <div className="brand">
          <img className="brand-mark" src="/icon.png" alt="RedisScope" />
          <div className="brand-text">
            <b>RedisScope</b>
            <span>redis insight desk</span>
          </div>
        </div>

        <nav className="nav">
          {PAGES.map((p) => (
            <button key={p} className={`nav-item ${page === p ? 'active' : ''}`} onClick={() => go(p)}>
              <Icon name={p} />
              <span>{PAGE_META[p].title}</span>
              {p === 'keys' && overview && <span className="count">{overview.totalKeys}</span>}
            </button>
          ))}
        </nav>

        <div className="side-foot">
          <div className="conn-card">
            <div className="row1">
              <span className={`dot ${connected ? 'on' : 'off'}`} />
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{conn.addr || cfg?.addr || '未连接'}</span>
            </div>
            <div className="conn-meta">
              <span>db{conn.db ?? 0}</span>
              <span>{conn.readonly ? '只读' : '可写'}</span>
              <span
                title={connected ? `连接建立于 ${conn.since ?? ''}` : undefined}
              >
                {connected ? `已连接 ${fmtUptime(nowTick - (conn.sinceMs ?? nowTick))}` : '离线'}
              </span>
            </div>
            <div style={{ display: 'flex', gap: 6, marginTop: 2 }}>
              <button className="btn sm" style={{ flex: 1 }} onClick={() => setModal(true)}>
                切换连接
              </button>
              {connected && (
                <button
                  className="btn sm ghost"
                  onClick={async () => {
                    await api.disconnect()
                    setConn({ connected: false })
                    notify('已断开')
                  }}
                >
                  断开
                </button>
              )}
            </div>
          </div>
          <div className="app-foot-row">
            <span className="app-ver" onClick={() => setUpdateOpen(true)} title="检查更新">
              {appVer ? `v${appVer}` : 'v—'}
            </span>
            <span
              style={{ cursor: 'pointer' }}
              onClick={() => setUpdateOpen(true)}
              title="检查更新"
            >
              {newVer?.hasUpdate ? `可更新 v${newVer.latest}` : '检查更新'}
            </span>
          </div>
        </div>
      </aside>

      <main className="main">
        <header className="topbar">
          <h1>{meta.title}</h1>
          <span className="sub">{meta.sub}</span>
          <div className="spacer" />
          {connected && overview && (
            <>
              <span className="chip" onClick={() => setPage('dash')}>
                <span className="dot on" style={{ width: 6, height: 6 }} />
                {overview.version} · {overview.mode || 'standalone'}
              </span>
              <button className={`chip ${conn.readonly ? 'on' : ''}`} onClick={toggleReadonly} title="只读模式下拦截所有写命令">
                {conn.readonly ? '只读模式' : '可写模式'}
              </button>
            </>
          )}
          {newVer?.hasUpdate && (
            <button
              className="chip new-ver"
              onClick={() => setUpdateOpen(true)}
              title={`发现新版本 v${newVer.latest}，点击查看更新说明`}
            >
              ↑ v{newVer.latest} 可更新
            </button>
          )}
          <button className="chip" onClick={toggleTheme} title="切换日间 / 夜间模式">
            {theme === 'light' ? '☾ 夜间' : '☀ 日间'}
          </button>
        </header>

        <div className={`content${isFill ? ' is-fill' : ''}`}>
          {booting ? (
            <div className="spinner-wrap">
              <div className="spinner" /> 正在连接…
            </div>
          ) : !connected ? (
            <div className="empty">
              <div className="empty-mark">◍</div>
              <div className="empty-title">尚未连接 Redis</div>
              <div className="empty-hint">填一个地址就能开始。默认 127.0.0.1:6379，若实例设了密码请一并填写。</div>
              <button className="btn primary" style={{ marginTop: 6 }} onClick={() => setModal(true)}>
                新建连接
              </button>
              {cfg && (
                <button
                  className="btn sm"
                  style={{ marginTop: 6 }}
                  onClick={async () => {
                    try {
                      await doConnect(cfg)
                    } catch (e) {
                      notify(String(e), true)
                    }
                  }}
                >
                  重连上次实例
                </button>
              )}
            </div>
          ) : (
            <div className="page-stack">
              <Pane key={`dash-${epoch}`} show={page === 'dash'}>
                <Dashboard overview={overview} history={history} />
              </Pane>
              <Pane key={`keys-${epoch}`} show={page === 'keys'}>
                <KeyBrowser
                  notify={notify}
                  refreshToken={writeNonce}
                  onChanged={() => {
                    void refresh()
                    setHistNonce((n) => n + 1)
                  }}
                />
              </Pane>
              <Pane key={`analysis-${epoch}`} show={page === 'analysis'}>
                <AnalysisPage notify={notify} />
              </Pane>
              <Pane key={`slow-${epoch}`} show={page === 'slow'}>
                <SlowLogPage />
              </Pane>
              <Pane key={`console-${epoch}`} show={page === 'console'}>
                <ConsolePage
                  notify={notify}
                  onChanged={() => {
                    void refresh()
                    setHistNonce((n) => n + 1)
                    setWriteNonce((n) => n + 1)
                  }}
                />
              </Pane>
              <Pane key={`history-${epoch}`} show={page === 'history'}>
                <HistoryPage
                  conn={conn}
                  refreshKey={histNonce}
                  notify={notify}
                  onChanged={() => {
                    void refresh()
                    setWriteNonce((n) => n + 1)
                  }}
                />
              </Pane>
              <Pane key={`reqlog-${epoch}`} show={page === 'reqlog'}>
                <RequestLogPage refreshKey={reqNonce} notify={notify} />
              </Pane>
              <Pane key={`cluster-${epoch}`} show={page === 'cluster'}>
                <TopologyPage />
              </Pane>
              <Pane key={`profiler-${epoch}`} show={page === 'profiler'}>
                <ProfilerPage />
              </Pane>
            </div>
          )}
        </div>
      </main>

      {modal && (
        <ConnectModal
          saved={conns}
          initial={cfg}
          onClose={() => setModal(false)}
          onConnect={doConnect}
          onRemove={async (id) => {
            await api.removeConnection(id)
            setConns(await api.listConnections())
          }}
          notify={notify}
        />
      )}

      <UpdateModal
        open={updateOpen}
        onClose={() => setUpdateOpen(false)}
        notify={notify}
        onChecked={(info) => setNewVer(info && info.hasUpdate ? info : null)}
      />

      {toast && <div className={`toast ${toast.err ? 'err' : ''}`}>{toast.msg}</div>}
      </div>
    </ErrorBoundary>
  )

  async function refresh() {
    try {
      setOverview(await api.overview())
    } catch {
      /* ignore */
    }
  }
}

// Pane 让页面常驻：切走只隐藏不卸载，页内状态与已加载数据保留；
// 但第一次可见时才挂载，避免启动瞬间把每个页面的重请求都发出去。
function Pane({ show, children }: { show: boolean; children: ReactNode }) {
  const [mounted, setMounted] = useState(show)
  useEffect(() => {
    if (show && !mounted) setMounted(true)
  }, [show, mounted])
  return (
    <div className="pane" style={{ display: show ? 'flex' : 'none' }}>
      {mounted ? children : null}
    </div>
  )
}

function ConnectModal(props: {
  saved: ConnConfig[]
  initial: ConnConfig | null
  onClose: () => void
  onConnect: (c: ConnConfig) => Promise<void>
  onRemove: (id: string) => Promise<void>
  notify: (msg: string, err?: boolean) => void
}) {
  const [addr, setAddr] = useState(props.initial?.addr || '127.0.0.1:6379')
  const [password, setPassword] = useState(props.initial?.password || '')
  const [db, setDb] = useState(props.initial?.db ?? 0)
  const [name, setName] = useState(props.initial?.name || '本地 Redis')
  const [readonly, setReadonly] = useState(props.initial?.readonly ?? false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')

  const cfg = (): ConnConfig => ({
    id: props.initial?.id || '',
    name,
    addr,
    password,
    db,
    readonly,
  })

  async function test() {
    setBusy(true)
    setErr('')
    try {
      const v = await api.testConnection(cfg())
      props.notify(`连接成功 · Redis ${v || ''}`)
    } catch (e) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  async function submit() {
    setBusy(true)
    setErr('')
    try {
      await props.onConnect(cfg())
    } catch (e) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  // 历史连接点一下就切过去，不用再填表单
  async function connectSaved(s: ConnConfig) {
    setBusy(true)
    setErr('')
    try {
      await props.onConnect(s)
    } catch (e) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="modal-mask" onMouseDown={(e) => e.target === e.currentTarget && props.onClose()}>
      <div className="modal">
        <h2>连接 Redis</h2>
        <p className="hint">支持单机与带密码实例；WSL 里的 Redis 同样走 127.0.0.1。</p>

        <div className="field">
          <label>名称</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 90px', gap: 10 }}>
          <div className="field">
            <label>地址 host:port</label>
            <input className="input mono" value={addr} onChange={(e) => setAddr(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && submit()} />
          </div>
          <div className="field">
            <label>DB</label>
            <input className="input mono" type="number" min={0} value={db} onChange={(e) => setDb(Number(e.target.value))} />
          </div>
        </div>
        <div className="field">
          <label>密码（无则留空）</label>
          <input className="input mono" type="password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </div>

        <label style={{ display: 'flex', gap: 8, alignItems: 'center', fontSize: 12.5, color: 'var(--muted)' }}>
          <input type="checkbox" checked={readonly} onChange={(e) => setReadonly(e.target.checked)} />
          只读模式：拦截所有写命令
        </label>

        {props.saved.length > 0 && (
          <div className="field">
            <label>已保存的连接（点击直接切换）</label>
            <div className="saved-list">
              {props.saved.map((s) => (
                <div key={s.id} className="saved-item" onClick={() => !busy && void connectSaved(s)}>
                  <span className="saved-name">
                    {s.readonly ? '🔒 ' : ''}
                    {s.name}
                  </span>
                  <span className="addr">
                    {s.addr} / db{s.db}
                  </span>
                  <button
                    className="btn sm ghost right"
                    onClick={async (e) => {
                      e.stopPropagation()
                      await props.onRemove(s.id)
                    }}
                  >
                    删除
                  </button>
                </div>
              ))}
            </div>
          </div>
        )}

        {err && <div style={{ color: 'var(--danger)', fontSize: 12, wordBreak: 'break-all' }}>{err}</div>}

        <div className="modal-actions">
          <button className="btn ghost" onClick={test} disabled={busy}>
            测试连接
          </button>
          <button className="btn" onClick={props.onClose}>
            取消
          </button>
          <button className="btn primary" onClick={submit} disabled={busy}>
            {busy ? '连接中…' : '连接'}
          </button>
        </div>
      </div>
    </div>
  )
}