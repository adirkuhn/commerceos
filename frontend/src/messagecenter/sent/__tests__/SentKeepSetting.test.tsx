// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'
import { clearRulesCache } from '../../../auth/useCanWrite'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))

import { SentKeepSetting, parseKeepDays } from '../SentKeepSetting'

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner' })

// The settings the server answers with, and the user's rules (GET).
function server(keepDays: number | null, rules: string[] = []) {
  let current = keepDays
  const bodies: unknown[] = []
  const writes = recordWrites((_method, path) => {
    if (path.endsWith('/iam/me/permissions')) return { permissions: rules }
    return { keep_days: current }
  })
  const fetchMock = vi.mocked(fetch)
  const answer = fetchMock.getMockImplementation()!
  fetchMock.mockImplementation(async (input, init) => {
    if (init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as { keep_days: number | null }
      bodies.push(body)
      current = body.keep_days
    }
    return answer(input, init)
  })
  return { writes, bodies }
}

async function open() {
  await userEvent.click(await screen.findByText(/Keep sent messages/, { selector: 'summary' }))
}

describe('parseKeepDays', () => {
  it('takes whole days from 1 to 36500', () => {
    expect(parseKeepDays('1')).toBe(1)
    expect(parseKeepDays(' 365 ')).toBe(365)
    expect(parseKeepDays('36500')).toBe(36500)
    expect(parseKeepDays('0')).toBeNull()
    expect(parseKeepDays('36501')).toBeNull()
    expect(parseKeepDays('1.5')).toBeNull()
    expect(parseKeepDays('')).toBeNull()
    expect(parseKeepDays('-3')).toBeNull()
  })
})

describe('SentKeepSetting', () => {
  it('shows forever by default and saves a number of days, through the routes of sentEmails.keepSetting', async () => {
    const { writes, bodies } = server(null)
    renderAt(<SentKeepSetting />, '/message-center/sent')

    expect(await screen.findByText('Forever', { selector: 'span' })).toBeInTheDocument()
    await open()
    await userEvent.click(screen.getByLabelText('For a number of days'))
    await userEvent.type(screen.getByLabelText('Days'), '90')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Saved.')
    expect(bodies).toEqual([{ keep_days: 90 }])
    expect(screen.getByText('90 days', { selector: 'span' })).toBeInTheDocument()
    expect(writes).toEqual(['PUT /api/v1/sent-email-settings'])
    expectWritesCoveredBy('sentEmails.keepSetting', writes)
  })

  it('goes back to forever', async () => {
    const { bodies } = server(30)
    renderAt(<SentKeepSetting />, '/message-center/sent')

    expect(await screen.findByText('30 days', { selector: 'span' })).toBeInTheDocument()
    await open()
    expect(screen.getByLabelText('Days')).toHaveValue(30)
    await userEvent.click(screen.getByLabelText('Forever'))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(bodies).toEqual([{ keep_days: null }]))
    expect(await screen.findByText('Forever', { selector: 'span' })).toBeInTheDocument()
  })

  it('refuses a number of days out of 1..36500 without saving', async () => {
    const { writes } = server(null)
    renderAt(<SentKeepSetting />, '/message-center/sent')
    await screen.findByText('Forever', { selector: 'span' })
    await open()

    await userEvent.click(screen.getByLabelText('For a number of days'))
    await userEvent.type(screen.getByLabelText('Days'), '36501')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(screen.getByRole('alert')).toHaveTextContent('Enter a number of days from 1 to 36500.')
    await userEvent.clear(screen.getByLabelText('Days'))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Enter a number of days from 1 to 36500.')
    expect(writes).toEqual([])
  })

  it('shows a save the server refused', async () => {
    server(null)
    const fetchMock = vi.mocked(fetch)
    const answer = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input, init) => {
      if (init?.method === 'PUT') {
        const body = { data: null, error: { code: 'VALIDATION', message: 'keep_days out of range' } }
        return { ok: false, status: 422, json: () => Promise.resolve(body) } as Response
      }
      return answer(input, init)
    })
    renderAt(<SentKeepSetting />, '/message-center/sent')
    await screen.findByText('Forever', { selector: 'span' })
    await open()

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('a read-only user without the rule sees the setting but cannot change it', async () => {
    auth.role = 'customer_user'
    server(30, [])
    renderAt(<SentKeepSetting />, '/message-center/sent')

    expect(await screen.findByText('30 days', { selector: 'span' })).toBeInTheDocument()
    await open()
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    expect(screen.getByLabelText('Days')).toBeDisabled()
  })

  it('a read-only user holding oms.sent_email_settings.update may change it', async () => {
    auth.role = 'customer_user'
    server(30, ['oms.sent_email_settings.update'])
    renderAt(<SentKeepSetting />, '/message-center/sent')
    await screen.findByText('30 days', { selector: 'span' })
    await open()

    expect(await screen.findByRole('button', { name: 'Save' })).toBeInTheDocument()
  })
})
