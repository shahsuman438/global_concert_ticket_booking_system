/**
 * Every fixed value the app depends on, in one place.
 *
 * Values the server also enforces (booking limits, error codes) must match the
 * API. The server makes the real check; the copies here only give early
 * feedback.
 */

// ─── API ─────────────────────────────────────────────────────────────────────

/** Prefix for every API request. Empty means the app's own origin. */
export const API_BASE_URL = import.meta.env.VITE_API_BASE_URL ?? ''

/** The API's routes, relative to API_BASE_URL. */
export const API_PATHS = {
  events: '/api/events',
  event: (id: string) => `/api/events/${encodeURIComponent(id)}`,
  bookings: '/api/bookings',
  adminEvents: '/api/admin/events',
  adminEvent: (id: string) => `/api/admin/events/${encodeURIComponent(id)}`,
  adminBookingSearch: '/api/admin/bookings/search',
  adminBooking: (id: string) => `/api/admin/bookings/${encodeURIComponent(id)}`,
} as const

export const HTTP_HEADERS = {
  contentType: 'Content-Type',
  authorization: 'Authorization',
  idempotencyKey: 'Idempotency-Key',
  /** Set by the server when it returns the stored response of an earlier request. */
  idempotentReplayed: 'Idempotent-Replayed',
} as const

export const HTTP_STATUS = {
  created: 201,
  unauthorized: 401,
  paymentRequired: 402,
  notFound: 404,
  /** Every status from here up is a server error, so the outcome is unknown. */
  firstServerError: 500,
} as const

/** A booking that takes longer than this is treated as a network failure. */
export const BOOKING_TIMEOUT_MS = 10_000

/** A read (event list, event details) that takes longer than this is retried. */
export const READ_TIMEOUT_MS = 8_000

/** How many times a failed read is retried after the first attempt. */
export const READ_RETRIES = 2

/** The first retry waits about this long; each later one waits twice as long. */
export const RETRY_BASE_DELAY_MS = 200

/** The `code` values in the API's error responses that the app acts on. */
export const API_ERROR_CODES = {
  insufficientInventory: 'INSUFFICIENT_INVENTORY',
  invalidRequest: 'INVALID_REQUEST',
  eventNotFound: 'EVENT_NOT_FOUND',
  eventClosed: 'EVENT_CLOSED',
  /** Used when an error response has no code of its own. */
  unknown: 'UNKNOWN_ERROR',
} as const

// ─── Pages ───────────────────────────────────────────────────────────────────

/** The app's own URLs. */
export const ROUTES = {
  home: '/',
  notFound: '/404',
  event: (id: string) => `/events/${id}`,
  admin: '/admin',
  adminNewEvent: '/admin/events/new',
  adminEvent: (id: string) => `/admin/events/${id}`,
  adminBookings: '/admin/bookings',
  adminPrint: (bookingId: string) => `/admin/bookings/${bookingId}/print`,
} as const

// ─── Booking ─────────────────────────────────────────────────────────────────

/** Most tickets one booking may hold, across all tiers. */
export const MAX_TICKETS_PER_BOOKING = 10

/** Longest email address allowed (RFC 5321). */
export const MAX_EMAIL_LENGTH = 254

// ─── Search and the event list ───────────────────────────────────────────────

/** Longest event name search; longer text in the URL is cut to this. */
export const MAX_SEARCH_LENGTH = 100

/** How long typing must pause before the name search runs. */
export const SEARCH_DEBOUNCE_MS = 300

/** How far below the screen the next page of events starts to load. */
export const LIST_PRELOAD_MARGIN = '400px'

// ─── Browser storage ─────────────────────────────────────────────────────────

export const STORAGE_KEYS = {
  /** localStorage: the demo user's ID. */
  mockUserId: 'concert.mockUserId',
  /** sessionStorage: a booking that was sent but never definitively answered. */
  pendingBooking: (eventId: string) => `concert.pendingBooking.${eventId}`,
  /** sessionStorage: the admin login key, kept only while the tab is open. */
  adminLoginKey: 'concert.adminLoginKey',
} as const

// ─── Admin ───────────────────────────────────────────────────────────────────

/** Shortest admin login key the server accepts (ADMIN_LOGIN_KEY). */
export const MIN_ADMIN_LOGIN_KEY_LENGTH = 12

/** Page sizes offered for the admin booking list. */
export const ADMIN_PAGE_SIZES = [20, 50] as const

/** Shortest search the server accepts: part of an email. */
export const MIN_BOOKING_QUERY_LENGTH = 3

/** Limits of a new event; the server enforces the same ones. */
export const EVENT_LIMITS = {
  maxNameLength: 200,
  maxCategoryNameLength: 40,
  maxCategories: 10,
  maxQuantity: 100_000,
  maxPriceCents: 1_000_000,
} as const
