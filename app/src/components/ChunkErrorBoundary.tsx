import { Component, type ReactNode } from 'react'

/**
 * Catches a page that fails to load, typically because a new deployment has
 * removed the code chunk this tab was built against. Reloading gets the new one.
 */
export class ChunkErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  render() {
    if (!this.state.failed) return this.props.children
    return (
      <div role="alert" className="result result--error">
        <p>This page could not be loaded.</p>
        <button type="button" onClick={() => window.location.reload()}>
          Reload
        </button>
      </div>
    )
  }
}
