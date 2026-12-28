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
  let current: TrackingSettings = { woocommerce: false, woocommerce_refunds: false }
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
    expect(await screen.findByText('parcels Off, refunds Off', { selector: 'span' })).toBeInTheDocument()
    await userEvent.click(screen.getByText(/Messages for WooCommerce orders/, { selector: 'summary' }))
    const box = screen.getByLabelText('Send the parcel messages for WooCommerce orders too')
    expect(box).not.toBeChecked()
    await userEvent.click(box)
    await userEvent.click(screen.getByText('Save'))
    expect(await screen.findByRole('status')).toHaveTextContent('Saved')
    expect(screen.getByText('parcels On, refunds Off', { selector: 'span' })).toBeInTheDocument()
    expect(bodies).toEqual([{ woocommerce: true, woocommerce_refunds: false }])
    expectWritesCoveredBy('messageCenter.trackingSetting', writes)
  })

  // #342: the refund messages are a switch of their own, and the shop is
  // told that refunds made in the WooCommerce admin are not reported.
  it('switches the refund messages on by themselves', async () => {
    const { bodies } = server()
    renderAt(<TrackingSetting />, '/message-center/automations')
    await userEvent.click(await screen.findByText(/Messages for WooCommerce orders/, { selector: 'summary' }))
    expect(screen.getByText(/Refunds made in the WooCommerce admin are not reported/)).toBeInTheDocument()
    await userEvent.click(screen.getByLabelText('Send the refund messages for WooCommerce orders too'))
    await userEvent.click(screen.getByText('Save'))
    expect(await screen.findByRole('status')).toHaveTextContent('Saved')
    expect(bodies).toEqual([{ woocommerce: false, woocommerce_refunds: true }])
    expect(screen.getByText('parcels Off, refunds On', { selector: 'span' })).toBeInTheDocument()
  })

  it('is read-only for a user without the rule', async () => {
    auth.role = 'customer_user'
    server()
    renderAt(<TrackingSetting />, '/message-center/automations')
    await userEvent.click(await screen.findByText(/Messages for WooCommerce orders/, { selector: 'summary' }))
    expect(await screen.findByLabelText('Send the parcel messages for WooCommerce orders too')).toBeDisabled()
    expect(screen.getByLabelText('Send the refund messages for WooCommerce orders too')).toBeDisabled()
    expect(screen.queryByText('Save')).toBeNull()
  })
})
