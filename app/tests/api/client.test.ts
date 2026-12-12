import { describe, expect, it, vi } from 'vitest'
import { api } from '../../src/api/client'
import type { BookingRequest } from '../../src/api/types'
import { EVENT_ID, jsonResponse, makeBooking } from '../support/fakeApi'

const req: BookingRequest = {
  eventId: EVENT_ID,
  items: [{ tier: 'VIP', quantity: 1 }],
  mockUserId: 'user-1',
  email: 'fan@example.com',
  simulatePaymentFailure: false,
}

function stubFetch(impl: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>) {
  const fn = vi.fn(impl)
  vi.stubGlobal('fetch', fn)
  return fn
}

describe('api.createBooking', () => {
  it('sends the Idempotency-Key header and maps 201 to confirmed', async () => {
    const fetchMock = stubFetch(async () =>
      jsonResponse(201, { booking: makeBooking() }, { 'Idempotent-Replayed': 'true' }),
    )

    const outcome = await api.createBooking(req, 'key-123')

    expect(outcome).toEqual({ kind: 'confirmed', booking: makeBooking(), replayed: true })
    const init = fetchMock.mock.calls[0][1] as RequestInit
    expect(new Headers(init.headers).get('Idempotency-Key')).toBe('key-123')
    expect(JSON.parse(String(init.body))).toEqual(req)
  })

  it('maps 402 to payment_failed', async () => {
    const booking = makeBooking({ status: 'payment_failed' })
    stubFetch(async () =>
      jsonResponse(402, { error: { code: 'PAYMENT_FAILED', message: 'Declined.' }, booking }),
    )

    expect(await api.createBooking(req, 'k')).toEqual({
      kind: 'payment_failed',
      booking,
      message: 'Declined.',
      replayed: false,
    })
  })

  it('maps other 4xx to rejected with the server code', async () => {
    stubFetch(async () =>
      jsonResponse(409, { error: { code: 'INSUFFICIENT_INVENTORY', message: 'Only 1 VIP ticket remains.' } }),
    )

    expect(await api.createBooking(req, 'k')).toEqual({
      kind: 'rejected',
      status: 409,
      code: 'INSUFFICIENT_INVENTORY',
      message: 'Only 1 VIP ticket remains.',
    })
  })

  it('maps 5xx to retryable', async () => {
    stubFetch(async () => jsonResponse(500, { error: { code: 'INTERNAL_ERROR', message: 'x' } }))
    expect((await api.createBooking(req, 'k')).kind).toBe('retryable')
  })

  it('maps a network failure to retryable', async () => {
    stubFetch(async () => {
      throw new TypeError('Failed to fetch')
    })
    expect((await api.createBooking(req, 'k')).kind).toBe('retryable')
  })

  it('maps a timeout to retryable', async () => {
    // A server that never answers; the request rejects when the client aborts it.
    stubFetch(
      (_input, init) =>
        new Promise<Response>((_, reject) => {
          init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
        }),
    )

    const outcome = await api.createBooking(req, 'k', 10)
    expect(outcome).toEqual({ kind: 'retryable', message: 'The request timed out.' })
  })
})

describe('api reads', () => {
  it('retries a server error and then succeeds', async () => {
    let calls = 0
    const fetchMock = stubFetch(async () =>
      ++calls < 3 ? jsonResponse(503, {}) : jsonResponse(200, { events: [], nextCursor: null }),
    )

    expect(await api.listEvents()).toEqual({ events: [], nextCursor: null })
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })

  it('gives up after two retries', async () => {
    const fetchMock = stubFetch(async () => {
      throw new TypeError('Failed to fetch')
    })

    await expect(api.listEvents()).rejects.toThrow('Failed to fetch')
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })

  it('does not retry a 4xx', async () => {
    const fetchMock = stubFetch(async () =>
      jsonResponse(404, { error: { code: 'EVENT_NOT_FOUND', message: 'The event does not exist.' } }),
    )

    await expect(api.getEvent(EVENT_ID)).rejects.toMatchObject({ status: 404, code: 'EVENT_NOT_FOUND' })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
