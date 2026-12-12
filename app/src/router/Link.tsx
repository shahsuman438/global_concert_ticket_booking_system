import type { AnchorHTMLAttributes, MouseEvent } from 'react'
import { entryState, navigate } from './navigation'

type Props = AnchorHTMLAttributes<HTMLAnchorElement> & {
  href: string
  /**
   * Go back instead, if the previous entry is this page, so that it returns
   * as it was left.
   */
  back?: boolean
}

/**
 * A real link that navigates in place on a plain left click. Ctrl, Cmd, Shift
 * and middle clicks keep their browser behaviour, such as opening a new tab.
 */
export function Link({ href, back, onClick, ...rest }: Props) {
  function handleClick(e: MouseEvent<HTMLAnchorElement>) {
    onClick?.(e)
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    if (back && entryState().from === href) {
      window.history.back()
    } else {
      navigate(href)
    }
  }
  return <a {...rest} href={href} onClick={handleClick} />
}
