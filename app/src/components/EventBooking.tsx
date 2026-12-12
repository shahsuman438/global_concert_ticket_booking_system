import { useCallback } from 'react'
import type { ConcertEvent } from '../api/types'
import { useBooking } from '../hooks/useBooking'
import { formatDate } from '../utils'
import { BookingForm, type BookingFormValues } from './BookingForm'
import { BookingResult } from './BookingResult'

interface Props {
  event: ConcertEvent
  mockUserId: string
  /** Called after every booking attempt so availability can be refreshed. */
  onAttempted: () => void
}

export function EventBooking({ event, mockUserId, onAttempted }: Props) {
  const { pending, outcome, lastRequest, submit, retry } = useBooking(event.id, onAttempted)
  // The server makes the final check; this only avoids offering a lost cause.
  const started = new Date(event.startsAt).getTime() <= Date.now()

  const handleSubmit = useCallback(
    (values: BookingFormValues) => void submit({ eventId: event.id, mockUserId, ...values }),
    [submit, event.id, mockUserId],
  )

  let form
  if (started) {
    form = <p className="field__error">Booking closed: this event has already started.</p>
  } else if (event.tiers.length === 0) {
    form = <p>No tickets are on sale for this event.</p>
  } else {
    form = (
      <BookingForm tiers={event.tiers} pending={pending} initial={lastRequest} onSubmit={handleSubmit} />
    )
  }

  return (
    <section className="event" aria-labelledby={`event-${event.id}`}>
      <header>
        <h1 id={`event-${event.id}`}>{event.name}</h1>
        <p className="event__meta">
          {event.venue} · {formatDate(event.startsAt)}
        </p>
      </header>

      {form}

      {outcome && (
        <BookingResult
          outcome={outcome}
          tiers={event.tiers}
          email={lastRequest?.email ?? ''}
          pending={pending}
          onRetry={() => void retry()}
        />
      )}
    </section>
  )
}
