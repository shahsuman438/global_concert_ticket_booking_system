import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import App from '../src/App'
import { EVENT_ID, jsonResponse, makeBooking, makeEvent, makeSummary, stubApi } from './support/fakeApi'

type User = ReturnType<typeof userEvent.setup>

const EVENT_PATH = `/events/${EVENT_ID}`
const EMAIL = 'fan@example.com'

function renderAt(path: string) {
  window.history.replaceState(null, '', path)
  const user = userEvent.setup()
  return { user, ...render(<App />) }
}

async function renderEvent() {
  const view = renderAt(EVENT_PATH)
  await screen.findByRole('heading', { name: 'Global Concert 2026' })
  return view
}

const quantity = (tier: string) => screen.getByRole('spinbutton', { name: tier })
const submitButton = () => screen.getByRole('button', { name: /book tickets|booking…/i })
const emailInput = () => screen.getByRole('textbox', { name: 'Email' })

async function setQuantity(user: User, tier: string, value: string) {
  await user.clear(quantity(tier))
  await user.type(quantity(tier), value)
}

/** Enters a valid email and one VIP ticket. */
async function fillForm(user: User) {
  await setQuantity(user, 'VIP', '1')
  await user.type(emailInput(), EMAIL)
}

const networkError = () => Promise.reject(new TypeError('Failed to fetch'))

describe('event list', () => {
  it('shows each event with venue, price and availability', async () => {
    stubApi({
      events: () => [
        makeSummary(),
        makeSummary({ id: 'other', name: 'Full House', availability: 'sold_out', minPriceCents: 5000 }),
      ],
    })
    renderAt('/')

    const first = await screen.findByRole('link', { name: /Global Concert 2026/ })
    expect(first).toHaveAttribute('href', EVENT_PATH)
    expect(within(first).getByText(/Example Arena/)).toBeInTheDocument()
    expect(within(first).getByText('From $10.00')).toBeInTheDocument()
    expect(within(first).getByText('Available')).toBeInTheDocument()

    const soldOut = screen.getByRole('link', { name: /Full House/ })
    expect(within(soldOut).getByText('Sold out')).toBeInTheDocument()
  })

  it('says when there are no events', async () => {
    stubApi({ events: () => [] })
    renderAt('/')
    expect(await screen.findByText('No events are on sale right now.')).toBeInTheDocument()
  })

  it('shows a retry option when events fail to load', async () => {
    let fail = true
    stubApi({
      events: () => {
        if (fail) throw new Error('down')
        return [makeSummary()]
      },
    })
    const { user } = renderAt('/')

    await screen.findByText(/Could not load events/, undefined, { timeout: 3000 })
    fail = false
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByRole('link', { name: /Global Concert 2026/ })).toBeInTheDocument()
  })
})

describe('routing', () => {
  it('opens an event without reloading, and leaves modified clicks to the browser', async () => {
    stubApi({})
    const { user } = renderAt('/')
    const link = await screen.findByRole('link', { name: /Global Concert 2026/ })

    // This listener runs after React's. It records whether the app took over the
    // click, then stops jsdom from attempting a real navigation.
    const takenOver: boolean[] = []
    const record = (e: Event) => {
      takenOver.push(e.defaultPrevented)
      e.preventDefault()
    }
    document.addEventListener('click', record)
    for (const init of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { button: 1 }]) {
      fireEvent.click(link, init)
    }
    document.removeEventListener('click', record)
    expect(takenOver).toEqual([false, false, false, false])
    expect(window.location.pathname).toBe('/')

    await user.click(link)
    expect(window.location.pathname).toBe(EVENT_PATH)
    expect(await screen.findByRole('spinbutton', { name: 'VIP' })).toBeInTheDocument()
  })

  it.each(['/abc', `${EVENT_PATH}/extra`, '/events/not-a-uuid', '/events/00000000-0000-0000-0000-000000000000'])(
    'redirects %s to the not-found page',
    async (path) => {
      stubApi({})
      renderAt(path)

      expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
      expect(window.location.pathname).toBe('/404')
      expect(screen.getByRole('link', { name: 'Back to all events' })).toHaveAttribute('href', '/')
      expect(document.head.querySelector('meta[name="robots"]')).toHaveAttribute('content', 'noindex')
    },
  )

  it('replaces the invalid URL, so Back does not return to it', async () => {
    stubApi({})
    window.history.replaceState(null, '', '/')
    window.history.pushState(null, '', '/abc')
    const entries = window.history.length
    render(<App />)

    await screen.findByRole('heading', { name: 'Page not found' })
    expect(window.history.length).toBe(entries)
  })

  it('shows a retryable error, not "not found", when the API is down', async () => {
    let fail = true
    stubApi({
      event: () => {
        if (fail) throw new Error('down')
        return makeEvent()
      },
    })
    const { user } = renderAt(EVENT_PATH)

    await screen.findByText(/Could not load this event/, undefined, { timeout: 3000 })
    expect(window.location.pathname).toBe(EVENT_PATH)
    fail = false
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByRole('spinbutton', { name: 'VIP' })).toBeInTheDocument()
  })
})

