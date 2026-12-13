import { useEffect } from 'react'
import { ROUTES } from '../constants'
import { Link } from '../router/Link'

export function NotFoundPage() {
  // The server answers 200 for every app path, so ask crawlers not to index this.
  useEffect(() => {
    const robotsMeta = document.createElement('meta')
    robotsMeta.name = 'robots'
    robotsMeta.content = 'noindex'
    document.head.append(robotsMeta)
    return () => robotsMeta.remove()
  }, [])

  return (
    <>
      <h1>Page not found</h1>
      <p>The page you asked for does not exist.</p>
      <Link href={ROUTES.home}>Back to all events</Link>
    </>
  )
}
