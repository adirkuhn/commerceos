// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ModuleState } from '../../modules/modules'
import { CodedApiError } from '../codedRequest'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 't', user: { userId: 'u', role: auth.role }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

const mods = vi.hoisted(() => ({ modules: null as ModuleState[] | null, setEnabled: vi.fn() }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ ...mods, isOn: () => true }) }))

import { ModulesSection } from '../ModulesSection'

const LIST: ModuleState[] = [
  { id: 'contacts', enabled: true, requires: [], needed_by: ['sales', 'buying'] },
  { id: 'sales', enabled: true, requires: ['contacts'], needed_by: ['warehouse'] },
  { id: 'warehouse', enabled: true, requires: ['sales'], needed_by: ['buying'] },
  { id: 'buying', enabled: true, requires: ['warehouse', 'contacts'], needed_by: [] },
  { id: 'invoices', enabled: false, requires: ['contacts'], needed_by: ['financial'] },
  { id: 'financial', enabled: false, requires: ['invoices'], needed_by: [] },
  { id: 'assistant', enabled: false, requires: [], needed_by: [] },
]

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
  mods.modules = LIST
  mods.setEnabled.mockResolvedValue(undefined)
})

describe('ModulesSection', () => {
  it('lists every module as a switch, with what it needs and what needs it', () => {
    render(<ModulesSection />)

    expect(screen.queryByText('Always on')).not.toBeInTheDocument()
    expect(screen.getByRole('switch', { name: 'Contacts' })).toBeChecked()
    expect(screen.getByRole('switch', { name: 'Sales' })).toBeChecked()
    expect(screen.getByRole('switch', { name: 'AI assistant' })).not.toBeChecked()
    expect(screen.getByText('Needs: Warehouse, Contacts')).toBeInTheDocument()
    expect(screen.getByText('Needed by: Sales, Buying')).toBeInTheDocument()
  })

  it('says what to turn off first, without asking the server', async () => {
    render(<ModulesSection />)

    await userEvent.click(screen.getByRole('switch', { name: 'Contacts' }))

    expect(mods.setEnabled).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent('Turn off Sales and Buying first.')
  })

  it('says what to turn on first', async () => {
    render(<ModulesSection />)

    await userEvent.click(screen.getByRole('switch', { name: 'Financial' }))

    expect(mods.setEnabled).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent('Turn on Invoices first.')
  })

  it('turns off a module nothing that is on needs', async () => {
    render(<ModulesSection />)

    await userEvent.click(screen.getByRole('switch', { name: 'Buying' }))

    expect(mods.setEnabled).toHaveBeenCalledWith('buying', false)
  })

  it('turns a module on', async () => {
    render(<ModulesSection />)

    await userEvent.click(screen.getByRole('switch', { name: 'AI assistant' }))

    expect(mods.setEnabled).toHaveBeenCalledWith('assistant', true)
  })

  it('shows why a change was refused', async () => {
    mods.setEnabled.mockRejectedValue(CodedApiError.fromEnvelope({ code: 'MODULE_IN_USE', message: 'x' }, 422))
    render(<ModulesSection />)

    await userEvent.click(screen.getByRole('switch', { name: 'Buying' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Another module that is on builds on this one')
  })

  it('is read-only for users', () => {
    auth.role = 'customer_user'
    render(<ModulesSection />)

    expect(screen.getByText('Only owners and admins can change modules.')).toBeInTheDocument()
    expect(screen.getByRole('switch', { name: 'Warehouse' })).toBeDisabled()
  })

  it('says it is loading before the list arrives', () => {
    mods.modules = null
    render(<ModulesSection />)

    expect(screen.getByText('Loading…')).toBeInTheDocument()
  })
})
