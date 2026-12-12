import { useId, useState, type FormEvent } from 'react'
import type { Tier, TierCode } from '../api/types'
import { formatCents } from '../utils'
import { TierSelector } from './TierSelector'

export const MAX_PER_BOOKING = 10

export interface BookingFormValues {
  tier: TierCode
  quantity: number
  simulatePaymentFailure: boolean
}

interface Props {
  tiers: Tier[]
  pending: boolean
  onSubmit: (values: BookingFormValues) => void
}

function defaultTier(tiers: Tier[]): TierCode {
  return (tiers.find((t) => t.availableQuantity > 0) ?? tiers[0]).tier
}

/** Returns an error message, or null if the quantity can be submitted. */
function quantityError(text: string, available: number): string | null {
  const max = Math.min(MAX_PER_BOOKING, available)
  const q = Number(text)
  if (text.trim() === '' || !Number.isInteger(q) || q < 1) {
    return `Enter a whole number from 1 to ${max}.`
  }
  if (q > MAX_PER_BOOKING) {
    return `You can book at most ${MAX_PER_BOOKING} tickets at a time.`
  }
  if (q > available) {
    return `Only ${available} left in this tier.`
  }
  return null
}

export function BookingForm({ tiers, pending, onSubmit }: Props) {
  const id = useId()
  const [tierCode, setTierCode] = useState<TierCode>(() => defaultTier(tiers))
  const [quantityText, setQuantityText] = useState('1')
  const [simulateFailure, setSimulateFailure] = useState(false)

  const tier = tiers.find((t) => t.tier === tierCode) ?? tiers[0]
  const soldOut = tier.availableQuantity === 0
  const error = soldOut ? null : quantityError(quantityText, tier.availableQuantity)
  const quantity = Number(quantityText)
  const canSubmit = !pending && !soldOut && error === null

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    onSubmit({ tier: tier.tier, quantity, simulatePaymentFailure: simulateFailure })
  }

  return (
    <form className="booking-form" onSubmit={handleSubmit} noValidate>
      <TierSelector
        name={`${id}-tier`}
        tiers={tiers}
        selected={tier.tier}
        onSelect={setTierCode}
        disabled={pending}
      />

      <div className="field">
        <label htmlFor={`${id}-qty`}>Quantity</label>
        <input
          id={`${id}-qty`}
          type="number"
          inputMode="numeric"
          min={1}
          max={Math.max(1, Math.min(MAX_PER_BOOKING, tier.availableQuantity))}
          step={1}
          value={quantityText}
          onChange={(e) => setQuantityText(e.target.value)}
          disabled={pending || soldOut}
          aria-invalid={error !== null}
          aria-describedby={error ? `${id}-qty-error` : undefined}
        />
        {soldOut && <p className="field__hint">This tier is sold out. Choose another tier.</p>}
        {error && (
          <p id={`${id}-qty-error`} className="field__error">
            {error}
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
        Estimated total:{' '}
        <strong>{error === null && !soldOut ? formatCents(tier.priceCents * quantity) : '—'}</strong>
      </p>

      <button type="submit" disabled={!canSubmit}>
        {pending ? 'Booking…' : 'Book tickets'}
      </button>
    </form>
  )
}
