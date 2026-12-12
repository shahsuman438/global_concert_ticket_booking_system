import { useCallback, useEffect, useState } from 'react'
import { api } from '../api/client'
import type { ConcertEvent } from '../api/types'

export interface EventsState {
  events: ConcertEvent[] | null
  loading: boolean
  error: string | null
  /** Reloads the catalog. Existing data stays visible while it loads. */
  refresh: () => Promise<void>
}

export function useEvents(): EventsState {
  const [events, setEvents] = useState<ConcertEvent[] | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.listEvents()
      setEvents(res.events)
      setError(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Request failed')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void refresh()
  }, [refresh])

  return { events, loading, error, refresh }
}
