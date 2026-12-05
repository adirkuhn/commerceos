// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import type { Layout, LayoutInput, LayoutKind } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../api', () => ({
  listLayouts: vi.fn(), listPresets: vi.fn(), createLayout: vi.fn(), updateLayout: vi.fn(), deleteLayout: vi.fn(), makeLayoutDefault: vi.fn(),
  previewLayout: vi.fn(), previewLayoutImage: vi.fn(),
}))
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { DocumentLayoutsSection } from '../DocumentLayoutsSection'

const preset = (style: LayoutInput['style'], accent = '#1f2937'): LayoutInput =>
  ({ style, accent_color: accent, font: 'serif', logo_side: 'right', address_side: 'left', footer: '', logo: null, logo_size: 'medium', text_size: 'normal', hidden_details: [], hidden_facts: [], hide_payment_text: false, show_payment_qr: false })
const layout = (id: string, kind: LayoutKind, name: string, style: LayoutInput['style'], isDefault = false): Layout =>
  ({ ...preset(style, '#0f766e'), font: 'sans', id, kind, name, is_default: isDefault, created_at: '', updated_at: '' })

beforeEach(() => {
  vi.clearAllMocks()
  URL.createObjectURL = vi.fn(() => 'blob:preview')
  URL.revokeObjectURL = vi.fn()
  vi.mocked(api.listPresets).mockResolvedValue([preset('classic'), preset('modern'), preset('compact')])
  vi.mocked(api.listLayouts).mockResolvedValue([layout('i1', 'invoice', 'Main', 'modern', true), layout('i2', 'invoice', 'Plain', 'compact')])
  vi.mocked(api.previewLayoutImage).mockResolvedValue(new Blob(['png']))
})

describe('DocumentLayoutsSection', () => {
  it("lists each type's layouts, marking its default", async () => {
    render(<DocumentLayoutsSection />)

    const quotes = await screen.findByTestId('layouts-quote')
    expect(within(quotes).getByRole('heading', { name: 'Quotes' })).toBeInTheDocument()
    expect(quotes).toHaveTextContent('No layouts yet: these print in the standard layout.')
    expect(screen.getByTestId('layouts-order')).toHaveTextContent('Sales orders')
    const main = screen.getByTestId('layout-i1')
    expect(main).toHaveTextContent('Main')
    expect(main).toHaveTextContent('Default')
    expect(main).toHaveTextContent('Modern · Sans serif')
    expect(within(main).queryByRole('button', { name: /Make .* the default/ })).not.toBeInTheDocument()
    expect(within(screen.getByTestId('layout-i2')).getByRole('button', { name: 'Make Plain the default' })).toBeInTheDocument()
  })

  it('adds a layout for a type from a style, previewing a sample of that type', async () => {
    vi.mocked(api.createLayout).mockResolvedValue(layout('o1', 'order', 'Modern', 'modern', true))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layouts-order')).getByRole('button', { name: 'Add a layout for Sales orders' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Start from Modern' }))
    expect(screen.getByRole('heading', { name: 'New sales order layout' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /Modern/ })).toBeChecked()
    await waitFor(() => expect(api.previewLayoutImage).toHaveBeenCalledWith('tok', 'order', expect.objectContaining({ style: 'modern' })), { timeout: 2000 })

    const name = screen.getByLabelText('Name')
    await userEvent.clear(name)
    await userEvent.type(name, 'Pallets')
    await userEvent.click(screen.getByRole('button', { name: 'Save layout' }))

    await waitFor(() => expect(api.createLayout).toHaveBeenCalledWith('tok', 'order', 'Pallets', expect.objectContaining({ style: 'modern' })))
    expect(await screen.findByRole('heading', { name: 'Document layouts' })).toBeInTheDocument()
    expect(api.listLayouts).toHaveBeenCalledTimes(2)
  })

  it("adds a copy of one of the type's layouts", async () => {
    vi.mocked(api.createLayout).mockResolvedValue(layout('i3', 'invoice', 'Copy of Plain', 'compact'))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layouts-invoice')).getByRole('button', { name: 'Add a layout for Sales invoices' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Copy of Plain' }))
    expect(screen.getByLabelText('Name')).toHaveValue('Copy of Plain')
    expect(screen.getByRole('radio', { name: /Compact/ })).toBeChecked()
    await userEvent.click(screen.getByRole('button', { name: 'Save layout' }))

    await waitFor(() => expect(api.createLayout).toHaveBeenCalledWith('tok', 'invoice', 'Copy of Plain', expect.objectContaining({ style: 'compact' })))
  })

  it('edits a layout, renaming it', async () => {
    vi.mocked(api.updateLayout).mockResolvedValue(layout('i2', 'invoice', 'Short', 'compact'))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-i2')).getByRole('button', { name: 'Edit Plain' }))
    expect(screen.getByRole('heading', { name: 'Plain' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /Compact/ })).toBeChecked()
    await userEvent.clear(screen.getByLabelText('Name'))
    await userEvent.type(screen.getByLabelText('Name'), 'Short')
    await userEvent.click(screen.getByRole('button', { name: 'Save layout' }))

    await waitFor(() => expect(api.updateLayout).toHaveBeenCalledWith('tok', 'i2', 'Short', expect.objectContaining({ style: 'compact' })))
  })

  it('makes a layout the default', async () => {
    vi.mocked(api.makeLayoutDefault).mockResolvedValue(null)
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-i2')).getByRole('button', { name: 'Make Plain the default' }))

    await waitFor(() => expect(api.makeLayoutDefault).toHaveBeenCalledWith('tok', 'i2'))
    expect(api.listLayouts).toHaveBeenCalledTimes(2)
  })

  it('deletes a layout after asking, and says why a default cannot go', async () => {
    vi.mocked(api.deleteLayout).mockResolvedValueOnce(null)
      .mockRejectedValueOnce(new CodedApiError('LAYOUT_DEFAULT_IN_USE', 'x'))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-i2')).getByRole('button', { name: 'Delete Plain' }))
    await acceptConfirm()
    await waitFor(() => expect(api.deleteLayout).toHaveBeenCalledWith('tok', 'i2'))

    await userEvent.click(within(screen.getByTestId('layout-i1')).getByRole('button', { name: 'Delete Main' }))
    await acceptConfirm()
    expect(await screen.findByRole('alert')).toHaveTextContent('This layout is the default for its type.')
  })
})
