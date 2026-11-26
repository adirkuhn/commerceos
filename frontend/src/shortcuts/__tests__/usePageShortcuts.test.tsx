// @vitest-environment jsdom
import { fireEvent, render } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ModuleId } from '../../modules/modules'
import { SETTLE_MS } from '../pageShortcuts'
import { usePageShortcuts } from '../usePageShortcuts'

function Probe({ enabled = true, isOn = () => true, onGo }: { enabled?: boolean; isOn?: (id: ModuleId) => boolean; onGo: (nav: string) => void }) {
  usePageShortcuts({ enabled, isOn, onGo })
  return <input aria-label="field" />
}

function setup(path = '/', props: Partial<Parameters<typeof Probe>[0]> = {}) {
  const onGo = vi.fn()
  const view = render(<MemoryRouter initialEntries={[path]}><Probe onGo={onGo} {...props} /></MemoryRouter>)
  return { onGo, view }
}

let clock = 1000
function press(key: string, init: KeyboardEventInit = {}, target: Element | Window = window, gap = 500) {
  clock += gap
  const e = new KeyboardEvent('keydown', { key, shiftKey: true, bubbles: true, cancelable: true, ...init })
  Object.defineProperty(e, 'timeStamp', { value: clock })
  fireEvent(target, e)
}

beforeEach(() => { vi.useFakeTimers() })
afterEach(() => { vi.useRealTimers() })

describe('usePageShortcuts', () => {
  it('jumps to the page after a short settle', () => {
    const { onGo } = setup()
    press('O')
    expect(onGo).not.toHaveBeenCalled()
    vi.advanceTimersByTime(SETTLE_MS)
    expect(onGo).toHaveBeenCalledWith('sales-orders')
  })

  it('ignores a scanner burst, first and last letter included', () => {
    const { onGo } = setup()
    press('A', {}, window, 500)
    press('O', {}, window, 5)
    press('1', { shiftKey: false }, window, 5)
    press('Q', {}, window, 5)
    vi.advanceTimersByTime(SETTLE_MS * 2)
    expect(onGo).not.toHaveBeenCalled()
  })

  it('does not count Shift itself as a key in a burst', () => {
    const { onGo } = setup()
    press('Shift', {}, window, 500)
    press('O', {}, window, 5)
    vi.advanceTimersByTime(SETTLE_MS)
    expect(onGo).toHaveBeenCalledWith('sales-orders')
  })

  it('leaves typing in a field alone', () => {
    const { onGo, view } = setup()
    press('O', {}, view.getByLabelText('field'))
    vi.advanceTimersByTime(SETTLE_MS)
    expect(onGo).not.toHaveBeenCalled()
  })

  it('is off on scan pages, when turned off, and for modules that are off', () => {
    const scan = setup('/packing')
    press('O')
    vi.advanceTimersByTime(SETTLE_MS)
    expect(scan.onGo).not.toHaveBeenCalled()
    scan.view.unmount()

    const off = setup('/', { enabled: false })
    press('O')
    vi.advanceTimersByTime(SETTLE_MS)
    expect(off.onGo).not.toHaveBeenCalled()
    off.view.unmount()

    const noWarehouse = setup('/', { isOn: id => id !== 'warehouse' })
    press('W')
    vi.advanceTimersByTime(SETTLE_MS)
    expect(noWarehouse.onGo).not.toHaveBeenCalled()
    press('Q')
    vi.advanceTimersByTime(SETTLE_MS)
    expect(noWarehouse.onGo).toHaveBeenCalledWith('quotes')
  })
})
