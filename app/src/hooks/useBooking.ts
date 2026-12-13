import { useCallback, useRef, useState } from 'react'
import { api } from '../api/client'
import type { BookingOutcome, BookingRequest } from '../api/types'
import { newId } from '../utils'
import {
  clearPendingBooking,
  loadPendingBooking,
  savePendingBooking,
  type PendingBooking,
} from './pendingBookingStorage'

export interface BookingState {
  isPending: boolean
  outcome: BookingOutcome | null
  /** The request behind `outcome`, or behind the attempt in flight. */
  lastRequest: BookingRequest | null
  submit: (request: BookingRequest) => Promise<void>
  /** Re-sends the last request with the same Idempotency-Key. */
  retry: () => Promise<void>
}

/** Whether two requests ask for the same booking, ignoring the order of the items. */
function isSameRequest(a: BookingRequest, b: BookingRequest): boolean {
  const itemsKey = (r: BookingRequest) =>
    r.items
      .map((item) => `${item.tier}:${item.quantity}`)
      .sort()
      .join(',')

  return (
    a.eventId === b.eventId &&
    itemsKey(a) === itemsKey(b) &&
    a.mockUserId === b.mockUserId &&
    a.email === b.email &&
    a.simulatePaymentFailure === b.simulatePaymentFailure
  )
}

/**
 * Submits bookings for one event and owns the Idempotency-Key lifecycle:
 * - one key per logical attempt, created on first submit;
 * - the attempt is stored before it is sent and kept until a definitive answer,
 *   so after a network error, timeout or 5xx, even one followed by leaving the
 *   page or reloading, resending the same request cannot book twice;
 * - a request with different details always gets a new key.
 */
export function useBooking(eventId: string, onSettled?: () => void): BookingState {
  const [restored] = useState(() => loadPendingBooking(eventId))
  const pendingBookingRef = useRef<PendingBooking | null>(restored)
  const [isPending, setIsPending] = useState(false)
  const [lastRequest, setLastRequest] = useState(restored?.request ?? null)
  const [outcome, setOutcome] = useState<BookingOutcome | null>(
    restored && { kind: 'retryable', message: 'Your last booking request was not confirmed.' },
  )
  // A ref (not state) so a fast double click cannot start two requests.
  const isInFlightRef = useRef(false)

  const submit = useCallback(
    async (request: BookingRequest) => {
      if (isInFlightRef.current) return
      isInFlightRef.current = true

      // Reuse the key only to resend the same unanswered request.
      const previous = pendingBookingRef.current
      const attempt =
        previous && isSameRequest(previous.request, request) ? previous : { key: newId(), request }
      pendingBookingRef.current = attempt
      savePendingBooking(attempt)

      setLastRequest(attempt.request)
      setIsPending(true)
      const result = await api.createBooking(attempt.request, attempt.key)

      const isDefinitive = result.kind !== 'retryable'
      if (isDefinitive) {
        pendingBookingRef.current = null
        clearPendingBooking(attempt)
      }

      setOutcome(result)
      setIsPending(false)
      isInFlightRef.current = false
      onSettled?.()
    },
    [onSettled],
  )

  const retry = useCallback(async () => {
    const pending = pendingBookingRef.current
    if (pending) await submit(pending.request)
  }, [submit])

  return { isPending, outcome, lastRequest, submit, retry }
}
