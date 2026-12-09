// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LayoutInput } from '../types'

vi.mock('../api', () => ({ previewLayout: vi.fn(), previewLayoutImage: vi.fn() }))
import * as api from '../api'
import { LayoutEditor } from '../LayoutEditor'

const initial: LayoutInput = { style: 'classic', accent_color: '#0f766e', font: 'sans', logo_side: 'left', address_side: 'left', footer: '', logo: null, logo_size: 'medium', text_size: 'normal', hidden_details: [], hidden_facts: [], hide_payment_text: false, show_payment_qr: false }

beforeEach(() => {
  vi.clearAllMocks()
  URL.createObjectURL = vi.fn(() => 'blob:preview')
  URL.revokeObjectURL = vi.fn()
  vi.mocked(api.previewLayoutImage).mockResolvedValue(new Blob(['png'], { type: 'image/png' }))
})

function renderEditor(onSave = vi.fn()) {
  render(<LayoutEditor token="tok" kind="quote" initial={initial} initialName="Main" title="Main" saving={false} error="" onSave={onSave} onBack={vi.fn()} />)
  return onSave
}

const section = (name: string) => screen.getByRole('group', { name })

describe('LayoutEditor', () => {
  it('groups the settings in sections that open and close', async () => {
    renderEditor()

    for (const name of ['Look', 'Logo', 'Your details', 'Customer address', 'Facts row', 'Footer and payment']) {
      expect(screen.getByText(name, { selector: 'summary *, summary' })).toBeInTheDocument()
    }
    const look = screen.getByText('Look', { selector: 'summary *, summary' }).closest('details')!
    expect(look).toHaveAttribute('open')
    await userEvent.click(screen.getByText('Look', { selector: 'summary *, summary' }))
    expect(look).not.toHaveAttribute('open')
  })

  it('shows the preview as an image of the page, redrawn after a change', async () => {
    renderEditor()

    const img = await screen.findByRole('img', { name: 'Preview' })
    expect(img).toHaveAttribute('src', 'blob:preview')
    expect(api.previewLayoutImage).toHaveBeenCalledTimes(1)
    expect(api.previewLayoutImage).toHaveBeenCalledWith('tok', 'quote', expect.anything())
    expect(screen.getByText('A sample quote in this layout')).toBeInTheDocument()

    await userEvent.click(within(section('Text size')).getByRole('radio', { name: 'Large' }))
    await waitFor(() => expect(api.previewLayoutImage).toHaveBeenLastCalledWith('tok', 'quote', expect.objectContaining({ text_size: 'large' })), { timeout: 2000 })
  })

  it('saves every print option', async () => {
    const onSave = renderEditor()

    await userEvent.click(screen.getByText('Logo', { selector: 'summary *, summary' }))
    await userEvent.click(within(section('Logo position')).getByRole('radio', { name: 'Centre' }))
    await userEvent.click(within(section('Logo size')).getByRole('radio', { name: 'Large' }))
    await userEvent.click(screen.getByText('Your details', { selector: 'summary *, summary' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Phone' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Website' }))
    await userEvent.click(screen.getByText('Facts row', { selector: 'summary *, summary' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Your reference' }))
    await userEvent.click(screen.getByText('Footer and payment', { selector: 'summary *, summary' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'End invoices with how to pay' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Payment QR code' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save layout' }))

    expect(onSave).toHaveBeenCalledWith('Main', expect.objectContaining({
      logo_side: 'center', logo_size: 'large', text_size: 'normal',
      hidden_details: ['phone', 'website'], hidden_facts: ['reference'], hide_payment_text: true, show_payment_qr: true,
    }))
  })

  it('names the layout', async () => {
    const onSave = renderEditor()

    const name = screen.getByLabelText('Name')
    expect(name).toHaveValue('Main')
    await userEvent.clear(name)
    await userEvent.type(name, ' Pallets ')
    await userEvent.click(screen.getByRole('button', { name: 'Save layout' }))

    expect(onSave).toHaveBeenCalledWith('Pallets', expect.anything())
  })

  it('opens the preview as a PDF too', async () => {
    vi.mocked(api.previewLayout).mockResolvedValue(new Blob(['%PDF']))
    const open = vi.spyOn(window, 'open').mockReturnValue({ location: { href: '' }, close: vi.fn() } as unknown as Window)
    renderEditor()

    await userEvent.click(screen.getByRole('button', { name: 'Open as PDF' }))

    await waitFor(() => expect(api.previewLayout).toHaveBeenCalledWith('tok', 'quote', expect.objectContaining({ style: 'classic' })))
    open.mockRestore()
  })
})
