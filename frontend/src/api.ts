import type {
  Analysis,
  CmdResult,
  ConnConfig,
  ConnInfo,
  KeyDetail,
  KeyPage,
  KeySearch,
  OpRecord,
  Overview,
  SlowEntry,
} from './types'

declare global {
  interface Window {
    go?: {
      main: {
        App: Record<string, (...args: unknown[]) => Promise<unknown>>
      }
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
  slowLog: (count = 128) => call<SlowEntry[]>('SlowLog', count),
  runCommand: (line: string) => call<CmdResult>('RunCommand', line),

  opHistory: (limit = 200) => call<OpRecord[]>('OpHistory', limit),
  revertOp: (id: string) => call<OpRecord>('RevertOp', id),
  clearHistory: () => call<void>('ClearHistory'),
  historyPath: () => call<string>('HistoryPath'),
}