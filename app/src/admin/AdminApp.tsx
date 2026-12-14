import { useEffect } from 'react'
import { ROUTES } from '../constants'
import { Link } from '../router/Link'
import type { AdminView } from '../router/navigation'
import { adminLoginKey, useAdminSession } from './adminClient'
import './admin.css'
import { BookingsPage } from './pages/BookingsPage'
import { CreateEventPage } from './pages/CreateEventPage'
import { DashboardPage } from './pages/DashboardPage'
import { EventAdminPage } from './pages/EventAdminPage'
import { PrintPage } from './pages/PrintPage'
import { SignInPage } from './pages/SignInPage'

/** Asks crawlers not to index the admin pages. */
function useNoIndex() {
  useEffect(() => {
    const robotsMeta = document.createElement('meta')
    robotsMeta.name = 'robots'
    robotsMeta.content = 'noindex'
    document.head.append(robotsMeta)
    return () => robotsMeta.remove()
  }, [])
}

const NAV_ITEMS = [
  { href: ROUTES.admin, label: 'Events', views: ['dashboard', 'event', 'newEvent'] },
  { href: ROUTES.adminBookings, label: 'Bookings', views: ['bookings'] },
] as const

/** The admin dashboard: its own chunk, loaded only for /admin pages. */
export default function AdminApp({ view }: { view: AdminView }) {
  useNoIndex()
  const { loginKey, isWaiting } = useAdminSession()

  if (isWaiting) {
    return (
      <main className="admin admin--narrow">
        <p role="status">Signing in…</p>
      </main>
    )
  }

  if (!loginKey) {
    return (
      <main className="admin admin--narrow">
        <SignInPage />
      </main>
    )
  }

  // Printed tickets get no navigation; the page has its own controls.
  if (view.name === 'print') {
    return <PrintPage bookingId={view.bookingId} />
  }

  return (
    <div className="admin">
      <header className="admin-header">
        <span className="admin-header__title">Concert admin</span>
        <nav aria-label="Admin">
          <ul className="admin-nav">
            {NAV_ITEMS.map((item) => {
              const isCurrent = (item.views as readonly string[]).includes(view.name)
              return (
                <li key={item.href}>
                  <Link href={item.href} aria-current={isCurrent ? 'page' : undefined}>
                    {item.label}
                  </Link>
                </li>
              )
            })}
          </ul>
        </nav>
        <button type="button" className="button--secondary" onClick={() => adminLoginKey.clear()}>
          Sign out
        </button>
      </header>
      <main className="admin-main">
        {view.name === 'dashboard' && <DashboardPage />}
        {view.name === 'newEvent' && <CreateEventPage />}
        {view.name === 'event' && <EventAdminPage key={view.eventId} eventId={view.eventId} />}
        {view.name === 'bookings' && <BookingsPage />}
      </main>
    </div>
  )
}
