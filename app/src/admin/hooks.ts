import { useCallback, useEffect, useRef, useState } from 'react'

/** `value`, once it has stopped changing for `delayMs`. */
export function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), delayMs)
    return () => clearTimeout(timer)
  }, [value, delayMs])
  return settled
}

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : 'Request failed'
}

function isAbort(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}

// ─── One thing ───────────────────────────────────────────────────────────────

export interface Resource<T> {
  data: T | null
  error: unknown
  isLoading: boolean
  reload: () => void
}

/**
 * Loads one thing for `key`. A new key starts over, and a late answer for an
 * old key is dropped.
 */
export function useResource<T>(key: string, load: (signal: AbortSignal) => Promise<T>): Resource<T> {
  const [state, setState] = useState<{ key: string; data: T | null; error: unknown }>({ key, data: null, error: null })
  const [attempt, setAttempt] = useState(0)
  const loadRef = useRef(load)
  loadRef.current = load

  useEffect(() => {
    const controller = new AbortController()
    setState({ key, data: null, error: null })
    loadRef.current(controller.signal).then(
      (data) => !controller.signal.aborted && setState({ key, data, error: null }),
      (error: unknown) => !controller.signal.aborted && !isAbort(error) && setState({ key, data: null, error }),
    )
    return () => controller.abort()
  }, [key, attempt])

  const current = state.key === key ? state : { data: null, error: null }
  return {
    data: current.data,
    error: current.error,
    isLoading: current.data === null && current.error === null,
    reload: useCallback(() => setAttempt((n) => n + 1), []),
  }
}

// ─── Pages behind cursors ────────────────────────────────────────────────────

export interface CursorPage<T> {
  items: T[]
  nextCursor: string | null
}

export interface CursorPages<T> {
  items: T[]
  isLoading: boolean
  error: string | null
  /** 0 for the first page. */
  pageIndex: number
  hasNext: boolean
  hasPrevious: boolean
  next: () => void
  previous: () => void
  retry: () => void
}

interface PagerState {
  key: string
  /** cursors[i] is where page i starts; null for the first page. */
  cursors: (string | null)[]
  pageIndex: number
}

/**
 * Pages through a list one page at a time, with Next and Previous. The cursors
 * used so far are kept, so Previous returns to exactly the page seen before.
 * A new `key` (another search) starts again from the first page, and a late
 * answer for an older page or search is dropped. Nothing is fetched while
 * `enabled` is false.
 */
export function useCursorPages<T>(
  key: string,
  fetchPage: (cursor: string | null, signal: AbortSignal) => Promise<CursorPage<T>>,
  enabled = true,
): CursorPages<T> {
  const [pager, setPager] = useState<PagerState>({ key, cursors: [null], pageIndex: 0 })
  const [result, setResult] = useState<{ tag: string; page: CursorPage<T> | null; error: string | null }>({
    tag: '',
    page: null,
    error: null,
  })
  const [attempt, setAttempt] = useState(0)
  const fetchRef = useRef(fetchPage)
  fetchRef.current = fetchPage

  // A new search starts from the first page.
  const current = pager.key === key ? pager : { key, cursors: [null], pageIndex: 0 }
  if (pager.key !== key) setPager(current)

  const cursor = current.cursors[current.pageIndex] ?? null
  const tag = `${key}\u0000${current.pageIndex}\u0000${cursor ?? ''}\u0000${attempt}`

  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    fetchRef.current(cursor, controller.signal).then(
      (page) => !controller.signal.aborted && setResult({ tag, page, error: null }),
      (err: unknown) =>
        !controller.signal.aborted && !isAbort(err) && setResult({ tag, page: null, error: errorMessage(err) }),
    )
    return () => controller.abort()
  }, [tag, cursor, enabled])

  const shown = result.tag === tag ? result : null
  const nextCursor = shown?.page?.nextCursor ?? null

  const next = useCallback(() => {
    if (!nextCursor) return
    setPager((p) => ({
      ...p,
      cursors: [...p.cursors.slice(0, p.pageIndex + 1), nextCursor],
      pageIndex: p.pageIndex + 1,
    }))
  }, [nextCursor])

  const previous = useCallback(() => {
    setPager((p) => ({ ...p, pageIndex: Math.max(0, p.pageIndex - 1) }))
  }, [])

  return {
    items: shown?.page?.items ?? [],
    isLoading: enabled && shown === null,
    error: shown?.error ?? null,
    pageIndex: current.pageIndex,
    hasNext: nextCursor !== null,
    hasPrevious: current.pageIndex > 0,
    next,
    previous,
    retry: useCallback(() => setAttempt((n) => n + 1), []),
  }
}
