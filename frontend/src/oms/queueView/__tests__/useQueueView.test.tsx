// @vitest-environment jsdom
import type { ReactNode } from 'react'
import { act, renderHook } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { useQueueView } from '../useQueueView'

const modules = { deliveries: true }
vi.mock('../../../modules/ModulesProvider', () => ({
  useModules: () => ({ modules: [], ready: true, isOn: (id: string) => id === 'deliveries' && modules.deliveries, setEnabled: vi.fn() }),
}))

const at = (url: string) => ({ children }: { children: ReactNode }) => <MemoryRouter initialEntries={[url]}>{children}</MemoryRouter>

beforeEach(() => { modules.deliveries = true })

describe('useQueueView', () => {
  it('is regular by default and frozen from the URL', () => {
    expect(renderHook(() => useQueueView(), { wrapper: at('/packing') }).result.current.view).toBe('regular')
    expect(renderHook(() => useQueueView(), { wrapper: at('/packing?queue=frozen') }).result.current.view).toBe('frozen')
  })

  it('puts the frozen tab in the URL and takes it out again', () => {
    const { result } = renderHook(() => ({ q: useQueueView(), search: useLocation().search }), { wrapper: at('/packing') })

    act(() => result.current.q.setView('frozen'))
    expect(result.current.search).toBe('?queue=frozen')
    act(() => result.current.q.setView('regular'))
    expect(result.current.search).toBe('')
  })

  it('shows the whole queue without tabs while Deliveries is off', () => {
    modules.deliveries = false
    const { result } = renderHook(() => useQueueView(), { wrapper: at('/packing?queue=frozen') })
    expect(result.current).toMatchObject({ view: 'all', split: false })
  })
})
