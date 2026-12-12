import { vi } from 'vitest'
import type { Booking, ConcertEvent, EventSummary } from '../../src/api/types'

export const EVENT_ID = '4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10'

export function makeEvent(overrides: Partial<Record<'VIP' | 'FRONT_ROW' | 'GA', number>> = {}): ConcertEvent {
  const avail = { VIP: 5, FRONT_ROW: 20, GA: 100, ...overrides }
  return {
    id: EVENT_ID,
    name: 'Global Concert 2026',
    venue: 'Example Arena',
    // Far enough ahead that booking stays open whenever the tests run.
    startsAt: '2099-12-31T20:00:00Z',
    tiers: [
      { tier: 'VIP', displayName: 'VIP', priceCents: 10000, totalQuantity: 50, availableQuantity: avail.VIP },
      { tier: 'FRONT_ROW', displayName: 'Front Row', priceCents: 5000, totalQuantity: 100, availableQuantity: avail.FRONT_ROW },
      { tier: 'GA', displayName: 'General Admission', priceCents: 1000, totalQuantity: 500, availableQuantity: avail.GA },
    ],
  }
}

export function makeSummary(overrides: Partial<EventSummary> = {}): EventSummary {
  return { ...makeEvent(), minPriceCents: 1000, availability: 'available', ...overrides }
}

export function makeBooking(overrides: Partial<Booking> = {}): Booking {
  return {
    id: 'booking-1',
    eventId: EVENT_ID,
    items: [{ tier: 'VIP', quantity: 1, unitPriceCents: 10000, lineTotalCents: 10000 }],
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

const notFound = () =>
  jsonResponse(404, { error: { code: 'EVENT_NOT_FOUND', message: 'The event does not exist.' } })

export interface BookingCall {
  key: string | null
  body: Record<string, unknown>
}

/**
 * Stubs global fetch. GET /api/events is answered by `list` if given, and
 * otherwise returns `events()` as the only page. GET /api/events/{id}
 * returns `event(id)` or a 404 when that is null, and each POST /api/bookings
 * is answered by the next handler in `bookingResponses`.
 */
export function stubApi(options: {
  events?: () => EventSummary[]
  list?: (params: URLSearchParams) => Response | Promise<Response>
  event?: (id: string) => ConcertEvent | null
  bookingResponses?: Array<() => Promise<Response> | Response>
}) {
  const bookingCalls: BookingCall[] = []
  const listQueries: URLSearchParams[] = []
  const calls = { list: 0, event: 0 }
  const queue = [...(options.bookingResponses ?? [])]

  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const [path, query] = url.split('?')
    if (path.endsWith('/api/events')) {
      calls.list++
      const params = new URLSearchParams(query)
      listQueries.push(params)
      if (options.list) return options.list(params)
      return jsonResponse(200, { events: options.events?.() ?? [makeSummary()], nextCursor: null })
    }
    const id = /\/api\/events\/([^/?]+)$/.exec(url)?.[1]
    if (id) {
      calls.event++
      const event = options.event ? options.event(id) : id === EVENT_ID ? makeEvent() : null
      return event ? jsonResponse(200, { event }) : notFound()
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
  return { bookingCalls, listQueries, listCalls: () => calls.list, eventCalls: () => calls.event }
}
