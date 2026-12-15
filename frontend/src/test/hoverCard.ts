import { fireEvent, waitFor, within } from '@testing-library/react'
import { expect } from 'vitest'

// expectHoverCard rests the pointer on an entity's name and checks that its
// hover card opens with a link to the entity's own page; Escape closes it
// again for the next check. The card is found through the name's
// aria-describedby, so a dialog the name sits in is not mistaken for it.
export async function expectHoverCard(anchor: HTMLElement, href: string) {
  fireEvent.pointerOver(anchor, { pointerType: 'mouse' })
  const card = await waitFor(() => {
    const id = anchor.closest('[aria-describedby]')?.getAttribute('aria-describedby')
    const el = id ? document.getElementById(id) : null
    if (!el) throw new Error('no hover card opened')
    return el
  })
  expect(card).toHaveAttribute('role', 'dialog')
  expect(within(card).getByRole('link')).toHaveAttribute('href', href)
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(card).not.toBeInTheDocument()
}
