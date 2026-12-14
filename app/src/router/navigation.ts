import { useSyncExternalStore } from 'react'
import { ROUTES } from '../constants'

// ─── Routes ──────────────────────────────────────────────────────────────────

/** The admin pages, all under /admin. */
export type AdminView =
  | { name: 'dashboard' }
  | { name: 'newEvent' }
  | { name: 'event'; eventId: string }
  | { name: 'bookings' }
  | { name: 'print'; bookingId: string }

export type Route =
  | { page: 'home' }
  | { page: 'event'; eventId: string }
  | { page: 'admin'; view: AdminView }
  | { page: 'notFound' }
  /** A path the app has no page for. It is redirected to ROUTES.notFound. */
  | { page: 'unknown' }

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const EVENT_PATH_PATTERN = /^\/events\/([^/]+)$/
const ADMIN_EVENT_PATTERN = /^\/admin\/events\/([^/]+)$/
const ADMIN_PRINT_PATTERN = /^\/admin\/bookings\/([^/]+)\/print$/

/** Removes trailing slashes, except from "/" itself. */
function withoutTrailingSlash(pathname: string): string {
  return pathname.replace(/(.)\/+$/, '$1')
}

/** Maps a path to a page. An event URL whose ID is not a UUID is "unknown". */
export function matchRoute(pathname: string): Route {
  const path = withoutTrailingSlash(pathname)
  if (path === ROUTES.home) return { page: 'home' }
  if (path === ROUTES.notFound) return { page: 'notFound' }

  const eventId = EVENT_PATH_PATTERN.exec(path)?.[1]
  if (eventId && UUID_PATTERN.test(eventId)) {
    return { page: 'event', eventId: eventId.toLowerCase() }
  }
  const view = matchAdminView(path)
  return view ? { page: 'admin', view } : { page: 'unknown' }
}

/** Maps an /admin path to its view, or null if there is none. */
function matchAdminView(path: string): AdminView | null {
  if (path === ROUTES.admin) return { name: 'dashboard' }
  if (path === ROUTES.adminNewEvent) return { name: 'newEvent' }
  if (path === ROUTES.adminBookings) return { name: 'bookings' }

  const eventId = ADMIN_EVENT_PATTERN.exec(path)?.[1]
  if (eventId && UUID_PATTERN.test(eventId)) return { name: 'event', eventId: eventId.toLowerCase() }

  const bookingId = ADMIN_PRINT_PATTERN.exec(path)?.[1]
  if (bookingId && UUID_PATTERN.test(bookingId)) return { name: 'print', bookingId: bookingId.toLowerCase() }
  return null
}

// ─── History entries ─────────────────────────────────────────────────────────

/** What the app keeps in each history entry. */
interface EntryState {
  /** Scroll position when the user left the entry. */
  scrollY?: number
  /** Path of the page that pushed the entry. */
  from?: string
}

// The browser would restore the scroll position before the list has rendered,
// so the pages do it themselves.
if ('scrollRestoration' in window.history) {
  window.history.scrollRestoration = 'manual'
}

/** The current entry's state. It survives reloads, so its shape is checked. */
export function entryState(): EntryState {
  const state: unknown = window.history.state
  if (typeof state !== 'object' || state === null) return {}

  const entry: EntryState = {}
  if ('scrollY' in state && typeof state.scrollY === 'number') entry.scrollY = state.scrollY
  if ('from' in state && typeof state.from === 'string') entry.from = state.from
  return entry
}

// ─── Changing the URL ────────────────────────────────────────────────────────

/** Fired on window when the app changes the URL. The browser fires popstate for Back and Forward. */
const NAVIGATE_EVENT = 'app:navigate'

function notifyUrlChanged(): void {
  window.dispatchEvent(new Event(NAVIGATE_EVENT))
}

/** Changes the URL without reloading the page. */
export function navigate(to: string, options: { replace?: boolean } = {}): void {
  if (options.replace) {
    window.history.replaceState(null, '', to)
  } else {
    // Remember where the user was on this page, for when they come back to it.
    window.history.replaceState({ ...entryState(), scrollY: window.scrollY }, '')
    const newEntry: EntryState = { from: window.location.pathname }
    window.history.pushState(newEntry, '', to)
  }
  notifyUrlChanged()
}

/** Rewrites the current entry's URL, for state such as the search. */
export function updateUrl(to: string): void {
  window.history.replaceState(window.history.state, '', to)
  notifyUrlChanged()
}

// ─── Reading the URL in components ───────────────────────────────────────────

function subscribeToUrl(onChange: () => void): () => void {
  window.addEventListener('popstate', onChange)
  window.addEventListener(NAVIGATE_EVENT, onChange)
  return () => {
    window.removeEventListener('popstate', onChange)
    window.removeEventListener(NAVIGATE_EVENT, onChange)
  }
}

/** The current path, e.g. "/events/…". Re-renders the component when it changes. */
export function usePathname(): string {
  return useSyncExternalStore(subscribeToUrl, () => window.location.pathname)
}

/** The current query string, e.g. "?q=rock". Re-renders the component when it changes. */
export function useQueryString(): string {
  return useSyncExternalStore(subscribeToUrl, () => window.location.search)
}
