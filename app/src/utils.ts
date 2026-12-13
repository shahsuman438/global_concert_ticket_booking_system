const usdFormat = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' })

/** An amount in cents as US dollars, e.g. 12550 → "$125.50". */
export function formatCents(cents: number): string {
  return usdFormat.format(cents / 100)
}

const dateTimeFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'full', timeStyle: 'short' })

/** A date and time in the user's locale and time zone. */
export function formatDate(iso: string): string {
  return dateTimeFormat.format(new Date(iso))
}

/**
 * Returns a random UUID (version 4). crypto.randomUUID only exists in secure
 * contexts (HTTPS or localhost), so elsewhere one is built from random bytes.
 */
export function newId(): string {
  if (typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }

  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 0x0f) | 0x40 // version 4
  bytes[8] = (bytes[8] & 0x3f) | 0x80 // RFC 4122 variant

  const hex = Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('')
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}
