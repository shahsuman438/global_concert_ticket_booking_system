import type { EventSummary } from '../api/types'
import { ROUTES } from '../constants'
import { Link } from '../router/Link'
import { formatCents, formatDate } from '../utils'

const availabilityLabels: Record<EventSummary['availability'], string> = {
  available: 'Available',
  few_left: 'Few left',
  sold_out: 'Sold out',
}

/** One event in the list, linking to its booking page. */
export function EventCard({ event }: { event: EventSummary }) {
  // 0 means the event has no tickets on sale.
  const hasPrice = event.minPriceCents > 0

  return (
    <Link href={ROUTES.event(event.id)} className="event-card">
      <h2>{event.name}</h2>
      <p className="event__meta">
        {event.venue} · {formatDate(event.startsAt)}
      </p>
      <span className="event-card__footer">
        <span>{hasPrice && `From ${formatCents(event.minPriceCents)}`}</span>
        <span className={`badge badge--${event.availability}`}>{availabilityLabels[event.availability]}</span>
      </span>
    </Link>
  )
}
