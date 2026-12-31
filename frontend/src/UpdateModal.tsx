import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from './api'
import type { UpdateInfo, UpdateProgress } from './types'

type Phase = 'checking' | 'uptodate' | 'available' | 'downloading' | 'ready' | 'error'

interface Props {
  /** 打开时自动检查一次 */
  open: boolean
  onClose: () => void
  notify: (msg: string, err?: boolean) => void
  /** 检查结果回传给外层，用于顶栏的「有新版本」徽标 */
  onChecked: (info: UpdateInfo | null) => void
}

function fmtSize(bytes: number): string {
  if (!bytes || bytes <= 0) return '未知大小'
  const mb = bytes / 1024 / 1024
  if (mb >= 1) return `${mb.toFixed(1)} MB`
  return `${Math.max(1, Math.round(bytes / 1024))} KB`
}

function fmtDate(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/**
 * 应用内更新弹窗。
 *
 * 交互约定沿用 RestLite：不用浏览器原生 confirm（在 WebView2 里点了可能不消失、
 * 也拿不到进度），改用应用内自绘弹窗；确认后进入进度态，进度态不允许关闭，
 * 避免用户半路把窗口关掉留下半包。下载完成后自动重启安装。
 */
export default function UpdateModal({ open, onClose, notify, onChecked }: Props) {
  const [phase, setPhase] = useState<Phase>('checking')
  const [info, setInfo] = useState<UpdateInfo | null>(null)
  const [progress, setProgress] = useState<UpdateProgress | null>(null)
  const [error, setError] = useState('')
  const [current, setCurrent] = useState('')
  const busyRef = useRef(false)
  // 回调必须用 ref 拿：外层 App 每秒刷新一次 tick，每次渲染都会传新的 onChecked，
  // 若把它放进 check 的依赖里，检查更新会被每秒重复触发一次。
  const checkedRef = useRef(onChecked)
  useEffect(() => {
    checkedRef.current = onChecked
  }, [onChecked])

  const check = useCallback(async () => {
    setPhase('checking')
    setError('')
    setInfo(null)
    setProgress(null)
    try {
      const cur = await api.appVersion().catch(() => '')
      if (cur) setCurrent(cur)
      const res = await api.checkUpdate(true)
      setInfo(res)
      checkedRef.current(res)
      setPhase(res.hasUpdate ? 'available' : 'uptodate')
    } catch (e) {
      setError(String(e))
      setPhase('error')
    }
  }, [])

  useEffect(() => {
    if (!open) return
    busyRef.current = false
    void check()
  }, [open, check])

  // 下载进度走事件推送；只在弹窗打开期间挂监听，关闭即摘掉
  useEffect(() => {
    if (!open) return
    const off = window.runtime?.EventsOn?.('update.progress', (raw) => {
      const p = raw as UpdateProgress | undefined
      if (!p || typeof p !== 'object') return
      setProgress(p)
    })
    return () => off?.()
  }, [open])

  const startDownload = async () => {
    if (!info || busyRef.current) return
    busyRef.current = true
    setPhase('downloading')
    setProgress({ phase: 'downloading', downloaded: 0, total: info.assetSize || 0, percent: 0, message: '正在下载更新包…' })
    try {
      const res = await api.downloadUpdate(info)
      setProgress({
        phase: 'ready',
        downloaded: res.bytes,
        total: res.bytes,
        percent: 100,
        message: '下载完成',
      })
      setPhase('ready')
      // 稍等一下让用户看清「已下载完成」，再触发替换重启
      window.setTimeout(() => {
        api.applyUpdate().catch((e) => {
          setError(`安装失败：${String(e)}`)
          setPhase('error')
        })
      }, 700)
    } catch (e) {
      busyRef.current = false
      setError(String(e))
      setPhase('error')
    }
  }

  const closeAllowed = phase === 'checking' || phase === 'uptodate' || phase === 'available' || phase === 'error'

  if (!open) return null

  const pct = progress?.percent ?? 0
  const ver = info?.latest || ''

  return (
    <div
      className="modal-mask"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && closeAllowed) onClose()
      }}
    >
      <div className="modal update-modal">
        <div className="update-head">
          <h2>
            {phase === 'available' ? `发现新版本 v${ver}` : phase === 'uptodate' ? '已是最新版本' : '检查更新'}
          </h2>
          <span className="update-ver-current">当前 v{info?.current || current || '—'}</span>
        </div>

        {phase === 'checking' && (
          <div className="update-body">
            <div className="update-checking">
              <div className="spinner" />
              正在向 GitHub 查询最新版本…
            </div>
          </div>
        )}

        {phase === 'uptodate' && (
          <div className="update-body">
            <p className="update-note-ok">你已经在用最新版本 v{info?.current || current}，无需更新。</p>
          </div>
        )}

        {(phase === 'available' || phase === 'downloading' || phase === 'ready') && info && (
          <>
            <div className="update-meta">
              <span className="update-tag">
                v{info.current} → <b>v{info.latest}</b>
              </span>
              {info.assetName && <span className="update-tag">{info.assetName}</span>}
              {info.assetSize > 0 && <span className="update-tag">{fmtSize(info.assetSize)}</span>}
              {info.published && <span className="update-tag">{fmtDate(info.published)}</span>}
            </div>

            {info.notes && (
              <div className="update-notes-wrap">
                <label className="update-notes-label">更新说明</label>
                <pre className="update-notes">{info.notes}</pre>
              </div>
            )}

            {!info.canSelfUpdate && info.skipReason && (
              <p className="update-warn">{info.skipReason}</p>
            )}

            {phase === 'downloading' && (
              <div className="update-progress-block">
                <div className="update-progress-track">
                  <div className="update-progress-bar" style={{ width: `${Math.max(pct, 2)}%` }} />
                </div>
                <div className="update-status">
                  <span>{progress?.message || '正在下载…'}</span>
                  <span className="mono">
                    {fmtSize(progress?.downloaded ?? 0)} / {fmtSize(progress?.total ?? info.assetSize)} · {pct}%
                  </span>
                </div>
              </div>
            )}

            {phase === 'ready' && (
              <div className="update-progress-block">
                <div className="update-progress-track">
                  <div className="update-progress-bar" style={{ width: '100%' }} />
                </div>
                <div className="update-status">
                  <span>更新包已下载并校验完成，正在重启应用完成安装…</span>
                  <span className="mono">100%</span>
                </div>
              </div>
            )}
          </>
        )}

        {phase === 'error' && (
          <div className="update-body">
            <p className="update-warn">{error || '检查更新失败'}</p>
            <p className="update-tip">
              也可以直接打开 Release 页面手动下载 exe，退出后覆盖原文件即可。
            </p>
          </div>
        )}

        <div className="modal-actions">
          {closeAllowed && (
            <>
              <button className="btn ghost" onClick={onClose}>
                关闭
              </button>
              {(phase === 'available' || phase === 'uptodate' || phase === 'error') && (
                <button className="btn" onClick={() => void check()}>
                  重新检查
                </button>
              )}
              {phase === 'available' && info?.canSelfUpdate && (
                <button className="btn primary" onClick={() => void startDownload()}>
                  立即更新
                </button>
              )}
              {phase === 'available' && !info?.canSelfUpdate && (
                <button
                  className="btn primary"
                  onClick={() => {
                    api.openUpdatePage().catch(() => notify('打开下载页失败', true))
                    onClose()
                  }}
                >
                  打开下载页
                </button>
              )}
              {phase === 'error' && (
                <button
                  className="btn primary"
                  onClick={() => {
                    api.openUpdatePage().catch(() => notify('打开下载页失败', true))
                    onClose()
                  }}
                >
                  打开下载页
                </button>
              )}
            </>
          )}
          {(phase === 'downloading' || phase === 'ready') && (
            <span className="update-lock-hint">{phase === 'ready' ? '正在重启…' : '下载中，请勿关闭窗口'}</span>
          )}
        </div>
      </div>
    </div>
  )
}
