import { useEffect, useRef, useState } from 'react'
import { MAX_QUERY_LENGTH, type Search } from '../search'

const DEBOUNCE_MS = 300

interface Props {
  search: Search
  onChange: (search: Search) => void
}

export function SearchBar({ search, onChange }: Props) {
  // What is in the name box, and the URL's query it was last matched against.
  const [draft, setDraft] = useState({ text: search.q, q: search.q })
  const timerRef = useRef<ReturnType<typeof setTimeout>>(undefined)

  // Follow the URL when it changes by other means, such as Back. Comparing
  // trimmed text keeps a space that is still being typed.
  if (draft.q !== search.q) {
    setDraft({ text: draft.text.trim() === search.q ? draft.text : search.q, q: search.q })
  }
  const { text } = draft
  const setText = (value: string) => setDraft((d) => ({ ...d, text: value }))

  // A pending keystroke belongs to the search that was showing when it was typed.
  useEffect(() => () => clearTimeout(timerRef.current), [search.q, search.date])

  function handleName(value: string) {
    setText(value)
    clearTimeout(timerRef.current)
    timerRef.current = setTimeout(() => onChange({ q: value.trim(), date: search.date }), DEBOUNCE_MS)
  }

  function handleDate(date: string) {
    clearTimeout(timerRef.current)
    onChange({ q: text.trim(), date })
  }

  function clear() {
    clearTimeout(timerRef.current)
    setText('')
    onChange({ q: '', date: '' })
  }

  return (
    <form className="search" role="search" onSubmit={(e) => e.preventDefault()}>
      <div className="field">
        <label htmlFor="search-name">Event name</label>
        <input
          id="search-name"
          type="search"
          maxLength={MAX_QUERY_LENGTH}
          value={text}
          onChange={(e) => handleName(e.target.value)}
        />
      </div>
      <div className="field">
        <label htmlFor="search-date">Date</label>
        <input id="search-date" type="date" value={search.date} onChange={(e) => handleDate(e.target.value)} />
      </div>
      {(text !== '' || search.date !== '') && (
        <button type="button" onClick={clear}>
          Clear search
        </button>
      )}
    </form>
  )
}
