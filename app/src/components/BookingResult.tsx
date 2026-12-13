import type { BookingOutcome, Tier } from '../api/types'
import { formatCents } from '../utils'

interface Props {
  outcome: BookingOutcome
  tiers: Tier[]
  /** The email submitted with the booking; the server does not echo it. */
  email: string
  pending: boolean
  onRetry: () => void
}

const rejectedTitles: Record<string, string> = {
  INSUFFICIENT_INVENTORY: 'Not enough tickets left',
  INVALID_REQUEST: 'Please check your booking',
  EVENT_NOT_FOUND: 'This event or tier is no longer available',
  EVENT_CLOSED: 'Booking closed',
}

export function BookingResult({ outcome, tiers, email, pending, onRetry }: Props) {
  const tierName = (code: string) => tiers.find((t) => t.tier === code)?.displayName ?? code

  switch (outcome.kind) {
    case 'confirmed': {
      const b = outcome.booking
      return (
        <div role="status" className="result result--success">
          <h3>Booking confirmed</h3>
          <dl>
            <dt>Booking ID</dt>
            <dd>
              <code>{b.id}</code>
            </dd>
            <dt>Tickets</dt>
            {b.items.map((item) => (
              <dd key={item.tier}>
                {item.quantity} × {tierName(item.tier)}: {formatCents(item.lineTotalCents)}
              </dd>
            ))}
            <dt>Total paid</dt>
            <dd>{formatCents(b.totalPriceCents)}</dd>
            <dt>Email</dt>
            <dd>{email}</dd>
          </dl>
          {email && (
            <p>
              A confirmation email with your ticket will be sent to {email}. This is a demo: the
              email is simulated and nothing is actually sent.
            </p>
          )}
        </div>
      )
    }
    case 'payment_failed':
      return (
        <div role="alert" className="result result--error">
          <h3>Payment declined</h3>
          <p>
            {outcome.message} You were not charged {formatCents(outcome.booking.totalPriceCents)}.
            Try again or choose a different option.
          </p>
        </div>
      )
    case 'rejected':
      return (
        <div role="alert" className="result result--error">
          <h3>{rejectedTitles[outcome.code] ?? 'Booking was not accepted'}</h3>
          <p>{outcome.message}</p>
          {outcome.code === 'INSUFFICIENT_INVENTORY' && (
            <p>Availability has been updated. Choose a smaller quantity or another tier.</p>
          )}
        </div>
      )
    case 'retryable':
      return (
        <div role="alert" className="result result--warning">
          <h3>We couldn't confirm your booking</h3>
          <p>
            {outcome.message} It may or may not have gone through. Retrying is safe: you won't be
            booked twice.
          </p>
          <button type="button" onClick={onRetry} disabled={pending}>
            {pending ? 'Retrying…' : 'Retry'}
          </button>
        </div>
      )
  }
}
