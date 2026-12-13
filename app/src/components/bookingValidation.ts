import type { Tier, TierCode } from '../api/types'
import { MAX_EMAIL_LENGTH, MAX_TICKETS_PER_BOOKING } from '../constants'

// These checks give early feedback only; the server makes the real ones.

// Rejects the common typos (spaces, missing domain dot) without trying to be RFC 5322.
const EMAIL_PATTERN = /^[^\s@<>(),;:"]+@[^\s@<>(),;:".]+(\.[^\s@<>(),;:".]+)+$/

/** What is wrong with an email address, or null if it looks valid. */
export function emailError(email: string): string | null {
  if (email === '') return 'Enter your email address.'
  if (email.length > MAX_EMAIL_LENGTH || !EMAIL_PATTERN.test(email)) {
    return 'Enter a valid email address, like name@example.com.'
  }
  return null
}

/** What is wrong with one tier's quantity, or null. 0 is valid: it means none. */
export function quantityError(quantity: number, available: number): string | null {
  if (!Number.isInteger(quantity) || quantity < 0) return 'Enter a whole number, 0 or more.'
  if (quantity > available) {
    return available === 0 ? 'This tier is now sold out.' : `Only ${available} left in this tier.`
  }
  return null
}

/** The quantity box of one tier, as typed and as checked. */
export interface TierLine {
  tier: Tier
  /** What is in the box, which may not be a number. */
  text: string
  quantity: number
  error: string | null
}

export interface Selection {
  lines: TierLine[]
  /** True if any tier's quantity has an error; the totals are then 0. */
  hasInvalidQuantity: boolean
  ticketCount: number
  totalCents: number
  /** Why the selection as a whole cannot be booked (none, or too many), or null. */
  selectionError: string | null
}

/** Checks the quantities typed for each tier and adds them up. */
export function summarizeSelection(tiers: Tier[], quantities: Partial<Record<TierCode, string>>): Selection {
  const lines = tiers.map((tier): TierLine => {
    const text = quantities[tier.tier] ?? '0'
    const quantity = Number(text)
    return { tier, text, quantity, error: quantityError(quantity, tier.availableQuantity) }
  })

  const hasInvalidQuantity = lines.some((line) => line.error !== null)
  if (hasInvalidQuantity) {
    return { lines, hasInvalidQuantity, ticketCount: 0, totalCents: 0, selectionError: null }
  }

  const ticketCount = lines.reduce((sum, line) => sum + line.quantity, 0)
  const totalCents = lines.reduce((sum, line) => sum + line.tier.priceCents * line.quantity, 0)

  let selectionError: string | null = null
  if (ticketCount > MAX_TICKETS_PER_BOOKING) {
    selectionError = `You can book at most ${MAX_TICKETS_PER_BOOKING} tickets in total.`
  } else if (ticketCount === 0) {
    const isSoldOut = tiers.every((tier) => tier.availableQuantity === 0)
    selectionError = isSoldOut ? 'This event is sold out.' : 'Choose at least one ticket.'
  }

  return { lines, hasInvalidQuantity, ticketCount, totalCents, selectionError }
}
