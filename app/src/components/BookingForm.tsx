import { useId, useRef, useState, type FormEvent } from 'react'
import type { BookingItemRequest, BookingRequest, Tier, TierCode } from '../api/types'
import { formatCents } from '../utils'

const MAX_PER_BOOKING = 10
const MAX_EMAIL_LENGTH = 254
// Early feedback only; the server makes the real check.
const EMAIL = /^[^\s@<>(),;:"]+@[^\s@<>(),;:".]+(\.[^\s@<>(),;:".]+)+$/

export type BookingFormValues = Pick<BookingRequest, 'items' | 'email' | 'simulatePaymentFailure'>

interface Props {
  tiers: Tier[]
  pending: boolean
  /** Fills the form, for example with an unresolved earlier attempt. */
  initial: BookingFormValues | null
  onSubmit: (values: BookingFormValues) => void
}

function emailError(email: string): string | null {
  if (email === '') return 'Enter your email address.'
  if (email.length > MAX_EMAIL_LENGTH || !EMAIL.test(email)) {
    return 'Enter a valid email address, like name@example.com.'
  }
  return null
}

/** Returns an error message for one tier's input, or null. Empty means none. */
function quantityError(quantity: number, available: number): string | null {
  if (!Number.isInteger(quantity) || quantity < 0) return 'Enter a whole number, 0 or more.'
  if (quantity > available) {
    return available === 0 ? 'This tier is now sold out.' : `Only ${available} left in this tier.`
  }
  return null
}

export function BookingForm({ tiers, pending, initial, onSubmit }: Props) {
  const id = useId()
  const [quantities, setQuantities] = useState<Partial<Record<TierCode, string>>>(() =>
    Object.fromEntries(initial?.items.map((i) => [i.tier, String(i.quantity)]) ?? []),
  )
  const [email, setEmail] = useState(initial?.email ?? '')
  const [showEmailError, setShowEmailError] = useState(false)
  const [simulateFailure, setSimulateFailure] = useState(initial?.simulatePaymentFailure ?? false)
  const emailRef = useRef<HTMLInputElement>(null)

  const lines = tiers.map((tier) => {
    const text = quantities[tier.tier] ?? '0'
    const quantity = Number(text)
    return { tier, text, quantity, error: quantityError(quantity, tier.availableQuantity) }
  })

  const invalid = lines.some((l) => l.error !== null)
  const count = invalid ? 0 : lines.reduce((sum, l) => sum + l.quantity, 0)
  const total = lines.reduce((sum, l) => sum + l.tier.priceCents * (invalid ? 0 : l.quantity), 0)
  const soldOut = tiers.every((t) => t.availableQuantity === 0)
  let limitError: string | null = null
  if (!invalid && count > MAX_PER_BOOKING) {
    limitError = `You can book at most ${MAX_PER_BOOKING} tickets in total.`
  } else if (!invalid && count === 0) {
    limitError = soldOut ? 'This event is sold out.' : 'Choose at least one ticket.'
  }
  const canSubmit = !pending && !invalid && limitError === null
  const emailProblem = emailError(email.trim())

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    if (emailProblem) {
      setShowEmailError(true)
      emailRef.current?.focus()
      return
    }
    const items: BookingItemRequest[] = lines
      .filter((l) => l.quantity > 0)
      .map((l) => ({ tier: l.tier.tier, quantity: l.quantity }))
    onSubmit({ items, email: email.trim(), simulatePaymentFailure: simulateFailure })
  }

  return (
    <form className="booking-form" onSubmit={handleSubmit} noValidate>
      <fieldset className="tiers" disabled={pending}>
        <legend>Tickets (up to {MAX_PER_BOOKING} in total)</legend>
        {lines.map(({ tier, text, quantity, error }) => {
          const inputId = `${id}-${tier.tier}`
          const empty = tier.availableQuantity === 0
          return (
            <div key={tier.tier} className={`tier${empty ? ' tier--sold-out' : ''}`}>
              <label htmlFor={inputId} className="tier__name">
                {tier.displayName}
              </label>
              <span className="tier__price">{formatCents(tier.priceCents)}</span>
              <span id={`${inputId}-available`} className="tier__available">
                {empty ? 'Sold out' : `${tier.availableQuantity} of ${tier.totalQuantity} left`}
              </span>
              <input
                id={inputId}
                type="number"
                inputMode="numeric"
                min={0}
                max={Math.min(MAX_PER_BOOKING, tier.availableQuantity)}
                step={1}
                value={text}
                onChange={(e) => setQuantities((q) => ({ ...q, [tier.tier]: e.target.value }))}
                // Stays editable if it sold out after a quantity was entered.
                disabled={empty && quantity === 0}
                aria-invalid={error !== null}
                aria-describedby={`${inputId}-available${error ? ` ${inputId}-error` : ''}`}
              />
              {error && (
                <p id={`${inputId}-error`} className="field__error">
                  {error}
                </p>
              )}
            </div>
          )
        })}
      </fieldset>

      <div className="field">
        <label htmlFor={`${id}-email`}>Email</label>
        <input
          ref={emailRef}
          id={`${id}-email`}
          type="email"
          autoComplete="email"
          required
          maxLength={MAX_EMAIL_LENGTH}
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          onBlur={() => setShowEmailError(email !== '')}
          disabled={pending}
          aria-invalid={showEmailError && emailProblem !== null}
          aria-describedby={showEmailError && emailProblem ? `${id}-email-error` : undefined}
        />
        {showEmailError && emailProblem && (
          <p id={`${id}-email-error`} className="field__error" role="alert">
            {emailProblem}
          </p>
        )}
      </div>

      <label className="toggle">
        <input
          type="checkbox"
          checked={simulateFailure}
          onChange={(e) => setSimulateFailure(e.target.checked)}
          disabled={pending}
        />
        Simulate payment failure (demo)
      </label>

      <p className="total">
        Estimated total: <strong>{invalid ? '—' : formatCents(total)}</strong>
      </p>
      {limitError && <p className="field__hint">{limitError}</p>}

      <button type="submit" disabled={!canSubmit}>
        {pending ? 'Booking…' : 'Book tickets'}
      </button>
    </form>
  )
}
