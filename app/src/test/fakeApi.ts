import { vi } from 'vitest'
import type { Booking, ConcertEvent } from '../api/types'

export const EVENT_ID = '4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10'

export function makeEvent(overrides: Partial<Record<'VIP' | 'FRONT_ROW' | 'GA', number>> = {}): ConcertEvent {
  const avail = { VIP: 5, FRONT_ROW: 20, GA: 100, ...overrides }
  return {
    id: EVENT_ID,
    name: 'Global Concert 2026',
    venue: 'Example Arena',
    startsAt: '2026-12-31T20:00:00Z',
    tiers: [
      { tier: 'VIP', displayName: 'VIP', priceCents: 10000, totalQuantity: 50, availableQuantity: avail.VIP },
      { tier: 'FRONT_ROW', displayName: 'Front Row', priceCents: 5000, totalQuantity: 100, availableQuantity: avail.FRONT_ROW },
      { tier: 'GA', displayName: 'General Admission', priceCents: 1000, totalQuantity: 500, availableQuantity: avail.GA },
    ],
  }
}

export function makeBooking(overrides: Partial<Booking> = {}): Booking {
  return {
    id: 'booking-1',
    eventId: EVENT_ID,
    tier: 'VIP',
    quantity: 1,
    unitPriceCents: 10000,
    totalPriceCents: 10000,
    status: 'confirmed',
    createdAt: '2026-12-11T10:00:00Z',
    ...overrides,
  }
}

export function jsonResponse(status: number, body: unknown, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

export interface BookingCall {
  key: string | null
  body: Record<string, unknown>
}

/**
 * Stubs global fetch. GET /api/events returns `events()`; each POST
 * /api/bookings is answered by the next handler in `bookingResponses`.
 */
export function stubApi(options: {
  events?: () => ConcertEvent[]
  bookingResponses?: Array<() => Promise<Response> | Response>
}) {
  const bookingCalls: BookingCall[] = []
  let eventCalls = 0
  const queue = [...(options.bookingResponses ?? [])]

  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.endsWith('/api/events')) {
      eventCalls++
      return jsonResponse(200, { events: options.events?.() ?? [makeEvent()] })
    }
    if (url.endsWith('/api/bookings') && init?.method === 'POST') {
      const headers = new Headers(init.headers)
      bookingCalls.push({ key: headers.get('Idempotency-Key'), body: JSON.parse(String(init.body)) })
      const next = queue.shift()
      if (!next) throw new Error('unexpected booking request')
      return next()
    }
    throw new Error(`unexpected fetch ${url}`)
  })

  vi.stubGlobal('fetch', fetchMock)
  return { bookingCalls, eventCalls: () => eventCalls }
}
