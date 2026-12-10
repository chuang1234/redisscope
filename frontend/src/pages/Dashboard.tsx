import type { Overview } from '../types'
import { Bars, Card, Donut, fmtBytes, fmtNum, fmtUptime, LineChart, Sparkline, typeColor } from '../ui'

interface Sample {
  t: number
  ops: number
  mem: number
  clients: number
  keys: number
}

export default function Dashboard({ overview, history }: { overview: Overview | null; history: Sample[] }) {
  if (!overview) return <div className="spinner-wrap"><div className="spinner" /> 读取指标…</div>

  const memSeries = history.length > 1 ? history.map((h) => h.mem) : [overview.usedMemory, overview.usedMemory]
  const opsSeries = history.length > 1 ? history.map((h) => h.ops) : [0, overview.opsPerSec]
  const keySeries = history.length > 1 ? history.map((h) => h.keys) : [overview.totalKeys, overview.totalKeys]
  const timeLabels = [
    history.length ? new Date(history[0].t).toLocaleTimeString('zh-CN', { hour12: false }).slice(0, 5) : '',
    history.length ? new Date(history[history.length - 1].t).toLocaleTimeString('zh-CN', { hour12: false }).slice(0, 5) : '',
  ]

  const memData = overview.memBreakdown.map((m, i) => ({
    label: m.name,
    value: m.bytes,
    color: ['#ff5a4d', '#fbbf24', '#38bdf8', '#a78bfa'][i % 4],
  }))

  return (
    <>
      <div className="stat-grid">
        <div className="stat">
          <div className="label">内存占用</div>
          <div className="value">
            {fmtBytes(overview.usedMemory).split(' ')[0]}
            <small>{fmtBytes(overview.usedMemory).split(' ')[1]}</small>
          </div>
          <div className="foot">
            <span>峰值 {fmtBytes(overview.peakMemory)}</span>
            <span>{overview.maxMemory > 0 ? `上限 ${fmtBytes(overview.maxMemory)}` : '无上限'}</span>
          </div>
          <Sparkline data={memSeries} color="#ff5a4d" height={34} />
        </div>

        <div className="stat">
          <div className="label">键总数</div>
          <div className="value">{fmtNum(overview.totalKeys)}</div>
          <div className="foot">
            <span>{fmtNum(overview.expiredKeys)} 已过期</span>
            <span>{fmtNum(overview.evicted)} 已淘汰</span>
          </div>
          <Sparkline data={keySeries} color="#38bdf8" height={34} />
        </div>

        <div className="stat">
          <div className="label">缓存命中率</div>
          <div className="value">
            {overview.hitRate.toFixed(1)}
            <small>%</small>
          </div>
          <div className="foot">
            <span>命中 {fmtNum(overview.keyspaceHits)}</span>
            <span>未命中 {fmtNum(overview.keyspaceMisses)}</span>
          </div>
          <Sparkline data={[overview.hitRate, overview.hitRate]} color="#34d399" height={34} />
        </div>

        <div className="stat">
          <div className="label">实时 QPS</div>
          <div className="value">
            {fmtNum(overview.opsPerSec)}
            <small>ops/s</small>
          </div>
          <div className="foot">
            <span>累计 {fmtNum(overview.totalCommands)}</span>
            <span>{overview.clients} 客户端</span>
          </div>
          <Sparkline data={opsSeries} color="#a78bfa" height={34} />
        </div>
      </div>

      <div className="grid-2">
        <Card title="命令吞吐趋势" subtitle="每 2 秒采样一次，保留最近 2 分钟">
          <LineChart series={[{ name: 'ops/sec', color: '#ff5a4d', data: opsSeries }]} labels={timeLabels} height={252} />
        </Card>
        <Card title="内存构成" subtitle="MEMORY STATS">
          <Donut data={memData.length ? memData : [{ label: '已用', value: overview.usedMemory, color: '#ff5a4d' }]} />
        </Card>
      </div>

      <div className="grid-3">
        <Card title="键类型分布" subtitle={`采样 ${overview.types.reduce((a, b) => a + b.count, 0)} 个键`}>
          {overview.types.length === 0 ? (
            <div className="muted" style={{ fontSize: 12 }}>键空间为空</div>
          ) : (
            <Bars
              items={overview.types.slice(0, 7).map((t) => ({
                label: t.type,
                value: t.count,
                color: typeColor(t.type),
                hint: `${fmtNum(t.count)} 键`,
              }))}
            />
          )}
        </Card>

        <Card title="各数据库键数" subtitle="INFO keyspace">
          {overview.dbs.length === 0 ? (
            <div className="muted" style={{ fontSize: 12 }}>当前实例没有数据</div>
          ) : (
            <Bars
              items={overview.dbs.map((d) => ({
                label: `db${d.index}`,
                value: d.keys,
                color: 'linear-gradient(90deg,#38bdf8,#6366f1)',
                hint: `${fmtNum(d.keys)} 键 / ${fmtNum(d.expires)} 过期`,
              }))}
            />
          )}
        </Card>

        <Card title="服务信息" subtitle="INFO / MEMORY">
          <div className="kv-grid" style={{ gridTemplateColumns: '1fr 1fr' }}>
            <div className="kv-item"><span>版本</span><b>{overview.version || '—'}</b></div>
            <div className="kv-item"><span>角色</span><b>{overview.role || '—'}</b></div>
            <div className="kv-item"><span>运行时长</span><b>{fmtUptime(overview.uptimeSeconds)}</b></div>
            <div className="kv-item"><span>内存碎片率</span><b>{overview.fragRatio ? overview.fragRatio.toFixed(2) : '—'}</b></div>
            <div className="kv-item"><span>慢日志条数</span><b>{fmtNum(overview.slowLogLen)}</b></div>
            <div className="kv-item"><span>连接时间</span><b style={{ fontSize: 11.5 }}>{overview.connectedAt.slice(11)}</b></div>
          </div>
        </Card>
      </div>
    </>
  )
}