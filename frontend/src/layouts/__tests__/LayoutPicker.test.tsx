// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import type { Layout, LayoutKind } from '../types'

vi.mock('../api', () => ({ listLayouts: vi.fn() }))
import * as api from '../api'
import { LayoutPicker } from '../LayoutPicker'

const layout = (id: string, name: string, defaultFor: LayoutKind[]): Layout => ({
  id, name, default_for: defaultFor, style: 'classic', accent_color: '#000000', font: 'sans', logo_side: 'left', address_side: 'left',
  footer: '', logo: null, created_at: '', updated_at: '',
})

describe('LayoutPicker', () => {
  it("names the default for the document's own type", async () => {
    vi.mocked(api.listLayouts).mockResolvedValue([layout('a', 'Quotes look', ['quote']), layout('b', 'Order look', ['order', 'invoice'])])

    render(<MemoryRouter><LayoutPicker token="t" kind="order" value={null} onChange={vi.fn()} /></MemoryRouter>)

    const select = screen.getByLabelText('Layout')
    await waitFor(() => expect(within(select).getAllByRole('option').map(o => o.textContent)).toEqual(['Default (Order look)', 'Quotes look']))
  })

  it('falls back to the first layout when the type has no default', async () => {
    vi.mocked(api.listLayouts).mockResolvedValue([layout('a', 'Alpha', ['quote']), layout('b', 'Beta', [])])

    render(<MemoryRouter><LayoutPicker token="t" kind="invoice" value={null} onChange={vi.fn()} /></MemoryRouter>)

    await waitFor(() => expect(within(screen.getByLabelText('Layout')).getAllByRole('option')[0]).toHaveTextContent('Default (Alpha)'))
  })
})
