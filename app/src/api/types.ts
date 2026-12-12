export type TierCode = 'VIP' | 'FRONT_ROW' | 'GA'

export interface Tier {
  tier: TierCode
  displayName: string
  priceCents: number
  totalQuantity: number
  availableQuantity: number
}

export interface ConcertEvent {
  id: string
  name: string
  venue: string
  startsAt: string
  tiers: Tier[]
}

export interface EventsResponse {
  events: ConcertEvent[]
}

export interface ApiErrorBody {
  error: { code: string; message: string }
}

export interface BookingRequest {
  eventId: string
  tier: TierCode
  quantity: number
  mockUserId: string
  simulatePaymentFailure: boolean
}

export interface Booking {
  id: string
  eventId: string
  tier: TierCode
  quantity: number
  unitPriceCents: number
  totalPriceCents: number
  status: 'confirmed' | 'payment_failed'
  createdAt: string
}

/**
 * The result of one booking attempt.
 * - confirmed / payment_failed / rejected are definitive answers from the server.
 * - retryable means we don't know whether the booking happened (network error,
 *   timeout or 5xx), so a retry must reuse the same Idempotency-Key.
 */
export type BookingOutcome =
  | { kind: 'confirmed'; booking: Booking; replayed: boolean }
  | { kind: 'payment_failed'; booking: Booking; message: string; replayed: boolean }
  | { kind: 'rejected'; status: number; code: string; message: string }
  | { kind: 'retryable'; message: string }
