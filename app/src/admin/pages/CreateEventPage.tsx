import { useMemo, useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../../api/client'
import { EVENT_LIMITS, HTTP_STATUS, ROUTES } from '../../constants'
import { Link } from '../../router/Link'
import { navigate } from '../../router/navigation'
import { formatCents, newId } from '../../utils'
import { adminApi } from '../adminClient'
import { parseDollars, timeZoneNames } from '../format'
import type { CreateEventRequest } from '../types'

interface CategoryRow {
  key: number
  name: string
  quantity: string
  price: string
}

interface Draft {
  name: string
  venue: string
  startsAtLocal: string
  timeZone: string
  categories: CategoryRow[]
}

type Errors = Partial<Record<string, string>>

const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'

function emptyRow(key: number): CategoryRow {
  return { key, name: '', quantity: '', price: '' }
}

function parseQuantity(text: string): number | null {
  if (!/^\d{1,6}$/.test(text.trim())) return null
  const n = Number(text.trim())
  return n >= 1 && n <= EVENT_LIMITS.maxQuantity ? n : null
}

/** Checks the form. Returns the request, or the message for each field in error. */
function validateDraft(id: string, d: Draft): { request?: CreateEventRequest; errors: Errors } {
  const errors: Errors = {}
  const name = d.name.trim()
  const venue = d.venue.trim()
  if (!name || name.length > EVENT_LIMITS.maxNameLength) errors.name = `Enter a name of up to ${EVENT_LIMITS.maxNameLength} characters.`
  if (!venue || venue.length > EVENT_LIMITS.maxNameLength) errors.venue = `Enter a venue of up to ${EVENT_LIMITS.maxNameLength} characters.`
  if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(d.startsAtLocal)) errors.startsAtLocal = 'Enter the date and time at the venue.'

  const seen = new Set<string>()
  const categories = d.categories.map((row) => {
    const rowName = row.name.trim()
    const quantity = parseQuantity(row.quantity)
    const priceCents = parseDollars(row.price)
    if (!rowName || rowName.length > EVENT_LIMITS.maxCategoryNameLength) {
      errors[`name-${row.key}`] = `Enter a name of up to ${EVENT_LIMITS.maxCategoryNameLength} characters.`
    } else if (seen.has(rowName.toLowerCase())) {
      errors[`name-${row.key}`] = 'Another category has this name.'
    }
    seen.add(rowName.toLowerCase())
    if (quantity === null) errors[`quantity-${row.key}`] = `Enter a whole number from 1 to ${EVENT_LIMITS.maxQuantity.toLocaleString()}.`
    if (priceCents === null || priceCents < 1 || priceCents > EVENT_LIMITS.maxPriceCents) {
      errors[`price-${row.key}`] = 'Enter a price from $0.01 to $10,000.00, e.g. 89.50.'
    }
    return { name: rowName, quantity: quantity ?? 0, priceCents: priceCents ?? 0 }
  })
  if (Object.keys(errors).length > 0) return { errors }
  return {
    errors,
    request: { id, name, venue, startsAtLocal: d.startsAtLocal, timeZone: d.timeZone, categories },
  }
}

type SubmitState =
  | { kind: 'idle' }
  | { kind: 'saving' }
  | { kind: 'rejected'; message: string }
  | { kind: 'retryable'; message: string }

