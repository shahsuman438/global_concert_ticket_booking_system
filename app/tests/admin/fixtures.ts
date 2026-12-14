import { vi } from 'vitest'
import type { AdminBooking, AdminEvent, AdminEventDetail } from '../../src/admin/types'
import { jsonResponse } from '../support/fakeApi'

export const ADMIN_KEY = 'test-admin-login-key'
export const EVENT_ID = '0b8d9c44-2f61-4c3e-a7a5-8f1d2e3c4b5a'
export const BOOKING_ID = '4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10'

export function makeAdminEvent(overrides: Partial<AdminEvent> = {}): AdminEvent {
  return {
    id: EVENT_ID,
    name: 'Aurora Nights',
    venue: 'Madison Square Garden',
    startsAt: '2027-03-15T00:00:00Z',
    timeZone: 'America/New_York',
    capacity: 100,
    sold: 25,
    confirmedBookings: 10,
    failedBookings: 2,
    revenueCents: 250000,
    ...overrides,
  }
}

export function makeAdminEventDetail(): AdminEventDetail {
  return {
    ...makeAdminEvent(),
    categories: [
      { tier: 'VIP', displayName: 'VIP', priceCents: 15000, totalQuantity: 20, availableQuantity: 15, sold: 5, revenueCents: 75000 },
      { tier: 'BALCONY', displayName: 'Balcony', priceCents: 4500, totalQuantity: 80, availableQuantity: 60, sold: 20, revenueCents: 90000 },
    ],
  }
}

export function makeAdminBooking(overrides: Partial<AdminBooking> = {}): AdminBooking {
  return {
    id: BOOKING_ID,
    eventId: EVENT_ID,
    eventName: 'Aurora Nights',
    venue: 'Madison Square Garden',
    startsAt: '2027-03-15T00:00:00Z',
    timeZone: 'America/New_York',
    email: 'fan@example.com',
    items: [{ tier: 'VIP', displayName: 'VIP', quantity: 2, unitPriceCents: 15000, lineTotalCents: 30000 }],
    ticketCount: 2,
    totalPriceCents: 30000,
    status: 'confirmed',
    createdAt: '2027-01-02T10:00:00Z',
    ...overrides,
  }
}

export interface AdminCall {
  method: string
  url: string
  auth: string | null
  body: Record<string, unknown> | null
}

type Handler = (call: AdminCall) => Response | Promise<Response>

/**
 * Stubs fetch with one handler per "METHOD /path" (no query string). Every call
 * is recorded. An unmatched request is a 404.
 */
export function stubAdminApi(routes: Record<string, Handler>): AdminCall[] {
  const calls: AdminCall[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: string, init: RequestInit = {}) => {
      const headers = new Headers(init.headers)
      const call: AdminCall = {
        method: init.method ?? 'GET',
        url: input,
        auth: headers.get('Authorization'),
        body: typeof init.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : null,
      }
      calls.push(call)
      const path = new URL(input, 'http://app.test').pathname
      const handler = routes[`${call.method} ${path}`]
      if (!handler) return jsonResponse(404, { error: { code: 'NOT_FOUND', message: 'route not found' } })
      return handler(call)
    }),
  )
  return calls
}

export const unauthorized = () =>
  jsonResponse(401, { error: { code: 'UNAUTHORIZED', message: 'A valid admin login key is required.' } })
