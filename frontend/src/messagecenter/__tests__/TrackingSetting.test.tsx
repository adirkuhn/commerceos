// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'
import { clearRulesCache } from '../../auth/useCanWrite'
import type { TrackingSettings } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))

import { TrackingSetting } from '../TrackingSetting'

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner' })

function server(rules: string[] = []) {
  let current: TrackingSettings = { woocommerce: false }
  const bodies: unknown[] = []
  const writes = recordWrites((_method, path) => (path.endsWith('/iam/me/permissions') ? { permissions: rules } : current))
  const fetchMock = vi.mocked(fetch)
  const answer = fetchMock.getMockImplementation()!
  fetchMock.mockImplementation(async (input, init) => {
    if (init?.method === 'PUT') {
      current = JSON.parse(String(init.body)) as TrackingSettings
      bodies.push(current)
    }
    return answer(input, init)
  })
  return { writes, bodies }
}

// #343: WooCommerce orders get the parcel messages only once switched on.
describe('TrackingSetting', () => {
  it('is off by default and switches on', async () => {
    const { writes, bodies } = server()
    renderAt(<TrackingSetting />, '/message-center/automations')
    expect(await screen.findByText('Off', { selector: 'span' })).toBeInTheDocument()
    await userEvent.click(screen.getByText(/Parcel messages for WooCommerce orders/, { selector: 'summary' }))
    const box = screen.getByLabelText('Send the parcel messages for WooCommerce orders too')
    expect(box).not.toBeChecked()
    await userEvent.click(box)
    await userEvent.click(screen.getByText('Save'))
    expect(await screen.findByRole('status')).toHaveTextContent('Saved')
    expect(screen.getByText('On', { selector: 'span' })).toBeInTheDocument()
    expect(bodies).toEqual([{ woocommerce: true }])
    expectWritesCoveredBy('messageCenter.trackingSetting', writes)
  })

  it('is read-only for a user without the rule', async () => {
    auth.role = 'customer_user'
    server()
    renderAt(<TrackingSetting />, '/message-center/automations')
    await userEvent.click(await screen.findByText(/Parcel messages for WooCommerce orders/, { selector: 'summary' }))
    expect(await screen.findByLabelText('Send the parcel messages for WooCommerce orders too')).toBeDisabled()
    expect(screen.queryByText('Save')).toBeNull()
  })
})
