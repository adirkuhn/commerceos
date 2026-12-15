import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../team/api', () => ({ listMembers: vi.fn() }))

import * as team from '../../team/api'
import type { CompanyMember } from '../../team/types'
import { shortUserId } from '../../packing/lockDisplay'
import { USERS_PATH } from '../../team/usersPaths'
import { ENTITY_MODULE, entityPath } from '../entityTypes'
import { forgetSummaries, loadSummary } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

const member: CompanyMember = {
  membership_id: 'ms-1', user_id: 'u-1', email: 'person@example.com', first_name: 'Example', last_name: 'Person',
  role: 'customer_user', status: 'active', last_login_at: '2026-12-14T08:00:00Z',
}

describe('user', () => {
  it('opens on the member’s view of the users page, with no module to gate it', () => {
    expect(entityPath('user', 'u 1')).toBe(`${USERS_PATH}/u%201`)
    expect(ENTITY_MODULE.user).toBeUndefined()
  })
})

describe('user summary', () => {
  it('names the member with their status, email, role and last login', async () => {
    vi.mocked(team.listMembers).mockResolvedValue([member])

    const s = await loadSummary('t', 'user', 'u-1')

    expect(team.listMembers).toHaveBeenCalledWith('t')
    expect(s).toEqual({
      title: 'Example Person', status: 'active',
      facts: [
        { label: 'email', kind: 'text', value: 'person@example.com' },
        { label: 'role', kind: 'term', value: 'customer_user' },
        { label: 'lastLogin', kind: 'date', value: '2026-12-14T08:00:00Z' },
      ],
    })
  })

  it('names a member with no name by their email, and loads the member list once for several cards', async () => {
    vi.mocked(team.listMembers).mockResolvedValue([{ ...member, first_name: '', last_name: '', last_login_at: null },
      { ...member, user_id: 'u-2', first_name: 'Other' }])

    const s = await loadSummary('t', 'user', 'u-1')
    await loadSummary('t', 'user', 'u-2')

    expect(s.title).toBe('person@example.com')
    expect(s.facts.map(f => f.label)).toEqual(['email', 'role'])
    expect(team.listMembers).toHaveBeenCalledTimes(1)
  })

  it('shows the short id alone for someone not in the list', async () => {
    vi.mocked(team.listMembers).mockResolvedValue([member])

    const s = await loadSummary('t', 'user', 'u-unknown')

    expect(s).toEqual({ title: shortUserId('u-unknown'), facts: [] })
  })

  it('shows the short id alone when the member list is refused, without failing', async () => {
    vi.mocked(team.listMembers).mockRejectedValue(new Error('HTTP 403'))

    const s = await loadSummary('t', 'user', 'u-1')

    expect(s).toEqual({ title: shortUserId('u-1'), facts: [] })
  })
})
