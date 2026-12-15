// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { AsRole } from '../../test/sessionRole'
import { EntityHoverCard, OPEN_DELAY } from '../EntityHoverCard'
import { forgetSummaries } from '../summaries'

vi.mock('../../team/api', () => ({ listMembers: vi.fn().mockResolvedValue([]) }))

beforeEach(() => forgetSummaries())

const card = <EntityHoverCard type="user" id="u-1">Example Person</EntityHoverCard>

describe('a user’s card', () => {
  it('opens for an owner, who may open the users page', async () => {
    renderAt(<AsRole role="customer_owner">{card}</AsRole>, '/')

    await expectHoverCard(screen.getByText('Example Person'), '/users/u-1')
  })

  async function expectNoCard() {
    fireEvent.pointerOver(screen.getByText('Example Person'), { pointerType: 'mouse' })
    await new Promise(r => setTimeout(r, OPEN_DELAY + 100))
    expect(screen.queryByRole('dialog')).toBeNull()
  }

  it.each(['customer_admin', 'customer_user'])('is plain text for a %s, as the users page is the owner’s', async role => {
    renderAt(<AsRole role={role}>{card}</AsRole>, '/')

    await expectNoCard()
  })

  it('is plain text with no session (the scanner app)', async () => {
    renderAt(card, '/')

    await expectNoCard()
  })
})
