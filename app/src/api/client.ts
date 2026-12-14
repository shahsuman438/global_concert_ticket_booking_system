import {
  API_BASE_URL,
  API_ERROR_CODES,
  API_PATHS,
  BOOKING_TIMEOUT_MS,
  HTTP_HEADERS,
  HTTP_STATUS,
  READ_RETRIES,
  READ_TIMEOUT_MS,
  RETRY_BASE_DELAY_MS,
} from '../constants'
import type { Booking, BookingOutcome, BookingRequest, ConcertEvent, EventsResponse } from './types'

/** An error response from the API: an HTTP status and the body's error code. */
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

// ─── Reading response bodies ─────────────────────────────────────────────────

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

/** The body as JSON, or null if it is empty or not JSON. */
async function readJson(res: Response): Promise<unknown> {
  try {
    return await res.json()
  } catch {
    return null
  }
}

/** The `{"error": {"code", "message"}}` part of a body, with whatever fields it has. */
function readErrorDetails(body: unknown): { code?: string; message?: string } {
  const error = isObject(body) ? body.error : undefined
  if (!isObject(error)) return {}
  return {
    code: typeof error.code === 'string' ? error.code : undefined,
    message: typeof error.message === 'string' ? error.message : undefined,
  }
}

/** The `booking` part of a body, if there is one. */
function readBooking(body: unknown): Booking | null {
  if (!isObject(body) || !isObject(body.booking)) return null
  // Only the server sends this body, and it always sends a whole booking.
  return body.booking as unknown as Booking
}

function toApiError(res: Response, body: unknown): ApiError {
  const { code, message } = readErrorDetails(body)
  return new ApiError(res.status, code ?? API_ERROR_CODES.unknown, message ?? res.statusText)
}

// ─── Reads: safe to repeat, so retried ───────────────────────────────────────

/**
 * Sends one request, aborted by `signal` or after READ_TIMEOUT_MS, and returns
 * its JSON body. Throws ApiError for an error status.
 */
export async function requestJson<T>(path: string, init: RequestInit = {}, signal?: AbortSignal): Promise<T> {
  // An abort during the retry delay would otherwise go unnoticed.
  signal?.throwIfAborted()

  const controller = new AbortController()
  const abort = () => controller.abort()
  signal?.addEventListener('abort', abort)
  const timer = setTimeout(abort, READ_TIMEOUT_MS)

  try {
    const res = await fetch(`${API_BASE_URL}${path}`, { ...init, signal: controller.signal })
    const body = await readJson(res)
    if (!res.ok) throw toApiError(res, body)
    // The response is trusted to match the API's documented shape.
    return body as T
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', abort)
  }
}

/** A 4xx is a definitive answer. A network error, timeout or 5xx may pass if tried again. */
function isWorthRetrying(err: unknown): boolean {
  return !(err instanceof ApiError && err.status < HTTP_STATUS.firstServerError)
}

/** Exponential backoff with jitter: about 200 ms, then 400 ms, … */
function retryDelayMs(attempt: number): number {
  const jitter = 0.5 + Math.random() / 2
  return RETRY_BASE_DELAY_MS * 2 ** attempt * jitter
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms))

/**
 * Runs `send`, then again up to READ_RETRIES times when that may help. Only for
 * requests that are safe to repeat.
 */
export async function withRetries<T>(send: () => Promise<T>, signal?: AbortSignal): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await send()
    } catch (err) {
      const isLastAttempt = attempt === READ_RETRIES
      if (isLastAttempt || signal?.aborted || !isWorthRetrying(err)) throw err
      await sleep(retryDelayMs(attempt))
    }
  }
}

/** Sends a GET request, retrying it when that may help. */
function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  return withRetries(() => requestJson<T>(path, {}, signal), signal)
}

// ─── Bookings: never retried here, and never throw ───────────────────────────

/** Turns the server's answer to a booking into an outcome. */
function toBookingOutcome(res: Response, body: unknown): BookingOutcome {
  const replayed = res.headers.get(HTTP_HEADERS.idempotentReplayed) === 'true'
  const booking = readBooking(body)
  const error = readErrorDetails(body)

  if (res.status === HTTP_STATUS.created && booking) {
    return { kind: 'confirmed', booking, replayed }
  }

  if (res.status === HTTP_STATUS.paymentRequired && booking) {
    const message = error.message ?? 'The payment was declined.'
    return { kind: 'payment_failed', booking, message, replayed }
  }

  const isClientError = res.status >= 400 && res.status < HTTP_STATUS.firstServerError
  if (isClientError) {
    return {
      kind: 'rejected',
      status: res.status,
      code: error.code ?? API_ERROR_CODES.unknown,
      message: error.message ?? res.statusText,
    }
  }

  // A 5xx, or a 201 or 402 without a booking: whether it was booked is unknown.
  return { kind: 'retryable', message: 'The server had a problem processing the booking.' }
}

/**
 * Sends a booking. Never throws: every result, including network failures, is
 * returned as a BookingOutcome, so the caller can decide whether the
 * idempotency key may be reused.
 */
async function createBooking(
  request: BookingRequest,
  idempotencyKey: string,
  timeoutMs = BOOKING_TIMEOUT_MS,
): Promise<BookingOutcome> {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)

  try {
    const res = await fetch(`${API_BASE_URL}${API_PATHS.bookings}`, {
      method: 'POST',
      headers: {
        [HTTP_HEADERS.contentType]: 'application/json',
        [HTTP_HEADERS.idempotencyKey]: idempotencyKey,
      },
      body: JSON.stringify(request),
      signal: controller.signal,
    })
    const body = await readJson(res)
    return toBookingOutcome(res, body)
  } catch {
    // fetch rejects only when no answer arrived: a network error or the timeout.
    const message = controller.signal.aborted
      ? 'The request timed out.'
      : 'Could not reach the server. Check your connection.'
    return { kind: 'retryable', message }
  } finally {
    clearTimeout(timer)
  }
}

// ─── Public API ──────────────────────────────────────────────────────────────

export const api = {
  /** A page of upcoming events. `params` holds the filters and the cursor. */
  listEvents(params?: URLSearchParams, signal?: AbortSignal): Promise<EventsResponse> {
    const query = params?.toString()
    const path = query ? `${API_PATHS.events}?${query}` : API_PATHS.events
    return get<EventsResponse>(path, signal)
  },

  /** One event with its tiers. Throws ApiError with status 404 if it does not exist. */
  getEvent(id: string, signal?: AbortSignal): Promise<{ event: ConcertEvent }> {
    return get<{ event: ConcertEvent }>(API_PATHS.event(id), signal)
  },

  createBooking,
}
