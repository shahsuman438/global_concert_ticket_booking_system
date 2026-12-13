import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '../api/client'
import type { EventSummary } from '../api/types'
import { searchParams, type Search } from '../search'

export interface EventListState {
  events: EventSummary[]
  isLoading: boolean
  /** Why the latest page failed to load, or null. */
  error: string | null
  /** True once the last page has been loaded. */
  isComplete: boolean
  /** Loads the next page, or retries the one that failed. */
  loadMore: () => Promise<void>
}

/**
 * The paging state of one search. A new search gets a new pager, and an answer
 * that arrives for an old pager is dropped.
 */
interface Pager {
  /** The search's API parameters as a string: equal keys mean the same search. */
  key: string
  params: URLSearchParams
  /** Where the next page starts; null for the first page. */
  cursor: string | null
  isBusy: boolean
  isComplete: boolean
  /** Cancels the pager's requests when the search changes. */
  controller: AbortController
}

type ListData = Omit<EventListState, 'loadMore'>

const initialData: ListData = { events: [], isLoading: true, error: null, isComplete: false }

function createPager(key: string): Pager {
  return {
    key,
    params: new URLSearchParams(key),
    cursor: null,
    isBusy: false,
    isComplete: false,
    controller: new AbortController(),
  }
}

/**
 * Upcoming events matching a search, loaded a page at a time. It fetches
 * nothing while `enabled` is false.
 */
export function useEventList(search: Search, enabled: boolean): EventListState {
  const searchKey = searchParams(search).toString()
  // The data is tagged with its search, so a stale list is never shown for a new one.
  const [data, setData] = useState({ searchKey, ...initialData })
  const pagerRef = useRef<Pager | null>(null)

  const loadMore = useCallback(async () => {
    const pager = pagerRef.current
    if (!pager || pager.isBusy || pager.isComplete) return

    pager.isBusy = true
    setData((d) => ({ ...d, isLoading: true, error: null }))

    const query = new URLSearchParams(pager.params)
    if (pager.cursor) query.set('cursor', pager.cursor)

    try {
      const page = await api.listEvents(query, pager.controller.signal)
      const isReplaced = pagerRef.current !== pager
      if (isReplaced) return

      pager.cursor = page.nextCursor
      pager.isComplete = page.nextCursor === null
      setData((d) => ({
        ...d,
        events: [...d.events, ...page.events],
        isLoading: false,
        isComplete: pager.isComplete,
      }))
    } catch (err) {
      const isReplaced = pagerRef.current !== pager
      if (isReplaced) return

      const message = err instanceof Error ? err.message : 'Request failed'
      setData((d) => ({ ...d, isLoading: false, error: message }))
    } finally {
      pager.isBusy = false
    }
  }, [])

  // Start over whenever the search changes (and the list is in use).
  useEffect(() => {
    const isSameSearch = pagerRef.current?.key === searchKey
    if (!enabled || isSameSearch) return

    pagerRef.current?.controller.abort()
    pagerRef.current = createPager(searchKey)
    setData({ searchKey, ...initialData })
    void loadMore()
  }, [enabled, searchKey, loadMore])

  // Until the effect runs, the data still belongs to the previous search.
  const current = data.searchKey === searchKey ? data : initialData
  return {
    events: current.events,
    isLoading: current.isLoading,
    error: current.error,
    isComplete: current.isComplete,
    loadMore,
  }
}
