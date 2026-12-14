import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, onTestFinished } from 'vitest'
import App from '../../src/App'
import { STORAGE_KEYS } from '../../src/constants'
import { jsonResponse } from '../support/fakeApi'
import {
  ADMIN_KEY,
  BOOKING_ID,
  EVENT_ID,
  makeAdminBooking,
  makeAdminEvent,
  makeAdminEventDetail,
  stubAdminApi,
  unauthorized,
} from './fixtures'

function renderAt(path: string, { signedIn = true } = {}) {
  if (signedIn) sessionStorage.setItem(STORAGE_KEYS.adminLoginKey, ADMIN_KEY)
  window.history.replaceState(null, '', path)
  const user = userEvent.setup()
  return { user, ...render(<App />) }
}

const eventsPage = (events = [makeAdminEvent()], nextCursor: string | null = null) => () =>
  jsonResponse(200, { events, nextCursor })

describe('admin sign-in', () => {
  it('checks the login key, keeps it for the tab and shows the dashboard', async () => {
    const calls = stubAdminApi({
      'GET /api/admin/events': (c) => (c.auth === `Bearer ${ADMIN_KEY}` ? eventsPage()() : unauthorized()),
    })
    const { user } = renderAt('/admin', { signedIn: false })

    await user.type(await screen.findByLabelText('Login key'), ADMIN_KEY)
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('link', { name: 'Aurora Nights' })).toBeInTheDocument()
    expect(sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)).toBe(ADMIN_KEY)
    expect(calls.every((c) => c.auth === `Bearer ${ADMIN_KEY}`)).toBe(true)
    expect(document.head.querySelector('meta[name="robots"][content="noindex"]')).not.toBeNull()
  })

  it('rejects a wrong login key without storing it', async () => {
    stubAdminApi({ 'GET /api/admin/events': unauthorized })
    const { user } = renderAt('/admin', { signedIn: false })

    await user.type(await screen.findByLabelText('Login key'), 'wrong-login-key')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('That login key is not valid.')
    expect(sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)).toBeNull()
  })

  it('asks for at least 12 characters before calling the server', async () => {
    const calls = stubAdminApi({})
    const { user } = renderAt('/admin', { signedIn: false })

    await user.type(await screen.findByLabelText('Login key'), 'short')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('A login key has at least 12 characters.')
    expect(calls).toHaveLength(0)
  })

  it('says when the server has the admin API turned off', async () => {
    stubAdminApi({})
    const { user } = renderAt('/admin', { signedIn: false })

    await user.type(await screen.findByLabelText('Login key'), 'any-login-key')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(/not enabled on this server/)
  })

  it('returns to sign-in when the server stops accepting the login key', async () => {
    stubAdminApi({ 'GET /api/admin/events': unauthorized })
    renderAt('/admin')

    expect(await screen.findByLabelText('Login key')).toBeInTheDocument()
    expect(sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)).toBeNull()
  })

  it('signs out', async () => {
    stubAdminApi({ 'GET /api/admin/events': eventsPage() })
    const { user } = renderAt('/admin')
    await user.click(await screen.findByRole('button', { name: 'Sign out' }))

    expect(await screen.findByLabelText('Login key')).toBeInTheDocument()
    expect(sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)).toBeNull()
  })
})

