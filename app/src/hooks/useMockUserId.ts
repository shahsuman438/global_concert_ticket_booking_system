import { useState } from 'react'
import { STORAGE_KEYS } from '../constants'
import { newId } from '../utils'

/** The saved ID, or a new one that is saved for next time. */
function loadOrCreateMockUserId(): string {
  try {
    const saved = localStorage.getItem(STORAGE_KEYS.mockUserId)
    if (saved) return saved

    const created = newId()
    localStorage.setItem(STORAGE_KEYS.mockUserId, created)
    return created
  } catch {
    // Storage can be unavailable (e.g. privacy mode); fall back to a per-session ID.
    return newId()
  }
}

/**
 * A stable demo identity, persisted in localStorage so retries after a reload
 * share the same idempotency scope. This is not authentication.
 */
export function useMockUserId(): string {
  const [mockUserId] = useState(loadOrCreateMockUserId)
  return mockUserId
}
