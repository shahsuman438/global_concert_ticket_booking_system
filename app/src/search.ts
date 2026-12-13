import { MAX_SEARCH_LENGTH, ROUTES } from './constants'

/** The home page search, as kept in the URL. */
export interface Search {
  /** Text to find in event names, or empty. */
  q: string
  /** A day as YYYY-MM-DD in the user's time zone, or empty. */
  date: string
}

/** The start of a day and of the next one, in local time, or null if it is not a real day. */
function dayRange(date: string): { start: Date; end: Date } | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!match) return null

  const [year, month, day] = match.slice(1).map(Number)
  const start = new Date(year, month - 1, day)
  // Date rolls an impossible day such as 2025-02-30 over into the next month.
  const isRealDay = start.getMonth() === month - 1 && start.getDate() === day
  if (!isRealDay) return null

  // The next local midnight, which is not always 24 hours later (DST).
  const end = new Date(year, month - 1, day + 1)
  return { start, end }
}

/** Reads the search from a URL's query string, dropping values that are not valid. */
export function parseSearch(queryString: string): Search {
  const params = new URLSearchParams(queryString)
  const q = (params.get('q') ?? '').trim().slice(0, MAX_SEARCH_LENGTH)
  const date = params.get('date') ?? ''
  return { q, date: dayRange(date) ? date : '' }
}

/** The home page URL that shows a search. */
export function homeUrl({ q, date }: Search): string {
  const params = new URLSearchParams()
  if (q) params.set('q', q)
  if (date) params.set('date', date)

  const query = params.toString()
  return query ? `${ROUTES.home}?${query}` : ROUTES.home
}

/** The API's filter parameters for a search. */
export function searchParams({ q, date }: Search): URLSearchParams {
  const params = new URLSearchParams()
  if (q) params.set('q', q)

  const range = dayRange(date)
  if (range) {
    params.set('startsFrom', range.start.toISOString())
    params.set('startsBefore', range.end.toISOString())
  }
  return params
}
