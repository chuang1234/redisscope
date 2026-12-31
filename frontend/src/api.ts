import type {
  Analysis,
  CmdResult,
  ConnConfig,
  ConnInfo,
  KeyDetail,
  KeyMeta,
  KeyPage,
  KeySearch,
  OpRecord,
  Overview,
  ReqEntry,
  SlowEntry,
  Topology,
  UpdateDownloadResult,
  UpdateInfo,
} from './types'

declare global {
  interface Window {
    go?: {
      main: {
        App: Record<string, (...args: unknown[]) => Promise<unknown>>
      }
    }
    runtime?: {
      EventsOn: (event: string, cb: (payload?: unknown) => void) => () => void
      EventsOff: (event: string) => void
    }
  }
}

function call<T>(method: string, ...args: unknown[]): Promise<T> {
  const app = window.go?.main?.App
  if (!app || typeof app[method] !== 'function') {
    return Promise.reject(new Error('Wails 运行时未就绪'))
  }
  return app[method](...args) as Promise<T>
}

export const api = {
  initialPage: () => call<string>('InitialPage'),
  initialTheme: () => call<string>('InitialTheme'),
  setTheme: (dark: boolean) => call<void>('SetTheme', dark),
  defaultSample: () => call<number>('DefaultSample'),
  initialPattern: () => call<string>('InitialPattern'),
  initialTypes: () => call<string>('InitialTypes'),
  connect: (cfg: ConnConfig) => call<Overview>('Connect', cfg),
  disconnect: () => call<void>('Disconnect'),
  testConnection: (cfg: ConnConfig) => call<string>('TestConnection', cfg),
  connectionInfo: () => call<ConnInfo>('ConnectionInfo'),
  setReadonly: (readonly: boolean) => call<void>('SetReadonly', readonly),
  cancelActive: () => call<void>('CancelActive'),
  listConnections: () => call<ConnConfig[]>('ListConnections'),
  saveConnection: (cfg: ConnConfig) => call<void>('SaveConnection', cfg),
  removeConnection: (id: string) => call<void>('RemoveConnection', id),

  overview: () => call<Overview>('GetOverview'),

  scanKeys: (pattern: string, cursor: string, count = 500, types: string[] = []) =>
    call<KeyPage>('ScanKeys', pattern, cursor, count, types),
  searchKeys: (pattern: string, limit = 1000, types: string[] = []) =>
    call<KeySearch>('SearchKeys', pattern, limit, types),
  keyDetail: (key: string, cursor = '0', count = 100) =>
    call<KeyDetail>('KeyDetail', key, cursor, count),

  updateString: (key: string, value: string, ttlSeconds: number) =>
    call<void>('UpdateString', key, value, ttlSeconds),
  upsertField: (key: string, field: string, value: string, score: number) =>
    call<void>('UpsertField', key, field, value, score),
  updateEntry: (key: string, field: string, value: string, score: number) =>
    call<void>('UpdateEntry', key, field, value, score),
  deleteField: (key: string, field: string) => call<void>('DeleteField', key, field),
  deleteKeys: (keys: string[]) => call<number>('DeleteKeys', keys),
  expireKey: (key: string, seconds: number) => call<boolean>('ExpireKey', key, seconds),
  renameKey: (oldKey: string, newKey: string) => call<void>('RenameKey', oldKey, newKey),

  analyze: (sample = 3000) => call<Analysis>('Analyze', sample),
  exportKeys: (keys: KeyMeta[], format: string) => call<string>('ExportKeys', keys, format),
  slowLog: (count = 128) => call<SlowEntry[]>('SlowLog', count),
  runCommand: (line: string) => call<CmdResult>('RunCommand', line),
  completeKeys: (prefix: string, limit = 20) => call<string[]>('CompleteKeys', prefix, limit),

  opHistory: (limit = 200) => call<OpRecord[]>('OpHistory', limit),
  revertOp: (id: string) => call<OpRecord>('RevertOp', id),
  clearHistory: () => call<void>('ClearHistory'),
  historyPath: () => call<string>('HistoryPath'),

  requestLog: (limit = 10000) => call<ReqEntry[]>('RequestLog', limit),
  clearRequestLog: () => call<void>('ClearRequestLog'),
  requestLogPath: () => call<string>('RequestLogPath'),

  consoleHistory: () => call<string[]>('ConsoleHistory'),
  addConsoleHistory: (line: string) => call<void>('AddConsoleHistory', line),
  favorites: () => call<string[]>('FavoriteCommands'),
  addFavorite: (line: string) => call<string[]>('AddFavorite', line),
  removeFavorite: (line: string) => call<string[]>('RemoveFavorite', line),

  topology: () => call<Topology>('ClusterTopology'),

  startMonitor: () => call<void>('StartMonitor'),
  stopMonitor: () => call<void>('StopMonitor'),

  appVersion: () => call<string>('AppVersion'),
  /** force=true 绕过本地缓存（用户主动点开弹窗时用）；启动静默检查传 false */
  checkUpdate: (force = false) => call<UpdateInfo>('CheckUpdate', force),
  downloadUpdate: (info: UpdateInfo) => call<UpdateDownloadResult>('DownloadUpdate', info),
  applyUpdate: () => call<void>('ApplyUpdate'),
  openUpdatePage: () => call<void>('OpenUpdatePage'),
}