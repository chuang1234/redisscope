import { useEffect, useState } from 'react'
import { api } from '../api'
import type { SlowEntry } from '../types'
import { Card, Empty, fmtNum, Spinner } from '../ui'

export default function SlowLogPage() {
  const [rows, setRows] = useState<SlowEntry[]>([])
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    void load()
  }, [])

  async function load() {
    setLoading(true)
    setErr('')
    try {
      setRows(await api.slowLog(128))
    } catch (e) {
      setErr(String(e))
    } finally {
      setLoading(false)
    }
  }

  const max = Math.max(...rows.map((r) => r.durationUs), 1)

  return (
    <>
      <div className="toolbar">
        <span className="muted" style={{ fontSize: 12 }}>
          只记录超过 slowlog-log-slower-than（默认 10000 微秒）的命令。
        </span>
        <div className="grow" />
        <button className="btn primary" onClick={load} disabled={loading}>
          {loading ? '刷新中…' : '刷新'}
        </button>
      </div>

      {err && <div className="card" style={{ padding: 14, color: 'var(--danger)' }}>{err}</div>}

      {loading && rows.length === 0 ? (
        <Spinner text="读取 SLOWLOG…" />
      ) : rows.length === 0 ? (
        <Card title="还没有慢日志">
          <Empty
            title="SLOWLOG 是空的"
            hint="当前没有超过阈值的命令。想验证面板可以把阈值临时调低：CONFIG SET slowlog-log-slower-than 0，然后执行几条命令再刷新。"
          />
        </Card>
      ) : (
        <Card title={`最近 ${rows.length} 条慢命令`} subtitle="耗时越长条越红，单位毫秒">
          <table className="data slow-table">
            <thead>
              <tr>
                <th style={{ width: 56 }}>#</th>
                <th style={{ width: 150 }}>时间</th>
                <th style={{ width: 96 }}>命令</th>
                <th>参数</th>
                <th style={{ width: 130 }}>耗时</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => {
                const ms = r.durationUs / 1000
                const ratio = r.durationUs / max
                const color = ratio > 0.66 ? '#f43f5e' : ratio > 0.33 ? '#fbbf24' : '#38bdf8'
                return (
                  <tr key={r.id}>
                    <td className="idx">{r.id}</td>
                    <td style={{ whiteSpace: 'nowrap' }}>
                      {new Date(r.time * 1000).toLocaleString('zh-CN', { hour12: false })}
                    </td>
                    <td>
                      <span style={{ color: 'var(--err-text)' }}>{r.command}</span>
                    </td>
                    <td>
                      <div className="ellipsis" title={r.args.join(' ')}>
                        {r.args.slice(1).join(' ') || '—'}
                      </div>
                    </td>
                    <td className="dur">
                      {ms.toFixed(2)} ms
                      <div className="dur-bar" style={{ width: `${Math.max(ratio * 100, 4)}%`, background: color }} />
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
          <div className="pager">
            <span>共 {fmtNum(rows.length)} 条</span>
            <span className="muted">阈值调整：CONFIG SET slowlog-log-slower-than 1000</span>
          </div>
        </Card>
      )}
    </>
  )
}