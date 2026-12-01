// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import type { Layout, LayoutInput, LayoutKind } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../api', () => ({
  listLayouts: vi.fn(), listPresets: vi.fn(), saveLayout: vi.fn(), resetLayout: vi.fn(), previewLayout: vi.fn(), previewLayoutImage: vi.fn(),
}))
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { DocumentLayoutsSection } from '../DocumentLayoutsSection'

const preset = (style: LayoutInput['style'], accent = '#1f2937'): LayoutInput =>
  ({ style, accent_color: accent, font: 'serif', logo_side: 'right', address_side: 'left', footer: '', logo: null })
const layout = (kind: LayoutKind, style: LayoutInput['style']): Layout =>
  ({ ...preset(style, '#0f766e'), font: 'sans', id: `l-${kind}`, kind, created_at: '', updated_at: '' })

beforeEach(() => {
  vi.clearAllMocks()
  URL.createObjectURL = vi.fn(() => 'blob:preview')
  URL.revokeObjectURL = vi.fn()
  vi.mocked(api.listPresets).mockResolvedValue([preset('classic'), preset('modern'), preset('compact')])
  vi.mocked(api.listLayouts).mockResolvedValue([layout('invoice', 'modern')])
  vi.mocked(api.previewLayoutImage).mockResolvedValue(new Blob(['png']))
})

describe('DocumentLayoutsSection', () => {
  it('shows one entry per type of document, each its own layout or the standard one', async () => {
    render(<DocumentLayoutsSection />)

    const quote = await screen.findByTestId('layout-quote')
    expect(quote).toHaveTextContent('Quote layout')
    expect(quote).toHaveTextContent('Standard layout · Classic · Serif')
    expect(screen.getByTestId('layout-order')).toHaveTextContent('Sales order layout')
    const invoice = screen.getByTestId('layout-invoice')
    expect(invoice).toHaveTextContent('Sales invoice layout')
    expect(invoice).toHaveTextContent('Your own layout · Modern · Sans serif')
    expect(within(quote).queryByRole('button', { name: /Reset/ })).not.toBeInTheDocument()
    expect(within(invoice).getByRole('button', { name: 'Reset Sales invoice layout to standard' })).toBeInTheDocument()
  })

  it('customises a standard type from the standard layout, previewing a sample of that type, and saves it', async () => {
    vi.mocked(api.saveLayout).mockResolvedValue(layout('order', 'classic'))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-order')).getByRole('button', { name: 'Edit Sales order layout' }))
    expect(screen.getByRole('heading', { name: 'Sales order layout' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /Classic/ })).toBeChecked()
    await waitFor(() => expect(api.previewLayoutImage).toHaveBeenCalledWith('tok', 'order', expect.objectContaining({ style: 'classic' })), { timeout: 2000 })

    await userEvent.click(screen.getByText('Customer address', { selector: 'summary *' }))
    await userEvent.click(within(screen.getByRole('group', { name: 'Customer address' })).getByRole('radio', { name: 'Right' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save layout' }))

    await waitFor(() => expect(api.saveLayout).toHaveBeenCalledWith('tok', 'order', expect.objectContaining({ style: 'classic', address_side: 'right' })))
    expect(await screen.findByRole('heading', { name: 'Document layouts' })).toBeInTheDocument()
    expect(api.listLayouts).toHaveBeenCalledTimes(2)
  })

  it('edits a type\'s own layout from what it is', async () => {
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-invoice')).getByRole('button', { name: 'Edit Sales invoice layout' }))

    expect(screen.getByRole('radio', { name: /Modern/ })).toBeChecked()
  })

  it('resets a type to the standard layout after asking, and says when it fails', async () => {
    vi.mocked(api.resetLayout).mockResolvedValueOnce(null).mockRejectedValueOnce(new CodedApiError('NOT_FOUND', 'x'))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-invoice')).getByRole('button', { name: 'Reset Sales invoice layout to standard' }))
    await acceptConfirm()
    await waitFor(() => expect(api.resetLayout).toHaveBeenCalledWith('tok', 'invoice'))

    await userEvent.click(within(screen.getByTestId('layout-invoice')).getByRole('button', { name: 'Reset Sales invoice layout to standard' }))
    await acceptConfirm()
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
