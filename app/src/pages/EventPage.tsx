import { useEffect, useLayoutEffect } from 'react'
import { EventBooking } from '../components/EventBooking'
import { useEvent } from '../hooks/useEvent'
import { Link } from '../router/Link'
import { navigate } from '../router/navigation'

interface Props {
  eventId: string
  mockUserId: string
}

export default function EventPage({ eventId, mockUserId }: Props) {
  const { event, loading, error, notFound, refresh } = useEvent(eventId)

  // Scroll restoration is manual, so a page opened by Back or Forward would
  // otherwise keep the previous page's position.
  // The braces matter: scrollTo returns a promise in current browsers, which
  // React would otherwise take to be the effect's clean-up function.
  useLayoutEffect(() => {
    window.scrollTo(0, 0)
  }, [])

  // Replace, so Back does not return to the URL that does not exist.
  useEffect(() => {
    if (notFound) navigate('/404', { replace: true })
  }, [notFound])

  return (
    <>
      <Link href="/" back className="back">
        ← All events
      </Link>

      {event === null && loading && <p role="status">Loading event…</p>}

      {error && (
        <div role="alert" className="result result--error">
          <p>Could not load this event: {error}</p>
          <button type="button" onClick={() => void refresh()} disabled={loading}>
            {loading ? 'Retrying…' : 'Retry'}
          </button>
        </div>
      )}

      {event && <EventBooking event={event} mockUserId={mockUserId} onAttempted={() => void refresh()} />}
    </>
  )
}
