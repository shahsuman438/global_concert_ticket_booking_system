import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import App from '../src/App'
import { EVENT_ID, jsonResponse, makeSummary, stubApi } from './support/fakeApi'
import { scrollToEnd } from './support/observer'

const page = (names: string[], nextCursor: string | null = null) =>
  jsonResponse(200, {
    events: names.map((name) => makeSummary({ id: name === 'First' ? EVENT_ID : name, name })),
    nextCursor,
  })

/** Three events, one per page. */
const threePages = (params: URLSearchParams) => {
  if (params.get('cursor') === 'c2') return page(['Third'])
  if (params.get('cursor') === 'c1') return page(['Second'], 'c2')
  return page(['First'], 'c1')
}

function renderAt(path: string) {
  window.history.replaceState(null, '', path)
  const user = userEvent.setup()
  render(<App />)
  return user
}

const names = () => screen.queryAllByRole('heading', { level: 2 }).map((h) => h.textContent)
const nameBox = () => screen.getByRole('searchbox', { name: 'Event name' })
const dateBox = () => screen.getByLabelText('Date')
const loadMore = () => screen.getByRole('button', { name: 'Load more' })

describe('lazy loading', () => {
  it('loads a page each time the end comes into view, until the last one', async () => {
    const api = stubApi({ list: threePages })
    renderAt('/')
    await screen.findByRole('heading', { name: 'First' })
    expect(api.listCalls()).toBe(1)

    scrollToEnd()
    scrollToEnd() // a second signal while the page is loading
    await screen.findByRole('heading', { name: 'Second' })
    expect(api.listCalls()).toBe(2)

    scrollToEnd()
    await screen.findByText('You have reached the end of the list.')
    expect(names()).toEqual(['First', 'Second', 'Third'])
    expect(api.listQueries.map((q) => q.get('cursor'))).toEqual([null, 'c1', 'c2'])
    expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument()
    scrollToEnd()
    expect(api.listCalls()).toBe(3)
  })

  it('also loads with the button', async () => {
    stubApi({ list: threePages })
    const user = renderAt('/')
    await screen.findByRole('heading', { name: 'First' })

    await user.click(loadMore())
    expect(await screen.findByRole('heading', { name: 'Second' })).toBeInTheDocument()
  })

  it('keeps the loaded events when a page fails, and retries only that page', async () => {
    let fail = true
    const api = stubApi({
      list: (params) =>
        params.get('cursor') && fail
          ? jsonResponse(400, { error: { code: 'INVALID_REQUEST', message: 'no' } })
          : threePages(params),
    })
    const user = renderAt('/')
    await screen.findByRole('heading', { name: 'First' })
    scrollToEnd()

    await screen.findByText(/Could not load more events/)
    expect(names()).toEqual(['First'])
    scrollToEnd() // must not retry by itself
    expect(api.listCalls()).toBe(2)

    fail = false
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    await screen.findByRole('heading', { name: 'Second' })
    expect(api.listQueries.map((q) => q.get('cursor'))).toEqual([null, 'c1', 'c1'])
  })

  it('keeps the loaded events and scroll position across a visit to an event', async () => {
    const api = stubApi({ list: threePages })
    const scrollTo = vi.spyOn(window, 'scrollTo')
    const user = renderAt('/')
    await screen.findByRole('heading', { name: 'First' })
    await user.click(loadMore())
    await screen.findByRole('heading', { name: 'Second' })

    vi.stubGlobal('scrollY', 640)
    await user.click(screen.getByRole('link', { name: /First/ }))
    const back = await screen.findByRole('link', { name: '← All events' })
    scrollTo.mockClear()
    await user.click(back)

    await waitFor(() => expect(names()).toEqual(['First', 'Second']))
    expect(scrollTo).toHaveBeenLastCalledWith(0, 640)
    expect(api.listCalls()).toBe(2)
  })
})

describe('search', () => {
  it('debounces typing into one request and puts the search in the URL', async () => {
    const api = stubApi({})
    const user = renderAt('/')
    await screen.findByRole('link', { name: /Global Concert 2026/ })

    await user.type(nameBox(), 'neon tour ')
    await waitFor(() => expect(api.listCalls()).toBe(2))
    expect(api.listQueries[1].get('q')).toBe('neon tour')
    expect(window.location.search).toBe('?q=neon+tour')
    // The space being typed is not lost when the URL catches up.
    expect(nameBox()).toHaveValue('neon tour ')
  })

  it('asks for the whole local day, together with the name', async () => {
    const api = stubApi({})
    renderAt('/?q=neon')
    await screen.findByRole('link', { name: /Global Concert 2026/ })

    fireEvent.change(dateBox(), { target: { value: '2027-03-14' } })
    await waitFor(() => expect(api.listCalls()).toBe(2))
    expect(Object.fromEntries(api.listQueries[1])).toEqual({
      q: 'neon',
      startsFrom: new Date(2027, 2, 14).toISOString(),
      startsBefore: new Date(2027, 2, 15).toISOString(),
    })
  })

  it('restores the search from the URL and ignores an impossible date', async () => {
    const api = stubApi({})
    renderAt('/?q=copper&date=2027-02-30')
    await screen.findByRole('link', { name: /Global Concert 2026/ })

    expect(nameBox()).toHaveValue('copper')
    expect(dateBox()).toHaveValue('')
    expect(Object.fromEntries(api.listQueries[0])).toEqual({ q: 'copper' })
  })

  it('says when nothing matches, and clears the search', async () => {
    const api = stubApi({ list: (params) => (params.get('q') ? page([]) : page(['First'])) })
    const user = renderAt('/?q=nothing&date=2027-01-01')
    await screen.findByText('No events found.')

    await user.click(screen.getByRole('button', { name: 'Clear search' }))
    await screen.findByRole('heading', { name: 'First' })
    expect(window.location.search).toBe('')
    expect(nameBox()).toHaveValue('')
    expect(dateBox()).toHaveValue('')
    expect(api.listCalls()).toBe(2)
  })

  it('never shows a late answer to an older search', async () => {
    let answerOld!: (r: Response) => void
    stubApi({
      list: (params) =>
        params.get('q') === 'old' ? new Promise<Response>((resolve) => (answerOld = resolve)) : page(['New result']),
    })
    const user = renderAt('/?q=old')
    await user.clear(nameBox())
    await user.type(nameBox(), 'new')
    await screen.findByRole('heading', { name: 'New result' })

    await act(async () => answerOld(page(['Old result'])))
    expect(names()).toEqual(['New result'])
  })

  it('lazy loads search results with the same filters', async () => {
    const api = stubApi({ list: threePages })
    renderAt('/?q=tour')
    await screen.findByRole('heading', { name: 'First' })

    scrollToEnd()
    await screen.findByRole('heading', { name: 'Second' })
    expect(Object.fromEntries(api.listQueries[1])).toEqual({ q: 'tour', cursor: 'c1' })
  })
})
