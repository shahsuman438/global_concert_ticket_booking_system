import type { Booking, BookingOutcome, Tier } from '../api/types'
import { API_ERROR_CODES } from '../constants'
import { formatCents } from '../utils'

interface BookingResultProps {
  outcome: BookingOutcome
  tiers: Tier[]
  /** The email submitted with the booking; the server does not echo it. */
  email: string
  isPending: boolean
  onRetry: () => void
}

/** Shows the answer to a booking attempt. */
export function BookingResult({ outcome, tiers, email, isPending, onRetry }: BookingResultProps) {
  switch (outcome.kind) {
    case 'confirmed':
      return <BookingConfirmed booking={outcome.booking} tiers={tiers} email={email} />
    case 'payment_failed':
      return <PaymentDeclined booking={outcome.booking} message={outcome.message} />
    case 'rejected':
      return <BookingRejected code={outcome.code} message={outcome.message} />
    case 'retryable':
      return <BookingUnconfirmed message={outcome.message} isPending={isPending} onRetry={onRetry} />
  }
}

function BookingConfirmed({ booking, tiers, email }: { booking: Booking; tiers: Tier[]; email: string }) {
  const tierName = (code: string) => tiers.find((tier) => tier.tier === code)?.displayName ?? code

  return (
    <div role="status" className="result result--success">
      <h3>Booking confirmed</h3>
      <dl>
        <dt>Booking ID</dt>
        <dd>
          <code>{booking.id}</code>
        </dd>

        <dt>Tickets</dt>
        {booking.items.map((item) => (
          <dd key={item.tier}>
            {item.quantity} × {tierName(item.tier)}: {formatCents(item.lineTotalCents)}
          </dd>
        ))}

        <dt>Total paid</dt>
        <dd>{formatCents(booking.totalPriceCents)}</dd>

        <dt>Email</dt>
        <dd>{email}</dd>
      </dl>

      {email && (
        <p>
          A confirmation email with your ticket will be sent to {email}. This is a demo: the email is
          simulated and nothing is actually sent.
        </p>
      )}
    </div>
  )
}

function PaymentDeclined({ booking, message }: { booking: Booking; message: string }) {
  return (
    <div role="alert" className="result result--error">
      <h3>Payment declined</h3>
      <p>
        {message} You were not charged {formatCents(booking.totalPriceCents)}. Try again or choose a
        different option.
      </p>
    </div>
  )
}

const rejectedTitles: Record<string, string> = {
  [API_ERROR_CODES.insufficientInventory]: 'Not enough tickets left',
  [API_ERROR_CODES.invalidRequest]: 'Please check your booking',
  [API_ERROR_CODES.eventNotFound]: 'This event or tier is no longer available',
  [API_ERROR_CODES.eventClosed]: 'Booking closed',
}

function BookingRejected({ code, message }: { code: string; message: string }) {
  const isSoldOutError = code === API_ERROR_CODES.insufficientInventory

  return (
    <div role="alert" className="result result--error">
      <h3>{rejectedTitles[code] ?? 'Booking was not accepted'}</h3>
      <p>{message}</p>
      {isSoldOutError && <p>Availability has been updated. Choose a smaller quantity or another tier.</p>}
    </div>
  )
}

/** The server never answered, so the booking may or may not exist. */
function BookingUnconfirmed({
  message,
  isPending,
  onRetry,
}: {
  message: string
  isPending: boolean
  onRetry: () => void
}) {
  return (
    <div role="alert" className="result result--warning">
      <h3>We couldn't confirm your booking</h3>
      <p>
        {message} It may or may not have gone through. Retrying is safe: you won't be booked twice.
      </p>
      <button type="button" onClick={onRetry} disabled={isPending}>
        {isPending ? 'Retrying…' : 'Retry'}
      </button>
    </div>
  )
}
