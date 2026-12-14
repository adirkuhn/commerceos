import { fireEvent, screen, within } from '@testing-library/react'
import { expect } from 'vitest'

// expectHoverCard rests the pointer on an entity's name and checks that its
// hover card opens with a link to the entity's own page; Escape closes it
// again for the next check.
export async function expectHoverCard(anchor: HTMLElement, href: string) {
  fireEvent.pointerOver(anchor, { pointerType: 'mouse' })
  const card = await screen.findByRole('dialog')
  expect(within(card).getByRole('link')).toHaveAttribute('href', href)
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByRole('dialog')).toBeNull()
}
