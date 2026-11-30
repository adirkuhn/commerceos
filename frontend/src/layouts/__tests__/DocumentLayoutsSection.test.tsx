// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import type { Layout, LayoutInput } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../api', () => ({
  listLayouts: vi.fn(), listPresets: vi.fn(), createLayout: vi.fn(), updateLayout: vi.fn(), deleteLayout: vi.fn(),
  makeDefaultLayout: vi.fn(), previewLayout: vi.fn(), previewLayoutImage: vi.fn(),
}))
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { DocumentLayoutsSection } from '../DocumentLayoutsSection'

const preset = (style: LayoutInput['style'], name: string): LayoutInput =>
  ({ name, style, accent_color: '#0f766e', font: 'sans', logo_side: 'left', address_side: 'left', footer: '', logo: null })
const layout = (id: string, name: string, isDefault: boolean): Layout =>
  ({ ...preset('classic', name), id, is_default: isDefault, created_at: '', updated_at: '' })

beforeEach(() => {
  vi.clearAllMocks()
  URL.createObjectURL = vi.fn(() => 'blob:preview')
  URL.revokeObjectURL = vi.fn()
  vi.mocked(api.listPresets).mockResolvedValue([preset('classic', 'Classic'), preset('modern', 'Modern'), preset('compact', 'Compact')])
  vi.mocked(api.listLayouts).mockResolvedValue([layout('l-1', 'Shop', true), layout('l-2', 'Plain', false)])
  vi.mocked(api.previewLayoutImage).mockResolvedValue(new Blob(['png']))
})

describe('DocumentLayoutsSection', () => {
  it('lists the layouts with the default marked', async () => {
    render(<DocumentLayoutsSection />)

    const shop = await screen.findByTestId('layout-l-1')
    expect(shop).toHaveTextContent('Default')
    expect(within(screen.getByTestId('layout-l-2')).getByRole('button', { name: 'Make default' })).toBeInTheDocument()
  })

  it('starts a new layout from a preset, previews it as it changes, and saves it', async () => {
    vi.mocked(api.createLayout).mockResolvedValue(layout('l-3', 'Bright', false))
    render(<DocumentLayoutsSection />)

    await userEvent.click(await screen.findByRole('button', { name: /Modern/ }))
    const name = screen.getByLabelText('Name')
    expect(name).toHaveValue('Modern')
    await waitFor(() => expect(api.previewLayoutImage).toHaveBeenCalledWith('tok', expect.objectContaining({ style: 'modern' })), { timeout: 2000 })
    expect(await screen.findByRole('img', { name: 'Preview' })).toHaveAttribute('src', 'blob:preview')

    await userEvent.clear(name)
    await userEvent.type(name, 'Bright')
    await userEvent.click(screen.getByText('Customer address', { selector: 'summary *' }))
    await userEvent.click(within(screen.getByRole('group', { name: 'Customer address' })).getByRole('radio', { name: 'Right' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save layout' }))

    await waitFor(() => expect(api.createLayout).toHaveBeenCalledWith('tok', expect.objectContaining({ name: 'Bright', style: 'modern', address_side: 'right' })))
    expect(await screen.findByRole('heading', { name: 'Document layouts' })).toBeInTheDocument()
  })

  it('makes another layout the default', async () => {
    vi.mocked(api.makeDefaultLayout).mockResolvedValue(layout('l-2', 'Plain', true))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-l-2')).getByRole('button', { name: 'Make default' }))

    expect(api.makeDefaultLayout).toHaveBeenCalledWith('tok', 'l-2')
  })

  it('deletes after asking, and shows why the default cannot go', async () => {
    vi.mocked(api.deleteLayout).mockRejectedValue(new CodedApiError('LAYOUT_DEFAULT_IN_USE', 'x'))
    render(<DocumentLayoutsSection />)

    await userEvent.click(within(await screen.findByTestId('layout-l-1')).getByRole('button', { name: 'Delete Shop' }))
    await acceptConfirm()

    expect(await screen.findByRole('alert')).toHaveTextContent('Make another layout the default before deleting this one.')
  })
})
