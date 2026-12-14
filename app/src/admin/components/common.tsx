import { ApiError } from '../../api/client'

interface PagerProps {
  label: string
  /** e.g. "Bookings 21–40", or null when there is nothing to show. */
  range: string | null
  hasPrevious: boolean
  hasNext: boolean
  onPrevious: () => void
  onNext: () => void
}

/** Previous / Next for a list paged by cursors. */
export function Pager({ label, range, hasPrevious, hasNext, onPrevious, onNext }: PagerProps) {
  return (
    <nav className="pager" aria-label={label}>
      <button type="button" className="button--secondary" onClick={onPrevious} disabled={!hasPrevious}>
        Previous
      </button>
      <span aria-live="polite">{range}</span>
      <button type="button" className="button--secondary" onClick={onNext} disabled={!hasNext}>
        Next
      </button>
    </nav>
  )
}

/** A failed request, with a way to try again. */
export function ErrorNotice({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  const message = error instanceof ApiError || error instanceof Error ? error.message : String(error)
  return (
    <div role="alert" className="result result--error">
      <p>{message}</p>
      {onRetry && (
        <button type="button" onClick={onRetry}>
          Try again
        </button>
      )}
    </div>
  )
}

/** Tickets sold out of capacity, as a bar and in words. */
export function SoldBar({ sold, capacity }: { sold: number; capacity: number }) {
  const percent = capacity > 0 ? Math.round((sold / capacity) * 100) : 0
  return (
    <span className="sold">
      <meter min={0} max={Math.max(capacity, 1)} value={sold} aria-hidden="true" />
      <span>
        {sold.toLocaleString()} / {capacity.toLocaleString()} ({percent}%)
      </span>
    </span>
  )
}
