import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import App from './App'
import { jsonResponse, makeBooking, makeEvent, stubApi } from './test/fakeApi'

async function renderApp() {
  const user = userEvent.setup()
  render(<App />)
  await screen.findByRole('heading', { name: 'Global Concert 2026' })
  return user
}

function quantityInput() {
  return screen.getByLabelText('Quantity')
}

function submitButton() {
  return screen.getByRole('button', { name: /book tickets|booking…/i })
}

async function setQuantity(user: ReturnType<typeof userEvent.setup>, value: string) {
  await user.clear(quantityInput())
  if (value) await user.type(quantityInput(), value)
}

describe('booking screen', () => {
  it('shows all tiers with USD prices and availability', async () => {
    stubApi({})
    await renderApp()

    const tiers = screen.getByRole('group', { name: 'Ticket tier' })
    expect(within(tiers).getByText('VIP')).toBeInTheDocument()
    expect(within(tiers).getByText('$100.00')).toBeInTheDocument()
    expect(within(tiers).getByText('Front Row')).toBeInTheDocument()
    expect(within(tiers).getByText('$50.00')).toBeInTheDocument()
    expect(within(tiers).getByText('General Admission')).toBeInTheDocument()
    expect(within(tiers).getByText('$10.00')).toBeInTheDocument()
    expect(within(tiers).getByText('5 of 50 left')).toBeInTheDocument()
  })

  it('marks sold-out tiers and selects the first available tier', async () => {
    stubApi({ events: () => [makeEvent({ VIP: 0 })] })
    await renderApp()

    expect(screen.getByText('Sold out')).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /VIP/ })).toBeDisabled()
    expect(screen.getByRole('radio', { name: /Front Row/ })).toBeChecked()
  })

  it('updates the estimated total and validates quantity', async () => {
    stubApi({})
    const user = await renderApp()

    await setQuantity(user, '3')
    expect(screen.getByText('$300.00')).toBeInTheDocument()

    await setQuantity(user, '6') // VIP has 5 left
    expect(screen.getByText('Only 5 left in this tier.')).toBeInTheDocument()
    expect(submitButton()).toBeDisabled()

    await user.click(screen.getByRole('radio', { name: /General Admission/ }))
    await setQuantity(user, '11')
    expect(screen.getByText('You can book at most 10 tickets at a time.')).toBeInTheDocument()
    expect(submitButton()).toBeDisabled()

    await setQuantity(user, '0')
    expect(screen.getByText('Enter a whole number from 1 to 10.')).toBeInTheDocument()
    expect(submitButton()).toBeDisabled()
  })

  it('disables the form while a booking is pending and shows the confirmation', async () => {
    let resolve!: (r: Response) => void
    const api = stubApi({
      bookingResponses: [() => new Promise<Response>((r) => (resolve = r))],
    })
    const user = await renderApp()

    await setQuantity(user, '2')
    await user.click(submitButton())

    expect(screen.getByRole('button', { name: 'Booking…' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'Booking…' }))
    expect(api.bookingCalls).toHaveLength(1)

    resolve(jsonResponse(201, { booking: makeBooking({ quantity: 2, totalPriceCents: 20000 }) }))

    const status = await screen.findByRole('status')
    expect(within(status).getByText('Booking confirmed')).toBeInTheDocument()
    expect(within(status).getByText('$200.00')).toBeInTheDocument()
    expect(api.bookingCalls[0].body).toMatchObject({ tier: 'VIP', quantity: 2, simulatePaymentFailure: false })
    // Availability is refreshed after the attempt.
    await waitFor(() => expect(api.eventCalls()).toBe(2))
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
    const user = await renderApp()

    await user.click(screen.getByLabelText('Simulate payment failure (demo)'))
    await user.click(submitButton())

    expect(await screen.findByText('Payment declined')).toBeInTheDocument()
    expect(api.bookingCalls[0].body).toMatchObject({ simulatePaymentFailure: true })
  })

  it('reports insufficient inventory', async () => {
    stubApi({
      bookingResponses: [
        () => jsonResponse(409, { error: { code: 'INSUFFICIENT_INVENTORY', message: 'Only 1 VIP ticket remains.' } }),
      ],
    })
    const user = await renderApp()

    await user.click(submitButton())

    expect(await screen.findByText('Not enough tickets left')).toBeInTheDocument()
    expect(screen.getByText('Only 1 VIP ticket remains.')).toBeInTheDocument()
  })

  it('reuses the idempotency key on retry and uses a new key for the next attempt', async () => {
    const api = stubApi({
      bookingResponses: [
        () => Promise.reject(new TypeError('Failed to fetch')),
        () => jsonResponse(201, { booking: makeBooking() }),
        () => jsonResponse(201, { booking: makeBooking({ id: 'booking-2' }) }),
      ],
    })
    const user = await renderApp()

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
      bookingResponses: [
        () => Promise.reject(new TypeError('Failed to fetch')),
        () => jsonResponse(201, { booking: makeBooking({ quantity: 2 }) }),
      ],
    })
    const user = await renderApp()

    await user.click(submitButton())
    await screen.findByRole('button', { name: 'Retry' })
    await setQuantity(user, '2')
    await user.click(submitButton())
    await screen.findByText('Booking confirmed')

    expect(api.bookingCalls[1].key).not.toBe(api.bookingCalls[0].key)
  })

  it('shows a retry option when events fail to load', async () => {
    let fail = true
    stubApi({
      events: () => {
        if (fail) throw new Error('down')
        return [makeEvent()]
      },
    })
    const user = userEvent.setup()
    render(<App />)

    await screen.findByText(/Could not load events/)
    fail = false
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByRole('heading', { name: 'Global Concert 2026' })).toBeInTheDocument()
  })
})
