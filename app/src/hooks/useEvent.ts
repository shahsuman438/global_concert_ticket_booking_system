import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../api/client'
import type { ConcertEvent } from '../api/types'
import { HTTP_STATUS } from '../constants'

export interface EventState {
  /** The event, once loaded. It stays set while a refresh is loading. */
  event: ConcertEvent | null
  isLoading: boolean
  /** Why the latest load failed, or null. */
  error: string | null
  /** True when the server says the event does not exist. */
  isNotFound: boolean
  /** Reloads the event. Existing data stays visible while it loads. */
  refresh: () => Promise<void>
}

/** Loads one event, and reloads it on request. */
export function useEvent(id: string): EventState {
  const [event, setEvent] = useState<ConcertEvent | null>(null)
  const [isLoading, setIsLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [isNotFound, setIsNotFound] = useState(false)
  // Numbers each request, so that a slow answer to an older one is ignored.
  const latestRequestRef = useRef(0)

  const refresh = useCallback(async () => {
    const requestNumber = ++latestRequestRef.current
    const isOutdated = () => requestNumber !== latestRequestRef.current
    setIsLoading(true)

    try {
      const response = await api.getEvent(id)
      if (isOutdated()) return
      setEvent(response.event)
      setError(null)
    } catch (err) {
      if (isOutdated()) return
      if (err instanceof ApiError && err.status === HTTP_STATUS.notFound) {
        setIsNotFound(true)
      } else {
        setError(err instanceof Error ? err.message : 'Request failed')
      }
    }

    setIsLoading(false)
  }, [id])

  useEffect(() => {
    void refresh()
  }, [refresh])

  return { event, isLoading, error, isNotFound, refresh }
}
