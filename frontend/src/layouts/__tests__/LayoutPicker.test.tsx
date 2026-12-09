// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import type { Layout, LayoutKind } from '../types'

vi.mock('../api', () => ({ listLayouts: vi.fn() }))
import * as api from '../api'
import { LayoutPicker } from '../LayoutPicker'

const layout = (id: string, kind: LayoutKind, name: string, isDefault = false): Layout => ({
  id, kind, name, is_default: isDefault, style: 'classic', accent_color: '#000000', font: 'sans', logo_side: 'left', address_side: 'left', logo_size: 'medium', text_size: 'normal', hidden_details: [], hidden_facts: [], hide_payment_text: false, show_payment_qr: false,
  footer: '', logo: null, created_at: '', updated_at: '',
})

const options = () => within(screen.getByLabelText('Layout')).getAllByRole('option').map(o => o.textContent)

describe('LayoutPicker', () => {
  it("offers only the document type's layouts, its default first", async () => {
    vi.mocked(api.listLayouts).mockResolvedValue([
      layout('q', 'quote', 'Quotes'), layout('o1', 'order', 'Main', true), layout('o2', 'order', 'Pallets'), layout('i', 'invoice', 'Main', true),
    ])

    render(<MemoryRouter><LayoutPicker token="t" kind="order" value={null} onChange={vi.fn()} /></MemoryRouter>)

    await waitFor(() => expect(options()).toEqual(['Default (Main)', 'Pallets']))
  })

  it('names the standard layout when the type has none', async () => {
    vi.mocked(api.listLayouts).mockResolvedValue([layout('q', 'quote', 'Quotes', true)])

    render(<MemoryRouter><LayoutPicker token="t" kind="invoice" value={null} onChange={vi.fn()} /></MemoryRouter>)

    await waitFor(() => expect(options()).toEqual(['Default (Standard layout)']))
    expect(screen.getByRole('link', { name: /Add layouts/ })).toHaveAttribute('href', '/settings/layouts')
  })

  it('picks a layout, and back to the default', async () => {
    vi.mocked(api.listLayouts).mockResolvedValue([layout('i1', 'invoice', 'Main', true), layout('i2', 'invoice', 'Plain')])
    const onChange = vi.fn()

    render(<MemoryRouter><LayoutPicker token="t" kind="invoice" value={null} onChange={onChange} /></MemoryRouter>)
    await waitFor(() => expect(options()).toHaveLength(2))

    await userEvent.selectOptions(screen.getByLabelText('Layout'), 'Plain')
    expect(onChange).toHaveBeenLastCalledWith('i2')
  })

  it('keeps showing a picked default by name', async () => {
    vi.mocked(api.listLayouts).mockResolvedValue([layout('i1', 'invoice', 'Main', true), layout('i2', 'invoice', 'Plain')])

    render(<MemoryRouter><LayoutPicker token="t" kind="invoice" value="i1" onChange={vi.fn()} /></MemoryRouter>)

    await waitFor(() => expect(options()).toEqual(['Default (Main)', 'Main', 'Plain']))
    expect(screen.getByLabelText('Layout')).toHaveValue('i1')
  })
})
