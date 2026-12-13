import { useCallback, useRef } from 'react'
import { LIST_PRELOAD_MARGIN } from '../constants'
import type { EventListState } from '../hooks/useEventList'
import { useInfiniteScroll } from '../hooks/useInfiniteScroll'
import { EventCard } from './EventCard'

export function EventList({ events, isLoading, error, isComplete, loadMore }: EventListState) {
  const sentinelRef = useRef<HTMLDivElement>(null)
  const hasEvents = events.length > 0
  const hasMore = hasEvents && !isComplete
  // A failed page waits for the user, so it is not retried in a loop.
  const shouldAutoLoad = hasMore && !isLoading && !error

  const handleLoadMore = useCallback(() => void loadMore(), [loadMore])
  useInfiniteScroll(sentinelRef, shouldAutoLoad, handleLoadMore, LIST_PRELOAD_MARGIN)

  return (
    <>
      <ul className="event-list">
        {events.map((event) => (
          <li key={event.id}>
            <EventCard event={event} />
          </li>
        ))}
      </ul>

      {/* Reaching this element loads the next page. */}
      <div ref={sentinelRef} />

      {isLoading && <p role="status">{hasEvents ? 'Loading more events…' : 'Loading events…'}</p>}

      {error && (
        <div role="alert" className="result result--error">
          <p>
            Could not load {hasEvents ? 'more events' : 'events'}: {error}
          </p>
          <button type="button" onClick={handleLoadMore}>
            Retry
          </button>
        </div>
      )}

      {hasMore && !error && (
        <button type="button" className="load-more" onClick={handleLoadMore} disabled={isLoading}>
          Load more
        </button>
      )}

      {isComplete && hasEvents && <p className="list-end">You have reached the end of the list.</p>}
    </>
  )
}
