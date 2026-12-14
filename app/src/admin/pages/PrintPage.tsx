import { useCallback } from 'react'
import { ApiError } from '../../api/client'
import { HTTP_STATUS, ROUTES } from '../../constants'
import { Link } from '../../router/Link'
import { adminApi } from '../adminClient'
import { ErrorNotice } from '../components/common'
import { Ticket } from '../components/Ticket'
import { admissions } from '../format'
import { useResource } from '../hooks'
import '../print.css'

/** The tickets of one booking, ready to print, one per admission. */
export function PrintPage({ bookingId }: { bookingId: string }) {
  const load = useCallback((signal: AbortSignal) => adminApi.getBooking(bookingId, signal), [bookingId])
  const { data, error, isLoading, reload } = useResource(bookingId, load)

  const controls = (
    <div className="print-controls">
      <Link href={ROUTES.adminBookings}>← Back to bookings</Link>
      {data?.booking.status === 'confirmed' && (
        <button type="button" onClick={() => window.print()}>
          Print tickets
        </button>
      )}
    </div>
  )

  if (isLoading) {
    return (
      <main className="print-page">
        <p role="status">Loading tickets…</p>
      </main>
    )
  }
  if (error instanceof ApiError && error.status === HTTP_STATUS.notFound) {
    return (
      <main className="print-page">
        {controls}
        <h1>Booking not found</h1>
      </main>
    )
  }
  if (error || !data) {
    return (
      <main className="print-page">
        {controls}
        <ErrorNotice error={error} onRetry={reload} />
      </main>
    )
  }

  const booking = data.booking
  if (booking.status !== 'confirmed') {
    return (
      <main className="print-page">
        {controls}
        <h1>Nothing to print</h1>
        <p>The payment for this booking failed, so it has no tickets.</p>
      </main>
    )
  }

  const tickets = admissions(booking)
  return (
    <main className="print-page">
      {controls}
      <h1 className="print-heading">
        {tickets.length} {tickets.length === 1 ? 'ticket' : 'tickets'} for booking{' '}
        <code>{booking.id.slice(0, 8)}</code>
      </h1>
      <div className="ticket-sheet">
        {tickets.map((a) => (
          <Ticket key={a.number} booking={booking} admission={a} />
        ))}
      </div>
    </main>
  )
}
