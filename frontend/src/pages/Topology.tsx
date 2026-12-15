import { useEffect, useState } from 'react'
import { api } from '../api'
import type { TopoNode, Topology } from '../types'
import { Badge, Card, Empty, Spinner } from '../ui'

function shortID(id: string): string {
  return id.length > 8 ? id.slice(0, 8) : id
}

export default function TopologyPage() {
  const [topo, setTopo] = useState<Topology | null>(null)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    void load()
  }, [])

  async function load() {
    setLoading(true)
    setErr('')
    try {
      setTopo(await api.topology())
    } catch (e) {
      setErr(String(e))
    } finally {
      setLoading(false)
    }
  }

  const masters = (topo?.nodes ?? []).filter((n) => n.role === 'master')
  const slaves = (topo?.nodes ?? []).filter((n) => n.role === 'slave')
  const online = (topo?.nodes ?? []).filter((n) => n.online).length

  function renderNode(n: TopoNode, sub = false) {
    return (
      <div
        key={n.id}
        style={{
          display: 'flex',
          alignItems: 'center',
          gap: 10,
          padding: '8px 12px',
          marginLeft: sub ? 24 : 0,
          borderLeft: sub ? '2px solid var(--line)' : 'none',
          opacity: n.online ? 1 : 0.55,
        }}
      >
        <span
          title={n.online ? '在线' : '离线'}
          style={{
            width: 8,
            height: 8,
            borderRadius: '50%',
            background: n.online ? '#22c55e' : '#94a3b8',
            flex: 'none',
          }}
        />
        <Badge text={n.role === 'master' ? '主' : '从'} color={n.role === 'master' ? '#f43f5e' : '#38bdf8'} />
        <span className="mono" style={{ fontSize: 12 }}>{n.address}</span>
        {n.slots && (
          <span className="mono muted" style={{ fontSize: 11 }}>槽位 {n.slots}</span>
        )}
        {n.role === 'slave' && n.masterId && n.masterId !== '-' && (
          <span className="muted" style={{ fontSize: 11 }}>主节点 {shortID(n.masterId)}</span>
        )}
        {n.flags && n.flags !== 'master' && (
          <span className="muted" style={{ fontSize: 11 }}>flags: {n.flags}</span>
        )}
      </div>
    )
  }

  return (
    <>
      <div className="toolbar">
        <span className="muted" style={{ fontSize: 12 }}>
          来自 CLUSTER NODES 的实时拓扑：主从角色、槽位区间与在线状态。
        </span>
        <div className="grow" />
        <button className="btn primary" onClick={load} disabled={loading}>
          {loading ? '刷新中…' : '刷新'}
        </button>
      </div>

      {err && <div className="card" style={{ padding: 14, color: 'var(--danger)' }}>{err}</div>}

      {loading && !topo ? (
        <Spinner text="读取集群拓扑…" />
      ) : topo?.mode === 'standalone' ? (
        <Card title="单机 / 哨兵连接">
          <Empty
            title="当前不是 Redis Cluster"
            hint="单机或哨兵模式下没有分片拓扑；集群模式接入后这里会列出每个主节点及其从节点。"
          />
        </Card>
      ) : (
        <Card title={`集群拓扑 · ${masters.length} 主 / ${slaves.length} 从 · 在线 ${online}`} subtitle="主节点按槽位划分，从节点挂在对应主节点下">
          {masters.map((m) => {
            const kids = slaves.filter((s) => s.masterId === m.id)
            return (
              <div key={m.id}>
                {renderNode(m)}
                {kids.map((s) => renderNode(s, true))}
              </div>
            )
          })}
          {slaves.filter((s) => s.masterId === '-' || !masters.some((m) => m.id === s.masterId)).map((s) => renderNode(s, true))}
        </Card>
      )}
    </>
  )
}
