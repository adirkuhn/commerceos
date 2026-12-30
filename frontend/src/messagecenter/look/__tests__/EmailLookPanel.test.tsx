// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'
import { clearRulesCache } from '../../../auth/useCanWrite'
import type { EmailLook } from '../../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))

import EmailLookPanel from '../EmailLookPanel'

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner' })

const builtIn: EmailLook = { color: '', logo_url: '', brand_color: '#1f2937', brand_text_color: '#ffffff' }
const outForDelivery = {
  key: 'shipment_out_for_delivery', trigger_subject: 'shipping.shipment.stage_reached', name: 'Out for delivery', description: '',
  category: 'tracking', channels: ['email'], subject: 'Order #{{order_number}}', body: '<p>{{brand_color}}</p>', text_body: 'x', text_language: 'en',
}

// server answers the email look, the defaults and the preview; it keeps
// what is saved and every body sent.
function server(rules: string[] = []) {
  let current: EmailLook = { ...builtIn }
  const bodies: unknown[] = []
  const writes = recordWrites((_method, path) => {
    if (path.endsWith('/iam/me/permissions')) return { permissions: rules }
    if (path.endsWith('/message-template-defaults')) return [outForDelivery]
    if (path.endsWith('/message-templates/preview')) return { subject: 's', html: `<p>preview</p>`, text: 't' }
    return current
  })
  const fetchMock = vi.mocked(fetch)
  const answer = fetchMock.getMockImplementation()!
  fetchMock.mockImplementation(async (input, init) => {
    const url = String(input)
    if (init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as { color: string; remove_logo: boolean }
      bodies.push(body)
      current = { ...current, color: body.color, brand_color: body.color || '#1f2937', logo_url: body.remove_logo ? '' : current.logo_url }
    }
    if (init?.method === 'POST' && url.endsWith('/email-look/logo')) {
      current = { ...current, logo_url: 'https://cdn.example/logo.png' }
    }
    if (init?.method === 'POST' && url.endsWith('/preview')) bodies.push(JSON.parse(String(init.body)))
    return answer(input, init)
  })
  return { writes, bodies }
}

const lookWrites = (writes: string[]) => writes.filter(w => !w.endsWith('/message-templates/preview'))

// #387: one colour and one logo for every built-in customer email.
describe('EmailLookPanel', () => {
  it('saves the main colour and previews it before saving', async () => {
    const { writes, bodies } = server()
    renderAt(<EmailLookPanel />, '/message-center/look')
    const code = await screen.findByLabelText('Main colour code (#rrggbb)')
    await waitFor(() => expect(code).toBeEnabled())
    await userEvent.type(code, '#ffd60a')
    await waitFor(() => expect(bodies).toContainEqual(expect.objectContaining({ trigger_subject: 'shipping.shipment.stage_reached', brand_color: '#ffd60a' })))
    expect(screen.getByTitle('Email preview')).toBeInTheDocument()

    await userEvent.click(screen.getByText('Save colour'))
    expect(await screen.findByRole('status')).toHaveTextContent('Saved')
    expect(bodies).toContainEqual({ color: '#ffd60a', remove_logo: false })
    expectWritesCoveredBy('messageCenter.emailLook', lookWrites(writes))
    expectWritesCoveredBy('messageCenter.emailLookPreview', writes.filter(w => w.endsWith('/preview')))
  })

  it('refuses a colour that is not #rrggbb', async () => {
    server()
    renderAt(<EmailLookPanel />, '/message-center/look')
    const code = await screen.findByLabelText('Main colour code (#rrggbb)')
    await waitFor(() => expect(code).toBeEnabled())
    await userEvent.type(code, 'red')
    expect(screen.getByText(/Write the colour as #rrggbb/)).toBeInTheDocument()
    expect(screen.getByText('Save colour')).toBeDisabled()
  })

  it('uploads a PNG or JPG logo and removes it', async () => {
    const { writes, bodies } = server()
    renderAt(<EmailLookPanel />, '/message-center/look')
    expect(await screen.findByText(/No logo/)).toBeInTheDocument()
    const input = screen.getByLabelText('Upload a logo') as HTMLInputElement
    expect(input.accept).toBe('image/png,image/jpeg')
    await userEvent.upload(input, new File(['png'], 'logo.png', { type: 'image/png' }))
    expect(await screen.findByAltText('The emails’ logo')).toHaveAttribute('src', 'https://cdn.example/logo.png')

    await userEvent.click(screen.getByText('Remove the logo'))
    expect(await screen.findByText(/No logo/)).toBeInTheDocument()
    expect(bodies).toContainEqual({ color: '', remove_logo: true })
    expectWritesCoveredBy('messageCenter.emailLook', lookWrites(writes))
  })

  it('is read-only for a user without the rule', async () => {
    auth.role = 'customer_user'
    server()
    renderAt(<EmailLookPanel />, '/message-center/look')
    expect(await screen.findByLabelText('Main colour code (#rrggbb)')).toBeDisabled()
    expect(screen.queryByText('Save colour')).toBeNull()
    expect(screen.queryByText('Upload a logo')).toBeNull()
    expect(screen.queryByTitle('Email preview')).toBeNull()
  })
})