/** The admin creates an event and its ticket categories. */
export function CreateEventPage() {
  // One ID per form: a retry or a double click cannot create a second event.
  const [eventId] = useState(newId)
  const nextKey = useRef(1)
  const [draft, setDraft] = useState<Draft>({
    name: '',
    venue: '',
    startsAtLocal: '',
    timeZone: browserZone,
    categories: [emptyRow(0)],
  })
  const [errors, setErrors] = useState<Errors>({})
  const [submit, setSubmit] = useState<SubmitState>({ kind: 'idle' })
  const zones = useMemo(timeZoneNames, [])

  const totals = draft.categories.reduce(
    (t, row) => {
      const qty = parseQuantity(row.quantity) ?? 0
      return { tickets: t.tickets + qty, cents: t.cents + qty * (parseDollars(row.price) ?? 0) }
    },
    { tickets: 0, cents: 0 },
  )

  function update(patch: Partial<Draft>) {
    setDraft((d) => ({ ...d, ...patch }))
  }

  function updateRow(key: number, patch: Partial<CategoryRow>) {
    setDraft((d) => ({ ...d, categories: d.categories.map((r) => (r.key === key ? { ...r, ...patch } : r)) }))
  }

  function addRow() {
    const key = nextKey.current++
    setDraft((d) => ({ ...d, categories: [...d.categories, emptyRow(key)] }))
  }

  function removeRow(key: number) {
    setDraft((d) => ({ ...d, categories: d.categories.filter((r) => r.key !== key) }))
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (submit.kind === 'saving') return
    const { request, errors: found } = validateDraft(eventId, draft)
    setErrors(found)
    if (!request) {
      setSubmit({ kind: 'idle' })
      return
    }
    setSubmit({ kind: 'saving' })
    try {
      const { event } = await adminApi.createEvent(request)
      navigate(ROUTES.adminEvent(event.id))
    } catch (err) {
      const isDefinitive =
        err instanceof ApiError && err.status >= 400 && err.status < HTTP_STATUS.firstServerError
      setSubmit(
        isDefinitive
          ? { kind: 'rejected', message: err.message }
          : { kind: 'retryable', message: 'The event may not have been saved. Try again: it will not be created twice.' },
      )
    }
  }

  const fieldProps = (id: string) => ({
    id,
    'aria-invalid': errors[id] ? true : undefined,
    'aria-describedby': errors[id] ? `${id}-error` : undefined,
  })
  const fieldError = (id: string) =>
    errors[id] && (
      <p id={`${id}-error`} className="field__error">
        {errors[id]}
      </p>
    )

  return (
    <>
      <Link href={ROUTES.admin} back className="back">
        ← All events
      </Link>
      <h1>New event</h1>
      <form className="admin-form" onSubmit={handleSubmit} noValidate>
        <div className="field">
          <label htmlFor="name">Event name</label>
          <input {...fieldProps('name')} value={draft.name} maxLength={EVENT_LIMITS.maxNameLength} onChange={(e) => update({ name: e.target.value })} />
          {fieldError('name')}
        </div>
        <div className="field">
          <label htmlFor="venue">Venue</label>
          <input {...fieldProps('venue')} value={draft.venue} maxLength={EVENT_LIMITS.maxNameLength} onChange={(e) => update({ venue: e.target.value })} />
          {fieldError('venue')}
        </div>
        <div className="field-row">
          <div className="field">
            <label htmlFor="startsAtLocal">Date and time at the venue</label>
            <input
              {...fieldProps('startsAtLocal')}
              type="datetime-local"
              value={draft.startsAtLocal}
              onChange={(e) => update({ startsAtLocal: e.target.value })}
            />
            {fieldError('startsAtLocal')}
          </div>
          <div className="field">
            <label htmlFor="timeZone">Venue time zone</label>
            <select id="timeZone" value={draft.timeZone} onChange={(e) => update({ timeZone: e.target.value })}>
              {zones.map((z) => (
                <option key={z} value={z}>
                  {z}
                </option>
              ))}
            </select>
          </div>
        </div>

        <fieldset className="categories">
          <legend>Ticket categories</legend>
          {draft.categories.map((row, i) => {
            const n = i + 1
            return (
              <div className="category-row" key={row.key} role="group" aria-label={`Category ${n}`}>
                <div className="field">
                  <label htmlFor={`name-${row.key}`}>Name</label>
                  <input
                    {...fieldProps(`name-${row.key}`)}
                    value={row.name}
                    maxLength={EVENT_LIMITS.maxCategoryNameLength}
                    placeholder="e.g. Balcony"
                    onChange={(e) => updateRow(row.key, { name: e.target.value })}
                  />
                  {fieldError(`name-${row.key}`)}
                </div>
                <div className="field">
                  <label htmlFor={`quantity-${row.key}`}>Tickets</label>
                  <input
                    {...fieldProps(`quantity-${row.key}`)}
                    inputMode="numeric"
                    value={row.quantity}
                    onChange={(e) => updateRow(row.key, { quantity: e.target.value })}
                  />
                  {fieldError(`quantity-${row.key}`)}
                </div>
                <div className="field">
                  <label htmlFor={`price-${row.key}`}>Price (USD)</label>
                  <div className="money-input">
                    <span aria-hidden="true">$</span>
                    <input
                      {...fieldProps(`price-${row.key}`)}
                      inputMode="decimal"
                      value={row.price}
                      placeholder="89.50"
                      onChange={(e) => updateRow(row.key, { price: e.target.value })}
                    />
                  </div>
                  {fieldError(`price-${row.key}`)}
                </div>
                <div className="category-row__actions">
                  <button
                    type="button"
                    className="button--secondary"
                    onClick={() => removeRow(row.key)}
                    disabled={draft.categories.length === 1}
                    aria-label={`Remove category ${n}`}
                  >
                    Remove
                  </button>
                </div>
              </div>
            )
          })}
          <button
            type="button"
            className="button--secondary"
            onClick={addRow}
            disabled={draft.categories.length >= EVENT_LIMITS.maxCategories}
          >
            Add category
          </button>
        </fieldset>

        <p className="total" aria-live="polite">
          Capacity {totals.tickets.toLocaleString()} tickets · {formatCents(totals.cents)} if all sell
        </p>

        {submit.kind === 'rejected' && (
          <p role="alert" className="result result--error">
            {submit.message}
          </p>
        )}
        {submit.kind === 'retryable' && (
          <p role="alert" className="result result--warning">
            {submit.message}
          </p>
        )}
        <button type="submit" disabled={submit.kind === 'saving'}>
          {submit.kind === 'saving' ? 'Creating…' : submit.kind === 'retryable' ? 'Try again' : 'Create event'}
        </button>
      </form>
    </>
  )
}
