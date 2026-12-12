import { useSyncExternalStore } from 'react'

const NAVIGATE = 'app:navigate'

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

function subscribe(onChange: () => void) {
  window.addEventListener('popstate', onChange)
  window.addEventListener(NAVIGATE, onChange)
  return () => {
    window.removeEventListener('popstate', onChange)
    window.removeEventListener(NAVIGATE, onChange)
  }
}

const changed = () => window.dispatchEvent(new Event(NAVIGATE))

/** The current entry's state. It survives reloads, so its shape is checked. */
export function entryState(): EntryState {
  const state: unknown = window.history.state
  if (typeof state !== 'object' || state === null) return {}
  const entry: EntryState = {}
  if ('scrollY' in state && typeof state.scrollY === 'number') entry.scrollY = state.scrollY
  if ('from' in state && typeof state.from === 'string') entry.from = state.from
  return entry
}

/** Changes the URL without reloading the page. */
export function navigate(to: string, options: { replace?: boolean } = {}): void {
  if (options.replace) {
    window.history.replaceState(null, '', to)
  } else {
    const from = window.location.pathname
    window.history.replaceState({ ...entryState(), scrollY: window.scrollY }, '')
    window.history.pushState({ from } satisfies EntryState, '', to)
  }
  changed()
}

/** Rewrites the current entry's URL, for state such as the search. */
export function updateUrl(to: string): void {
  window.history.replaceState(window.history.state, '', to)
  changed()
}

export function usePathname(): string {
  return useSyncExternalStore(subscribe, () => window.location.pathname)
}

export function useQueryString(): string {
  return useSyncExternalStore(subscribe, () => window.location.search)
}

export type Route =
  | { page: 'home' }
  | { page: 'event'; eventId: string }
  | { page: 'notFound' }
  | { page: 'unknown' }

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/**
 * Maps a path to a page. "unknown" paths, including an event URL whose ID is
 * not a UUID, are redirected to /404.
 */
export function matchRoute(pathname: string): Route {
  const path = pathname.replace(/(.)\/+$/, '$1')
  if (path === '/') return { page: 'home' }
  if (path === '/404') return { page: 'notFound' }
  const eventId = /^\/events\/([^/]+)$/.exec(path)?.[1]
  if (eventId && UUID.test(eventId)) return { page: 'event', eventId: eventId.toLowerCase() }
  return { page: 'unknown' }
}
