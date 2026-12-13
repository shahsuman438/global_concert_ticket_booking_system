import { useEffect, type RefObject } from 'react'

/**
 * Calls `onReached` when the element scrolls to within `rootMargin` of the
 * screen, while `enabled` is true.
 *
 * Turning `enabled` off and on again (for example around each page load)
 * observes the element afresh, which also covers a screen that is still not
 * full after a page.
 */
export function useInfiniteScroll(
  targetRef: RefObject<Element | null>,
  enabled: boolean,
  onReached: () => void,
  rootMargin: string,
): void {
  useEffect(() => {
    const target = targetRef.current
    const isSupported = 'IntersectionObserver' in window
    if (!enabled || !target || !isSupported) return

    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) onReached()
      },
      { rootMargin },
    )
    observer.observe(target)
    return () => observer.disconnect()
  }, [targetRef, enabled, onReached, rootMargin])
}
