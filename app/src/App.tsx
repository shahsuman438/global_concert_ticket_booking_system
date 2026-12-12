import { lazy, Suspense, useEffect } from 'react'
import { ChunkErrorBoundary } from './components/ChunkErrorBoundary'
import { useEventList } from './hooks/useEventList'
import { useMockUserId } from './hooks/useMockUserId'
import { HomePage } from './pages/HomePage'
import { NotFoundPage } from './pages/NotFoundPage'
import { matchRoute, navigate, usePathname, useQueryString } from './router/navigation'
import { parseSearch } from './search'

// Booking code is downloaded only when an event is opened.
const EventPage = lazy(() => import('./pages/EventPage'))

export default function App() {
  const mockUserId = useMockUserId()
  const route = matchRoute(usePathname())
  const search = parseSearch(useQueryString())
  const list = useEventList(search, route.page === 'home')

  useEffect(() => {
    if (route.page === 'unknown') navigate('/404', { replace: true })
  }, [route.page])

  return (
    <main className="container">
      {route.page === 'home' && <HomePage search={search} list={list} />}

      {route.page === 'event' && (
        <ChunkErrorBoundary key={route.eventId}>
          <Suspense fallback={<p role="status">Loading event…</p>}>
            <EventPage eventId={route.eventId} mockUserId={mockUserId} />
          </Suspense>
        </ChunkErrorBoundary>
      )}

      {route.page === 'notFound' && <NotFoundPage />}

      <footer className="footer">
        Availability is updated after each booking; the server makes the final check.
      </footer>
    </main>
  )
}
