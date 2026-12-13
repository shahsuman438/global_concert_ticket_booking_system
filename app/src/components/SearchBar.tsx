import { useEffect, useRef, useState } from 'react'
import { MAX_SEARCH_LENGTH, SEARCH_DEBOUNCE_MS } from '../constants'
import type { Search } from '../search'

interface SearchBarProps {
  search: Search
  onChange: (search: Search) => void
}

export function SearchBar({ search, onChange }: SearchBarProps) {
  // What is in the name box, and the URL's query it was last matched against.
  const [draft, setDraft] = useState({ text: search.q, q: search.q })
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined)

  // Follow the URL when it changes by other means, such as Back. Comparing
  // trimmed text keeps a space that is still being typed.
  if (draft.q !== search.q) {
    const keepTypedText = draft.text.trim() === search.q
    setDraft({ text: keepTypedText ? draft.text : search.q, q: search.q })
  }
  const nameText = draft.text
  const setNameText = (text: string) => setDraft((d) => ({ ...d, text }))
  const hasSearch = nameText !== '' || search.date !== ''

  function cancelPendingSearch() {
    clearTimeout(debounceTimerRef.current)
  }

  // A pending keystroke belongs to the search that was showing when it was typed.
  useEffect(() => () => clearTimeout(debounceTimerRef.current), [search.q, search.date])

  function handleNameChange(text: string) {
    setNameText(text)
    cancelPendingSearch()
    debounceTimerRef.current = setTimeout(() => onChange({ q: text.trim(), date: search.date }), SEARCH_DEBOUNCE_MS)
  }

  function handleDateChange(date: string) {
    cancelPendingSearch()
    onChange({ q: nameText.trim(), date })
  }

  function handleClear() {
    cancelPendingSearch()
    setNameText('')
    onChange({ q: '', date: '' })
  }

  return (
    <form className="search" role="search" onSubmit={(e) => e.preventDefault()}>
      <div className="field">
        <label htmlFor="search-name">Event name</label>
        <input
          id="search-name"
          type="search"
          maxLength={MAX_SEARCH_LENGTH}
          value={nameText}
          onChange={(e) => handleNameChange(e.target.value)}
        />
      </div>

      <div className="field">
        <label htmlFor="search-date">Date</label>
        <input id="search-date" type="date" value={search.date} onChange={(e) => handleDateChange(e.target.value)} />
      </div>

      {hasSearch && (
        <button type="button" onClick={handleClear}>
          Clear search
        </button>
      )}
    </form>
  )
}
