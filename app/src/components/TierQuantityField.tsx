import { MAX_TICKETS_PER_BOOKING } from '../constants'
import { formatCents } from '../utils'
import type { TierLine } from './bookingValidation'

interface TierQuantityFieldProps {
  line: TierLine
  /** The input's id; the hint and error ids are built from it. */
  inputId: string
  onChange: (text: string) => void
}

/** One tier's name, price, availability and quantity box. */
export function TierQuantityField({ line, inputId, onChange }: TierQuantityFieldProps) {
  const { tier, text, quantity, error } = line
  const isSoldOut = tier.availableQuantity === 0
  const availableId = `${inputId}-available`
  const errorId = `${inputId}-error`

  return (
    <div className={`tier${isSoldOut ? ' tier--sold-out' : ''}`}>
      <label htmlFor={inputId} className="tier__name">
        {tier.displayName}
      </label>
      <span className="tier__price">{formatCents(tier.priceCents)}</span>
      <span id={availableId} className="tier__available">
        {isSoldOut ? 'Sold out' : `${tier.availableQuantity} of ${tier.totalQuantity} left`}
      </span>
      <input
        id={inputId}
        type="number"
        inputMode="numeric"
        min={0}
        max={Math.min(MAX_TICKETS_PER_BOOKING, tier.availableQuantity)}
        step={1}
        value={text}
        onChange={(e) => onChange(e.target.value)}
        // Stays editable if it sold out after a quantity was entered.
        disabled={isSoldOut && quantity === 0}
        aria-invalid={error !== null}
        aria-describedby={error ? `${availableId} ${errorId}` : availableId}
      />
      {error && (
        <p id={errorId} className="field__error">
          {error}
        </p>
      )}
    </div>
  )
}
