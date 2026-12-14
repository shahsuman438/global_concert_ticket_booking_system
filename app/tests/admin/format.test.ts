import { describe, expect, it } from 'vitest'
import { admissions, formatEventDate, formatEventTime, pageRange, parseDollars } from '../../src/admin/format'
import { makeAdminBooking } from './fixtures'

describe('parseDollars', () => {
  it.each([
    ['89.50', 8950],
    ['89.5', 8950],
    ['$89.50', 8950],
    ['  12 ', 1200],
    ['0.01', 1],
    ['1,250.00', 125000],
    ['10000', 1000000],
  ])('reads %s as %i cents', (text, cents) => {
    expect(parseDollars(text)).toBe(cents)
  })

  it.each(['', 'abc', '89.505', '-1', '1e3', '123456', '.5', '12.'])('rejects %s', (text) => {
    expect(parseDollars(text)).toBeNull()
  })
})

describe('admissions', () => {
  it('numbers one ticket per admission in item order', () => {
    const tickets = admissions(
      makeAdminBooking({
        id: '4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10',
        items: [
          { tier: 'VIP', displayName: 'VIP', quantity: 5, unitPriceCents: 15000, lineTotalCents: 75000 },
          { tier: 'BALCONY', displayName: 'Balcony', quantity: 3, unitPriceCents: 4500, lineTotalCents: 13500 },
        ],
      }),
    )
    expect(tickets).toHaveLength(8)
    expect(tickets[0]).toMatchObject({ number: 1, count: 8, ticketNumber: '4B7F6C1E-01', displayName: 'VIP' })
    expect(tickets[7]).toMatchObject({ number: 8, ticketNumber: '4B7F6C1E-08', displayName: 'Balcony' })
  })
})

describe('event time at the venue', () => {
  it('uses the event time zone, not the browser one', () => {
    // 01:00 UTC on 15 March is 9:00 PM the day before in New York (EDT).
    expect(formatEventDate('2027-03-15T01:00:00Z', 'America/New_York')).toBe('Sun 14 Mar 2027')
    expect(formatEventTime('2027-03-15T01:00:00Z', 'America/New_York')).toBe('9:00 PM EDT')
    expect(formatEventTime('2027-01-15T01:00:00Z', 'America/New_York')).toBe('8:00 PM EST')
  })

  it('falls back to UTC for a zone the browser does not know', () => {
    expect(formatEventTime('2027-03-15T01:00:00Z', 'Mars/Base')).toBe('1:00 AM UTC')
  })
})

describe('pageRange', () => {
  it('states the page range', () => {
    expect(pageRange('Bookings', 1, 20, 20)).toBe('Bookings 21–40')
    expect(pageRange('Bookings', 0, 20, 3)).toBe('Bookings 1–3')
    expect(pageRange('Bookings', 0, 20, 0)).toBeNull()
  })
})
