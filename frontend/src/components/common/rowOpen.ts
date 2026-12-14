import type { KeyboardEvent } from 'react'

// rowOpenProps makes a list row that opens its record reachable by
// keyboard as well as by click: it takes focus, and Enter on the row
// itself (not on a checkbox or button inside it) opens the record.
export function rowOpenProps(open: () => void) {
  return {
    tabIndex: 0,
    onClick: open,
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      if (e.key === 'Enter' && e.target === e.currentTarget) {
        e.preventDefault()
        open()
      }
    },
  }
}
