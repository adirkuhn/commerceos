// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import type { CustomField } from '../types'

vi.unmock('../CustomFieldsPanel')
vi.mock('../api', () => ({ listCustomFields: vi.fn(), getCustomFieldValues: vi.fn(), setCustomFieldValues: vi.fn() }))
import * as api from '../api'
import { CustomFieldsPanel } from '../CustomFieldsPanel'

const field = (id: string, over: Partial<CustomField> = {}): CustomField => ({
  id, entity: 'invoice', key: id, labels: { en: id.toUpperCase() }, type: 'text', options: [], required: false, show_on_pdf: false,
  position: 0, archived_at: null, created_at: '', updated_at: '', ...over,
})

function show(props: Partial<Parameters<typeof CustomFieldsPanel>[0]> = {}) {
  return render(<MemoryRouter><CustomFieldsPanel token="t" entity="invoice" entityId="inv-1" {...props} /></MemoryRouter>)
}

describe('CustomFieldsPanel', () => {
  beforeEach(() => vi.resetAllMocks())

  it('shows nothing while the shop has no fields here', async () => {
    vi.mocked(api.listCustomFields).mockResolvedValue([field('old', { archived_at: '2026-12-01T00:00:00Z' })])
    const { container } = show()
    await waitFor(() => expect(api.listCustomFields).toHaveBeenCalledWith('t', 'invoice'))
    expect(container.querySelector('[data-testid="custom-fields-panel"]')).toBeNull()
    expect(api.getCustomFieldValues).not.toHaveBeenCalled()
  })

  it('fills each field in and saves it on its own', async () => {
    vi.mocked(api.listCustomFields).mockResolvedValue([
      field('po', { labels: { en: 'PO number' }, required: true }),
      field('region', { labels: { en: 'Region' }, type: 'select', options: [{ key: 'north', labels: { en: 'North' } }] }),
    ])
    vi.mocked(api.getCustomFieldValues).mockResolvedValue([{ field_id: 'po', value: 'PO-1' }])
    vi.mocked(api.setCustomFieldValues).mockImplementation(async (_t, _e, _id, changed) =>
      Object.entries(changed).map(([field_id, value]) => ({ field_id, value })))
    show()

    const po = await screen.findByLabelText(/PO number/)
    expect(po).toHaveValue('PO-1')
    expect(screen.getByText(/required/)).toBeInTheDocument()
    await userEvent.clear(po)
    await userEvent.type(po, 'PO-2')
    await userEvent.tab()
    await waitFor(() => expect(api.setCustomFieldValues).toHaveBeenCalledWith('t', 'invoice', 'inv-1', { po: 'PO-2' }))

    await userEvent.selectOptions(screen.getByLabelText('Region'), 'North')
    await waitFor(() => expect(api.setCustomFieldValues).toHaveBeenLastCalledWith('t', 'invoice', 'inv-1', { region: 'north' }))
    expect(await screen.findAllByText('Saved')).toHaveLength(2)
  })

  it('shows why a value was not taken', async () => {
    vi.mocked(api.listCustomFields).mockResolvedValue([field('pallets', { labels: { en: 'Pallets' }, type: 'number' })])
    vi.mocked(api.getCustomFieldValues).mockResolvedValue([])
    vi.mocked(api.setCustomFieldValues).mockRejectedValue(new CodedApiError('CUSTOM_FIELD_INVALID_VALUE', 'bad', undefined))
    show()

    await userEvent.type(await screen.findByLabelText('Pallets'), 'many{Enter}')
    expect(await screen.findByRole('alert')).toHaveTextContent("This value doesn't fit the field.")
  })

  it('is read-only on a fixed document', async () => {
    vi.mocked(api.listCustomFields).mockResolvedValue([field('po', { labels: { en: 'PO number' } })])
    vi.mocked(api.getCustomFieldValues).mockResolvedValue([{ field_id: 'po', value: 'PO-1' }])
    show({ fixed: true })

    expect(await screen.findByLabelText('PO number')).toBeDisabled()
    expect(screen.getByText(/issued, final or booked/)).toBeInTheDocument()
  })
})
