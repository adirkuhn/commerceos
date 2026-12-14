// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { rowOpenProps } from '../rowOpen'

describe('rowOpenProps', () => {
  it('opens on click and on Enter on the row, not on Enter inside it', () => {
    const open = vi.fn()
    render(<table><tbody><tr data-testid="row" {...rowOpenProps(open)}><td><input type="checkbox" aria-label="pick" /></td></tr></tbody></table>)
    const row = screen.getByTestId('row')

    expect(row).toHaveAttribute('tabindex', '0')
    fireEvent.click(row)
    fireEvent.keyDown(row, { key: 'Enter' })
    fireEvent.keyDown(screen.getByRole('checkbox'), { key: 'Enter' })
    fireEvent.keyDown(row, { key: 'a' })

    expect(open).toHaveBeenCalledTimes(2)
  })
})
