import { useId, useRef, useState, type FormEvent } from 'react'
import type { BookingItemRequest, BookingRequest, Tier, TierCode } from '../api/types'
import { MAX_EMAIL_LENGTH, MAX_TICKETS_PER_BOOKING } from '../constants'
import { formatCents } from '../utils'
import { emailError, summarizeSelection } from './bookingValidation'
import { TierQuantityField } from './TierQuantityField'

export type BookingFormValues = Pick<BookingRequest, 'items' | 'email' | 'simulatePaymentFailure'>

interface BookingFormProps {
  tiers: Tier[]
  isPending: boolean
  /** Fills the form, for example with an unresolved earlier attempt. */
  initial: BookingFormValues | null
  onSubmit: (values: BookingFormValues) => void
}

type QuantityTexts = Partial<Record<TierCode, string>>

function quantityTextsFrom(initial: BookingFormValues | null): QuantityTexts {
  return Object.fromEntries(initial?.items.map((item) => [item.tier, String(item.quantity)]) ?? [])
}

export function BookingForm({ tiers, isPending, initial, onSubmit }: BookingFormProps) {
  const formId = useId()
  const emailId = `${formId}-email`
  const emailErrorId = `${formId}-email-error`

  const [quantityTexts, setQuantityTexts] = useState(() => quantityTextsFrom(initial))
  const [email, setEmail] = useState(initial?.email ?? '')
  const [showEmailError, setShowEmailError] = useState(false)
  const [simulateFailure, setSimulateFailure] = useState(initial?.simulatePaymentFailure ?? false)
  const emailRef = useRef<HTMLInputElement>(null)

  const { lines, hasInvalidQuantity, totalCents, selectionError } = summarizeSelection(tiers, quantityTexts)
  const canSubmit = !isPending && !hasInvalidQuantity && selectionError === null
  const trimmedEmail = email.trim()
  const emailProblem = emailError(trimmedEmail)
  const isEmailErrorShown = showEmailError && emailProblem !== null

  function handleQuantityChange(tier: TierCode, text: string) {
    setQuantityTexts((texts) => ({ ...texts, [tier]: text }))
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return

    if (emailProblem) {
      setShowEmailError(true)
      emailRef.current?.focus()
      return
    }

    const items: BookingItemRequest[] = lines
      .filter((line) => line.quantity > 0)
      .map((line) => ({ tier: line.tier.tier, quantity: line.quantity }))
    onSubmit({ items, email: trimmedEmail, simulatePaymentFailure: simulateFailure })
  }

  return (
    <form className="booking-form" onSubmit={handleSubmit} noValidate>
      <fieldset className="tiers" disabled={isPending}>
        <legend>Tickets (up to {MAX_TICKETS_PER_BOOKING} in total)</legend>
        {lines.map((line) => (
          <TierQuantityField
            key={line.tier.tier}
            line={line}
            inputId={`${formId}-${line.tier.tier}`}
            onChange={(text) => handleQuantityChange(line.tier.tier, text)}
          />
        ))}
      </fieldset>

      <div className="field">
        <label htmlFor={emailId}>Email</label>
        <input
          ref={emailRef}
          id={emailId}
          type="email"
          autoComplete="email"
          required
          maxLength={MAX_EMAIL_LENGTH}
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          // Don't complain about an empty box the user only tabbed through.
          onBlur={() => setShowEmailError(email !== '')}
          disabled={isPending}
          aria-invalid={isEmailErrorShown}
          aria-describedby={isEmailErrorShown ? emailErrorId : undefined}
        />
        {isEmailErrorShown && (
          <p id={emailErrorId} className="field__error" role="alert">
            {emailProblem}
          </p>
        )}
      </div>

      <label className="toggle">
        <input
          type="checkbox"
          checked={simulateFailure}
          onChange={(e) => setSimulateFailure(e.target.checked)}
          disabled={isPending}
        />
        Simulate payment failure (demo)
      </label>

      <p className="total">
        Estimated total: <strong>{hasInvalidQuantity ? '—' : formatCents(totalCents)}</strong>
      </p>
      {selectionError && <p className="field__hint">{selectionError}</p>}

      <button type="submit" disabled={!canSubmit}>
        {isPending ? 'Booking…' : 'Book tickets'}
      </button>
    </form>
  )
}
