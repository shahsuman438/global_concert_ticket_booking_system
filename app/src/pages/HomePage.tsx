import { useLayoutEffect, useRef } from 'react'
import { EventList } from '../components/EventList'
import { SearchBar } from '../components/SearchBar'
import type { EventListState } from '../hooks/useEventList'
import { entryState, updateUrl } from '../router/navigation'
import { homeUrl, type Search } from '../search'

interface HomePageProps {
  search: Search
  eventList: EventListState
}

export function HomePage({ search, eventList }: HomePageProps) {
  const hasScrollBeenRestoredRef = useRef(false)
  const hasEvents = eventList.events.length > 0
  const isSearching = search.q !== '' || search.date !== ''
  const isEmpty = eventList.isComplete && !hasEvents

  // Put the user back where they left the list, once it has something to show.
  useLayoutEffect(() => {
    if (hasScrollBeenRestoredRef.current || !hasEvents) return
    hasScrollBeenRestoredRef.current = true
    window.scrollTo(0, entryState().scrollY ?? 0)
  }, [hasEvents])

  function handleSearchChange(next: Search) {
    updateUrl(homeUrl(next))
  }

  return (
    <>
      <h1>Concert Tickets</h1>

      <SearchBar search={search} onChange={handleSearchChange} />

      {isEmpty && (
        <p role="status">{isSearching ? 'No events found.' : 'No events are on sale right now.'}</p>
      )}

      <EventList {...eventList} />
    </>
  )
}
