import { useCallback, useRef, useState } from 'react'
import { api } from '../api/client'
import type { BookingOutcome, BookingRequest } from '../api/types'
import { newId } from '../utils'

export interface BookingState {
  pending: boolean
  outcome: BookingOutcome | null
  submit: (req: BookingRequest) => Promise<void>
  /** Re-sends the last request with the same Idempotency-Key. */
  retry: () => Promise<void>
}

function sameRequest(a: BookingRequest | null, b: BookingRequest): boolean {
  return (
    a !== null &&
    a.eventId === b.eventId &&
    a.tier === b.tier &&
    a.quantity === b.quantity &&
    a.mockUserId === b.mockUserId &&
    a.simulatePaymentFailure === b.simulatePaymentFailure
  )
}

/**
 * Submits bookings and owns the Idempotency-Key lifecycle (spec §6):
 * - one key per logical attempt, created on first submit;
 * - the key is kept only after a "retryable" outcome (network error, timeout,
 *   5xx), so resending the same request cannot book twice;
 * - the key is dropped after any definitive answer, and a request with
 *   different details (tier, quantity, toggle) always gets a new key.
 */
export function useBooking(onSettled?: () => void): BookingState {
  const [pending, setPending] = useState(false)
  const [outcome, setOutcome] = useState<BookingOutcome | null>(null)
  const keyRef = useRef<string | null>(null)
  const lastRequestRef = useRef<BookingRequest | null>(null)
  // A ref (not state) so a fast double click cannot start two requests.
  const inFlightRef = useRef(false)

  const submit = useCallback(
    async (req: BookingRequest) => {
      if (inFlightRef.current) return
      inFlightRef.current = true

      if (!keyRef.current || !sameRequest(lastRequestRef.current, req)) {
        keyRef.current = newId()
      }
      lastRequestRef.current = req

      setPending(true)
      const result = await api.createBooking(req, keyRef.current)
      if (result.kind !== 'retryable') {
        keyRef.current = null
      }
      setOutcome(result)
      setPending(false)
      inFlightRef.current = false
      onSettled?.()
    },
    [onSettled],
  )

  const retry = useCallback(async () => {
    if (lastRequestRef.current) {
      await submit(lastRequestRef.current)
    }
  }, [submit])

  return { pending, outcome, submit, retry }
}
