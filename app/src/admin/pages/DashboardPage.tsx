import { useCallback, useState } from 'react'
import { MAX_SEARCH_LENGTH, ROUTES, SEARCH_DEBOUNCE_MS } from '../../constants'
import { Link } from '../../router/Link'
import { formatCents } from '../../utils'
import { adminApi } from '../adminClient'
import { ErrorNotice, Pager, SoldBar } from '../components/common'
import { formatEventDateTime, pageRange } from '../format'
import { useCursorPages, useDebouncedValue } from '../hooks'
import type { AdminEvent } from '../types'

const PAGE_SIZE = 20

/** Every event, latest first, with what it has sold. */
export function DashboardPage() {
  const [text, setText] = useState('')
  const query = useDebouncedValue(text.trim(), SEARCH_DEBOUNCE_MS)

  const fetchPage = useCallback(async (cursor: string | null, signal: AbortSignal) => {
    const params = new URLSearchParams({ limit: String(PAGE_SIZE) })
    if (query) params.set('q', query)
    if (cursor) params.set('cursor', cursor)
    const page = await adminApi.listEvents(params, signal)
    return { items: page.events, nextCursor: page.nextCursor }
  }, [query])
  const list = useCursorPages<AdminEvent>(query, fetchPage)

  return (
    <>
      <div className="admin-title">
        <h1>Events</h1>
        <Link href={ROUTES.adminNewEvent} className="button-link">
          New event
        </Link>
      </div>

      <form className="search" role="search" onSubmit={(e) => e.preventDefault()}>
        <div className="field">
          <label htmlFor="admin-event-search">Event name</label>
          <input
            id="admin-event-search"
            type="search"
            maxLength={MAX_SEARCH_LENGTH}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </div>
      </form>

      {list.error && <ErrorNotice error={list.error} onRetry={list.retry} />}
      {list.isLoading && <p role="status">Loading events…</p>}
      {!list.isLoading && !list.error && list.items.length === 0 && <p>No events found.</p>}

      {list.items.length > 0 && (
        <div className="table-wrap">
          <table className="admin-table">
            <caption className="visually-hidden">Events with tickets sold, bookings and revenue</caption>
            <thead>
              <tr>
                <th scope="col">Event</th>
                <th scope="col">Date at venue</th>
                <th scope="col">Sold</th>
                <th scope="col" className="num">Bookings</th>
                <th scope="col" className="num">Revenue</th>
              </tr>
            </thead>
            <tbody>
              {list.items.map((e) => (
                <tr key={e.id}>
                  <td>
                    <Link href={ROUTES.adminEvent(e.id)}>{e.name}</Link>
                    <div className="muted">{e.venue}</div>
                  </td>
                  <td>{formatEventDateTime(e.startsAt, e.timeZone)}</td>
                  <td>
                    <SoldBar sold={e.sold} capacity={e.capacity} />
                  </td>
                  <td className="num">
                    {e.confirmedBookings}
                    {e.failedBookings > 0 && <div className="muted">{e.failedBookings} declined</div>}
                  </td>
                  <td className="num">{formatCents(e.revenueCents)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <Pager
        label="Event pages"
        range={pageRange('Events', list.pageIndex, PAGE_SIZE, list.items.length)}
        hasPrevious={list.hasPrevious}
        hasNext={list.hasNext}
        onPrevious={list.previous}
        onNext={list.next}
      />
    </>
  )
}
