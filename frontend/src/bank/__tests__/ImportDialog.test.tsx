// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { bankAccount } from './fixtures'

vi.mock('../api', () => ({ previewStatement: vi.fn(), importStatement: vi.fn(), saveMapping: vi.fn() }))
import * as api from '../api'
import { ImportDialog } from '../ImportDialog'

beforeEach(() => vi.clearAllMocks())

const accounts = [bankAccount(), bankAccount({ id: 'acc-2', name: 'Till', kind: 'cash', iban: '' })]

describe('ImportDialog', () => {
  it('imports a known format into the account the file names', async () => {
    vi.mocked(api.previewStatement).mockResolvedValue({ format: 'camt', delimiter: '', rows: [], mapped: false })
    vi.mocked(api.importStatement).mockResolvedValue([{ id: 'imp-1', account_id: 'acc-1', format: 'camt', file_name: 's.xml', added: 3, skipped: 1, adopted: 0, created_at: '' }])
    const onImported = vi.fn()
    renderAt(<ImportDialog token="t" accounts={accounts} onImported={onImported} onClose={vi.fn()} />, '/bank')

    const file = new File(['<Document/>'], 's.xml', { type: 'text/xml' })
    await userEvent.upload(screen.getByLabelText('Statement file'), file)
    expect(await screen.findByText('Recognised as CAMT (ISO 20022).')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Import' }))

    await waitFor(() => expect(api.importStatement).toHaveBeenCalledWith('t', file, '', undefined))
    expect(await screen.findByText('Main account: 3 added, 1 already there')).toBeInTheDocument()
    expect(onImported).toHaveBeenCalled()
  })

  it('maps a CSV once, then imports it', async () => {
    vi.mocked(api.previewStatement).mockResolvedValue({ format: 'csv', delimiter: 'semicolon', mapped: false,
      rows: [['Datum', 'Omschrijving', 'Bedrag'], ['01-11-2026', 'Coffee', '-3,00']] })
    vi.mocked(api.saveMapping).mockImplementation(async (_t, _a, m) => m)
    vi.mocked(api.importStatement).mockResolvedValue([{ id: 'imp-1', account_id: 'acc-2', format: 'csv', file_name: 'x.csv', added: 1, skipped: 0, adopted: 0, created_at: '' }])
    renderAt(<ImportDialog token="t" accounts={accounts} accountId="acc-2" onImported={vi.fn()} onClose={vi.fn()} />, '/bank/acc-2')

    const file = new File(['x'], 'x.csv', { type: 'text/csv' })
    await userEvent.upload(screen.getByLabelText('Statement file'), file)
    const map = await screen.findByRole('region', { name: 'Which column holds what?' })
    const save = screen.getByRole('button', { name: 'Save columns and import' })
    expect(save).toBeDisabled()

    await userEvent.selectOptions(within(map).getByLabelText('Column 1'), 'date')
    await userEvent.selectOptions(within(map).getByLabelText('Column 2'), 'description')
    await userEvent.selectOptions(within(map).getByLabelText('Column 3'), 'amount')
    await userEvent.click(within(map).getByLabelText('Decimal comma (1.234,56)'))
    expect(save).toBeEnabled()
    await userEvent.click(save)

    // The mapping goes with the import, one call (#231).
    await waitFor(() => expect(api.importStatement).toHaveBeenCalledWith('t', file, 'acc-2', expect.objectContaining({
      delimiter: 'semicolon', decimal_comma: true, date_column: 0, description_column: 1, amount_column: 2, skip_rows: 1,
    })))
    expect(api.saveMapping).not.toHaveBeenCalled()
    expect(await screen.findByText('Till: 1 added, 0 already there')).toBeInTheDocument()
  })

  it('asks for the account before a CSV can be read', async () => {
    vi.mocked(api.previewStatement).mockResolvedValue({ format: 'csv', delimiter: 'comma', rows: [['a', 'b']], mapped: false })
    renderAt(<ImportDialog token="t" accounts={accounts} onImported={vi.fn()} onClose={vi.fn()} />, '/bank')

    await userEvent.upload(screen.getByLabelText('Statement file'), new File(['a,b'], 'x.csv', { type: 'text/csv' }))
    expect(await screen.findByText('Choose the account this CSV is for.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save columns and import' })).toBeDisabled()
  })
})
