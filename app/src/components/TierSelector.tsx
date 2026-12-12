import type { Tier, TierCode } from '../api/types'
import { formatCents } from '../utils'

interface Props {
  name: string
  tiers: Tier[]
  selected: TierCode
  onSelect: (tier: TierCode) => void
  disabled?: boolean
}

/** A native radio group, so arrow keys and Tab work without extra code. */
export function TierSelector({ name, tiers, selected, onSelect, disabled }: Props) {
  return (
    <fieldset className="tiers" disabled={disabled}>
      <legend>Ticket tier</legend>
      {tiers.map((t) => {
        const soldOut = t.availableQuantity === 0
        return (
          <label key={t.tier} className={`tier${soldOut ? ' tier--sold-out' : ''}`}>
            <input
              type="radio"
              name={name}
              value={t.tier}
              checked={selected === t.tier}
              disabled={soldOut}
              onChange={() => onSelect(t.tier)}
            />
            <span className="tier__name">{t.displayName}</span>
            <span className="tier__price">{formatCents(t.priceCents)}</span>
            <span className="tier__available">
              {soldOut ? 'Sold out' : `${t.availableQuantity} of ${t.totalQuantity} left`}
            </span>
          </label>
        )
      })}
    </fieldset>
  )
}
