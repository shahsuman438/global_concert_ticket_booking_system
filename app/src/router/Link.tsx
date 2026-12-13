import type { ComponentProps, MouseEvent } from 'react'
import { entryState, navigate } from './navigation'

type LinkProps = ComponentProps<'a'> & {
  href: string
  /**
   * Go back instead, if the previous entry is this page, so that it returns
   * as it was left.
   */
  back?: boolean
}

/** A left click with no modifier key: one the app handles itself. */
function isPlainLeftClick(e: MouseEvent): boolean {
  return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey
}

/**
 * A real link that navigates in place on a plain left click. Ctrl, Cmd, Shift
 * and middle clicks keep their browser behaviour, such as opening a new tab.
 */
export function Link({ href, back = false, onClick, ...rest }: LinkProps) {
  function handleClick(e: MouseEvent<HTMLAnchorElement>) {
    onClick?.(e)
    if (e.defaultPrevented || !isPlainLeftClick(e)) return

    e.preventDefault()
    const cameFromTarget = entryState().from === href
    if (back && cameFromTarget) {
      window.history.back()
    } else {
      navigate(href)
    }
  }

  return <a {...rest} href={href} onClick={handleClick} />
}
