import { useLayoutEffect, useRef } from 'react'
import { EventList } from '../components/EventList'
import { SearchBar } from '../components/SearchBar'
import type { EventListState } from '../hooks/useEventList'
import { entryState, updateUrl } from '../router/navigation'
import { homeUrl, type Search } from '../search'

interface Props {
  search: Search
  list: EventListState
}

export function HomePage({ search, list }: Props) {
  const restoredRef = useRef(false)
  const hasEvents = list.events.length > 0
  const searching = search.q !== '' || search.date !== ''

  // Put the user back where they left the list, once it has something to show.
  useLayoutEffect(() => {
    if (restoredRef.current || !hasEvents) return
    restoredRef.current = true
    window.scrollTo(0, entryState().scrollY ?? 0)
  }, [hasEvents])

  return (
    <>
      <h1>Concert Tickets</h1>

      <SearchBar search={search} onChange={(next) => updateUrl(homeUrl(next))} />

      {list.done && !hasEvents && (
        <p role="status">{searching ? 'No events found.' : 'No events are on sale right now.'}</p>
      )}

      <EventList {...list} />
    </>
  )
}
