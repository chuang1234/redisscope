import { useEffect, useMemo, useState } from 'react'
import { api } from '../api'
import type { ConnInfo, OpRecord } from '../types'
import { Empty, fmtNum, Spinner } from '../ui'

const KIND_COLOR: Record<string, string> = {
  string: 'var(--ok)',
  'hash-field': '#3b82f6',
  'set-member': '#d97706',
  'zset-member': '#8b5cf6',
  'delete-keys': 'var(--danger)',
  expire: '#ea580c',
  rename: '#0891b2',
  revert: 'var(--muted)',
  other: 'var(--muted-2)',
}

function fmtTime(ms: number): string {
  const d = new Date(ms)
  const now = new Date()
  const hm = d.toLocaleTimeString('zh-CN', { hour12: false })
  if (d.toDateString() === now.toDateString()) return hm
  const md = `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  return `${md} ${hm.slice(0, 5)}`
}

function preview(s: string, n = 64): string {
  const one = (s || '').replace(/\s+/g, ' ').trim()
  if (!one) return ''
  return one.length > n ? `${one.slice(0, n)}…` : one
}

function stateText(r: OpRecord): string {
  if (r.reverted) return '已回退'
  if (r.undoable) return '可回退'
  return '仅留痕'
}

function ttlText(v: string, n: number): string {
  const sec = Number(v)
  if (!Number.isFinite(sec)) return n > 0 ? `${n} 秒` : '永久'
  if (sec < 0) return '永久'
  return `${sec} 秒`
}

export default function HistoryPage({
  conn,
  refreshKey,
  notify,
  onChanged,
}: {
  conn: ConnInfo
  refreshKey: number
  notify: (msg: string, err?: boolean) => void
  onChanged: () => void
}) {
  const [rows, setRows] = useState<OpRecord[]>([])
  const [sel, setSel] = useState('')
  const [q, setQ] = useState('')
  const [onlyUndo, setOnlyUndo] = useState(false)
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [path, setPath] = useState('')

  useEffect(() => {
    void load()
    api.historyPath().then(setPath).catch(() => {})
  }, [refreshKey])

  async function load() {
    setLoading(true)
    try {
      const list = await api.opHistory(200)
      setRows(list ?? [])
      setSel((prev) => (prev && list.some((r) => r.id === prev) ? prev : list[0]?.id || ''))
    } catch (e) {
      notify(String(e), true)
    } finally {
      setLoading(false)
    }
  }

  const filtered = useMemo(() => {
    const kw = q.trim().toLowerCase()
    return rows.filter((r) => {
      if (onlyUndo && !(r.undoable && !r.reverted)) return false
      if (!kw) return true
      const hay = `${r.key} ${r.field || ''} ${r.title} ${r.command} ${r.note} ${(r.keys || []).join(' ')}`
      return hay.toLowerCase().includes(kw)
    })
  }, [rows, q, onlyUndo])

  const cur = rows.find((r) => r.id === sel) || null
  const connMatch = !!cur && conn.connected && cur.addr === (conn.addr || '') && cur.db === (conn.db ?? 0)
  const canRevert = !!cur && cur.undoable && !cur.reverted && connMatch

  async function doRevert() {
    if (!cur) return
    if (!connMatch) {
      notify(`这条记录来自 ${cur.addr}/db${cur.db}，请先切换回该连接`, true)
      return
    }
    if (!window.confirm(`回退这次修改？\n\n${cur.title} ${cur.key}\n${cur.note || ''}\n\n回退会立即写回 Redis，并作为一条新记录留在历史里。`)) {
      return
    }
    setBusy(true)
    try {
      const rec = await api.revertOp(cur.id)
      notify(rec?.revertInfo || '已回退')
      await load()
      onChanged() // 通知键浏览页清详情缓存、重拉当前键，并刷新概览指标
    } catch (e) {
      notify(String(e), true)
    } finally {
      setBusy(false)
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text)
      notify('已复制反向命令')
    } catch {
      notify('复制失败，请手动选中', true)
    }
  }

  async function clearAll() {
    if (!window.confirm('清空全部操作历史？回退依据会一起删除，且不可恢复。')) return
    try {
      await api.clearHistory()
      setRows([])
      setSel('')
      notify('历史已清空')
    } catch (e) {
      notify(String(e), true)
    }
  }

  return (
    <div className="history-layout">
      <section className="op-panel">
        <div className="panel-head">
          <div className="search-row">
            <input
              className="input"
              placeholder="按键名、命令或说明过滤…"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
            <button className={`btn sm ${onlyUndo ? 'primary' : 'ghost'}`} onClick={() => setOnlyUndo((v) => !v)}>
              可回退
            </button>
            <button className="btn sm" onClick={load} disabled={loading}>
              刷新
            </button>
          </div>
          <div className="op-hint">
            <span>
              {fmtNum(rows.length)} 条 · 保留最近 200 条
              {path ? ` · ${path}` : ''}
            </span>
            <button className="btn sm ghost" onClick={clearAll}>
              清空
            </button>
          </div>
        </div>

        <div className="op-list">
          {loading && rows.length === 0 ? (
            <Spinner text="读取操作历史…" />
          ) : filtered.length === 0 ? (
            <Empty
              title={rows.length === 0 ? '还没有操作记录' : '没有匹配的记录'}
              hint={
                rows.length === 0
                  ? '在「键浏览」里改值、删字段、改 TTL、删键，或在「命令台」执行写命令，都会自动记到这里，并附上回退依据。'
                  : '换个关键词，或取消「可回退」筛选。'
              }
            />
          ) : (
            filtered.map((r) => (
              <div
                key={r.id}
                className={`op-row ${sel === r.id ? 'active' : ''}`}
                onClick={() => setSel(r.id)}
              >
                <span className="op-time">{fmtTime(r.time)}</span>
                <span
                  className="op-tag"
                  style={{
                    color: KIND_COLOR[r.kind] || 'var(--muted)',
                    borderColor: `${KIND_COLOR[r.kind] || 'var(--muted)'}55`,
                  }}
                >
                  {r.title}
                </span>
                <span className="op-key mono">
                  {r.key || (r.keys?.length ? `${r.keys.length} 个键` : '—')}
                  {r.field ? <em> · {r.field}</em> : null}
                </span>
                <span className={`op-state ${r.reverted ? 'done' : r.undoable ? 'can' : ''}`}>{stateText(r)}</span>
              </div>
            ))
          )}
        </div>
      </section>

      <section className="op-detail-panel">
        {!cur ? (
          <Empty title="选中一条记录" hint="左侧挑一条，这里会列出修改前后的值和等价的反向命令。" />
        ) : (
          <>
            <div className="detail-head">
              <span className="k" style={{ color: KIND_COLOR[cur.kind] || 'var(--text)' }}>
                {cur.title}
              </span>
              <div style={{ flex: 1 }} />
              <span className={`chip ${cur.reverted ? 'on' : ''}`}>{stateText(cur)}</span>
            </div>
            <div className="detail-meta">
              <span>
                时间 <b>{new Date(cur.time).toLocaleString('zh-CN', { hour12: false })}</b>
              </span>
              <span>
                连接 <b>{cur.addr}/db{cur.db}</b>
              </span>
            </div>

            <div className="op-detail-body">
              {cur.command && (
                <div className="op-sec">
                  <label>来源命令</label>
                  <pre className="op-pre">{cur.command}</pre>
                </div>
              )}

              {cur.kind === 'revert' ? (
                <div className="op-sec">
                  <label>回退结果</label>
                  <pre className="op-pre">{cur.revertInfo || cur.note || '已回退'}</pre>
                </div>
              ) : cur.kind === 'delete-keys' ? (
                <div className="op-sec">
                  <label>被删除的键（{cur.keys?.length || 1}）</label>
                  <pre className="op-pre">
                    {(cur.keys || [cur.key]).map((k) => `${k}${cur.types?.[k] ? `  [${cur.types[k]}]` : ''}`).join('\n')}
                  </pre>
                  <div className="op-sub">
                    有快照：{Object.keys(cur.dumps || {}).length} 个 · 无快照：
                    {(cur.keys || []).length - Object.keys(cur.dumps || {}).length} 个
                  </div>
                </div>
              ) : cur.kind === 'expire' ? (
                <div className="op-sec">
                  <label>TTL 变化</label>
                  <pre className="op-pre">
                    {ttlText(cur.before, Number(cur.before))} → {ttlText(cur.after, Number(cur.after))}
                  </pre>
                </div>
              ) : (
                <>
                  <div className="op-sec">
                    <label>修改前</label>
                    <pre className="op-pre">
                      {cur.before
                        ? preview(cur.before, 4000)
                        : cur.existed
                          ? '（空值）'
                          : '（这个键原本不存在）'}
                    </pre>
                  </div>
                  {(cur.after || cur.kind === 'rename') && (
                    <div className="op-sec">
                      <label>修改后</label>
                      <pre className="op-pre">
                        {cur.kind === 'rename' ? cur.after : preview(cur.after, 4000) || '（空值）'}
                      </pre>
                    </div>
                  )}
                </>
              )}

              {cur.note && cur.kind !== 'revert' && <div className="notice" style={{ marginTop: 10 }}>{cur.note}</div>}

              {cur.undoHint && (
                <div className="op-sec">
                  <label>等价的反向命令</label>
                  <pre className="op-pre">{cur.undoHint}</pre>
                  <button className="btn sm ghost" onClick={() => copy(cur.undoHint)}>
                    复制命令
                  </button>
                </div>
              )}

              {cur.reverted && (
                <div className="notice" style={{ marginTop: 10 }}>
                  已于 {new Date(cur.revertedAt).toLocaleString('zh-CN', { hour12: false })} 回退：
                  {cur.revertInfo || '已恢复'}
                </div>
              )}
            </div>

            <div className="op-actions">
              {!cur.reverted && cur.undoable && !connMatch && (
                <span className="muted" style={{ fontSize: 11.5 }}>
                  当前连的不是 {cur.addr}/db{cur.db}
                </span>
              )}
              <div style={{ flex: 1 }} />
              <button className="btn primary" disabled={!canRevert || busy} onClick={doRevert}>
                {busy ? '回退中…' : '回退这次修改'}
              </button>
            </div>
          </>
        )}
      </section>
    </div>
  )
}