describe('admin tabs', () => {
  /** Stands in for another admin tab of the same origin. */
  function otherTab(key: string | null) {
    const channel = new BroadcastChannel('concert.admin-login-key')
    const received: unknown[] = []
    channel.onmessage = (event: MessageEvent<{ type: string }>) => {
      received.push(event.data)
      if (event.data.type === 'request' && key) channel.postMessage({ type: 'key', key })
    }
    onTestFinished(() => channel.close())
    return received
  }

  it('a tab opened from the dashboard gets the login key from it', async () => {
    otherTab(ADMIN_KEY)
    const calls = stubAdminApi({ 'GET /api/admin/events': eventsPage() })
    renderAt('/admin', { signedIn: false })

    expect(await screen.findByRole('link', { name: 'Aurora Nights' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Login key')).not.toBeInTheDocument()
    expect(sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)).toBe(ADMIN_KEY)
    expect(calls.every((c) => c.auth === `Bearer ${ADMIN_KEY}`)).toBe(true)
  })

  it('asks for the login key when no other admin tab has it', async () => {
    otherTab(null)
    stubAdminApi({})
    renderAt('/admin', { signedIn: false })

    expect(await screen.findByLabelText('Login key')).toBeInTheDocument()
    expect(sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)).toBeNull()
  })

  it('signing out signs out the other admin tabs', async () => {
    const received = otherTab(null)
    stubAdminApi({ 'GET /api/admin/events': eventsPage() })
    const { user } = renderAt('/admin')
    await user.click(await screen.findByRole('button', { name: 'Sign out' }))

    await waitFor(() => expect(received).toContainEqual({ type: 'signed-out' }))
  })

  it('signs out when another admin tab signs out', async () => {
    stubAdminApi({ 'GET /api/admin/events': eventsPage() })
    renderAt('/admin')
    expect(await screen.findByRole('link', { name: 'Aurora Nights' })).toBeInTheDocument()

    const channel = new BroadcastChannel('concert.admin-login-key')
    channel.postMessage({ type: 'signed-out' })
    channel.close()

    expect(await screen.findByLabelText('Login key')).toBeInTheDocument()
    expect(sessionStorage.getItem(STORAGE_KEYS.adminLoginKey)).toBeNull()
  })
})

describe('event dashboard', () => {
  it('shows figures in the event time zone and pages with Next and Previous', async () => {
    const calls = stubAdminApi({
      'GET /api/admin/events': (c) =>
        c.url.includes('cursor=c2')
          ? eventsPage([makeAdminEvent({ id: 'e2', name: 'Second Show' })])()
          : eventsPage([makeAdminEvent()], 'c2')(),
    })
    const { user } = renderAt('/admin')

    const row = (await screen.findByRole('link', { name: 'Aurora Nights' })).closest('tr')!
    expect(row).toHaveTextContent('Sun 14 Mar 2027, 8:00 PM EDT')
    expect(row).toHaveTextContent('25 / 100 (25%)')
    expect(row).toHaveTextContent('$2,500.00')
    expect(screen.getByText('Events 1–1')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('link', { name: 'Second Show' })).toBeInTheDocument()
    expect(screen.getByText('Events 21–21')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Previous' }))
    expect(await screen.findByRole('link', { name: 'Aurora Nights' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Previous' })).toBeDisabled()
    expect(calls.filter((c) => c.url.includes('cursor=')).map((c) => new URL(c.url, 'http://x').searchParams.get('cursor'))).toEqual(['c2'])
  })

  it('shows one event with its categories and its bookings', async () => {
    const calls = stubAdminApi({
      [`GET /api/admin/events/${EVENT_ID}`]: () => jsonResponse(200, { event: makeAdminEventDetail() }),
      'POST /api/admin/bookings/search': () => jsonResponse(200, { bookings: [makeAdminBooking()], nextCursor: null }),
    })
    renderAt(`/admin/events/${EVENT_ID}`)

    const categories = await screen.findByRole('table', { name: 'Ticket categories' })
    expect(within(categories).getByText('Balcony')).toBeInTheDocument()
    expect(await screen.findByText('fan@example.com')).toBeInTheDocument()
    const search = calls.find((c) => c.method === 'POST')!
    expect(search.body).toMatchObject({ eventId: EVENT_ID, limit: 20 })
  })
})

// Typing every field character by character is slow; leave room on a busy machine.
describe('creating an event', { timeout: 15_000 }, () => {
  async function fillForm(user: ReturnType<typeof userEvent.setup>) {
    await user.type(await screen.findByLabelText('Event name'), 'Aurora Nights')
    await user.type(screen.getByLabelText('Venue'), 'Madison Square Garden')
    await user.type(screen.getByLabelText('Date and time at the venue'), '2027-03-14T20:00')
    await user.selectOptions(screen.getByLabelText('Venue time zone'), 'America/New_York')
    const first = screen.getByRole('group', { name: 'Category 1' })
    await user.type(within(first).getByLabelText('Name'), 'Floor')
    await user.type(within(first).getByLabelText('Tickets'), '2000')
    await user.type(within(first).getByLabelText('Price (USD)'), '89.50')
  }

  it('validates prices in the form before sending anything', async () => {
    const calls = stubAdminApi({})
    const { user } = renderAt('/admin/events/new')
    await fillForm(user)
    const price = within(screen.getByRole('group', { name: 'Category 1' })).getByLabelText('Price (USD)')
    await user.clear(price)
    await user.type(price, '89.505')
    await user.click(screen.getByRole('button', { name: 'Create event' }))

    expect(price).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByText(/Enter a price from \$0.01/)).toBeInTheDocument()
    expect(calls).toHaveLength(0)
  })

  it('sends cents, and retries with the same event ID after a network error', async () => {
    let attempts = 0
    const calls = stubAdminApi({
      'POST /api/admin/events': () => {
        attempts++
        if (attempts === 1) return Promise.reject(new TypeError('Failed to fetch'))
        return jsonResponse(201, { event: makeAdminEventDetail() })
      },
      [`GET /api/admin/events/${EVENT_ID}`]: () => jsonResponse(200, { event: makeAdminEventDetail() }),
      'POST /api/admin/bookings/search': () => jsonResponse(200, { bookings: [], nextCursor: null }),
    })
    const { user } = renderAt('/admin/events/new')
    await fillForm(user)
    await user.click(screen.getByRole('button', { name: 'Add category' }))
    const second = screen.getByRole('group', { name: 'Category 2' })
    await user.type(within(second).getByLabelText('Name'), 'Balcony')
    await user.type(within(second).getByLabelText('Tickets'), '100')
    await user.type(within(second).getByLabelText('Price (USD)'), '45')
    expect(screen.getByText(/Capacity 2,100 tickets · \$183,500\.00 if all sell/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Create event' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(/will not be created twice/)
    await user.click(screen.getByRole('button', { name: 'Try again' }))

    expect(await screen.findByRole('heading', { name: 'Aurora Nights' })).toBeInTheDocument()
    expect(window.location.pathname).toBe(`/admin/events/${EVENT_ID}`)
    const posts = calls.filter((c) => c.method === 'POST' && c.url.endsWith('/api/admin/events'))
    expect(posts).toHaveLength(2)
    expect(posts[0].body).toEqual(posts[1].body)
    expect(posts[0].body).toMatchObject({
      name: 'Aurora Nights',
      startsAtLocal: '2027-03-14T20:00',
      timeZone: 'America/New_York',
      categories: [
        { name: 'Floor', quantity: 2000, priceCents: 8950 },
        { name: 'Balcony', quantity: 100, priceCents: 4500 },
      ],
    })
  })

  it('shows the server reason for a rejected event', async () => {
    stubAdminApi({
      'POST /api/admin/events': () =>
        jsonResponse(400, { error: { code: 'INVALID_REQUEST', message: 'The event must start in the future.' } }),
    })
    const { user } = renderAt('/admin/events/new')
    await fillForm(user)
    await user.click(screen.getByRole('button', { name: 'Create event' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('The event must start in the future.')
  })
})

describe('bookings', () => {
  it('searches by email in the request body, never in the URL', async () => {
    const calls = stubAdminApi({
      'POST /api/admin/bookings/search': (c) =>
        jsonResponse(200, { bookings: c.body?.query ? [makeAdminBooking()] : [], nextCursor: null }),
    })
    const { user } = renderAt('/admin/bookings')
    expect(await screen.findByText('No bookings found.')).toBeInTheDocument()

    await user.type(screen.getByLabelText('Booking ID or email'), 'fan@exa')
    expect(await screen.findByText('fan@example.com')).toBeInTheDocument()

    const searches = calls.filter((c) => c.body?.query)
    expect(searches.map((c) => c.body?.query)).toEqual(['fan@exa'])
    expect(calls.every((c) => !c.url.includes('fan'))).toBe(true)
    expect(window.location.href).not.toContain('fan')
    expect(JSON.stringify({ ...sessionStorage, ...localStorage })).not.toContain('fan@exa')
  })

  it('waits for 3 characters before searching', async () => {
    const calls = stubAdminApi({
      'POST /api/admin/bookings/search': () => jsonResponse(200, { bookings: [], nextCursor: null }),
    })
    const { user } = renderAt('/admin/bookings')
    await screen.findByText('No bookings found.')
    await user.type(screen.getByLabelText('Booking ID or email'), 'ab')

    expect(await screen.findByText('Type at least 3 characters to search.')).toBeInTheDocument()
    expect(calls.some((c) => c.body?.query === 'ab')).toBe(false)
  })

  it('pages with the cursor and offers Print for confirmed bookings only', async () => {
    const failed = makeAdminBooking({ id: '9a9a9a9a-0000-4000-8000-000000000000', status: 'payment_failed' })
    const calls = stubAdminApi({
      'POST /api/admin/bookings/search': (c) =>
        c.body?.cursor === 'next-page'
          ? jsonResponse(200, { bookings: [failed], nextCursor: null })
          : jsonResponse(200, { bookings: [makeAdminBooking()], nextCursor: 'next-page' }),
    })
    const { user } = renderAt('/admin/bookings')

    const print = await screen.findByRole('link', { name: 'Print' })
    expect(print).toHaveAttribute('href', `/admin/bookings/${BOOKING_ID}/print`)
    expect(print).toHaveAttribute('target', '_blank')

    await user.click(screen.getByRole('button', { name: 'Next' }))
    const disabled = await screen.findByRole('button', { name: 'Print' })
    expect(disabled).toBeDisabled()
    expect(disabled).toHaveAccessibleDescription('Nothing to print: the payment failed.')
    expect(screen.getByText('Bookings 21–21')).toBeInTheDocument()
    expect(calls.map((c) => c.body?.cursor ?? null)).toEqual([null, 'next-page'])
  })
})

describe('printed tickets', () => {
  it('prints one ticket per admission, numbered, in the event time zone, without the email', async () => {
    stubAdminApi({
      [`GET /api/admin/bookings/${BOOKING_ID}`]: () =>
        jsonResponse(200, {
          booking: makeAdminBooking({
            items: [
              { tier: 'VIP', displayName: 'VIP', quantity: 5, unitPriceCents: 15000, lineTotalCents: 75000 },
              { tier: 'BALCONY', displayName: 'Balcony', quantity: 3, unitPriceCents: 4500, lineTotalCents: 13500 },
            ],
            ticketCount: 8,
          }),
        }),
    })
    renderAt(`/admin/bookings/${BOOKING_ID}/print`)

    const tickets = await screen.findAllByRole('article')
    expect(tickets).toHaveLength(8)
    expect(tickets[0]).toHaveAccessibleName('Ticket 1 of 8, VIP')
    expect(tickets[7]).toHaveAccessibleName('Ticket 8 of 8, Balcony')
    expect(tickets[2]).toHaveTextContent('4B7F6C1E-03')
    expect(tickets[0]).toHaveTextContent('Sun 14 Mar 2027 · 8:00 PM EDT')
    expect(tickets[0]).toHaveTextContent('$150.00')
    expect(document.body).not.toHaveTextContent('fan@example.com')
    expect(screen.queryByRole('navigation')).toBeNull()
    expect(screen.getByRole('button', { name: 'Print tickets' })).toBeInTheDocument()
  })

  it('has nothing to print for a declined payment', async () => {
    stubAdminApi({
      [`GET /api/admin/bookings/${BOOKING_ID}`]: () =>
        jsonResponse(200, { booking: makeAdminBooking({ status: 'payment_failed' }) }),
    })
    renderAt(`/admin/bookings/${BOOKING_ID}/print`)

    expect(await screen.findByRole('heading', { name: 'Nothing to print' })).toBeInTheDocument()
    expect(screen.queryAllByRole('article')).toHaveLength(0)
    expect(screen.queryByRole('button', { name: 'Print tickets' })).toBeNull()
  })

  it('says when the booking does not exist', async () => {
    stubAdminApi({})
    renderAt(`/admin/bookings/${BOOKING_ID}/print`)
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Booking not found' })).toBeInTheDocument())
  })
})
