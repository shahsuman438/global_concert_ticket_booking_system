import { useCallback, useId, useState } from 'react'
import { ADMIN_PAGE_SIZES, MIN_BOOKING_QUERY_LENGTH, ROUTES, SEARCH_DEBOUNCE_MS } from '../../constants'
import { formatCents } from '../../utils'
import { adminApi } from '../adminClient'
import { pageRange } from '../format'
import { useCursorPages, useDebouncedValue } from '../hooks'
import type { AdminBooking, BookingStatus } from '../types'
import { ErrorNotice, Pager } from './common'

const createdFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

const STATUS_LABELS: Record<BookingStatus, string> = {
  confirmed: 'Confirmed',
  payment_failed: 'Payment failed',
}

function ticketsSummary(b: AdminBooking): string {
  return b.items.map((item) => `${item.quantity} × ${item.displayName}`).join(', ')
}

/**
 * Bookings, newest first, with search and printing. The search text stays in
 * component state: it may be an email, which must not reach the URL or storage.
 */
export function BookingsPanel({ eventId }: { eventId?: string }) {
  const [text, setText] = useState('')
  const [status, setStatus] = useState<BookingStatus | ''>('')
  const [pageSize, setPageSize] = useState<number>(ADMIN_PAGE_SIZES[0])
  const query = useDebouncedValue(text.trim(), SEARCH_DEBOUNCE_MS)
  const isQueryTooShort = query.length > 0 && query.length < MIN_BOOKING_QUERY_LENGTH
  const ids = useId()

  const fetchPage = useCallback(
    async (cursor: string | null, signal: AbortSignal) => {
      const page = await adminApi.searchBookings(
        { eventId, query: query || undefined, status: status || undefined, limit: pageSize, cursor },
        signal,
      )
      return { items: page.bookings, nextCursor: page.nextCursor }
    },
    [eventId, query, status, pageSize],
  )
  // The key identifies the search. It is only compared, never stored.
  const searchKey = JSON.stringify([eventId, query, status, pageSize])
  const list = useCursorPages<AdminBooking>(searchKey, fetchPage, !isQueryTooShort)

  return (
    <section aria-labelledby={`${ids}-title`}>
      <h2 id={`${ids}-title`}>Bookings</h2>
      <form className="search" role="search" onSubmit={(e) => e.preventDefault()}>
        <div className="field">
          <label htmlFor={`${ids}-query`}>Booking ID or email</label>
          <input
            id={`${ids}-query`}
            type="search"
            autoComplete="off"
            maxLength={254}
            value={text}
            onChange={(e) => setText(e.target.value)}
            aria-describedby={`${ids}-hint`}
          />
          <p id={`${ids}-hint`} className="field__hint">
            A whole booking ID, its first 4 or more characters, or part of an email.
          </p>
        </div>
        <div className="field">
          <label htmlFor={`${ids}-status`}>Status</label>
          <select
            id={`${ids}-status`}
            value={status}
            onChange={(e) => setStatus(e.target.value as BookingStatus | '')}
          >
            <option value="">All</option>
            <option value="confirmed">Confirmed</option>
            <option value="payment_failed">Payment failed</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor={`${ids}-size`}>Per page</label>
          <select id={`${ids}-size`} value={pageSize} onChange={(e) => setPageSize(Number(e.target.value))}>
            {ADMIN_PAGE_SIZES.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </div>
      </form>

      {isQueryTooShort && (
        <p role="status">Type at least {MIN_BOOKING_QUERY_LENGTH} characters to search.</p>
      )}
      {list.error && <ErrorNotice error={list.error} onRetry={list.retry} />}
      {list.isLoading && <p role="status">Loading bookings…</p>}
      {!isQueryTooShort && !list.isLoading && !list.error && list.items.length === 0 && (
        <p>No bookings found.</p>
      )}

      {!isQueryTooShort && list.items.length > 0 && (
        <div className="table-wrap">
          <table className="admin-table">
            <caption className="visually-hidden">Bookings, newest first</caption>
            <thead>
              <tr>
                <th scope="col">Booking</th>
                {!eventId && <th scope="col">Event</th>}
                <th scope="col">Email</th>
                <th scope="col">Tickets</th>
                <th scope="col" className="num">Total</th>
                <th scope="col">Status</th>
                <th scope="col">Booked</th>
                <th scope="col">
                  <span className="visually-hidden">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {list.items.map((b) => (
                <BookingRow key={b.id} booking={b} showEvent={!eventId} />
              ))}
            </tbody>
          </table>
        </div>
      )}

      {!isQueryTooShort && (
        <Pager
          label="Booking pages"
          range={pageRange('Bookings', list.pageIndex, pageSize, list.items.length)}
          hasPrevious={list.hasPrevious}
          hasNext={list.hasNext}
          onPrevious={list.previous}
          onNext={list.next}
        />
      )}
    </section>
  )
}

function BookingRow({ booking: b, showEvent }: { booking: AdminBooking; showEvent: boolean }) {
  const reasonId = useId()
  const [copied, setCopied] = useState(false)

  async function copyId() {
    try {
      await navigator.clipboard.writeText(b.id)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  return (
    <tr>
      <td>
        <code title={b.id}>{b.id.slice(0, 8)}</code>{' '}
        <button type="button" className="button--link" onClick={copyId} aria-label={`Copy booking ID ${b.id}`}>
          {copied ? 'Copied' : 'Copy'}
        </button>
      </td>
      {showEvent && <td>{b.eventName}</td>}
      <td className="wrap">{b.email ?? <span className="muted">None</span>}</td>
      <td>{ticketsSummary(b)}</td>
      <td className="num">{formatCents(b.totalPriceCents)}</td>
      <td>
        <span className={`status status--${b.status}`}>{STATUS_LABELS[b.status]}</span>
      </td>
      <td>{createdFormat.format(new Date(b.createdAt))}</td>
      <td>
        {b.status === 'confirmed' ? (
          // A new tab keeps this list where it is.
          <a href={ROUTES.adminPrint(b.id)} target="_blank" rel="noopener" className="button-link button-link--small">
            Print
          </a>
        ) : (
          <>
            <button type="button" className="button--small" disabled aria-describedby={reasonId}>
              Print
            </button>
            <span id={reasonId} className="visually-hidden">
              Nothing to print: the payment failed.
            </span>
          </>
        )}
      </td>
    </tr>
  )
}
