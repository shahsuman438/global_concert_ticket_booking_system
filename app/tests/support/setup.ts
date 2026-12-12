import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import { FakeIntersectionObserver } from './observer'

// jsdom does not implement scrolling. Return a promise, as current browsers do,
// so that an effect which leaks the return value fails here too.
window.scrollTo = (() => Promise.resolve()) as unknown as typeof window.scrollTo

// jsdom has no IntersectionObserver. Tests trigger this one by hand.
beforeEach(() => {
  FakeIntersectionObserver.active.clear()
  vi.stubGlobal('IntersectionObserver', FakeIntersectionObserver)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  localStorage.clear()
  sessionStorage.clear()
  window.history.replaceState(null, '', '/')
})
