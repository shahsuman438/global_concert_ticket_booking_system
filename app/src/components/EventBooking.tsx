import { useCallback } from 'react'
import type { ConcertEvent } from '../api/types'
import { useBooking } from '../hooks/useBooking'
import { formatDate } from '../utils'
import { BookingForm, type BookingFormValues } from './BookingForm'
import { BookingResult } from './BookingResult'

interface EventBookingProps {
  event: ConcertEvent
  mockUserId: string
  /** Called after every booking attempt so availability can be refreshed. */
  onAttempted: () => void
}

/** An event's details, its booking form and the answer to the last booking. */
export function EventBooking({ event, mockUserId, onAttempted }: EventBookingProps) {
  const { isPending, outcome, lastRequest, submit, retry } = useBooking(event.id, onAttempted)
  const headingId = `event-${event.id}`
  // The server makes the final check; this only avoids offering a lost cause.
  const hasStarted = new Date(event.startsAt).getTime() <= Date.now()
  const hasTickets = event.tiers.length > 0

  const handleSubmit = useCallback(
    (values: BookingFormValues) => void submit({ eventId: event.id, mockUserId, ...values }),
    [submit, event.id, mockUserId],
  )

  return (
    <section className="event" aria-labelledby={headingId}>
      <header>
        <h1 id={headingId}>{event.name}</h1>
        <p className="event__meta">
          {event.venue} · {formatDate(event.startsAt)}
        </p>
      </header>

      {hasStarted && <p className="field__error">Booking closed: this event has already started.</p>}

      {!hasStarted && !hasTickets && <p>No tickets are on sale for this event.</p>}

      {!hasStarted && hasTickets && (
        <BookingForm tiers={event.tiers} isPending={isPending} initial={lastRequest} onSubmit={handleSubmit} />
      )}

      {outcome && (
        <BookingResult
          outcome={outcome}
          tiers={event.tiers}
          email={lastRequest?.email ?? ''}
          isPending={isPending}
          onRetry={() => void retry()}
        />
      )}
    </section>
  )
}
