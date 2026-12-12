import { useCallback } from 'react'
import type { ConcertEvent } from '../api/types'
import { useBooking } from '../hooks/useBooking'
import { BookingForm, type BookingFormValues } from './BookingForm'
import { BookingResult } from './BookingResult'

interface Props {
  event: ConcertEvent
  mockUserId: string
  /** Called after every booking attempt so availability can be refreshed. */
  onAttempted: () => void
}

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'full', timeStyle: 'short' })

export function EventBooking({ event, mockUserId, onAttempted }: Props) {
  const { pending, outcome, submit, retry } = useBooking(onAttempted)

  const handleSubmit = useCallback(
    (values: BookingFormValues) =>
      void submit({ eventId: event.id, mockUserId, ...values }),
    [submit, event.id, mockUserId],
  )

  return (
    <section className="event" aria-labelledby={`event-${event.id}`}>
      <header>
        <h2 id={`event-${event.id}`}>{event.name}</h2>
        <p className="event__meta">
          {event.venue} · {dateFormat.format(new Date(event.startsAt))}
        </p>
      </header>

      {event.tiers.length === 0 ? (
        <p>No tickets are on sale for this event.</p>
      ) : (
        <BookingForm tiers={event.tiers} pending={pending} onSubmit={handleSubmit} />
      )}

      {outcome && (
        <BookingResult
          outcome={outcome}
          tiers={event.tiers}
          pending={pending}
          onRetry={() => void retry()}
        />
      )}
    </section>
  )
}
