// @vitest-environment jsdom
import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MonthRangePicker } from '../MonthRangePicker'
import { monthOf, type MonthRange } from '../reportFilter'

function Picker({ initial, onChange }: { initial: MonthRange; onChange: (r: MonthRange) => void }) {
  const [value, setValue] = useState(initial)
  return <MonthRangePicker value={value} thisYear={2026} onChange={r => { setValue(r); onChange(r) }} />
}

const Q2 = { from: monthOf(2026, 4), to: monthOf(2026, 6) }

describe('MonthRangePicker', () => {
  it('picks a quarter, then widens it to a range with a second choice', async () => {
    const onChange = vi.fn()
    render(<Picker initial={Q2} onChange={onChange} />)
    expect(screen.getByRole('button', { name: 'Q2 2026' })).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(screen.getByRole('button', { name: 'Q1 2025' }))
    expect(onChange).toHaveBeenLastCalledWith({ from: monthOf(2025, 1), to: monthOf(2025, 3) })
    await userEvent.click(screen.getByRole('button', { name: 'August 2025' }))
    expect(onChange).toHaveBeenLastCalledWith({ from: monthOf(2025, 1), to: monthOf(2025, 8) })
    await userEvent.click(screen.getByRole('button', { name: '2026' }))
    expect(onChange).toHaveBeenLastCalledWith({ from: monthOf(2026, 1), to: monthOf(2026, 12) })
  })

  it('moves an end a month with the arrow keys, the start never past the end', async () => {
    const onChange = vi.fn()
    render(<Picker initial={Q2} onChange={onChange} />)
    const start = screen.getByRole('slider', { name: 'Start of period' })
    start.focus()
    await userEvent.keyboard('{ArrowLeft}')
    expect(onChange).toHaveBeenLastCalledWith({ from: monthOf(2026, 3), to: monthOf(2026, 6) })
    const end = screen.getByRole('slider', { name: 'End of period' })
    end.focus()
    await userEvent.keyboard('{End}')
    expect(onChange).toHaveBeenLastCalledWith({ from: monthOf(2026, 3), to: monthOf(2026, 12) })
    expect(end).toHaveAttribute('aria-valuetext', 'December 2026')
  })

  it('shows earlier years but not past this year', async () => {
    render(<Picker initial={Q2} onChange={vi.fn()} />)
    expect(screen.getByRole('button', { name: 'Later years' })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Earlier years' }))
    expect(screen.getByRole('button', { name: '2024' })).toBeInTheDocument()
    expect(screen.queryByRole('slider')).not.toBeInTheDocument()
  })

  describe('in a narrow panel', () => {
    // jsdom has no layout: the picker learns its width from a ResizeObserver.
    function narrow(width: number) {
      vi.stubGlobal('ResizeObserver', class {
        constructor(private cb: ResizeObserverCallback) {}
        observe(el: Element) { this.cb([{ contentRect: { width }, target: el } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver) }
        unobserve() {}
        disconnect() {}
      })
    }
    afterEach(() => { vi.unstubAllGlobals() })

    it('shows one year, so every month keeps room for its name', () => {
      narrow(600)
      render(<Picker initial={Q2} onChange={vi.fn()} />)
      expect(screen.getByRole('group', { name: 'Months' }).querySelectorAll('button')).toHaveLength(12)
      expect(screen.getByRole('button', { name: 'January 2026' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'January 2025' })).not.toBeInTheDocument()
      expect(screen.getByRole('group', { name: 'Quarters' }).querySelectorAll('button')).toHaveLength(4)
    })

    it('steps a year at a time and not past this year', async () => {
      narrow(600)
      render(<Picker initial={Q2} onChange={vi.fn()} />)
      expect(screen.getByRole('button', { name: 'Later years' })).toBeDisabled()
      await userEvent.click(screen.getByRole('button', { name: 'Earlier years' }))
      expect(screen.getByRole('button', { name: '2025' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: '2026' })).not.toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'Later years' }))
      expect(screen.getByRole('button', { name: '2026' })).toBeInTheDocument()
    })

    it('keeps two years where the panel is wide enough', () => {
      narrow(1100)
      render(<Picker initial={Q2} onChange={vi.fn()} />)
      expect(screen.getByRole('group', { name: 'Months' }).querySelectorAll('button')).toHaveLength(24)
    })
  })
})