describe('booking page', () => {
  it('starts every tier at zero and keeps a running total', async () => {
    stubApi({})
    const { user } = await renderEvent()

    for (const tier of ['VIP', 'Front Row', 'General Admission']) {
      expect(quantity(tier)).toHaveValue(0)
    }
    expect(screen.getByText('Choose at least one ticket.')).toBeInTheDocument()
    expect(submitButton()).toBeDisabled()

    await setQuantity(user, 'VIP', '5')
    await setQuantity(user, 'Front Row', '3')
    expect(screen.getByText('$650.00')).toBeInTheDocument()
    expect(submitButton()).toBeEnabled()
  })

  it('explains the per-tier and total limits', async () => {
    stubApi({})
    const { user } = await renderEvent()

    await setQuantity(user, 'VIP', '6') // 5 left
    expect(screen.getByText('Only 5 left in this tier.')).toBeInTheDocument()
    expect(submitButton()).toBeDisabled()

    await setQuantity(user, 'VIP', '5')
    await setQuantity(user, 'General Admission', '6')
    expect(screen.getByText('You can book at most 10 tickets in total.')).toBeInTheDocument()
    expect(submitButton()).toBeDisabled()
  })

  it('disables a sold-out tier', async () => {
    stubApi({ event: () => makeEvent({ VIP: 0 }) })
    await renderEvent()

    expect(screen.getByText('Sold out')).toBeInTheDocument()
    expect(quantity('VIP')).toBeDisabled()
  })

  it('closes booking once the event has started', async () => {
    stubApi({ event: () => ({ ...makeEvent(), startsAt: '2020-01-01T00:00:00Z' }) })
    await renderEvent()

    expect(screen.getByText(/Booking closed/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Book tickets' })).not.toBeInTheDocument()
  })

  it('requires a valid email', async () => {
    const api = stubApi({})
    const { user } = await renderEvent()
    await setQuantity(user, 'VIP', '1')
    expect(emailInput()).toHaveAttribute('type', 'email')
    expect(emailInput()).toHaveAttribute('autocomplete', 'email')

    await user.click(submitButton())
    expect(screen.getByRole('alert')).toHaveTextContent('Enter your email address.')
    expect(emailInput()).toHaveFocus()
    expect(emailInput()).toHaveAttribute('aria-invalid', 'true')

    await user.type(emailInput(), 'fan@localhost')
    await user.click(submitButton())
    expect(screen.getByRole('alert')).toHaveTextContent('Enter a valid email address')
    expect(api.bookingCalls).toHaveLength(0)
  })

  it('books several tiers and confirms every line and the email', async () => {
    let resolve!: (r: Response) => void
    const api = stubApi({
      bookingResponses: [() => new Promise<Response>((r) => (resolve = r))],
    })
    const { user } = await renderEvent()
    await setQuantity(user, 'Front Row', '3')
    await setQuantity(user, 'VIP', '5')
    await user.type(emailInput(), ` ${EMAIL} `)
    await user.click(submitButton())

    expect(screen.getByRole('button', { name: 'Booking…' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'Booking…' }))
    expect(api.bookingCalls).toHaveLength(1)
    expect(api.bookingCalls[0].body).toMatchObject({
      eventId: EVENT_ID,
      items: [
        { tier: 'VIP', quantity: 5 },
        { tier: 'FRONT_ROW', quantity: 3 },
      ],
      email: EMAIL,
      simulatePaymentFailure: false,
    })

    resolve(
      jsonResponse(201, {
        booking: makeBooking({
          items: [
            { tier: 'VIP', quantity: 5, unitPriceCents: 10000, lineTotalCents: 50000 },
            { tier: 'FRONT_ROW', quantity: 3, unitPriceCents: 5000, lineTotalCents: 15000 },
          ],
          totalPriceCents: 65000,
        }),
      }),
    )

    const status = await screen.findByRole('status')
    expect(within(status).getByText('5 × VIP: $500.00')).toBeInTheDocument()
    expect(within(status).getByText('3 × Front Row: $150.00')).toBeInTheDocument()
    expect(within(status).getByText('$650.00')).toBeInTheDocument()
    expect(within(status).getByText(EMAIL)).toBeInTheDocument()
    expect(status).toHaveTextContent(`will be sent to ${EMAIL}. This is a demo: the email is simulated`)
    // Availability is refreshed after the attempt.
    await waitFor(() => expect(api.eventCalls()).toBe(2))
    expect(sessionStorage.length).toBe(0)
  })

  it('reports a simulated payment failure', async () => {
    const api = stubApi({
      bookingResponses: [
        () =>
          jsonResponse(402, {
            error: { code: 'PAYMENT_FAILED', message: 'The payment was declined. No tickets were booked.' },
            booking: makeBooking({ status: 'payment_failed' }),
          }),
      ],
    })
    const { user } = await renderEvent()
    await fillForm(user)
    await user.click(screen.getByLabelText('Simulate payment failure (demo)'))
    await user.click(submitButton())

    expect(await screen.findByText('Payment declined')).toBeInTheDocument()
    expect(screen.queryByText(/email is simulated/)).not.toBeInTheDocument()
    expect(api.bookingCalls[0].body).toMatchObject({ simulatePaymentFailure: true })
  })

  it.each([
    ['INSUFFICIENT_INVENTORY', 'Not enough tickets left', 'Only 1 VIP ticket remains.'],
    ['EVENT_CLOSED', 'Booking closed', 'Booking is closed: this event has already started.'],
  ])('reports %s', async (code, title, message) => {
    stubApi({ bookingResponses: [() => jsonResponse(409, { error: { code, message } })] })
    const { user } = await renderEvent()
    await fillForm(user)
    await user.click(submitButton())

    expect(await screen.findByRole('heading', { name: title })).toBeInTheDocument()
    expect(screen.getByText(message)).toBeInTheDocument()
  })
})

describe('idempotency keys', () => {
  it('reuses the key on retry and uses a new key for the next attempt', async () => {
    const api = stubApi({
      bookingResponses: [
        networkError,
        () => jsonResponse(201, { booking: makeBooking() }),
        () => jsonResponse(201, { booking: makeBooking({ id: 'booking-2' }) }),
      ],
    })
    const { user } = await renderEvent()
    await fillForm(user)

    await user.click(submitButton())
    await user.click(await screen.findByRole('button', { name: 'Retry' }))
    await screen.findByText('Booking confirmed')
    await user.click(submitButton())
    await screen.findByText('booking-2')

    const [first, retry, next] = api.bookingCalls.map((c) => c.key)
    expect(first).toBeTruthy()
    expect(retry).toBe(first)
    expect(next).not.toBe(first)
  })

  it('uses a new key when the request changes after a network error', async () => {
    const api = stubApi({
      bookingResponses: [networkError, () => jsonResponse(201, { booking: makeBooking() })],
    })
    const { user } = await renderEvent()
    await fillForm(user)

    await user.click(submitButton())
    await screen.findByRole('button', { name: 'Retry' })
    await user.type(emailInput(), '.au')
    await user.click(submitButton())
    await screen.findByText('Booking confirmed')

    expect(api.bookingCalls[1].key).not.toBe(api.bookingCalls[0].key)
  })

  it('keeps an unresolved attempt across leaving the page', async () => {
    const api = stubApi({
      bookingResponses: [networkError, () => jsonResponse(201, { booking: makeBooking() })],
    })
    const { user } = await renderEvent()
    await fillForm(user)
    await user.click(submitButton())
    await screen.findByRole('button', { name: 'Retry' })

    await user.click(screen.getByRole('link', { name: '← All events' }))
    await screen.findByRole('link', { name: /Global Concert 2026/ })
    act(() => window.history.back())

    await user.click(await screen.findByRole('button', { name: 'Retry' }))
    await screen.findByText('Booking confirmed')
    expect(api.bookingCalls[1]).toEqual(api.bookingCalls[0])
    expect(sessionStorage.length).toBe(0)
  })

  it('stores the attempt before the answer arrives, so a reload cannot lose it', async () => {
    const api = stubApi({
      bookingResponses: [
        () => new Promise<Response>(() => {}),
        () => jsonResponse(201, { booking: makeBooking() }),
      ],
    })
    const view = await renderEvent()
    await fillForm(view.user)
    await view.user.click(submitButton())
    view.unmount()

    const { user } = await renderEvent()
    // The form is filled in as it was, and submitting it again reuses the key.
    expect(quantity('VIP')).toHaveValue(1)
    expect(emailInput()).toHaveValue(EMAIL)
    await user.click(submitButton())
    await screen.findByText('Booking confirmed')
    expect(api.bookingCalls[1].key).toBe(api.bookingCalls[0].key)
  })
})
