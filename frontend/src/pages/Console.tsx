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

interface Comp {
  label: string
  hint?: string
  source: 'cmd' | 'key'
}

// 命令名词典：cmd 内部按小写匹配，展示时大写。hint 是简短用途说明。
const CMD_DICT: { cmd: string; hint: string }[] = [
  // 通用 / 字符串
  { cmd: 'GET', hint: '取字符串值' },
  { cmd: 'SET', hint: '写字符串值' },
  { cmd: 'SETEX', hint: '写字符串并带过期秒' },
  { cmd: 'SETNX', hint: '仅当不存在时写入' },
  { cmd: 'GETSET', hint: '写入并返回旧值' },
  { cmd: 'DEL', hint: '删除键' },
  { cmd: 'UNLINK', hint: '异步删除键' },
  { cmd: 'EXISTS', hint: '判断键是否存在' },
  { cmd: 'TYPE', hint: '查看键类型' },
  { cmd: 'TTL', hint: '剩余存活秒' },
  { cmd: 'PTTL', hint: '剩余存活毫秒' },
  { cmd: 'EXPIRE', hint: '设置过期秒' },
  { cmd: 'PEXPIRE', hint: '设置过期毫秒' },
  { cmd: 'PERSIST', hint: '去掉过期时间' },
  { cmd: 'RENAME', hint: '重命名键' },
  { cmd: 'RANDOMKEY', hint: '随机返回一个键' },
  { cmd: 'STRLEN', hint: '字符串长度' },
  { cmd: 'APPEND', hint: '追加到字符串末尾' },
  { cmd: 'SETRANGE', hint: '覆盖写字符串片段' },
  { cmd: 'GETRANGE', hint: '取字符串子串' },
  { cmd: 'OBJECT ENCODING', hint: '查看内部编码' },
  { cmd: 'OBJECT FREQ', hint: '访问频率（LFU）' },
  { cmd: 'OBJECT IDLETIME', hint: '空闲时长' },
  // 诊断 / 服务
  { cmd: 'KEYS', hint: '列出匹配键（大库慎用）' },
  { cmd: 'SCAN', hint: '游标扫描键' },
  { cmd: 'DBSIZE', hint: '当前库键总数' },
  { cmd: 'INFO', hint: '服务器信息' },
  { cmd: 'MEMORY USAGE', hint: '键内存占用' },
  { cmd: 'MEMORY STATS', hint: '内存统计' },
  { cmd: 'MEMORY DOCTOR', hint: '内存体检建议' },
  { cmd: 'CONFIG GET', hint: '读取配置项' },
  { cmd: 'CLIENT LIST', hint: '在线客户端列表' },
  { cmd: 'SLOWLOG GET', hint: '读慢日志' },
  { cmd: 'SLOWLOG LEN', hint: '慢日志条数' },
  { cmd: 'SLOWLOG RESET', hint: '清空慢日志' },
  { cmd: 'PING', hint: '连通性探测' },
  // Hash
  { cmd: 'HGET', hint: '取哈希字段值' },
  { cmd: 'HSET', hint: '写哈希字段' },
  { cmd: 'HGETALL', hint: '取全部字段与值' },
  { cmd: 'HKEYS', hint: '全部字段名' },
  { cmd: 'HVALS', hint: '全部字段值' },
  { cmd: 'HLEN', hint: '字段数量' },
  { cmd: 'HEXISTS', hint: '字段是否存在' },
  { cmd: 'HDEL', hint: '删除字段' },
  { cmd: 'HINCRBY', hint: '字段整数自增' },
  { cmd: 'HSCAN', hint: '哈希游标扫描' },
  // List
  { cmd: 'LPUSH', hint: '左侧插入' },
  { cmd: 'RPUSH', hint: '右侧插入' },
  { cmd: 'LPOP', hint: '左侧弹出' },
  { cmd: 'RPOP', hint: '右侧弹出' },
  { cmd: 'LRANGE', hint: '取区间元素' },
  { cmd: 'LLEN', hint: '列表长度' },
  { cmd: 'LINDEX', hint: '按下标取元素' },
  { cmd: 'LSET', hint: '按下标写元素' },
  { cmd: 'LREM', hint: '按值删除元素' },
  // Set
  { cmd: 'SADD', hint: '加入集合成员' },
  { cmd: 'SREM', hint: '移除集合成员' },
  { cmd: 'SMEMBERS', hint: '全部成员' },
  { cmd: 'SISMEMBER', hint: '是否为成员' },
  { cmd: 'SCARD', hint: '成员数量' },
  { cmd: 'SSCAN', hint: '集合游标扫描' },
  // ZSet
  { cmd: 'ZADD', hint: '写有序集合成员' },
  { cmd: 'ZREM', hint: '移除成员' },
  { cmd: 'ZRANGE', hint: '按排名取成员' },
  { cmd: 'ZRANGEBYSCORE', hint: '按分值区间取成员' },
  { cmd: 'ZCARD', hint: '成员数量' },
  { cmd: 'ZSCORE', hint: '成员分值' },
  { cmd: 'ZRANK', hint: '成员排名' },
  { cmd: 'ZSCAN', hint: '有序集合游标扫描' },
  // Stream
  { cmd: 'XLEN', hint: '消息条数' },
  { cmd: 'XRANGE', hint: '取消息区间' },
  { cmd: 'XINFO STREAM', hint: '流信息' },
]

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
  const [comps, setComps] = useState<Comp[]>([])
  const [compActive, setCompActive] = useState(0)
  const idRef = useRef(1)
  const boxRef = useRef<HTMLDivElement>(null)
  const compSeq = useRef(0)
  const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  // 启动时从后端落盘的命令历史恢复；敏感命令由后端过滤，这里不再判断
  useEffect(() => {
    api.consoleHistory().then(setHistory).catch(() => {})
    api.favorites().then(setFavs).catch(() => {})
  }, [])

  // 点击输入框外部时关闭补全下拉
  useEffect(() => {
    function onDown(e: MouseEvent) {
      if (boxRef.current && !boxRef.current.contains(e.target as Node)) setComps([])
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [])

  // 卸载时清掉未触发的防抖定时器，避免对已卸载组件 setState
  useEffect(() => {
    return () => {
      if (debounceRef.current) clearTimeout(debounceRef.current)
    }
  }, [])

  // 解析当前输入：before 是当前待补全词之前的部分，current 是正在输入的词。
  // 光标默认在末尾（命令台输入场景），末尾空格表示正在开一个新词。
  function splitCurrent() {
    const trailing = /\s$/.test(input)
    const lastSpace = input.lastIndexOf(' ')
    let before: string
    let current: string
    if (trailing) {
      before = input.trimEnd()
      current = ''
    } else if (lastSpace >= 0) {
      before = input.slice(0, lastSpace)
      current = input.slice(lastSpace + 1)
    } else {
      before = ''
      current = input
    }
    const tokenIndex = before.trim() === '' ? 0 : before.trim().split(/\s+/).length
    return { before, current, tokenIndex }
  }

  // 补全候选：命令位走本地词典；key 位走后端前缀扫描（防抖 + 竞态丢弃）
  useEffect(() => {
    if (debounceRef.current) clearTimeout(debounceRef.current)
    const { before, current, tokenIndex } = splitCurrent()
    setCompActive(0)

    if (tokenIndex === 0) {
      const q = current.toLowerCase()
      const hit = CMD_DICT.filter((d) => d.cmd.toLowerCase().startsWith(q)).slice(0, 12)
      setComps(hit.map((d) => ({ label: d.cmd, hint: d.hint, source: 'cmd' })))
      return
    }

    // key 位：输入为空时不发请求，避免一上来扫全库
    if (current === '') {
      setComps([])
      return
    }
    const seq = ++compSeq.current
    debounceRef.current = setTimeout(() => {
      api
        .completeKeys(current, 20)
        .then((keys) => {
          if (compSeq.current !== seq) return
          setComps(keys.map((k) => ({ label: k, source: 'key' as const })))
        })
        .catch(() => {
          if (compSeq.current === seq) setComps([])
        })
    }, 150)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [input])

  function acceptComp(idx: number) {
    const c = comps[idx]
    if (!c) return
    const { before, tokenIndex } = splitCurrent()
    if (tokenIndex === 0) {
      // 命令补全后自动补一个空格，方便接着输 key
      setInput(before.trim() === '' ? `${c.label} ` : `${before} ${c.label} `)
    } else {
      setInput(`${before} ${c.label} `)
    }
    setComps([])
  }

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
    const open = comps.length > 0

    // 下拉打开时，方向键优先移动补全选择，而不是翻历史
    if (open && e.key === 'ArrowDown') {
      e.preventDefault()
      setCompActive((i) => (i + 1) % comps.length)
      return
    }
    if (open && e.key === 'ArrowUp') {
      e.preventDefault()
      setCompActive((i) => (i - 1 + comps.length) % comps.length)
      return
    }
    if (open && e.key === 'Tab') {
      e.preventDefault()
      acceptComp(compActive)
      return
    }
    if (e.key === 'Enter') {
      // 下拉打开时 Enter 先接受补全，不直接执行；再按一次才执行
      if (open) {
        e.preventDefault()
        acceptComp(compActive)
      } else {
        void run()
      }
      return
    }
    if (e.key === 'Escape') {
      setComps([])
      return
    }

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

      <div className="cmd-input-row" ref={boxRef}>
        <input
          className="input mono"
          style={{ flex: 1 }}
          autoFocus
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={onKeyDown}
          placeholder="GET some:key"
          spellCheck={false}
          autoComplete="off"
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

        {comps.length > 0 && (
          <div className="comp-menu">
            {comps.map((c, i) => (
              <div
                key={`${c.source}:${c.label}`}
                className={`comp-item${i === compActive ? ' on' : ''}`}
                onMouseEnter={() => setCompActive(i)}
                onMouseDown={(e) => {
                  e.preventDefault()
                  acceptComp(i)
                }}
              >
                <span className="comp-label mono">{c.label}</span>
                {c.hint && <span className="comp-hint">{c.hint}</span>}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
