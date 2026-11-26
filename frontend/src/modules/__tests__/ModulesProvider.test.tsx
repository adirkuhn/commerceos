// @vitest-environment jsdom
import { act, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ModuleState } from '../modules'

const api = vi.hoisted(() => ({ listModules: vi.fn(), updateModule: vi.fn() }))
vi.mock('../api', () => api)

import { ModulesProvider, useModules } from '../ModulesProvider'

const list = (marketing: boolean): ModuleState[] => [
  { id: 'sales', enabled: true, mandatory: true, requires: [] },
  { id: 'marketing', enabled: marketing, mandatory: false, requires: [] },
]

let ctx: ReturnType<typeof useModules>
function Probe() {
  ctx = useModules()
  return <p>{ctx.isOn('marketing') ? 'marketing on' : 'marketing off'}{ctx.ready ? ' ready' : ''}</p>
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('ModulesProvider', () => {
  it('starts from the defaults, then follows the shop', async () => {
    api.listModules.mockResolvedValue(list(false))
    render(<ModulesProvider token="t"><Probe /></ModulesProvider>)

    expect(screen.getByText(/marketing on/)).toBeInTheDocument()
    await waitFor(() => expect(screen.getByText(/marketing off/)).toBeInTheDocument())
    expect(api.listModules).toHaveBeenCalledWith('t')
  })

  it('keeps the defaults when the list cannot load', async () => {
    api.listModules.mockRejectedValue(new Error('down'))
    render(<ModulesProvider token="t"><Probe /></ModulesProvider>)

    expect(await screen.findByText('marketing on ready')).toBeInTheDocument()
  })

  it('turns a module on or off and takes the returned list', async () => {
    api.listModules.mockResolvedValue(list(false))
    api.updateModule.mockResolvedValue(list(true))
    render(<ModulesProvider token="t"><Probe /></ModulesProvider>)
    await waitFor(() => expect(screen.getByText(/marketing off/)).toBeInTheDocument())

    await act(() => ctx.setEnabled('marketing', true))

    expect(api.updateModule).toHaveBeenCalledWith('t', 'marketing', true)
    expect(screen.getByText(/marketing on/)).toBeInTheDocument()
  })

  it('works without a provider, with the defaults', () => {
    render(<Probe />)
    expect(screen.getByText(/marketing on/)).toBeInTheDocument()
  })
})
