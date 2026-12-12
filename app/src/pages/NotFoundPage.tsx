import { useEffect } from 'react'
import { Link } from '../router/Link'

export function NotFoundPage() {
  // The server answers 200 for every SPA path, so ask crawlers not to index this.
  useEffect(() => {
    const meta = document.createElement('meta')
    meta.name = 'robots'
    meta.content = 'noindex'
    document.head.append(meta)
    return () => meta.remove()
  }, [])

  return (
    <>
      <h1>Page not found</h1>
      <p>The page you asked for does not exist.</p>
      <Link href="/">Back to all events</Link>
    </>
  )
}
