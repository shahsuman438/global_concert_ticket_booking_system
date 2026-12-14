import type { AdminBooking } from './types'

// ─── Money ───────────────────────────────────────────────────────────────────

const DOLLARS_PATTERN = /^(\d{1,5})(?:\.(\d{1,2}))?$/

/**
 * Parses a dollar amount typed by the admin ("89.5", "$1,250.00") into cents,
 * by string, so that no floating-point rounding is involved. Returns null for
 * anything else, including more than two decimals.
 */
export function parseDollars(text: string): number | null {
  const match = DOLLARS_PATTERN.exec(text.trim().replace(/^\$/, '').replace(/,(?=\d{3}(\D|$))/g, ''))
  if (!match) return null
  const [, whole, fraction = ''] = match
  return Number(whole) * 100 + Number(fraction.padEnd(2, '0'))
}

// ─── Time in the event's own time zone ───────────────────────────────────────

/** The time zone to format in: the event's, or UTC if the browser does not know it. */
function usableZone(timeZone: string): string {
  try {
    new Intl.DateTimeFormat('en-US', { timeZone })
    return timeZone
  } catch {
    return 'UTC'
  }
}

function parts(iso: string, timeZone: string, options: Intl.DateTimeFormatOptions): Record<string, string> {
  const format = new Intl.DateTimeFormat('en-US', { ...options, timeZone: usableZone(timeZone) })
  return Object.fromEntries(format.formatToParts(new Date(iso)).map((p) => [p.type, p.value]))
}

/** "Sun 14 Mar 2027" at the venue. */
export function formatEventDate(iso: string, timeZone: string): string {
  const p = parts(iso, timeZone, { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' })
  return `${p.weekday} ${p.day} ${p.month} ${p.year}`
}

/** "8:00 PM EDT" at the venue, with the zone's abbreviation. */
export function formatEventTime(iso: string, timeZone: string): string {
  const p = parts(iso, timeZone, { hour: 'numeric', minute: '2-digit', timeZoneName: 'short' })
  return `${p.hour}:${p.minute} ${p.dayPeriod} ${p.timeZoneName}`
}

/** Date and time at the venue, for tables: "Sun 14 Mar 2027, 8:00 PM EDT". */
export function formatEventDateTime(iso: string, timeZone: string): string {
  return `${formatEventDate(iso, timeZone)}, ${formatEventTime(iso, timeZone)}`
}

/** The time zones the browser knows, for the event form. */
export function timeZoneNames(): string[] {
  const intl = Intl as { supportedValuesOf?: (key: string) => string[] }
  const zones = intl.supportedValuesOf?.('timeZone') ?? []
  const own = Intl.DateTimeFormat().resolvedOptions().timeZone
  return [...new Set([own, 'UTC', ...zones])].filter(Boolean).sort()
}

// ─── Printed tickets ─────────────────────────────────────────────────────────

/** One admission of a booking: one printed ticket. */
export interface Admission {
  /** 1 to count, in the order of the booking's items. */
  number: number
  count: number
  /** First 8 characters of the booking ID and the admission number, e.g. 4B7F6C1E-03. */
  ticketNumber: string
  displayName: string
  unitPriceCents: number
}

/**
 * Expands a booking into its admissions. The server sends items in a fixed
 * order, so printing the same booking twice gives the same tickets.
 */
export function admissions(booking: AdminBooking): Admission[] {
  const count = booking.items.reduce((n, item) => n + item.quantity, 0)
  const prefix = booking.id.slice(0, 8).toUpperCase()
  const out: Admission[] = []
  for (const item of booking.items) {
    for (let i = 0; i < item.quantity; i++) {
      const number = out.length + 1
      out.push({
        number,
        count,
        ticketNumber: `${prefix}-${String(number).padStart(2, '0')}`,
        displayName: item.displayName,
        unitPriceCents: item.unitPriceCents,
      })
    }
  }
  return out
}

// ─── Lists ───────────────────────────────────────────────────────────────────

/** "Bookings 21–40" for a page, or null if it is empty. */
export function pageRange(noun: string, pageIndex: number, pageSize: number, count: number): string | null {
  if (count === 0) return null
  const first = pageIndex * pageSize + 1
  return `${noun} ${first}–${first + count - 1}`
}
