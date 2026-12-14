/**
 * A ticket category's code. The original tiers are VIP, FRONT_ROW and GA; an
 * admin can create others, so any code the API returns is valid.
 */
export type TierCode = string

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

export interface EventSummary extends ConcertEvent {
  minPriceCents: number
  availability: 'available' | 'few_left' | 'sold_out'
}

export interface EventsResponse {
  events: EventSummary[]
  nextCursor: string | null
}

export interface ApiErrorBody {
  error: { code: string; message: string }
}

export interface BookingItemRequest {
  tier: TierCode
  quantity: number
}

export interface BookingRequest {
  eventId: string
  items: BookingItemRequest[]
  mockUserId: string
  email: string
  simulatePaymentFailure: boolean
}

export interface BookingItem extends BookingItemRequest {
  unitPriceCents: number
  lineTotalCents: number
}

export interface Booking {
  id: string
  eventId: string
  items: BookingItem[]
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
