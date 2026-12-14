import type { TierCode } from '../api/types'

/** An event with its sales figures. */
export interface AdminEvent {
  id: string
  name: string
  venue: string
  startsAt: string
  /** IANA name of the venue's time zone. */
  timeZone: string
  capacity: number
  sold: number
  confirmedBookings: number
  failedBookings: number
  revenueCents: number
}

export interface AdminCategory {
  tier: TierCode
  displayName: string
  priceCents: number
  totalQuantity: number
  availableQuantity: number
  sold: number
  revenueCents: number
}

export interface AdminEventDetail extends AdminEvent {
  categories: AdminCategory[]
}

export interface AdminEventsResponse {
  events: AdminEvent[]
  nextCursor: string | null
}

export interface CategoryInput {
  name: string
  quantity: number
  priceCents: number
}

export interface CreateEventRequest {
  /** Generated once per form, so that sending it again creates one event. */
  id: string
  name: string
  venue: string
  /** Wall-clock time at the venue, e.g. 2027-03-14T20:00. */
  startsAtLocal: string
  timeZone: string
  categories: CategoryInput[]
}

export type BookingStatus = 'confirmed' | 'payment_failed'

export interface AdminBookingItem {
  tier: TierCode
  displayName: string
  quantity: number
  unitPriceCents: number
  lineTotalCents: number
}

/** A booking with its event. It holds the customer's email: never put it in a URL or storage. */
export interface AdminBooking {
  id: string
  eventId: string
  eventName: string
  venue: string
  startsAt: string
  timeZone: string
  /** null for bookings made before emails were collected. */
  email: string | null
  /** In the order printed tickets are numbered in. */
  items: AdminBookingItem[]
  ticketCount: number
  totalPriceCents: number
  status: BookingStatus
  createdAt: string
}

export interface BookingSearchRequest {
  eventId?: string
  /** A booking ID, the start of one, or part of an email. */
  query?: string
  status?: BookingStatus
  limit?: number
  cursor?: string | null
}

export interface BookingSearchResponse {
  bookings: AdminBooking[]
  nextCursor: string | null
}
