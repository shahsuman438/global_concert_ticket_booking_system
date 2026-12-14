import { formatCents } from '../../utils'
import { formatEventDate, formatEventTime, type Admission } from '../format'
import type { AdminBooking } from '../types'

/** Names longer than this get smaller type on two lines, so they are not cut. */
const LONG_NAME = 30

/**
 * One printed concert ticket: a 5.5 × 2 in main body and a 1.5 in tear-off
 * stub. It carries no personal data.
 */
export function Ticket({ booking, admission }: { booking: AdminBooking; admission: Admission }) {
  const date = formatEventDate(booking.startsAt, booking.timeZone)
  const time = formatEventTime(booking.startsAt, booking.timeZone)
  const of = `${admission.number} of ${admission.count}`

  return (
    <article className="ticket" aria-label={`Ticket ${of}, ${admission.displayName}`}>
      <div className="ticket__main">
        <div className="ticket__top">
          <span className="ticket__admit">Admit one</span>
          <span className="ticket__category-band">{admission.displayName}</span>
        </div>
        <h2 className={booking.eventName.length > LONG_NAME ? 'ticket__event ticket__event--long' : 'ticket__event'}>
          {booking.eventName}
        </h2>
        <p className="ticket__venue">{booking.venue}</p>
        <p className="ticket__when">
          {date} · {time}
        </p>
        <dl className="ticket__details">
          <div>
            <dt>Category</dt>
            <dd>{admission.displayName} · No assigned seat</dd>
          </div>
          <div>
            <dt>Price</dt>
            <dd>{formatCents(admission.unitPriceCents)}</dd>
          </div>
          <div>
            <dt>Ticket</dt>
            <dd>
              {of} · No. <span className="ticket__mono">{admission.ticketNumber}</span>
            </dd>
          </div>
        </dl>
        <p className="ticket__booking">
          Booking <span className="ticket__mono">{booking.id}</span>
        </p>
        <p className="ticket__terms">Valid for one admission. Not for resale.</p>
      </div>
      <div className="ticket__stub" aria-hidden="true">
        <span className="ticket__admit">Admit one</span>
        <p className="ticket__stub-event">{booking.eventName}</p>
        <p>{date}</p>
        <p>{time}</p>
        <p className="ticket__stub-category">{admission.displayName}</p>
        <p>{of}</p>
        <p className="ticket__mono">{admission.ticketNumber}</p>
      </div>
    </article>
  )
}
