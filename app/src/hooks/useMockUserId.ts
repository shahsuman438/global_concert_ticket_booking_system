import { useState } from 'react'
import { newId } from '../utils'

const STORAGE_KEY = 'concert.mockUserId'

/**
 * A stable demo identity, persisted in localStorage so retries after a reload
 * share the same idempotency scope. This is not authentication.
 */
export function useMockUserId(): string {
  const [id] = useState(() => {
    try {
      const existing = localStorage.getItem(STORAGE_KEY)
      if (existing) return existing
      const created = newId()
      localStorage.setItem(STORAGE_KEY, created)
      return created
    } catch {
      // Storage can be unavailable (e.g. privacy mode); fall back to a per-session id.
      return newId()
    }
  })
  return id
}
