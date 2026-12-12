import { EventBooking } from './components/EventBooking'
import { useEvents } from './hooks/useEvents'
import { useMockUserId } from './hooks/useMockUserId'

export default function App() {
  const mockUserId = useMockUserId()
  const { events, loading, error, refresh } = useEvents()

  return (
    <main className="container">
      <h1>Concert Tickets</h1>

      {events === null && loading && <p role="status">Loading events…</p>}

      {error && (
        <div role="alert" className="result result--error">
          <p>Could not load events: {error}</p>
          <button type="button" onClick={() => void refresh()} disabled={loading}>
            {loading ? 'Retrying…' : 'Retry'}
          </button>
        </div>
      )}

      {events !== null && events.length === 0 && <p>No events are on sale right now.</p>}

      {events?.map((event) => (
        <EventBooking
          key={event.id}
          event={event}
          mockUserId={mockUserId}
          onAttempted={() => void refresh()}
        />
      ))}

      <footer className="footer">
        Availability is updated after each booking; the server makes the final check.
      </footer>
    </main>
  )
}
