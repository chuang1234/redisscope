import React from 'react'

export const TYPE_COLORS: Record<string, string> = {
  string: '#4ade80',
  hash: '#60a5fa',
  list: '#f472b6',
  set: '#fbbf24',
  zset: '#a78bfa',
  stream: '#22d3ee',
  'ReJSON-RL': '#fb923c',
  json: '#fb923c',
  none: '#64748b',
  unknown: '#64748b',
}

export const typeColor = (t: string) => TYPE_COLORS[t] || '#94a3b8'

export function fmtBytes(n: number): string {
  if (!n || n < 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`
}

export function fmtNum(n: number): string {
  return (n ?? 0).toLocaleString('en-US')
}

export function fmtUptime(sec: number): string {
  if (!sec) return '—'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  if (d > 0) return `${d} 天 ${h} 小时`
  if (h > 0) return `${h} 小时 ${m} 分`
  return `${m} 分钟`
}

export function fmtTTL(ttl: number): string {
  if (ttl === -1) return '永久'
  if (ttl < 0) return '—'
  if (ttl < 60) return `${ttl}s`
  if (ttl < 3600) return `${Math.floor(ttl / 60)}m`
  if (ttl < 86400) return `${Math.floor(ttl / 3600)}h`
  return `${Math.floor(ttl / 86400)}d`
}

export function Card(props: {
  title?: string
  subtitle?: string
  extra?: React.ReactNode
  className?: string
  children: React.ReactNode
}) {
  return (
    <section className={`card ${props.className || ''}`}>
      {(props.title || props.extra) && (
        <header className="card-head">
          <div>
            {props.title && <h3>{props.title}</h3>}
            {props.subtitle && <p>{props.subtitle}</p>}
          </div>
          {props.extra}
        </header>
      )}
      <div className="card-body">{props.children}</div>
    </section>
  )
}

export function Badge({ text, color }: { text: string; color?: string }) {
  return (
    <span className="badge" style={color ? { color, borderColor: color + '55', background: color + '18' } : undefined}>
      {text}
    </span>
  )
}

export function Empty({ title, hint }: { title: string; hint?: string }) {
  return (
    <div className="empty">
      <div className="empty-mark">◍</div>
      <div className="empty-title">{title}</div>
      {hint && <div className="empty-hint">{hint}</div>}
    </div>
  )
}

export function Sparkline({ data, color = '#ff5a4d', height = 40 }: { data: number[]; color?: string; height?: number }) {
  const pts = data.length > 1 ? data : [0, 0]
  const max = Math.max(...pts, 1)
  const min = Math.min(...pts, 0)
  const span = max - min || 1
  const step = 100 / (pts.length - 1 || 1)
  // 数值不变时画一条居中的平线，避免面积填充糊成一个色块
  const flat = pts.every((v) => v === pts[0])
  const yOf = (v: number) => (flat ? 20 : 40 - ((v - min) / span) * 36)
  const path = pts.map((v, i) => `${i === 0 ? 'M' : 'L'} ${i * step} ${yOf(v)}`).join(' ')
  const area = `${path} L 100 40 L 0 40 Z`
  return (
    <svg className="spark" viewBox="0 0 100 40" preserveAspectRatio="none" style={{ height }}>
      <defs>
        <linearGradient id={`sg-${color.replace('#', '')}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.35" />
          <stop offset="100%" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      {!flat && <path d={area} fill={`url(#sg-${color.replace('#', '')})`} />}
      <path d={path} fill="none" stroke={color} strokeWidth="1.6" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  )
}

export function LineChart({
  series,
  labels,
  height = 240,
}: {
  series: { name: string; color: string; data: number[] }[]
  labels?: string[]
  height?: number
}) {
  const H = 240
  const all = series.flatMap((s) => s.data)
  const max = Math.max(...all, 1)
  const n = Math.max(...series.map((s) => s.data.length), 2)
  const X = (i: number) => (i / (n - 1 || 1)) * 1000
  const Y = (v: number) => H - 20 - (v / max) * (H - 40)
  const grid = [0, 0.25, 0.5, 0.75, 1]

  return (
    <div className="chart" style={{ height }}>
      <div className="chart-legend">
        {series.map((s) => (
          <span key={s.name}>
            <i style={{ background: s.color }} />
            {s.name}
          </span>
        ))}
      </div>
      <svg viewBox={`0 0 1000 ${H}`} preserveAspectRatio="none" className="chart-svg">
        {grid.map((g) => (
          <line key={g} x1="0" x2="1000" y1={20 + g * (H - 40)} y2={20 + g * (H - 40)} className="grid-line" />
        ))}
        {series.map((s) => {
          const d = s.data.map((v, i) => `${i === 0 ? 'M' : 'L'} ${X(i)} ${Y(v)}`).join(' ')
          return (
            <g key={s.name}>
              <path
                d={`${d} L 1000 ${H - 20} L 0 ${H - 20} Z`}
                fill={s.color}
                opacity="0.10"
              />
              <path d={d} fill="none" stroke={s.color} strokeWidth="2" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
            </g>
          )
        })}
      </svg>
      <div className="chart-axis">
        <span>{labels?.[0] || ''}</span>
        <span>{labels?.[labels.length - 1] || ''}</span>
      </div>
    </div>
  )
}

