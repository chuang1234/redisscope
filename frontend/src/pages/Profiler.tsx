import { useEffect, useRef, useState } from 'react'
import { api } from '../api'
import type { MonitorEntry } from '../types'
import { Card, Empty, fmtNum } from '../ui'

const MAX_ENTRIES = 10000

// 常见写命令，命中后用暖色标注，便于在流水里分辨读写
const WRITE_CMDS = new Set([
  'SET', 'SETEX', 'SETNX', 'MSET', 'DEL', 'UNLINK', 'RENAME', 'RENAMENX', 'EXPIRE', 'PEXPIRE', 'EXPIREAT', 'PERSIST',
  'HSET', 'HSETNX', 'HDEL', 'HMSET', 'LPUSH', 'RPUSH', 'LPOP', 'RPOP', 'LREM', 'LSET',
  'SADD', 'SREM', 'ZADD', 'ZREM', 'ZINCRBY', 'SMOVE', 'SINTERSTORE', 'SETBIT',
  'APPEND', 'INCR', 'DECR', 'INCRBY', 'DECRBY', 'INCRBYFLOAT', 'GETSET', 'GETDEL',
  'FLUSHDB', 'FLUSHALL', 'COPY', 'MOVE',
])

export default function ProfilerPage() {
  const [entries, setEntries] = useState<MonitorEntry[]>([])
  const [listening, setListening] = useState(false)
  const [paused, setPaused] = useState(false)
  const [autoScroll, setAutoScroll] = useState(true)
  const [filter, setFilter] = useState('')
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)

  const pausedRef = useRef(false)
  const listRef = useRef<HTMLDivElement>(null)

  pausedRef.current = paused

  useEffect(() => {
    const onMessage = (payload?: unknown) => {
      const e = payload as MonitorEntry
      if (!e || typeof e.command !== 'string') return
      // 暂停时先不追加，避免看历史时被新流水冲掉；恢复后继续
      if (pausedRef.current) return
      setEntries((prev) => {
        const next = prev.length >= MAX_ENTRIES ? prev.slice(prev.length - MAX_ENTRIES + 1) : prev.slice()
        next.push(e)
        return next
      })
    }
    const onStopped = (payload?: unknown) => {
      const r = typeof payload === 'string' ? payload : ''
      setReason(r)
      setListening(false)
    }
    const offMsg = window.runtime?.EventsOn?.('monitor.message', onMessage)
    const offStop = window.runtime?.EventsOn?.('monitor.stopped', onStopped)
    return () => {
      offMsg?.()
      offStop?.()
    }
  }, [])

  // 离开页面/卸载时停止订阅，避免后台一直占用一条 MONITOR 连接
  useEffect(() => {
    return () => {
      void api.stopMonitor().catch(() => {})
    }
  }, [])

  useEffect(() => {
    if (autoScroll && listRef.current) {
      listRef.current.scrollTop = listRef.current.scrollHeight
    }
  }, [entries, autoScroll])

  async function start() {
    setBusy(true)
    setReason('')
    try {
      await api.startMonitor()
      setListening(true)
    } catch (e) {
      setReason(String(e))
    } finally {
      setBusy(false)
    }
  }

  async function stop() {
    setBusy(true)
    try {
      await api.stopMonitor()
      setListening(false)
    } catch (e) {
      setReason(String(e))
    } finally {
      setBusy(false)
    }
  }

  const q = filter.trim().toLowerCase()
  const shown = q
    ? entries.filter((e) => e.command.toLowerCase().includes(q) || e.raw.toLowerCase().includes(q) || e.args.some((a) => a.toLowerCase().includes(q)))
    : entries

  const fmtTime = (ms: number) => {
    const d = new Date(ms)
    const t = d.toLocaleTimeString('zh-CN', { hour12: false })
    return `${t}.${String(d.getMilliseconds()).padStart(3, '0')}`
  }

  return (
    <div className="profiler-layout">
      <div className="toolbar">
        {listening ? (
          <button className="btn primary" onClick={stop} disabled={busy}>
            ■ 停止监听
          </button>
        ) : (
          <button className="btn primary" onClick={start} disabled={busy}>
            ● 开始监听
          </button>
        )}
        <button className="btn" onClick={() => setPaused((p) => !p)} disabled={!listening}>
          {paused ? '▶ 继续' : '⏸ 暂停'}
        </button>
        <button className="btn ghost" onClick={() => setEntries([])}>
          清空
        </button>
        <label className="inline-check">
          <input type="checkbox" checked={autoScroll} onChange={(e) => setAutoScroll(e.target.checked)} />
          自动滚动
        </label>
        <div className="grow" />
        <input
          className="input mono profiler-filter"
          placeholder="过滤命令 / 参数"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
      </div>

      <div className="profiler-warn">
        MONITOR 会让 Redis 把每条命令复制一份推给订阅者，高 QPS 下带来额外网络与 CPU 开销；排查完请及时停止。只读观察，不会改动数据。
      </div>

      {reason && <div className="profiler-reason">{reason}</div>}

      <Card title={`实时命令流水`} subtitle={`共 ${fmtNum(entries.length)} 条 · 缓存上限 ${MAX_ENTRIES}`} className="profiler-card">
        {shown.length === 0 ? (
          <Empty
            title={listening ? '等待命令…' : '尚未开始监听'}
            hint={listening ? '在另一个客户端对 Redis 执行命令，这里会实时列出。' : '点「开始监听」后，当前实例上经过的每条命令都会出现在这里。'}
          />
        ) : (
          <div className="profiler-list" ref={listRef}>
            {shown.map((e) => {
              const write = WRITE_CMDS.has(e.command)
              return (
                <div className="profiler-row" key={e.seq}>
                  <span className="profiler-time">{fmtTime(e.at)}</span>
                  {e.db && <span className="profiler-db">db{e.db}</span>}
                  <span className={`profiler-cmd ${write ? 'write' : 'read'}`}>{e.command}</span>
                  <span className="profiler-args">{e.args.join(' ') || '—'}</span>
                  {e.client && <span className="profiler-client">{e.client}</span>}
                </div>
              )
            })}
          </div>
        )}
      </Card>
    </div>
  )
}
