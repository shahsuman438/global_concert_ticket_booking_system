import { lazy, Suspense, useEffect } from 'react'
import { ChunkErrorBoundary } from './components/ChunkErrorBoundary'
import { ROUTES } from './constants'
import { useEventList } from './hooks/useEventList'
import { useMockUserId } from './hooks/useMockUserId'
import { HomePage } from './pages/HomePage'
import { NotFoundPage } from './pages/NotFoundPage'
import { matchRoute, navigate, usePathname, useQueryString } from './router/navigation'
import { parseSearch } from './search'

// Booking code is downloaded only when an event is opened.
const EventPage = lazy(() => import('./pages/EventPage'))
// Admin code is downloaded only for /admin pages; customers never fetch it.
const AdminApp = lazy(() => import('./admin/AdminApp'))

export default function App() {
  const mockUserId = useMockUserId()
  const route = matchRoute(usePathname())
  const search = parseSearch(useQueryString())
  // Held here, above the pages, so the loaded list survives a visit to an event.
  const eventList = useEventList(search, route.page === 'home')

  // Replace, so Back does not return to a URL that does not exist.
  useEffect(() => {
    if (route.page === 'unknown') navigate(ROUTES.notFound, { replace: true })
  }, [route.page])

  if (route.page === 'admin') {
    return (
      <ChunkErrorBoundary>
        <Suspense fallback={<p role="status">Loading admin…</p>}>
          <AdminApp view={route.view} />
        </Suspense>
      </ChunkErrorBoundary>
    )
  }

  return (
    <main className="container">
      {route.page === 'home' && <HomePage search={search} eventList={eventList} />}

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
