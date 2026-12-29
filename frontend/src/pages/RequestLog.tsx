import { useEffect, useMemo, useState } from 'react'
import { api } from '../api'
import type { ReqEntry } from '../types'
import { Empty, fmtNum, Spinner } from '../ui'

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

export default function RequestLogPage({
  refreshKey,
  notify,
}: {
  refreshKey: number
  notify: (msg: string, err?: boolean) => void
}) {
  const [rows, setRows] = useState<ReqEntry[]>([])
  const [sel, setSel] = useState('')
  const [q, setQ] = useState('')
  const [onlyErr, setOnlyErr] = useState(false)
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [path, setPath] = useState('')

  useEffect(() => {
    void load()
    api.requestLogPath().then(setPath).catch(() => {})
  }, [refreshKey])

  async function load() {
    setLoading(true)
    try {
      const list = await api.requestLog(10000)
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
      if (onlyErr && r.kind !== 'error') return false
      if (!kw) return true
      return `${r.command} ${r.output} ${r.addr}`.toLowerCase().includes(kw)
    })
  }, [rows, q, onlyErr])

  const cur = rows.find((r) => r.id === sel) || null

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text)
      notify('已复制命令')
    } catch {
      notify('复制失败，请手动选中', true)
    }
  }

  async function clearAll() {
    if (!window.confirm('清空全部请求快照？输入与输出记录会一起删除，且不可恢复。')) return
    setBusy(true)
    try {
      await api.clearRequestLog()
      setRows([])
      setSel('')
      notify('快照已清空')
    } catch (e) {
      notify(String(e), true)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="history-layout">
      <section className="op-panel">
        <div className="panel-head">
          <div className="search-row">
            <input
              className="input"
              placeholder="按命令、输出或地址过滤…"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
            <button className={`btn sm ${onlyErr ? 'primary' : 'ghost'}`} onClick={() => setOnlyErr((v) => !v)}>
              仅失败
            </button>
            <button className="btn sm" onClick={load} disabled={loading}>
              刷新
            </button>
          </div>
          <div className="op-hint">
            <span>
              {fmtNum(rows.length)} 条 · 保留最近 10000 条
              {path ? ` · ${path}` : ''}
            </span>
            <button className="btn sm ghost" onClick={clearAll} disabled={busy}>
              清空
            </button>
          </div>
        </div>

        <div className="op-list">
          {loading && rows.length === 0 ? (
            <Spinner text="读取请求快照…" />
          ) : filtered.length === 0 ? (
            <Empty
              title={rows.length === 0 ? '还没有请求快照' : '没有匹配的记录'}
              hint={
                rows.length === 0
                  ? '在「命令台」执行的命令，输入与输出都会自动记到这里，重启后仍可回看。'
                  : '换个关键词，或取消「仅失败」筛选。'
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
                <span className={`op-tag ${r.kind === 'error' ? 'tag-err' : 'tag-ok'}`}>
                  {r.kind === 'error' ? '失败' : '成功'}
                </span>
                <span className="op-key mono">{preview(r.command, 48) || '—'}</span>
                <span className="op-state">{r.elapsedMs.toFixed(1)} ms</span>
              </div>
            ))
          )}
        </div>
      </section>

      <section className="op-detail-panel">
        {!cur ? (
          <Empty title="选中一条快照" hint="左侧挑一条，这里会列出输入命令与完整输出。" />
        ) : (
          <>
            <div className="detail-head">
              <span className={`k ${cur.kind === 'error' ? 'text-err' : 'text-ok'}`}>{cur.command}</span>
              <div style={{ flex: 1 }} />
              <span className={`chip ${cur.kind === 'error' ? '' : 'on'}`}>
                {cur.kind === 'error' ? '失败' : '成功'}
              </span>
              {cur.wrote && <span className="chip">写操作</span>}
            </div>
            <div className="detail-meta">
              <span>
                时间 <b>{new Date(cur.time).toLocaleString('zh-CN', { hour12: false })}</b>
              </span>
              <span>
                连接 <b>{cur.addr}/db{cur.db}</b>
              </span>
              <span>
                耗时 <b>{cur.elapsedMs.toFixed(1)} ms</b>
              </span>
            </div>

            <div className="op-detail-body">
              <div className="op-sec">
                <label>输入命令</label>
                <pre className="op-pre">{cur.command}</pre>
                <button className="btn sm ghost" onClick={() => copy(cur.command)}>
                  复制命令
                </button>
              </div>

              <div className="op-sec">
                <label>输出</label>
                <pre className="op-pre">{cur.output || '（空值）'}</pre>
              </div>
            </div>
          </>
        )}
      </section>
    </div>
  )
}
