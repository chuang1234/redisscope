import { useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../api'
import type { KeyDetail, KeyMeta, KeySearch, KV } from '../types'
import { Badge, Empty, fmtBytes, fmtNum, fmtTTL, typeColor } from '../ui'

type Dialog =
  | { type: 'confirm'; title: string; text: string; okText?: string; onOk: () => Promise<void> | void }
  | { type: 'prompt'; title: string; label: string; value: string; numeric?: boolean; onOk: (v: string) => Promise<void> | void }
  | { type: 'pair'; title: string; label1: string; label2: string; v1: string; v2: string; onOk: (a: string, b: string) => Promise<void> | void }

const PAGE_SIZE = 100
const ROW_H = 34 // 与 .key-item 的固定行高一致，虚拟列表按它算区间
const BATCH = 500 // 每次 SCAN 拉取的键数
const SEARCH_LIMIT = 5000 // 全库搜索一次最多返回多少个键（撞到就标"命中达上限"）
const TYPE_FILTERS = ['string', 'hash', 'set', 'zset', 'list', 'stream'] as const

function mergeKeys(prev: KeyMeta[], add: KeyMeta[] | null | undefined): KeyMeta[] {
  if (!add || add.length === 0) return prev
  const map = new Map<string, KeyMeta>()
  prev.forEach((k) => map.set(k.key, k))
  add.forEach((k) => map.set(k.key, k))
  return [...map.values()].sort((a, b) => a.key.localeCompare(b.key))
}

type ViewFmt = 'text' | 'json' | 'hex' | 'ascii'

const VIEW_FMTS: { id: ViewFmt; label: string }[] = [
  { id: 'text', label: '文本' },
  { id: 'json', label: 'JSON' },
  { id: 'hex', label: 'Hex' },
  { id: 'ascii', label: 'ASCII' },
]

function b64ToBytes(b64?: string): Uint8Array {
  if (!b64) return new Uint8Array(0)
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

/** 尝试把原始字符串美化成 JSON；解析失败返回 ok=false */
function tryPrettyJSON(raw: string): { ok: boolean; text: string } {
  try {
    const v: unknown = JSON.parse(raw)
    return { ok: true, text: JSON.stringify(v, null, 2) }
  } catch {
    return { ok: false, text: raw }
  }
}

interface HexRow {
  offset: string
  hex: string
  ascii: string
}

/** 把字节切成 16 字节一行的 Hex/ASCII 转储行 */
function toHexRows(bytes: Uint8Array): HexRow[] {
  const rows: HexRow[] = []
  const PER = 16
  for (let i = 0; i < bytes.length; i += PER) {
    const chunk = bytes.subarray(i, i + PER)
    const hex: string[] = []
    let ascii = ''
    chunk.forEach((b) => {
      hex.push(b.toString(16).padStart(2, '0'))
      ascii += b >= 32 && b <= 126 ? String.fromCharCode(b) : '.'
    })
    rows.push({ offset: i.toString(16).padStart(8, '0'), hex: hex.join(' '), ascii })
  }
  return rows
}

// Hex / ASCII 预览只渲染前 8KB，避免大键一次铺出上万行
const PREVIEW_BYTES = 8192

function JsonValuePanel({ raw }: { raw: string }) {
  const j = tryPrettyJSON(raw)
  if (!j.ok) {
    return (
      <>
        <div className="muted" style={{ fontSize: 11.5, marginBottom: 6 }}>不是合法 JSON，按原文展示</div>
        <pre className="code-block" style={{ flex: 1, overflow: 'auto' }}>{raw || '（空值）'}</pre>
      </>
    )
  }
  return <pre className="code-block" style={{ flex: 1, overflow: 'auto' }}>{j.text}</pre>
}

function HexPanel({ b64 }: { b64?: string }) {
  const bytes = b64ToBytes(b64)
  if (bytes.length === 0) return <pre className="code-block" style={{ flex: 1 }}>（空值）</pre>
  const overflow = bytes.length > PREVIEW_BYTES
  const rows = toHexRows(bytes.subarray(0, PREVIEW_BYTES))
  return (
    <>
      {overflow && <div className="muted" style={{ fontSize: 11.5 }}>字节过多，仅预览前 {fmtBytes(PREVIEW_BYTES)}</div>}
      <div className="code-block mono" style={{ flex: 1, overflow: 'auto', lineHeight: 1.6 }}>
        {rows.map((r) => (
          <div key={r.offset} style={{ display: 'flex', gap: 12 }}>
            <span style={{ color: 'var(--muted)', flexShrink: 0 }}>{r.offset}</span>
            <span style={{ flex: 1, whiteSpace: 'pre' }}>{r.hex}</span>
            <span style={{ flexShrink: 0 }}>{r.ascii}</span>
          </div>
        ))}
      </div>
    </>
  )
}

function AsciiPanel({ b64 }: { b64?: string }) {
  const bytes = b64ToBytes(b64)
  if (bytes.length === 0) return <pre className="code-block" style={{ flex: 1 }}>（空值）</pre>
  const overflow = bytes.length > PREVIEW_BYTES
  const slice = bytes.subarray(0, PREVIEW_BYTES)
  const lines: string[] = []
  for (let i = 0; i < slice.length; i += 16) {
    let s = ''
    slice.subarray(i, i + 16).forEach((b) => {
      s += b >= 32 && b <= 126 ? String.fromCharCode(b) : '.'
    })
    lines.push(s)
  }
  return (
    <>
      {overflow && <div className="muted" style={{ fontSize: 11.5 }}>字节过多，仅预览前 {fmtBytes(PREVIEW_BYTES)}</div>}
      <pre className="code-block" style={{ flex: 1, overflow: 'auto', lineHeight: 1.6 }}>{lines.join('\n')}</pre>
    </>
  )
}

export default function KeyBrowser({
  notify,
  onChanged,
  refreshToken = 0,
}: {
  notify: (msg: string, err?: boolean) => void
  onChanged: () => void
  // 外部写操作（命令台等）后由上层 +1，触发缓存失效与详情重载
  refreshToken?: number
}) {
  const [pattern, setPattern] = useState('*')
  const [keys, setKeys] = useState<KeyMeta[]>([])
  // 上一次全库搜索的元信息（是否扫完 / 是否截断 / 耗时），仅搜索模式用
  const [search, setSearch] = useState<KeySearch | null>(null)
  // 类型过滤：空数组表示全部类型
  const [types, setTypes] = useState<string[]>([])
  const [cursor, setCursor] = useState('')
  const [hasMore, setHasMore] = useState(true)
  const [loading, setLoading] = useState(false)
  const [sel, setSel] = useState('')
  const [detail, setDetail] = useState<KeyDetail | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [stack, setStack] = useState<string[]>(['0'])
  const [pageIdx, setPageIdx] = useState(0)
  const [editField, setEditField] = useState<string | null>(null)
  const [editValue, setEditValue] = useState('')
  const [draft, setDraft] = useState('')
  const [viewFmt, setViewFmt] = useState<ViewFmt>('text')
  const [dialog, setDialog] = useState<Dialog | null>(null)

  // 虚拟滚动 & 详情缓存：列表上千条时只渲染视口内的行，看过的键点回去秒开
  const listRef = useRef<HTMLDivElement | null>(null)
  const [scrollTop, setScrollTop] = useState(0)
  const [viewH, setViewH] = useState(600)
  const detailCache = useRef(new Map<string, KeyDetail>())
  // 详情请求序号：快速的连点会让先发的请求后返回，序号对不上就丢弃，避免旧数据盖新选中
  const detailSeq = useRef(0)
  // 在 effect 里读最新的选中键，避免把 sel 写进依赖导致重复触发
  const selRef = useRef('')
  selRef.current = sel

  // 外部写过数据（命令台 SET/DEL 等）后，缓存的详情全部作废，当前键回到第一页重新拉
  useEffect(() => {
    if (refreshToken === 0) return
    detailCache.current.clear()
    const cur = selRef.current
    if (!cur) return
    setStack(['0'])
    setPageIdx(0)
    setEditField(null)
    void loadDetail(cur, '0')
  }, [refreshToken])

  useEffect(() => {
    let alive = true
    // 启动参数：REDISSCOPE_TYPES 指定默认类型过滤，REDISSCOPE_PATTERN 直接带着搜索词开（演示 / 自动化截图用）
    const boot = async () => {
      let ts: string[] = []
      try {
        const raw = await api.initialTypes()
        if (raw) ts = raw.split(',').map((s) => s.trim().toLowerCase()).filter(Boolean)
      } catch {
        /* 忽略：没有这个绑定就按无过滤跑 */
      }
      let p = ''
      try {
        p = (await api.initialPattern()) || ''
      } catch {
        /* 同上 */
      }
      if (!alive) return
      if (ts.length > 0) setTypes(ts)
      const pat = p.trim()
      if (pat && pat !== '*') {
        setPattern(pat)
        void runSearch(pat, ts)
      } else {
        void runScan(true, 2, ts) // 首屏直接取两批，避免"点一次加载一次"
      }
    }
    void boot()
    return () => {
      alive = false
    }
  }, [])

  useEffect(() => {
    const el = listRef.current
    if (!el) return
    const sync = () => setViewH(el.clientHeight || 600)
    sync()
    const ro = new ResizeObserver(sync)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // 输入了具体模式（不是 *）就走"全库搜索"，否则是普通的游标翻页浏览
  const isSearchPattern = (p: string) => {
    const t = p.trim()
    return t !== '' && t !== '*'
  }

  // 全库搜索：让后端把游标一直推到扫完，而不是只过滤当前已加载的那一小段
  async function runSearch(p?: string, t?: string[]) {
    const pat = (p ?? pattern).trim()
    const ts = t ?? types
    if (!pat || loading) return
    setLoading(true)
    try {
      const r = await api.searchKeys(pat, SEARCH_LIMIT, ts)
      const list = r.keys ?? []
      setKeys(list)
      setSearch(r)
      setCursor('')
      setHasMore(false)
      setScrollTop(0)
      if (listRef.current) listRef.current.scrollTop = 0
      if (list.length > 0) void openKey(list[0].key)
      else setSel('')
    } catch (e) {
      notify(String(e), true)
    } finally {
      setLoading(false)
    }
  }

  // 导出当前已加载列表的元数据（不含值），由后端弹保存对话框落盘
  async function exportList(format: 'csv' | 'json') {
    if (keys.length === 0) {
      notify('当前没有可导出的键', true)
      return
    }
    try {
      const p = await api.exportKeys(keys, format)
      notify(`已导出 ${keys.length} 个键到 ${p}`)
    } catch (e) {
      notify(String(e), true)
    }
  }

  async function runScan(reset: boolean, batches: number, t?: string[]) {
    const ts = t ?? types
    if (isSearchPattern(pattern)) {
      await runSearch(undefined, ts)
      return
    }
    setSearch(null)
    setLoading(true)
    let cur = reset ? '' : cursor
    let acc = reset ? [] : keys
    let done = reset ? false : !hasMore
    try {
      for (let i = 0; i < batches && !done; i++) {
        const page = await api.scanKeys(pattern, cur, BATCH, ts)
        const got = page.keys ?? []
        acc = mergeKeys(acc, got)
        const advanced = page.cursor !== cur || got.length > 0
        cur = page.cursor
        done = page.done
        if (!advanced) break
      }
      setKeys(acc)
      setCursor(cur)
      setHasMore(!done)
      if (reset) {
        setScrollTop(0)
        if (listRef.current) listRef.current.scrollTop = 0
        if (acc.length > 0) void openKey(acc[0].key)
      }
    } catch (e) {
      notify(String(e), true)
    } finally {
      setLoading(false)
    }
  }

  // 勾选/取消一个类型就立刻重查，不用再点一次扫描
  function toggleType(tp: string) {
    const next = types.includes(tp) ? types.filter((x) => x !== tp) : [...types, tp]
    setTypes(next)
    if (loading) return
    void (isSearchPattern(pattern) ? runSearch(undefined, next) : runScan(true, 2, next))
  }

  async function openKey(k: string) {
    setSel(k)
    setStack(['0'])
    setPageIdx(0)
    const cached = detailCache.current.get(k)
    if (cached) {
      setDetail(cached)
      setDetailLoading(false)
      if (cached.type === 'string') {
        setDraft(cached.value)
        setViewFmt('text')
      }
      return
    }
    setDetail(null)
    await loadDetail(k, '0')
  }

  async function loadDetail(k: string, c: string) {
    const seq = ++detailSeq.current
    setDetailLoading(true)
    try {
      const d = await api.keyDetail(k, c, PAGE_SIZE)
      if (seq !== detailSeq.current) return // 已经有更新的请求发出，这条结果作废
      setDetail(d)
      if (c === '0' || c === '') detailCache.current.set(k, d)
      if (d.type === 'string') {
        setDraft(d.value)
        setViewFmt('text')
      }
    } catch (e) {
      if (seq !== detailSeq.current) return
      notify(String(e), true)
      setDetail(null)
      detailCache.current.delete(k)
    } finally {
      if (seq === detailSeq.current) setDetailLoading(false)
    }
  }

  // 刷新当前键：清掉它的缓存，回到第一页重新拉值（回退 / 外部改了数据后用）
  async function refreshCurrent() {
    if (!sel) return
    detailCache.current.delete(sel)
    setStack(['0'])
    setPageIdx(0)
    setEditField(null)
    await loadDetail(sel, '0')
  }

  // 刷新全部：清全部详情缓存，按当前模式重扫列表，并通知上层刷新概览指标
  async function refreshAll() {
    detailCache.current.clear()
    setSel('')
    setDetail(null)
    setEditField(null)
    setStack(['0'])
    setPageIdx(0)
    if (isSearchPattern(pattern)) await runSearch(undefined, types)
    else await runScan(true, 2, types)
    onChanged()
  }

  async function gotoPage(idx: number) {
    if (idx < 0 || idx > pageIdx) return
    const c = stack[idx]
    setPageIdx(idx)
    await loadDetail(sel, c)
  }

  async function nextPage() {
    if (!detail?.hasMore) return
    // Stream 用消息 ID 当游标，其它类型用数字游标
    const next = detail.cursorStr && detail.cursorStr !== '' ? detail.cursorStr : String(detail.cursor)
    setStack((s) => {
      const copy = s.slice(0, pageIdx + 1)
      copy.push(next)
      return copy
    })
    setPageIdx((i) => i + 1)
    await loadDetail(sel, next)
  }

  // 新增条目：hash 写 field/value，set 只写 member，zset 写 member/score
  async function saveNew(field: string, value: string, score = 0) {
    try {
      await api.upsertField(sel, field, value, score)
      setEditField(null)
      detailCache.current.delete(sel) // 条目变了，缓存的第一页已经过期
      await loadDetail(sel, stack[pageIdx])
      notify('已新增')
      onChanged()
    } catch (e) {
      notify(String(e), true)
    }
  }

  // 修改已有条目。不同结构语义不同：
  //   hash 改字段值、set 把成员 field 换成 value、zset 改成员 field 的分值、list 改第 field 项
  async function saveEdit(field: string, value: string, score = 0) {
    try {
      await api.updateEntry(sel, field, value, score)
      setEditField(null)
      detailCache.current.delete(sel) // 同上：第 2 页改的条目不会回写缓存，只能让它失效
      await loadDetail(sel, stack[pageIdx])
      notify('已保存')
      onChanged()
    } catch (e) {
      notify(String(e), true)
    }
  }

  // 回车提交时按类型决定传什么：zset 输入框里是分值，set 输入框里是成员名
  function commitEdit(f: KV) {
    if (detail?.type === 'zset') {
      const n = Number(editValue)
      if (editValue.trim() === '' || !Number.isFinite(n)) {
        notify('分值必须是数字', true)
        return
      }
      void saveEdit(f.field, '', n)
      return
    }
    if (detail?.type === 'set' && editValue.trim() === '') {
      notify('成员内容不能为空', true)
      return
    }
    void saveEdit(f.field, editValue, 0)
  }

  const grouped = useMemo(() => keys, [keys])
  // 虚拟列表只渲染视口附近的行，5000 条也不会拖慢滚动
  const start = Math.max(0, Math.floor(scrollTop / ROW_H) - 8)
  const end = Math.min(grouped.length, Math.ceil((scrollTop + viewH) / ROW_H) + 8)
  const bigKey = (detail?.len ?? 0) > 5000

  return (
    <div className="keys-layout" style={{ flex: 1, minHeight: 0, width: '100%' }}>
      <div className="keys-panel">
        <div className="panel-head">
          <div className="search-row">
            <input
              className="input mono"
              value={pattern}
              placeholder="匹配模式，如 app:user:*"
              onChange={(e) => setPattern(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && runScan(true, 2)}
            />
            <button className="btn primary" onClick={() => runScan(true, 2)} disabled={loading}>
              {loading ? '…' : '扫描'}
            </button>
          </div>
          <div className="type-filter">
            <button
              className={`tf ${types.length === 0 ? 'on' : ''}`}
              onClick={() => {
                if (loading || types.length === 0) return
                setTypes([])
                void (isSearchPattern(pattern) ? runSearch(undefined, []) : runScan(true, 2, []))
              }}
              title="不过滤，显示全部类型"
            >
              全部
            </button>
            {TYPE_FILTERS.map((t) => (
              <button
                key={t}
                className={`tf ${types.includes(t) ? 'on' : ''}`}
                onClick={() => toggleType(t)}
                title={types.includes(t) ? `取消 ${t} 过滤` : `只看 ${t}（可多选）`}
              >
                {t.toUpperCase()}
              </button>
            ))}
          </div>
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            <button className="btn sm" onClick={() => void exportList('csv')} disabled={keys.length === 0} title="导出当前已加载键的元数据（不含值）">
              导出 CSV
            </button>
            <button className="btn sm" onClick={() => void exportList('json')} disabled={keys.length === 0} title="导出当前已加载键的元数据（不含值）">
              导出 JSON
            </button>
            <button className="btn sm" onClick={() => void refreshAll()} disabled={loading} title="清空详情缓存，重新扫描列表并刷新概览指标">
              刷新全部
            </button>
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11, color: 'var(--muted-2)' }}>
            {search ? (
              <>
                <span>
                  匹配 {grouped.length} 个键 · {(search.elapsedMs / 1000).toFixed(1)}s
                </span>
                <span>
                  {search.exhausted
                    ? '已扫完整库'
                    : search.truncated
                      ? '命中达上限，可能还有'
                      : '大库较大，仅扫了一部分'}
                </span>
              </>
            ) : (
              <>
                <span>已加载 {grouped.length} 个键</span>
                <span>{hasMore ? '还有更多（SCAN 未结束）' : '已扫描完'}</span>
              </>
            )}
          </div>
        </div>
        <div
          className="key-list"
          ref={listRef}
          onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
        >
          {grouped.length === 0 && !loading && (
            <Empty
              title={
                search
                  ? '整个键空间没有匹配的键'
                  : types.length > 0
                    ? `这个实例里没有 ${types.map((t) => t.toUpperCase()).join(' / ')} 类型的键`
                    : '没有匹配的键'
              }
              hint={
                search
                  ? '已经扫完全部键确认不存在，检查一下 db 序号、连接是不是目标实例，或者模式里的通配符位置'
                  : types.length > 0
                    ? '类型过滤是在整个键空间上做的，确实没有这类键；点「全部」可以取消过滤'
                    : '换个匹配模式再试，比如 * 或 app:*'
              }
            />
          )}
          <div style={{ height: start * ROW_H, flex: 'none' }} />
          {grouped.slice(start, end).map((k) => (
            <div key={k.key} className={`key-item ${sel === k.key ? 'active' : ''}`} onClick={() => openKey(k.key)}>
              <span className="ktype" style={{ background: typeColor(k.type) }}>
                {k.type.slice(0, 4).toUpperCase()}
              </span>
              <span className="kname" title={k.key}>
                {k.key}
              </span>
              <span style={{ fontSize: 10, color: 'var(--muted-2)' }}>{k.ttl >= 0 ? fmtTTL(k.ttl) : ''}</span>
            </div>
          ))}
          <div style={{ height: Math.max(0, (grouped.length - end) * ROW_H), flex: 'none' }} />
        </div>
        <div className="key-foot">
          {search ? (
            <button className="btn sm" style={{ width: '100%' }} onClick={() => void runSearch()} disabled={loading}>
              {loading ? '搜索中…' : '重新搜索（全库）'}
            </button>
          ) : (
            <button className="btn sm" style={{ width: '100%' }} onClick={() => runScan(false, 1)} disabled={loading || !hasMore}>
              {loading ? '加载中…' : hasMore ? `继续加载 ${BATCH} 个` : '已全部加载'}
            </button>
          )}
        </div>
      </div>

      <div className="detail-panel">
        {!sel ? (
          <Empty title="选择左侧的键查看内容" hint="hash / zset / list / stream 都支持分页，大 key 不会被一次性拉爆。" />
        ) : (
          <>
            <div className="detail-head">
              <span className="k" title={sel}>
                {sel}
              </span>
              {detail && <Badge text={detail.type} color={typeColor(detail.type)} />}
              <div className="right" style={{ display: 'flex', gap: 6 }}>
                <button
                  className="btn sm"
                  onClick={() => void refreshCurrent()}
                  disabled={detailLoading}
                  title="丢弃缓存，重新读取当前键"
                >
                  刷新
                </button>
                <button
                  className="btn sm"
                  onClick={() =>
                    setDialog({
                      type: 'prompt',
                      title: '设置 TTL',
                      label: '秒（0 表示永久）',
                      value: String(detail?.ttl && detail.ttl > 0 ? detail.ttl : 0),
                      numeric: true,
                      onOk: async (v) => {
                        await api.expireKey(sel, Number(v))
                        await loadDetail(sel, '0')
                        setStack(['0'])
                        setPageIdx(0)
                        notify(Number(v) > 0 ? 'TTL 已更新' : '已设为永久')
                      },
                    })
                  }
                >
                  设 TTL
                </button>
                <button
                  className="btn sm"
                  onClick={() =>
                    setDialog({
                      type: 'prompt',
                      title: '重命名键',
                      label: '新的键名',
                      value: sel,
                      onOk: async (v) => {
                        if (!v || v === sel) return
                        await api.renameKey(sel, v)
                        notify('已重命名')
                        detailCache.current.delete(sel)
                        setSel(v)
                        await runScan(true, 2)
                        await loadDetail(v, '0')
                      },
                    })
                  }
                >
                  重命名
                </button>
                <button
                  className="btn sm danger"
                  onClick={() =>
                    setDialog({
                      type: 'confirm',
                      title: '删除键',
                      text: `确认删除 ${sel}？此操作不可撤销。`,
                      okText: '删除',
                      onOk: async () => {
                        await api.deleteKeys([sel])
                        notify('已删除')
                        detailCache.current.delete(sel)
                        setSel('')
                        setDetail(null)
                        await runScan(true, 2)
                        onChanged()
                      },
                    })
                  }
                >
                  删除
                </button>
              </div>
            </div>

            {detail && (
              <div className="detail-meta">
                <span>
                  大小 <b>{fmtBytes(detail.size)}</b>
                </span>
                <span>
                  TTL <b>{fmtTTL(detail.ttl)}</b>
                </span>
                <span>
                  编码 <b>{detail.encoding || '—'}</b>
                </span>
                <span>
                  长度 <b>{fmtNum(detail.len)}</b>
                </span>
                {bigKey && <span style={{ color: 'var(--warn)' }}>大 key，已按页加载</span>}
              </div>
            )}

            <div className="detail-body">
              {detailLoading && <div className="spinner-wrap"><div className="spinner" /> 读取…</div>}
              {!detailLoading && detail?.type === 'string' && (
                <div style={{ padding: 14, display: 'flex', flexDirection: 'column', gap: 10, height: '100%' }}>
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}>
                    {VIEW_FMTS.map((f) => (
                      <button
                        key={f.id}
                        className={`chip${viewFmt === f.id ? ' on' : ''}`}
                        onClick={() => setViewFmt(f.id)}
                      >
                        {f.label}
                      </button>
                    ))}
                    <span className="muted" style={{ fontSize: 11, marginLeft: 'auto' }}>
                      {viewFmt === 'text' ? '可编辑' : '只读预览'}
                    </span>
                  </div>

                  {detail.truncated && <div className="muted" style={{ fontSize: 11.5 }}>内容超过 256KB，仅显示前 256KB</div>}

                  {viewFmt === 'text' && (
                    <>
                      <textarea
                        className="input mono"
                        style={{ flex: 1, minHeight: 260, resize: 'none', lineHeight: 1.6 }}
                        value={draft}
                        onChange={(e) => setDraft(e.target.value)}
                      />
                      <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
                        <button className="btn" onClick={() => setDraft(detail.value)}>
                          还原
                        </button>
                        <button
                          className="btn primary"
                          onClick={async () => {
                            try {
                              await api.updateString(sel, draft, detail.ttl > 0 ? detail.ttl : 0)
                              notify('已保存')
                              await loadDetail(sel, '0')
                            } catch (e) {
                              notify(String(e), true)
                            }
                          }}
                        >
                          保存
                        </button>
                      </div>
                    </>
                  )}

                  {viewFmt === 'json' && <JsonValuePanel raw={detail.value} />}
                  {viewFmt === 'hex' && <HexPanel b64={detail.rawB64} />}
                  {viewFmt === 'ascii' && <AsciiPanel b64={detail.rawB64} />}
                </div>
              )}

              {!detailLoading && detail && ['hash', 'set', 'zset'].includes(detail.type) && (
                <>
                  <table className="data">
                    <thead>
                      <tr>
                        <th style={{ width: 54 }}>#</th>
                        <th>{detail.type === 'hash' ? 'field' : detail.type === 'zset' ? 'member' : 'member'}</th>
                        <th>value{detail.type === 'zset' ? ' / score' : ''}</th>
                        <th style={{ width: 60 }}></th>
                      </tr>
                    </thead>
                    <tbody>
                      {detail.fields.map((f, i) => (
                        <tr key={`${f.field}-${i}`}>
                          <td className="idx">{pageIdx * PAGE_SIZE + i + 1}</td>
                          <td>
                            <div
                              className="ellipsis"
                              title={detail.type === 'set' ? `${f.field}\n（双击改名）` : f.field}
                              onDoubleClick={
                                detail.type === 'set'
                                  ? () => {
                                      setEditField(f.field)
                                      setEditValue('')
                                    }
                                  : undefined
                              }
                            >
                              {f.field}
                            </div>
                          </td>
                          <td>
                            {editField === f.field ? (
                              <input
                                className="input mono"
                                autoFocus
                                placeholder={
                                  detail.type === 'set' ? '新成员名' : detail.type === 'zset' ? '新分值' : '新值'
                                }
                                value={editValue}
                                onChange={(e) => setEditValue(e.target.value)}
                                onBlur={() => setEditField(null)}
                                onKeyDown={(e) => {
                                  if (e.key === 'Enter') commitEdit(f)
                                  if (e.key === 'Escape') setEditField(null)
                                }}
                              />
                            ) : (
                              <div
                                className="ellipsis"
                                title={f.value}
                                onDoubleClick={() => {
                                  setEditField(f.field)
                                  setEditValue(
                                    detail.type === 'zset' ? String(f.score) : detail.type === 'set' ? '' : f.value,
                                  )
                                }}
                              >
                                {detail.type === 'zset' ? `${f.value}  ·  ${f.score}` : f.value}
                              </div>
                            )}
                          </td>
                          <td className="actions">
                            <button
                              className="btn sm ghost"
                              onClick={() =>
                                setDialog({
                                  type: 'confirm',
                                  title: '删除字段',
                                  text: `确认删除 ${f.field}？`,
                                  okText: '删除',
                                  onOk: async () => {
                                    await api.deleteField(sel, f.field)
                                    notify('已删除')
                                    detailCache.current.delete(sel)
                                    await loadDetail(sel, stack[pageIdx])
                                  },
                                })
                              }
                            >
                              ✕
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                  <div className="pager">
                    <span>
                      第 {pageIdx + 1} 页 · 每页 {PAGE_SIZE}
                    </span>
                    <span className="muted">
                      {detail.type === 'set'
                        ? '双击成员名可修改'
                        : detail.type === 'zset'
                          ? '双击分值可修改'
                          : '双击 value 可直接编辑'}
                    </span>
                    <div className="right" style={{ display: 'flex', gap: 6 }}>
                      <button
                        className="btn sm"
                        onClick={() => {
                          if (detail.type === 'set') {
                            // 集合的成员就是值，一个输入框足够
                            setDialog({
                              type: 'prompt',
                              title: '新增成员',
                              label: 'member',
                              value: '',
                              onOk: async (m) => {
                                if (!m) return
                                await saveNew(m, '', 0)
                              },
                            })
                            return
                          }
                          setDialog({
                            type: 'pair',
                            title: '新增字段',
                            label1: detail.type === 'hash' ? 'field' : 'member',
                            label2: detail.type === 'zset' ? 'score' : 'value',
                            v1: '',
                            v2: '',
                            onOk: async (a, b) => {
                              if (!a) return
                              await saveNew(a, detail.type === 'zset' ? '' : b, detail.type === 'zset' ? Number(b) || 0 : 0)
                            },
                          })
                        }}
                      >
                        新增
                      </button>
                      <button className="btn sm" disabled={pageIdx === 0} onClick={() => gotoPage(pageIdx - 1)}>
                        上一页
                      </button>
                      <button className="btn sm" disabled={!detail.hasMore} onClick={nextPage}>
                        下一页
                      </button>
                    </div>
                  </div>
                </>
              )}

              {!detailLoading && detail && ['list', 'stream'].includes(detail.type) && (
                <>
                  <table className="data">
                    <thead>
                      <tr>
                        <th style={{ width: 90 }}>{detail.type === 'list' ? 'index' : 'id'}</th>
                        <th>value</th>
                        <th style={{ width: 60 }}></th>
                      </tr>
                    </thead>
                    <tbody>
                      {detail.fields.map((f, i) => (
                        <tr key={i}>
                          <td className="idx">{f.field}</td>
                          <td>
                            {detail.type === 'list' && editField === f.field ? (
                              <input
                                className="input mono"
                                autoFocus
                                value={editValue}
                                onChange={(e) => setEditValue(e.target.value)}
                                onBlur={() => setEditField(null)}
                                onKeyDown={(e) => {
                                  if (e.key === 'Enter') void saveEdit(f.field, editValue, 0)
                                  if (e.key === 'Escape') setEditField(null)
                                }}
                              />
                            ) : (
                              <div
                                className="ellipsis"
                                title={detail.type === 'list' ? `${f.value}\n（双击修改）` : f.value}
                                onDoubleClick={
                                  detail.type === 'list'
                                    ? () => {
                                        setEditField(f.field)
                                        setEditValue(f.value)
                                      }
                                    : undefined
                                }
                              >
                                {f.value}
                              </div>
                            )}
                          </td>
                          <td className="actions">
                            {detail.type === 'list' && (
                              <button
                                className="btn sm ghost"
                                onClick={() =>
                                  setDialog({
                                    type: 'confirm',
                                    title: '删除元素',
                                    text: `确认删除第 ${f.field} 项？`,
                                    okText: '删除',
                                    onOk: async () => {
                                      await api.deleteField(sel, f.field)
                                      notify('已删除')
                                      await loadDetail(sel, stack[pageIdx])
                                    },
                                  })
                                }
                              >
                                ✕
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                  <div className="pager">
                    <span>第 {pageIdx + 1} 页 · 每页 {PAGE_SIZE}</span>
                    {detail.type === 'list' && <span className="muted">双击元素可直接修改</span>}
                    <div className="right" style={{ display: 'flex', gap: 6 }}>
                      <button className="btn sm" disabled={pageIdx === 0} onClick={() => gotoPage(pageIdx - 1)}>
                        上一页
                      </button>
                      <button className="btn sm" disabled={!detail.hasMore} onClick={nextPage}>
                        下一页
                      </button>
                    </div>
                  </div>
                </>
              )}

              {!detailLoading && detail && detail.type !== 'string' && !['hash', 'set', 'zset', 'list', 'stream'].includes(detail.type) && (
                <pre className="code-block">{detail.value || '（空）'}</pre>
              )}
            </div>
          </>
        )}
      </div>

      {dialog && (
        <DialogBox dialog={dialog} onClose={() => setDialog(null)} />
      )}
    </div>
  )
}

function DialogBox({ dialog, onClose }: { dialog: Dialog; onClose: () => void }) {
  const [v1, setV1] = useState(dialog.type === 'prompt' ? dialog.value : dialog.type === 'pair' ? dialog.v1 : '')
  const [v2, setV2] = useState(dialog.type === 'pair' ? dialog.v2 : '')

  async function ok() {
    if (dialog.type === 'confirm') await dialog.onOk()
    if (dialog.type === 'prompt') await dialog.onOk(v1)
    if (dialog.type === 'pair') await dialog.onOk(v1, v2)
    onClose()
  }

  return (
    <div className="modal-mask" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal" style={{ width: 400 }}>
        <h2>{dialog.title}</h2>
        {dialog.type === 'confirm' && <p className="hint">{dialog.text}</p>}
        {dialog.type === 'prompt' && (
          <div className="field">
            <label>{dialog.label}</label>
            <input
              className="input mono"
              autoFocus
              value={v1}
              onChange={(e) => setV1(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && void ok()}
            />
          </div>
        )}
        {dialog.type === 'pair' && (
          <>
            <div className="field">
              <label>{dialog.label1}</label>
              <input className="input mono" autoFocus value={v1} onChange={(e) => setV1(e.target.value)} />
            </div>
            <div className="field">
              <label>{dialog.label2}</label>
              <input className="input mono" value={v2} onChange={(e) => setV2(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && void ok()} />
            </div>
          </>
        )}
        <div className="modal-actions">
          <button className="btn" onClick={onClose}>
            取消
          </button>
          <button className="btn primary" onClick={ok}>
            {dialog.type === 'confirm' ? dialog.okText || '确认' : '确定'}
          </button>
        </div>
      </div>
    </div>
  )
}