import type {
  ApiErrorBody,
  Booking,
  BookingOutcome,
  BookingRequest,
  ConcertEvent,
  EventsResponse,
} from './types'

const BASE_URL = import.meta.env.VITE_API_BASE_URL ?? ''
const BOOKING_TIMEOUT_MS = 10_000
const READ_TIMEOUT_MS = 8_000
const READ_RETRIES = 2
const RETRY_BASE_MS = 200

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function getOnce<T>(path: string, signal?: AbortSignal): Promise<T> {
  // An abort during the retry delay would otherwise go unnoticed.
  signal?.throwIfAborted()
  const controller = new AbortController()
  const abort = () => controller.abort()
  signal?.addEventListener('abort', abort)
  const timer = setTimeout(abort, READ_TIMEOUT_MS)
  try {
    const res = await fetch(`${BASE_URL}${path}`, { signal: controller.signal })
    const body: unknown = await res.json().catch(() => null)
    if (!res.ok) {
      const err = (body as ApiErrorBody | null)?.error
      throw new ApiError(res.status, err?.code ?? 'UNKNOWN_ERROR', err?.message ?? res.statusText)
    }
    return body as T
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', abort)
  }
}

/**
 * Reads are safe to repeat, so a network error, timeout or 5xx is retried twice
 * with exponential backoff and jitter. A 4xx is an answer and is not retried.
 */
async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await getOnce<T>(path, signal)
    } catch (err) {
      const answered = err instanceof ApiError && err.status < 500
      if (answered || signal?.aborted || attempt === READ_RETRIES) throw err
      const delay = RETRY_BASE_MS * 2 ** attempt * (0.5 + Math.random() / 2)
      await new Promise((resolve) => setTimeout(resolve, delay))
    }
  }
}

/**
 * Sends a booking. Never throws: every result, including network failures,
 * is returned as a BookingOutcome so the caller can decide whether the
 * idempotency key may be reused.
 */
async function createBooking(
  req: BookingRequest,
  idempotencyKey: string,
  timeoutMs = BOOKING_TIMEOUT_MS,
): Promise<BookingOutcome> {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)

  let res: Response
  try {
    res = await fetch(`${BASE_URL}/api/bookings`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Idempotency-Key': idempotencyKey },
      body: JSON.stringify(req),
      signal: controller.signal,
    })
  } catch {
    clearTimeout(timer)
    return {
      kind: 'retryable',
      message: controller.signal.aborted
        ? 'The request timed out.'
        : 'Could not reach the server. Check your connection.',
    }
  }

  let body: unknown
  try {
    body = await res.json()
  } catch {
    body = null
  } finally {
    clearTimeout(timer)
  }

  const replayed = res.headers.get('Idempotent-Replayed') === 'true'
  const err = (body as Partial<ApiErrorBody> | null)?.error
  const booking = (body as { booking?: Booking } | null)?.booking

  if (res.status === 201 && booking) {
    return { kind: 'confirmed', booking, replayed }
  }
  if (res.status === 402 && booking) {
    return {
      kind: 'payment_failed',
      booking,
      message: err?.message ?? 'The payment was declined.',
      replayed,
    }
  }
  if (res.status >= 400 && res.status < 500) {
    return {
      kind: 'rejected',
      status: res.status,
      code: err?.code ?? 'UNKNOWN_ERROR',
      message: err?.message ?? res.statusText,
    }
  }
  return { kind: 'retryable', message: 'The server had a problem processing the booking.' }
}

export const api = {
  /** A page of upcoming events. `params` holds the filters and the cursor. */
  listEvents: (params?: URLSearchParams, signal?: AbortSignal) => {
    const query = params?.toString()
    return get<EventsResponse>(query ? `/api/events?${query}` : '/api/events', signal)
  },
  getEvent: (id: string, signal?: AbortSignal) =>
    get<{ event: ConcertEvent }>(`/api/events/${encodeURIComponent(id)}`, signal),
  createBooking,
}
