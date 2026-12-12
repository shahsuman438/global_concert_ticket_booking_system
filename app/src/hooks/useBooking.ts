import { useCallback, useRef, useState } from 'react'
import { api } from '../api/client'
import type { BookingOutcome, BookingRequest } from '../api/types'
import { newId } from '../utils'

/** A booking sent to the server that has not had a definitive answer. */
export interface Attempt {
  key: string
  request: BookingRequest
}

export interface BookingState {
  pending: boolean
  outcome: BookingOutcome | null
  /** The request behind `outcome`, or behind the attempt in flight. */
  lastRequest: BookingRequest | null
  submit: (req: BookingRequest) => Promise<void>
  /** Re-sends the last request with the same Idempotency-Key. */
  retry: () => Promise<void>
}

const storageKey = (eventId: string) => `concert.pendingBooking.${eventId}`

// Storage can be unavailable (e.g. privacy mode). Booking still works then, but
// an unresolved attempt does not survive leaving the page.
function loadAttempt(eventId: string): Attempt | null {
  try {
    const saved = JSON.parse(sessionStorage.getItem(storageKey(eventId)) ?? 'null') as Attempt | null
    if (typeof saved?.key === 'string' && saved.request?.eventId === eventId && Array.isArray(saved.request.items)) {
      return saved
    }
  } catch {
    // Unreadable or unavailable: nothing to restore.
  }
  return null
}

function saveAttempt(attempt: Attempt): void {
  try {
    sessionStorage.setItem(storageKey(attempt.request.eventId), JSON.stringify(attempt))
  } catch {
    // See above.
  }
}

/** Removes the stored attempt, unless a newer one has replaced it. */
function clearAttempt({ key, request }: Attempt): void {
  if (loadAttempt(request.eventId)?.key !== key) return
  try {
    sessionStorage.removeItem(storageKey(request.eventId))
  } catch {
    // See above.
  }
}

const itemsOf = (r: BookingRequest) =>
  r.items
    .map((i) => `${i.tier}:${i.quantity}`)
    .sort()
    .join(',')

function sameRequest(a: BookingRequest, b: BookingRequest): boolean {
  return (
    a.eventId === b.eventId &&
    itemsOf(a) === itemsOf(b) &&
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
  const [restored] = useState(() => loadAttempt(eventId))
  const attemptRef = useRef<Attempt | null>(restored)
  const [pending, setPending] = useState(false)
  const [lastRequest, setLastRequest] = useState(restored?.request ?? null)
  const [outcome, setOutcome] = useState<BookingOutcome | null>(
    restored && { kind: 'retryable', message: 'Your last booking request was not confirmed.' },
  )
  // A ref (not state) so a fast double click cannot start two requests.
  const inFlightRef = useRef(false)

  const submit = useCallback(
    async (req: BookingRequest) => {
      if (inFlightRef.current) return
      inFlightRef.current = true

      const previous = attemptRef.current
      const attempt = previous && sameRequest(previous.request, req) ? previous : { key: newId(), request: req }
      attemptRef.current = attempt
      saveAttempt(attempt)

      setLastRequest(attempt.request)
      setPending(true)
      const result = await api.createBooking(attempt.request, attempt.key)
      if (result.kind !== 'retryable') {
        attemptRef.current = null
        clearAttempt(attempt)
      }
      setOutcome(result)
      setPending(false)
      inFlightRef.current = false
      onSettled?.()
    },
    [onSettled],
  )

  const retry = useCallback(async () => {
    if (attemptRef.current) {
      await submit(attemptRef.current.request)
    }
  }, [submit])

  return { pending, outcome, lastRequest, submit, retry }
}