export function Donut({
  data,
  size = 168,
  format,
}: {
  data: { label: string; value: number; color: string }[]
  size?: number
  format?: (n: number) => string
}) {
  const f = format || fmtBytes
  const total = data.reduce((a, b) => a + b.value, 0) || 1
  const R = 56
  const C = 2 * Math.PI * R
  let offset = 0
  return (
    <div className="donut-wrap">
      <svg width={size} height={size} viewBox="0 0 160 160">
        <circle cx="80" cy="80" r={R} fill="none" className="donut-track" strokeWidth="18" />
        {data.map((d) => {
          const len = (d.value / total) * C
          const el = (
            <circle
              key={d.label}
              cx="80"
              cy="80"
              r={R}
              fill="none"
              stroke={d.color}
              strokeWidth="18"
              strokeDasharray={`${Math.max(len - 2, 0)} ${C - Math.max(len - 2, 0)}`}
              strokeDashoffset={-offset}
              transform="rotate(-90 80 80)"
              strokeLinecap="butt"
            />
          )
          offset += len
          return el
        })}
        <text x="80" y="76" textAnchor="middle" className="donut-total">
          {f(total).split(' ')[0]}
        </text>
        <text x="80" y="94" textAnchor="middle" className="donut-unit">
          {f(total).split(' ')[1] || ''}
        </text>
      </svg>
      <ul className="legend">
        {data.map((d) => (
          <li key={d.label}>
            <i style={{ background: d.color }} />
            <span>{d.label}</span>
            <b>{f(d.value)}</b>
          </li>
        ))}
      </ul>
    </div>
  )
}

export function Bars({
  items,
  unit = '',
}: {
  items: { label: string; value: number; color?: string; hint?: string }[]
  unit?: string
}) {
  const max = Math.max(...items.map((i) => i.value), 1)
  return (
    <div className="bars">
      {items.map((it) => (
        <div className="bar-row" key={it.label}>
          <span className="bar-label" title={it.label}>
            {it.label}
          </span>
          <div className="bar-track">
            <div
              className="bar-fill"
              style={{ width: `${Math.max((it.value / max) * 100, 1.5)}%`, background: it.color || 'linear-gradient(90deg,#ff5a4d,#ff8a5b)' }}
            />
          </div>
          <span className="bar-value">
            {it.hint ?? `${fmtNum(it.value)}${unit}`}
          </span>
        </div>
      ))}
    </div>
  )
}

export function HeatTiles({
  items,
}: {
  items: { label: string; keys: number; bytes: number }[]
}) {
  const max = Math.max(...items.map((i) => i.bytes), 1)
  return (
    <div className="heat">
      {items.map((it) => {
        const t = Math.pow(it.bytes / max, 0.45)
        const bg = `rgba(232, 70, 58, ${0.08 + t * 0.82})`
        // 深色块上用白字，浅色块上跟随主题文字色
        const fg = t > 0.55 ? '#fff' : undefined
        return (
          <div
            className="heat-tile"
            key={it.label}
            style={{ background: bg, color: fg }}
            title={`${it.label}\n${it.keys} 个键\n${fmtBytes(it.bytes)}`}
          >
            <span className="heat-label">{it.label}</span>
            <span className="heat-meta">
              {it.keys} 键 · {fmtBytes(it.bytes)}
            </span>
          </div>
        )
      })}
    </div>
  )
}

export function Spinner({ text }: { text?: string }) {
  return (
    <div className="spinner-wrap">
      <div className="spinner" />
      {text && <span>{text}</span>}
    </div>
  )
}

export function Icon({ name, size = 18 }: { name: string; size?: number }) {
  const common = {
    width: size,
    height: size,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: 1.8,
    strokeLinecap: 'round' as const,
    strokeLinejoin: 'round' as const,
  }
  switch (name) {
    case 'dash':
      return (
        <svg {...common}>
          <rect x="3" y="3" width="7" height="9" rx="1.5" />
          <rect x="14" y="3" width="7" height="5" rx="1.5" />
          <rect x="14" y="12" width="7" height="9" rx="1.5" />
          <rect x="3" y="16" width="7" height="5" rx="1.5" />
        </svg>
      )
    case 'keys':
      return (
        <svg {...common}>
          <circle cx="7.5" cy="15.5" r="4" />
          <path d="M10.5 12.5 20 3m-3 0 3 3m-6 0 2 2" />
        </svg>
      )
    case 'analysis':
      return (
        <svg {...common}>
          <path d="M3 20h18" />
          <path d="M6 20v-6m5 6V8m5 12v-9m5 9V5" />
        </svg>
      )
    case 'slow':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="9" />
          <path d="M12 7v5l3 2" />
        </svg>
      )
    case 'console':
      return (
        <svg {...common}>
          <rect x="2.5" y="4" width="19" height="16" rx="2.5" />
          <path d="m7 9 3 3-3 3m6 0h5" />
        </svg>
      )
    case 'history':
      return (
        <svg {...common}>
          <path d="M3.2 12a8.8 8.8 0 1 0 2.6-6.2" />
          <path d="M3 4.5V9h4.5" />
          <path d="M12 8v4.2l2.8 1.6" />
        </svg>
      )
    case 'reqlog':
      return (
        <svg {...common}>
          <path d="M4 5h16M4 12h16M4 19h10" />
          <circle cx="18" cy="19" r="1.6" />
        </svg>
      )
    case 'cluster':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="2.4" />
          <circle cx="5" cy="5.5" r="2" />
          <circle cx="19" cy="5.5" r="2" />
          <circle cx="5" cy="18.5" r="2" />
          <circle cx="19" cy="18.5" r="2" />
          <path d="m6.7 7 3 3.4m7.3-3.4-3 3.4m-7.3 8.1 3-3.4m7.3 3.4-3-3.4" />
        </svg>
      )
    case 'profiler':
      return (
        <svg {...common}>
          <path d="M3 12h3l2-6 4 12 2-6 2 0h5" />
        </svg>
      )
    default:
      return null
  }
}