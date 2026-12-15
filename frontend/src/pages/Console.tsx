import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { api } from '../api'
import type { CmdResult } from '../types'

interface Row {
  id: number
  cmd: string
  at: string
  ok: boolean
  out: string
  kind: string
  ms: number
}

const QUICK = ['INFO stats', 'DBSIZE', 'MEMORY STATS', 'SLOWLOG GET 10', 'CLIENT LIST', 'SCAN 0 COUNT 10', 'TYPE app:big:hash']

export default function ConsolePage({
  notify,
  onChanged,
}: {
  notify: (msg: string, err?: boolean) => void
  // 写命令执行成功后通知上层：别的页面缓存的键详情已经过期
  onChanged?: () => void
}) {
  const [input, setInput] = useState('INFO stats')
  const [rows, setRows] = useState<Row[]>([])
  const [busy, setBusy] = useState(false)
  const [history, setHistory] = useState<string[]>([])
  const [favs, setFavs] = useState<string[]>([])
  const [hIdx, setHIdx] = useState(-1)
  const idRef = useRef(1)

  // 启动时从后端落盘的命令历史恢复；敏感命令由后端过滤，这里不再判断
  useEffect(() => {
    api.consoleHistory().then(setHistory).catch(() => {})
    api.favorites().then(setFavs).catch(() => {})
  }, [])

  async function favCurrent() {
    const line = input.trim()
    if (!line) return
    try {
      setFavs(await api.addFavorite(line))
    } catch (e) {
      notify(String(e), true)
    }
  }

  async function unfav(line: string) {
    try {
      setFavs(await api.removeFavorite(line))
    } catch (e) {
      notify(String(e), true)
    }
  }

  async function run(cmd?: string) {
    const line = (cmd ?? input).trim()
    if (!line || busy) return
    setBusy(true)
    const at = new Date().toLocaleTimeString('zh-CN', { hour12: false })
    try {
      const res: CmdResult = await api.runCommand(line)
      setRows((r) => [
        {
          id: idRef.current++,
          cmd: line,
          at,
          ok: res.kind !== 'error',
          out: res.raw || '(empty)',
          kind: res.kind,
          ms: res.elapsedMs,
        },
        ...r,
      ])
      setHistory((h) => [line, ...h.filter((x) => x !== line)].slice(0, 200))
      setHIdx(-1)
      void api.addConsoleHistory(line).catch(() => {})
      if (res.wrote) onChanged?.()
    } catch (e) {
      setRows((r) => [
        { id: idRef.current++, cmd: line, at, ok: false, out: String(e), kind: 'error', ms: 0 },
        ...r,
      ])
      notify(String(e), true)
    } finally {
      setBusy(false)
    }
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Enter') void run()
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      const next = Math.min(hIdx + 1, history.length - 1)
      if (history[next]) {
        setHIdx(next)
        setInput(history[next])
      }
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      const next = hIdx - 1
      setHIdx(next)
      setInput(next >= 0 ? history[next] : '')
    }
  }

  return (
    <div className="console">
      <div className="console-log">
        {rows.length === 0 && (
          <div className="empty" style={{ padding: 30 }}>
            <div className="empty-mark">⌘</div>
            <div className="empty-title">输入命令并回车</div>
            <div className="empty-hint">FLUSHALL / FLUSHDB / DEBUG / SHUTDOWN 已被拦截；只读模式下所有写命令也会被拒绝。</div>
          </div>
        )}
        {rows.map((r) => (
          <div key={r.id} className={`cmd-row ${r.ok ? 'ok' : 'err'}`}>
            <div className="cmd-line">
              <span className="t">{r.at}</span>
              <span>{r.cmd}</span>
              <span className="right t">
                {r.kind} · {r.ms.toFixed(2)} ms
              </span>
            </div>
            <pre className="cmd-out">{r.out}</pre>
          </div>
        ))}
      </div>

      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        {QUICK.map((q) => (
          <button key={q} className="chip" onClick={() => void run(q)}>
            {q}
          </button>
        ))}
        <button className="chip right" onClick={() => setRows([])}>
          清空输出
        </button>
      </div>

      {favs.length > 0 && (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
          <span className="t" style={{ fontSize: 11, color: 'var(--muted-2)' }}>收藏</span>
          {favs.map((f) => (
            <span key={f} className="chip fav-chip">
              <span className="fav-cmd" onClick={() => void run(f)}>{f}</span>
              <button className="fav-x" onClick={() => void unfav(f)} title="移除收藏">×</button>
            </span>
          ))}
        </div>
      )}

      <div className="cmd-input-row">
        <input
          className="input mono"
          style={{ flex: 1 }}
          autoFocus
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={onKeyDown}
          placeholder="GET some:key"
          spellCheck={false}
        />
        <button
          className="btn sm"
          onClick={() => void favCurrent()}
          disabled={busy || !input.trim()}
          title="收藏当前命令"
        >
          ☆
        </button>
        <button className="btn primary" onClick={() => void run()} disabled={busy}>
          {busy ? '执行中…' : '执行'}
        </button>
      </div>
    </div>
  )
}