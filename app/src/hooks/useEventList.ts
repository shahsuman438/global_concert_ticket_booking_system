import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '../api/client'
import type { EventSummary } from '../api/types'
import { searchParams, type Search } from '../search'

export interface EventListState {
  events: EventSummary[]
  loading: boolean
  /** Why the latest page failed to load, or null. */
  error: string | null
  /** True once the last page has been loaded. */
  done: boolean
  /** Loads the next page, or retries the one that failed. */
  loadMore: () => Promise<void>
}

/** The paging state of one search. A new search gets a new one. */
interface Pager {
  key: string
  params: URLSearchParams
  cursor: string | null
  busy: boolean
  done: boolean
  controller: AbortController
}

type Loaded = Omit<EventListState, 'loadMore'>

const empty: Loaded = { events: [], loading: true, error: null, done: false }

/**
 * Upcoming events matching a search, loaded a page at a time. It is held above
 * the pages so that the loaded events survive a visit to a booking page, and it
 * fetches nothing while `enabled` is false.
 */
export function useEventList(search: Search, enabled: boolean): EventListState {
  const params = searchParams(search)
  const key = params.toString()
  const [state, setState] = useState({ key, ...empty })
  const pagerRef = useRef<Pager | null>(null)

  const loadMore = useCallback(async () => {
    const pager = pagerRef.current
    if (!pager || pager.busy || pager.done) return
    pager.busy = true
    setState((s) => ({ ...s, loading: true, error: null }))

    const query = new URLSearchParams(pager.params)
    if (pager.cursor) query.set('cursor', pager.cursor)
    try {
      const page = await api.listEvents(query, pager.controller.signal)
      // A newer search has replaced this one: drop its late answer.
      if (pagerRef.current !== pager) return
      pager.cursor = page.nextCursor
      pager.done = page.nextCursor === null
      setState((s) => ({ ...s, events: [...s.events, ...page.events], loading: false, done: pager.done }))
    } catch (err) {
      if (pagerRef.current !== pager) return
      const message = err instanceof Error ? err.message : 'Request failed'
      setState((s) => ({ ...s, loading: false, error: message }))
    } finally {
      pager.busy = false
    }
  }, [])

  useEffect(() => {
    if (!enabled || pagerRef.current?.key === key) return
    pagerRef.current?.controller.abort()
    pagerRef.current = {
      key,
      params: new URLSearchParams(key),
      cursor: null,
      busy: false,
      done: false,
      controller: new AbortController(),
    }
    setState({ key, ...empty })
    void loadMore()
  }, [enabled, key, loadMore])

  // Until the effect runs, the state still belongs to the previous search.
  const current = state.key === key ? state : empty
  return { events: current.events, loading: current.loading, error: current.error, done: current.done, loadMore }
}
