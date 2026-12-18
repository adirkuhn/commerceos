// @vitest-environment jsdom
import type { ReactNode } from 'react'
import { act, renderHook } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { queueTabs, useQueueView } from '../useQueueView'

const modules = { deliveries: true }
vi.mock('../../../modules/ModulesProvider', () => ({
  useModules: () => ({ modules: [], ready: true, isOn: (id: string) => id === 'deliveries' && modules.deliveries, setEnabled: vi.fn() }),
}))

const at = (url: string) => ({ children }: { children: ReactNode }) => <MemoryRouter initialEntries={[url]}>{children}</MemoryRouter>

beforeEach(() => { modules.deliveries = true })

describe('useQueueView', () => {
  it('is regular by default and frozen from the URL', () => {
    expect(renderHook(() => useQueueView(), { wrapper: at('/packing') }).result.current).toMatchObject({ tab: 'regular', view: 'regular' })
    expect(renderHook(() => useQueueView(), { wrapper: at('/packing?queue=frozen') }).result.current).toMatchObject({ tab: 'frozen', view: 'frozen' })
  })

  it('puts the tab in the URL and takes the default one out again', () => {
    const { result } = renderHook(() => ({ q: useQueueView(), search: useLocation().search }), { wrapper: at('/packing') })

    act(() => result.current.q.setTab('frozen'))
    expect(result.current.search).toBe('?queue=frozen')
    act(() => result.current.q.setTab('regular'))
    expect(result.current.search).toBe('')
  })

  it("reads the Frozen tab's delivery day and drops it when the tab changes", () => {
    const { result } = renderHook(() => ({ q: useQueueView(), search: useLocation().search }), { wrapper: at('/packing?queue=frozen') })

    act(() => result.current.q.setDay('2026-12-12'))
    expect(result.current.q.day).toBe('2026-12-12')
    act(() => result.current.q.setTab('regular'))
    expect(result.current.search).toBe('')
    expect(result.current.q.day).toBeNull()
  })

  it('shows the next delivery day on the Frozen tab unless a day is picked (#2)', () => {
    expect(renderHook(() => useQueueView(), { wrapper: at('/packing?queue=frozen') }).result.current.day).toBe('next')
    expect(renderHook(() => useQueueView(), { wrapper: at('/packing?queue=frozen&date=all') }).result.current.day).toBe('all')
  })

  it('ignores a day on the other tabs', () => {
    expect(renderHook(() => useQueueView(), { wrapper: at('/packing?date=2026-12-12') }).result.current.day).toBeNull()
  })

  it('offers the packed tab only where asked for', () => {
    expect(renderHook(() => useQueueView(), { wrapper: at('/picking?queue=packed') }).result.current.tab).toBe('regular')
    expect(renderHook(() => useQueueView({ withPacked: true }), { wrapper: at('/packing?queue=packed') }).result.current).toMatchObject({ tab: 'packed', view: 'all' })
  })

  it('shows the whole queue while Deliveries is off', () => {
    modules.deliveries = false
    const { result } = renderHook(() => useQueueView({ withPacked: true }), { wrapper: at('/packing?queue=frozen') })
    expect(result.current).toMatchObject({ tab: 'all', view: 'all', split: false })
  })
})

describe('queueTabs', () => {
  it('lists the tabs in order', () => {
    expect(queueTabs({ split: true, withPacked: true })).toEqual(['regular', 'frozen', 'packed'])
    expect(queueTabs({ split: false, withPacked: true })).toEqual(['all', 'packed'])
    expect(queueTabs({ split: false, withPacked: false })).toEqual(['all'])
  })
})
