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
  { id: 'sales', enabled: true, mandatory: true, requires: [] },
  { id: 'warehouse', enabled: true, mandatory: false, requires: [] },
  { id: 'buying', enabled: true, mandatory: false, requires: ['warehouse'] },
  { id: 'assistant', enabled: false, mandatory: false, requires: [] },
]

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
  mods.modules = LIST
  mods.setEnabled.mockResolvedValue(undefined)
})

describe('ModulesSection', () => {
  it('lists every module with its state; the core is always on', () => {
    render(<ModulesSection />)

    expect(screen.getByText('Always on')).toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Sales' })).not.toBeInTheDocument()
    expect(screen.getByRole('switch', { name: 'Warehouse' })).toBeChecked()
    expect(screen.getByRole('switch', { name: 'AI assistant' })).not.toBeChecked()
    expect(screen.getByText('Needs: Warehouse')).toBeInTheDocument()
  })

  it('turns a module on', async () => {
    render(<ModulesSection />)

    await userEvent.click(screen.getByRole('switch', { name: 'AI assistant' }))

    expect(mods.setEnabled).toHaveBeenCalledWith('assistant', true)
  })

  it('shows why a change was refused', async () => {
    mods.setEnabled.mockRejectedValue(CodedApiError.fromEnvelope({ code: 'MODULE_IN_USE', message: 'x' }, 422))
    render(<ModulesSection />)

    await userEvent.click(screen.getByRole('switch', { name: 'Warehouse' }))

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
