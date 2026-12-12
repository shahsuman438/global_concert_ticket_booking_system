/** The home page search, as kept in the URL. */
export interface Search {
  q: string
  /** A day as YYYY-MM-DD in the user's time zone, or empty. */
  date: string
}

export const MAX_QUERY_LENGTH = 100

/** The start and end of a day in local time, or null if it is not a real day. */
function dayRange(date: string): [Date, Date] | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!match) return null
  const [year, month, day] = match.slice(1).map(Number)
  const start = new Date(year, month - 1, day)
  if (start.getMonth() !== month - 1 || start.getDate() !== day) return null
  // The next local midnight, which is not always 24 hours later (DST).
  return [start, new Date(year, month - 1, day + 1)]
}

export function parseSearch(queryString: string): Search {
  const params = new URLSearchParams(queryString)
  const date = params.get('date') ?? ''
  return {
    q: (params.get('q') ?? '').trim().slice(0, MAX_QUERY_LENGTH),
    date: dayRange(date) ? date : '',
  }
}

export function homeUrl({ q, date }: Search): string {
  const params = new URLSearchParams()
  if (q) params.set('q', q)
  if (date) params.set('date', date)
  const query = params.toString()
  return query ? `/?${query}` : '/'
}

/** The API's filter parameters for a search. */
export function searchParams({ q, date }: Search): URLSearchParams {
  const params = new URLSearchParams()
  if (q) params.set('q', q)
  const range = dayRange(date)
  if (range) {
    params.set('startsFrom', range[0].toISOString())
    params.set('startsBefore', range[1].toISOString())
  }
  return params
}
