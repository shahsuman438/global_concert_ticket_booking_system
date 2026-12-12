import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../api/client'
import type { ConcertEvent } from '../api/types'

export interface EventState {
  event: ConcertEvent | null
  loading: boolean
  error: string | null
  notFound: boolean
  /** Reloads the event. Existing data stays visible while it loads. */
  refresh: () => Promise<void>
}

export function useEvent(id: string): EventState {
  const [event, setEvent] = useState<ConcertEvent | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [notFound, setNotFound] = useState(false)
  // Only the newest request may update the state.
  const latestRef = useRef(0)

  const refresh = useCallback(async () => {
    const request = ++latestRef.current
    setLoading(true)
    try {
      const res = await api.getEvent(id)
      if (request !== latestRef.current) return
      setEvent(res.event)
      setError(null)
    } catch (err) {
      if (request !== latestRef.current) return
      if (err instanceof ApiError && err.status === 404) {
        setNotFound(true)
      } else {
        setError(err instanceof Error ? err.message : 'Request failed')
      }
    }
    setLoading(false)
  }, [id])

  useEffect(() => {
    void refresh()
  }, [refresh])

  return { event, loading, error, notFound, refresh }
}
