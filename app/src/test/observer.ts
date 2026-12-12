import { act } from '@testing-library/react'

/** Stands in for IntersectionObserver, which jsdom does not implement. */
export class FakeIntersectionObserver {
  static active = new Set<FakeIntersectionObserver>()

  private readonly callback: (entries: { isIntersecting: boolean }[]) => void

  constructor(callback: (entries: { isIntersecting: boolean }[]) => void) {
    this.callback = callback
  }

  observe() {
    FakeIntersectionObserver.active.add(this)
  }

  disconnect() {
    FakeIntersectionObserver.active.delete(this)
  }

  intersect() {
    this.callback([{ isIntersecting: true }])
  }
}

/** Behaves as if the end of the list had scrolled into view. */
export function scrollToEnd(): void {
  act(() => FakeIntersectionObserver.active.forEach((o) => o.intersect()))
}
