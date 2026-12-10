import { useEffect, useState } from 'react'
import { api } from '../api'
import type { Analysis } from '../types'
import { Badge, Bars, Card, Donut, fmtBytes, fmtNum, fmtTTL, HeatTiles, Spinner, typeColor } from '../ui'

export default function AnalysisPage({ notify }: { notify: (msg: string, err?: boolean) => void }) {
  const [data, setData] = useState<Analysis | null>(null)
  const [loading, setLoading] = useState(false)
  const [sample, setSample] = useState(3000)

  useEffect(() => {
    void (async () => {
      let s = sample
      try {
        const v = await api.defaultSample()
        if (v) {
          s = v
          setSample(v)
        }
      } catch {
        /* 用默认值 */
      }
      await run(s)
    })()
  }, [])

  async function run(useSample: number = sample) {
    setLoading(true)
    try {
      setData(await api.analyze(useSample))
    } catch (e) {
      notify(String(e), true)
    } finally {
      setLoading(false)
    }
  }

  const typeData = (data?.typeBuckets || []).map((t) => ({
    label: t.type,
    value: t.count,
    color: typeColor(t.type),
  }))

  return (
    <>
      <div className="toolbar">
        <span className="muted" style={{ fontSize: 12 }}>
          通过 SCAN 采样键，再用 MEMORY USAGE 估算体积；采样越多越准，也越慢。
        </span>
        <div className="grow" />
        <select className="input" style={{ width: 132 }} value={sample} onChange={(e) => setSample(Number(e.target.value))}>
          <option value={1000}>采样 1000</option>
          <option value={3000}>采样 3000</option>
          <option value={8000}>采样 8000</option>
          <option value={20000}>采样 20000</option>
        </select>
        <button className="btn primary" onClick={() => run()} disabled={loading}>
          {loading ? '分析中…' : '重新分析'}
        </button>
      </div>

      {loading && !data ? (
        <Spinner text="正在采样键空间…" />
      ) : !data ? null : (
        <>
          {data.exhausted && (
            <div className="notice" style={{ marginTop: 14 }}>
              <span>
                键空间已扫完：当前连接可见 <b>{fmtNum(data.visibleKeys)}</b> 个键（<b>{data.nodes}</b> 个节点），
                采样上限就是这些，所以调到 20000 也只拿到 {fmtNum(data.sampled)} 个 —— 不是采样被截断。
                {data.nodes <= 1 &&
                  (data.reportedMasters > 1
                    ? ` 该节点报告的集群共有 ${data.reportedMasters} 个 master，其余分片的地址在当前网络不可达，只能看到其中 1 个。`
                    : ' 当前入口只暴露了 1 个节点（单机实例或只转发单个分片的代理），没有其它分片的键可扫。')}
              </span>
            </div>
          )}

          <div className="stat-grid" style={{ marginTop: data.exhausted ? 12 : 0 }}>
            <div className="stat">
              <div className="label">采样键数</div>
              <div className="value">{fmtNum(data.sampled)}</div>
              <div className="foot">
                <span>
                  扫描经过 {fmtNum(data.scanned)} 键 · 可见 {data.nodes} 个节点
                </span>
              </div>
            </div>
            <div className="stat">
              <div className="label">采样总内存</div>
              <div className="value">
                {fmtBytes(data.totalBytes).split(' ')[0]}
                <small>{fmtBytes(data.totalBytes).split(' ')[1]}</small>
              </div>
              <div className="foot">
                <span>平均 {(data.totalBytes / Math.max(data.sampled, 1)).toFixed(0)} B / 键</span>
              </div>
            </div>
            <div className="stat">
              <div className="label">无 TTL 键</div>
              <div className="value">
                {Math.round((data.noTTL / Math.max(data.sampled, 1)) * 100)}
                <small>%</small>
              </div>
              <div className="foot">
                <span>{fmtNum(data.noTTL)} 个键永不过期</span>
              </div>
            </div>
            <div className="stat">
              <div className="label">前缀数量</div>
              <div className="value">{fmtNum(data.prefixes.length)}</div>
              <div className="foot">
                <span>按 key 的前两段聚合</span>
              </div>
            </div>
          </div>

          <div style={{ marginTop: 14 }}>
            <Card
              title="前缀内存热力图"
              subtitle="格子颜色越深代表该前缀平均占用越高，尺寸信息在标签里"
            >
              <HeatTiles
                items={data.prefixes.slice(0, 48).map((p) => ({ label: p.prefix, keys: p.keys, bytes: p.avgSize }))}
              />
            </Card>
          </div>

          <div className="grid-2" style={{ marginTop: 14 }}>
            <Card title="大 key 排行" subtitle="按 MEMORY USAGE 排序，Top 20">
              <table className="data">
                <thead>
                  <tr>
                    <th style={{ width: 54 }}>#</th>
                    <th>键</th>
                    <th style={{ width: 74 }}>类型</th>
                    <th style={{ width: 92 }}>体积</th>
                    <th style={{ width: 70 }}>TTL</th>
                  </tr>
                </thead>
                <tbody>
                  {data.topKeys.map((k, i) => (
                    <tr key={k.key}>
                      <td className="idx">{i + 1}</td>
                      <td>
                        <div className="ellipsis" title={k.key}>{k.key}</div>
                      </td>
                      <td>
                        <Badge text={k.type} color={typeColor(k.type)} />
                      </td>
                      <td style={{ whiteSpace: 'nowrap' }}>{fmtBytes(k.size)}</td>
                      <td>{fmtTTL(k.ttl)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
              <Card title="TTL 分布">
                <Bars
                  items={data.ttlBuckets.map((b, i) => ({
                    label: b.label,
                    value: b.count,
                    color: ['#64748b', '#fbbf24', '#38bdf8', '#34d399'][i],
                    hint: `${fmtNum(b.count)} 键`,
                  }))}
                />
              </Card>
              <Card title="类型构成">
                <Donut data={typeData.length ? typeData : [{ label: '空', value: 1, color: '#334155' }]} size={150} format={fmtNum} />
              </Card>
            </div>
          </div>

          <div style={{ marginTop: 14 }}>
            <Card title="前缀明细" subtitle="按体积降序">
              <table className="data">
                <thead>
                  <tr>
                    <th>前缀</th>
                    <th style={{ width: 90 }}>键数</th>
                    <th style={{ width: 110 }}>总内存</th>
                    <th style={{ width: 110 }}>平均体积</th>
                  </tr>
                </thead>
                <tbody>
                  {data.prefixes.map((p) => (
                    <tr key={p.prefix}>
                      <td className="mono">{p.prefix}</td>
                      <td>{fmtNum(p.keys)}</td>
                      <td>{fmtBytes(p.bytes)}</td>
                      <td>{fmtBytes(p.avgSize)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
          </div>
        </>
      )}
    </>
  )
}