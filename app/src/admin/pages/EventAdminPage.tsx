import { useCallback } from 'react'
import { ApiError } from '../../api/client'
import { HTTP_STATUS, ROUTES } from '../../constants'
import { Link } from '../../router/Link'
import { formatCents } from '../../utils'
import { adminApi } from '../adminClient'
import { BookingsPanel } from '../components/BookingsPanel'
import { ErrorNotice, SoldBar } from '../components/common'
import { formatEventDateTime } from '../format'
import { useResource } from '../hooks'

/** One event: its figures per category, and its bookings. */
export function EventAdminPage({ eventId }: { eventId: string }) {
  const load = useCallback((signal: AbortSignal) => adminApi.getEvent(eventId, signal), [eventId])
  const { data, error, isLoading, reload } = useResource(eventId, load)

  if (isLoading) return <p role="status">Loading event…</p>
  if (error instanceof ApiError && error.status === HTTP_STATUS.notFound) {
    return (
      <>
        <h1>Event not found</h1>
        <Link href={ROUTES.admin}>Back to events</Link>
      </>
    )
  }
  if (error || !data) return <ErrorNotice error={error} onRetry={reload} />

  const e = data.event
  return (
    <>
      <Link href={ROUTES.admin} back className="back">
        ← All events
      </Link>
      <h1>{e.name}</h1>
      <p className="event__meta">
        {e.venue} · {formatEventDateTime(e.startsAt, e.timeZone)} ({e.timeZone})
      </p>

      <dl className="figures">
        <div>
          <dt>Sold</dt>
          <dd>
            <SoldBar sold={e.sold} capacity={e.capacity} />
          </dd>
        </div>
        <div>
          <dt>Confirmed bookings</dt>
          <dd>{e.confirmedBookings}</dd>
        </div>
        <div>
          <dt>Declined payments</dt>
          <dd>{e.failedBookings}</dd>
        </div>
        <div>
          <dt>Revenue</dt>
          <dd>{formatCents(e.revenueCents)}</dd>
        </div>
      </dl>

      <div className="table-wrap">
        <table className="admin-table">
          <caption>Ticket categories</caption>
          <thead>
            <tr>
              <th scope="col">Category</th>
              <th scope="col" className="num">Price</th>
              <th scope="col">Sold</th>
              <th scope="col" className="num">Remaining</th>
              <th scope="col" className="num">Revenue</th>
            </tr>
          </thead>
          <tbody>
            {e.categories.map((c) => (
              <tr key={c.tier}>
                <td>
                  {c.displayName} <code className="muted">{c.tier}</code>
                </td>
                <td className="num">{formatCents(c.priceCents)}</td>
                <td>
                  <SoldBar sold={c.sold} capacity={c.totalQuantity} />
                </td>
                <td className="num">{c.availableQuantity.toLocaleString()}</td>
                <td className="num">{formatCents(c.revenueCents)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <BookingsPanel eventId={eventId} />
    </>
  )
}
