import { useEffect, useRef } from 'react'
import type { EventSummary } from '../api/types'
import type { EventListState } from '../hooks/useEventList'
import { Link } from '../router/Link'
import { formatCents, formatDate } from '../utils'

const availabilityLabels: Record<EventSummary['availability'], string> = {
  available: 'Available',
  few_left: 'Few left',
  sold_out: 'Sold out',
}

// How far below the screen the next page starts to load.
const PRELOAD_MARGIN = '400px'

export function EventList({ events, loading, error, done, loadMore }: EventListState) {
  const sentinelRef = useRef<HTMLDivElement>(null)
  const more = events.length > 0 && !done
  // A failed page waits for the user, so it is not retried in a loop.
  const autoLoad = more && !loading && !error

  // Observing again after each page also covers a screen that is still not full.
  useEffect(() => {
    const sentinel = sentinelRef.current
    if (!autoLoad || !sentinel || !('IntersectionObserver' in window)) return
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) void loadMore()
      },
      { rootMargin: PRELOAD_MARGIN },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [autoLoad, loadMore])

  return (
    <>
      <ul className="event-list">
        {events.map((event) => (
          <li key={event.id}>
            <Link href={`/events/${event.id}`} className="event-card">
              <h2>{event.name}</h2>
              <p className="event__meta">
                {event.venue} · {formatDate(event.startsAt)}
              </p>
              <span className="event-card__footer">
                {/* 0 means the event has no tickets on sale. */}
                <span>{event.minPriceCents > 0 && `From ${formatCents(event.minPriceCents)}`}</span>
                <span className={`badge badge--${event.availability}`}>
                  {availabilityLabels[event.availability]}
                </span>
              </span>
            </Link>
          </li>
        ))}
      </ul>

      <div ref={sentinelRef} />

      {loading && <p role="status">{events.length === 0 ? 'Loading events…' : 'Loading more events…'}</p>}

      {error && (
        <div role="alert" className="result result--error">
          <p>
            Could not load {events.length === 0 ? 'events' : 'more events'}: {error}
          </p>
          <button type="button" onClick={() => void loadMore()}>
            Retry
          </button>
        </div>
      )}

      {more && !error && (
        <button type="button" className="load-more" onClick={() => void loadMore()} disabled={loading}>
          Load more
        </button>
      )}

      {done && events.length > 0 && <p className="list-end">You have reached the end of the list.</p>}
    </>
  )
}
