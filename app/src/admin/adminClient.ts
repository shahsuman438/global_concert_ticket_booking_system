import { useEffect, useState, useSyncExternalStore } from 'react'
import { ApiError, requestJson, withRetries } from '../api/client'
import { API_PATHS, HTTP_HEADERS, HTTP_STATUS, STORAGE_KEYS } from '../constants'
import type {
  AdminBooking,
  AdminEventDetail,
  AdminEventsResponse,
  BookingSearchRequest,
  BookingSearchResponse,
  CreateEventRequest,
} from './types'

// ─── The admin login key ─────────────────────────────────────────────────────

/** Fired on window when the login key is stored or removed. */
const KEY_EVENT = 'app:admin-login-key'

/** The channel admin tabs of this origin use to hand the key to each other. */
const KEY_CHANNEL = 'concert.admin-login-key'

/** How long a tab without a key waits for another admin tab to send one. */
export const KEY_HANDOFF_WAIT_MS = 300

type KeyMessage = { type: 'request' } | { type: 'key'; key: string } | { type: 'signed-out' }

const canShareKey = () => typeof BroadcastChannel !== 'undefined'

function storeKey(key: string): void {
  sessionStorage.setItem(STORAGE_KEYS.adminLoginKey, key)
  window.dispatchEvent(new Event(KEY_EVENT))
}

function removeKey(): void {
  sessionStorage.removeItem(STORAGE_KEYS.adminLoginKey)
  window.dispatchEvent(new Event(KEY_EVENT))
}

/**
 * The admin login key lives in sessionStorage, so it never outlives the
 * browser session. A tab opened from the dashboard (the print view, a
 * middle-click) starts with empty sessionStorage, so it asks the other admin
 * tabs for the key (useAdminSession). Clearing it, on sign-out or on a 401,
 * signs out every admin tab.
 */
export const adminLoginKey = {
  get(): string | null {
    return sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)
  },
  set(key: string): void {
    storeKey(key)
  },
  clear(): void {
    removeKey()
    if (!canShareKey()) return
    // Messages already posted are delivered after the sender closes.
    const channel = new BroadcastChannel(KEY_CHANNEL)
    channel.postMessage({ type: 'signed-out' } satisfies KeyMessage)
    channel.close()
  },
}

function subscribeToKey(onChange: () => void): () => void {
  window.addEventListener(KEY_EVENT, onChange)
  return () => window.removeEventListener(KEY_EVENT, onChange)
}

/** The stored admin login key, or null. Re-renders the component when it changes. */
export function useAdminLoginKey(): string | null {
  return useSyncExternalStore(subscribeToKey, adminLoginKey.get)
}

/**
 * The login key, shared between this origin's admin tabs. A tab without a key
 * asks the others for one and reports `isWaiting` for up to
 * KEY_HANDOFF_WAIT_MS, so it does not flash the sign-in form. A tab with a
 * key answers those requests.
 */
export function useAdminSession(): { loginKey: string | null; isWaiting: boolean } {
  const loginKey = useAdminLoginKey()
  const [isAsking, setIsAsking] = useState(() => canShareKey() && adminLoginKey.get() === null)

  useEffect(() => {
    if (!canShareKey()) return
    const channel = new BroadcastChannel(KEY_CHANNEL)
    channel.onmessage = (event: MessageEvent<KeyMessage>) => {
      const message = event.data
      const ownKey = adminLoginKey.get()
      if (message.type === 'request' && ownKey) {
        channel.postMessage({ type: 'key', key: ownKey } satisfies KeyMessage)
      } else if (message.type === 'key' && !ownKey && typeof message.key === 'string') {
        storeKey(message.key)
      } else if (message.type === 'signed-out' && ownKey) {
        removeKey()
      }
    }

    let timer: ReturnType<typeof setTimeout> | undefined
    if (adminLoginKey.get() === null) {
      channel.postMessage({ type: 'request' } satisfies KeyMessage)
      timer = setTimeout(() => setIsAsking(false), KEY_HANDOFF_WAIT_MS)
    }
    return () => {
      clearTimeout(timer)
      channel.close()
    }
  }, [])

  return { loginKey, isWaiting: isAsking && loginKey === null }
}

// ─── Requests ────────────────────────────────────────────────────────────────

interface Options {
  method?: 'GET' | 'POST'
  body?: unknown
  signal?: AbortSignal
  /** Repeat the request when that may help. Only for requests safe to repeat. */
  retry?: boolean
  /** A login key to use instead of the stored one, to check it before storing it. */
  loginKey?: string
}

/** Sends an admin request. A 401 signs the admin out, then throws as usual. */
async function adminRequest<T>(path: string, options: Options = {}): Promise<T> {
  const { method = 'GET', body, signal, retry = true } = options
  const headers: Record<string, string> = {
    [HTTP_HEADERS.authorization]: `Bearer ${options.loginKey ?? adminLoginKey.get() ?? ''}`,
  }
  if (body !== undefined) headers[HTTP_HEADERS.contentType] = 'application/json'
  const init: RequestInit = { method, headers, body: body === undefined ? undefined : JSON.stringify(body) }

  const send = () => requestJson<T>(path, init, signal)
  try {
    return await (retry ? withRetries(send, signal) : send())
  } catch (err) {
    const isUnauthorized = err instanceof ApiError && err.status === HTTP_STATUS.unauthorized
    if (isUnauthorized && options.loginKey === undefined) adminLoginKey.clear()
    throw err
  }
}

export const adminApi = {
  /** Resolves if the server accepts `loginKey`. Throws ApiError otherwise (401 wrong, 404 admin disabled). */
  async checkLoginKey(loginKey: string, signal?: AbortSignal): Promise<void> {
    await adminRequest<AdminEventsResponse>(`${API_PATHS.adminEvents}?limit=1`, { loginKey, signal, retry: false })
  },

  /** A page of all events, latest first. */
  listEvents(params: URLSearchParams, signal?: AbortSignal): Promise<AdminEventsResponse> {
    const query = params.toString()
    return adminRequest(query ? `${API_PATHS.adminEvents}?${query}` : API_PATHS.adminEvents, { signal })
  },

  getEvent(id: string, signal?: AbortSignal): Promise<{ event: AdminEventDetail }> {
    return adminRequest(API_PATHS.adminEvent(id), { signal })
  },

  /**
   * Creates an event. Not retried here: the caller offers a retry, which is
   * safe because the request carries the same event ID.
   */
  createEvent(request: CreateEventRequest, signal?: AbortSignal): Promise<{ event: AdminEventDetail }> {
    return adminRequest(API_PATHS.adminEvents, { method: 'POST', body: request, signal, retry: false })
  },

  /** A page of bookings, newest first. A POST, so a searched email never appears in a URL. */
  searchBookings(request: BookingSearchRequest, signal?: AbortSignal): Promise<BookingSearchResponse> {
    return adminRequest(API_PATHS.adminBookingSearch, { method: 'POST', body: request, signal })
  },

  getBooking(id: string, signal?: AbortSignal): Promise<{ booking: AdminBooking }> {
    return adminRequest(API_PATHS.adminBooking(id), { signal })
  },
}
