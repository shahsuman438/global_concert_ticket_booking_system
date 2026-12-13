import { useEffect, useLayoutEffect } from 'react'
import { EventBooking } from '../components/EventBooking'
import { ROUTES } from '../constants'
import { useEvent } from '../hooks/useEvent'
import { Link } from '../router/Link'
import { navigate } from '../router/navigation'

interface EventPageProps {
  eventId: string
  mockUserId: string
}

export default function EventPage({ eventId, mockUserId }: EventPageProps) {
  const { event, isLoading, error, isNotFound, refresh } = useEvent(eventId)
  const isFirstLoad = event === null && isLoading

  // Scroll restoration is manual, so a page opened by Back or Forward would
  // otherwise keep the previous page's position.
  // The braces matter: scrollTo returns a promise in current browsers, which
  // React would otherwise take to be the effect's clean-up function.
  useLayoutEffect(() => {
    window.scrollTo(0, 0)
  }, [])

  // Replace, so Back does not return to the URL that does not exist.
  useEffect(() => {
    if (isNotFound) navigate(ROUTES.notFound, { replace: true })
  }, [isNotFound])

  function handleRefresh() {
    void refresh()
  }

  return (
    <>
      <Link href={ROUTES.home} back className="back">
        ← All events
      </Link>

      {isFirstLoad && <p role="status">Loading event…</p>}

      {error && (
        <div role="alert" className="result result--error">
          <p>Could not load this event: {error}</p>
          <button type="button" onClick={handleRefresh} disabled={isLoading}>
            {isLoading ? 'Retrying…' : 'Retry'}
          </button>
        </div>
      )}

      {event && <EventBooking event={event} mockUserId={mockUserId} onAttempted={handleRefresh} />}
    </>
  )
}
