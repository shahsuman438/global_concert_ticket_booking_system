import type { BookingRequest } from '../api/types'
import { STORAGE_KEYS } from '../constants'

/**
 * A booking sent to the server that has not had a definitive answer, with the
 * Idempotency-Key it was sent with.
 */
export interface PendingBooking {
  key: string
  request: BookingRequest
}

// Storage can be unavailable (e.g. privacy mode), so every access is guarded.
// Booking still works then, but an unanswered booking does not survive leaving
// the page.

/** The event's pending booking, or null. It survives reloads, so its shape is checked. */
export function loadPendingBooking(eventId: string): PendingBooking | null {
  try {
    const saved: unknown = JSON.parse(sessionStorage.getItem(STORAGE_KEYS.pendingBooking(eventId)) ?? 'null')
    return isPendingBookingFor(saved, eventId) ? saved : null
  } catch {
    return null
  }
}

export function savePendingBooking(pending: PendingBooking): void {
  try {
    sessionStorage.setItem(STORAGE_KEYS.pendingBooking(pending.request.eventId), JSON.stringify(pending))
  } catch {
    // Not saved: see above.
  }
}

/** Removes the stored booking, unless a newer one has replaced it. */
export function clearPendingBooking({ key, request }: PendingBooking): void {
  const isReplaced = loadPendingBooking(request.eventId)?.key !== key
  if (isReplaced) return
  try {
    sessionStorage.removeItem(STORAGE_KEYS.pendingBooking(request.eventId))
  } catch {
    // Not removed: see above.
  }
}

function isPendingBookingFor(value: unknown, eventId: string): value is PendingBooking {
  if (typeof value !== 'object' || value === null) return false
  if (!('key' in value) || typeof value.key !== 'string') return false
  if (!('request' in value) || typeof value.request !== 'object' || value.request === null) return false

  const request = value.request
  return 'eventId' in request && request.eventId === eventId && 'items' in request && Array.isArray(request.items)
}
