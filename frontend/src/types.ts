export interface ConnConfig {
  id: string
  name: string
  addr: string
  password: string
  db: number
  readonly: boolean
}

export interface ConnInfo {
  connected: boolean
  addr?: string
  db?: number
  name?: string
  readonly?: boolean
  since?: string
  /** 连接建立的绝对时刻（毫秒），前端每秒算出已连接时长 */
  sinceMs?: number
  uptime?: number
}

export interface DBStat {
  index: number
  keys: number
  expires: number
}

export interface MemPart {
  name: string
  bytes: number
}

export interface TypeCount {
  type: string
  count: number
}

export interface Overview {
  version: string
  role: string
  mode: string
  uptimeSeconds: number
  clients: number
  usedMemory: number
  peakMemory: number
  maxMemory: number
  fragRatio: number
  totalKeys: number
  keyspaceHits: number
  keyspaceMisses: number
  hitRate: number
  opsPerSec: number
  totalCommands: number
  evicted: number
  expiredKeys: number
  connectedAt: string
  dbs: DBStat[]
  memBreakdown: MemPart[]
  types: TypeCount[]
  slowLogLen: number
  timestamp: number
}

export interface KeyMeta {
  key: string
  type: string
  ttl: number
  size: number
  encoding: string
  len: number
}

export interface KeyPage {
  cursor: string
  keys: KeyMeta[]
  done: boolean
}

export interface KeySearch {
  keys: KeyMeta[]
  exhausted: boolean
  truncated: boolean
  elapsedMs: number
}

export interface KV {
  field: string
  value: string
  score: number
}

export interface KeyDetail {
  key: string
  type: string
  ttl: number
  size: number
  encoding: string
  len: number
  value: string
  /** string 类型原始字节的 base64，供 Hex/ASCII 视图精确还原 */
  rawB64?: string
  fields: KV[]
  cursor: number
  cursorStr?: string
  hasMore: boolean
  truncated: boolean
}

export interface PrefixStat {
  prefix: string
  keys: number
  bytes: number
  avgSize: number
}

export interface Bucket {
  label: string
  count: number
  bytes: number
}

export interface Analysis {
  sampled: number
  scanned: number
  prefixes: PrefixStat[]
  topKeys: KeyMeta[]
  ttlBuckets: Bucket[]
  typeBuckets: TypeCount[]
  totalBytes: number
  noTTL: number
  nodes: number
  visibleKeys: number
  exhausted: boolean
  reportedMasters: number
}

export interface SlowEntry {
  id: number
  time: number
  durationUs: number
  args: string[]
  command: string
  clientAddr: string
}

export interface CmdResult {
  kind: string
  value: unknown
  raw: string
  elapsedMs: number
  /** 是否可能改动了数据（写命令且执行成功） */
  wrote?: boolean
}

/** 一条操作历史：改了什么、改前是什么、能不能回退 */
export interface OpRecord {
  id: string
  seq: number
  time: number
  addr: string
  db: number
  kind: string
  title: string
  key: string
  keys?: string[]
  field?: string
  before: string
  after: string
  existed: boolean
  ttl: number
  ttls?: Record<string, number>
  dumps?: Record<string, string>
  types?: Record<string, string>
  undoable: boolean
  undoHint: string
  note: string
  command: string
  reverted: boolean
  revertedAt: number
  revertOf: string
  revertInfo: string
}

export interface TopoNode {
  id: string
  address: string
  role: string
  masterId: string
  flags: string
  slots: string
  online: boolean
}

export interface Topology {
  mode: string
  nodes: TopoNode[]
}

/** MONITOR 实时监听到的一条命令 */
export interface MonitorEntry {
  seq: number
  /** 本地接收时刻（毫秒） */
  at: number
  db: string
  client: string
  command: string
  args: string[]
  raw: string
}

/** 一条命令台请求快照：输入命令 + 输出结果 + 元信息 */
export interface ReqEntry {
  id: string
  seq: number
  time: number
  addr: string
  db: number
  command: string
  /** ok / error */
  kind: string
  output: string
  elapsedMs: number
  wrote: boolean
}

export type Page = 'dash' | 'keys' | 'analysis' | 'slow' | 'console' | 'history' | 'reqlog' | 'cluster' | 'profiler'

/** 一次检查更新的结果 */
export interface UpdateInfo {
  current: string
  latest: string
  hasUpdate: boolean
  notes: string
  published: string
  assetName: string
  assetUrl: string
  assetSize: number
  digest: string
  pageUrl: string
  /** false 时只能打开下载页手动更新 */
  canSelfUpdate: boolean
  skipReason: string
}

/** 下载进度事件（update.progress） */
export interface UpdateProgress {
  phase: 'downloading' | 'verifying' | 'done' | 'installing' | string
  downloaded: number
  total: number
  percent: number
  message: string
}

/** 下载完成结果 */
export interface UpdateDownloadResult {
  path: string
  bytes: number
  /** digest / size / none */
  verified: string
}