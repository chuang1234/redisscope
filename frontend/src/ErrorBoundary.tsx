import { Component, type ReactNode } from 'react'

interface BoundaryState {
  error: Error | null
}

/**
 * 全局错误边界：任一页面渲染抛异常时，接住而不是整窗白屏。
 * onReset 由 App 传入，回到概览；复制按钮把错误信息贴走方便排查。
 */
export default function ErrorBoundary(props: { children: ReactNode; onReset: () => void }) {
  return <Boundary onReset={props.onReset}>{props.children}</Boundary>
}

class Boundary extends Component<
  { children: ReactNode; onReset: () => void },
  BoundaryState
> {
  state: BoundaryState = { error: null }

  static getDerivedStateFromError(error: Error): BoundaryState {
    return { error }
  }

  componentDidCatch(error: Error) {
    console.error('渲染异常：', error)
  }

  render() {
    const { error } = this.state
    if (!error) return this.props.children

    return (
      <div className="empty" style={{ padding: 40 }}>
        <div className="empty-mark">⚠</div>
        <div className="empty-title">页面渲染出错</div>
        <pre className="cmd-out" style={{ maxWidth: 720, marginTop: 10 }}>
          {String(error)}
        </pre>
        <div style={{ display: 'flex', gap: 8, marginTop: 12 }}>
          <button className="btn primary" onClick={this.props.onReset}>
            回到概览
          </button>
          <button
            className="btn sm"
            onClick={() => void navigator.clipboard?.writeText(String(error)).catch(() => {})}
          >
            复制错误
          </button>
        </div>
      </div>
    )
  }
}
