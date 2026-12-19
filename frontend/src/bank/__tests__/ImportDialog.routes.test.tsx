// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'
import { bankAccount } from './fixtures'
import { ImportDialog } from '../ImportDialog'

// #222, #231: "Import statement" (Bank) is offered for the rules of bank.import
// in actionRules.json; reading, mapping and importing a CSV, against the
// real bank client, calls only that action's routes.
afterEach(() => { vi.unstubAllGlobals() })

describe('Import statement routes', () => {
  it('previews, maps and imports a CSV through the routes of bank.import', async () => {
    const writes = recordWrites((_method, path) => {
      if (path.endsWith('/bank-imports/preview')) {
        return { format: 'csv', delimiter: 'semicolon', mapped: false, rows: [['Datum', 'Omschrijving', 'Bedrag'], ['01-11-2026', 'Coffee', '-3,00']] }
      }
      return [{ id: 'imp-1', account_id: 'acc-1', format: 'csv', file_name: 'x.csv', added: 1, skipped: 0, adopted: 0, created_at: '' }]
    })
    const onImported = vi.fn()
    renderAt(<ImportDialog token="t" accounts={[bankAccount()]} accountId="acc-1" onImported={onImported} onClose={vi.fn()} />, '/bank')

    await userEvent.upload(screen.getByLabelText('Statement file'), new File(['x'], 'x.csv', { type: 'text/csv' }))
    const map = await screen.findByRole('region', { name: 'Which column holds what?' })
    await userEvent.selectOptions(within(map).getByLabelText('Column 1'), 'date')
    await userEvent.selectOptions(within(map).getByLabelText('Column 2'), 'description')
    await userEvent.selectOptions(within(map).getByLabelText('Column 3'), 'amount')
    await userEvent.click(screen.getByRole('button', { name: 'Save columns and import' }))

    await waitFor(() => expect(onImported).toHaveBeenCalled())
    // Read, then import with the mapping: no separate mapping call (#231).
    expect(writes).toEqual(['POST /api/v1/bank-imports/preview', 'POST /api/v1/bank-imports'])
    expectWritesCoveredBy('bank.import', writes)
  })
})
