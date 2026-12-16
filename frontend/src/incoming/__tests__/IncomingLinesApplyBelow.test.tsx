// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import type { LedgerAccount, VatCode } from '../../bookkeeping/types'
import { IncomingLines, type LineDraft } from '../IncomingLines'

const code = (id: string, name: string, rate: number): VatCode =>
  ({ id, key: '', name, kind: 'purchase', rate_basis_points: rate, boxes: [], active: true, position: 0, is_default: false })
const codes = [code('v21', '21% VAT', 2100), code('v9', '9% VAT', 900), code('v0', 'No VAT', 0)]
const account = (id: string, name: string): LedgerAccount =>
  ({ id, code: id, name, type: 'expenses', taxonomy: '', role: '', archived: false })
const accounts = [account('4000', 'Office'), account('4100', 'Transport')]

const line = (key: string): LineDraft => ({ key, description: key, quantity: '1', price: '10', vat_code_id: 'v21', ledger_account_id: '4000' })

// The lines as the page keeps them, with what was last handed up.
function Harness({ start, readOnly = false, seen }: { start: LineDraft[]; readOnly?: boolean; seen: { lines: LineDraft[] } }) {
  const [lines, setLines] = useState(start)
  return <IncomingLines lines={lines} onChange={l => { seen.lines = l; setLines(l) }} codes={codes} accounts={accounts} currency="EUR" readOnly={readOnly} />
}

async function pick(label: string, option: string) {
  await userEvent.click(screen.getByRole('combobox', { name: label }))
  await userEvent.click(screen.getByRole('option', { name: option }))
}

describe('IncomingLines: apply to the lines below', () => {
  it('gives a changed VAT rate to every line below, and then offers it no more', async () => {
    const seen = { lines: [] as LineDraft[] }
    render(<Harness start={[line('a'), line('b'), line('c')]} seen={seen} />)
    expect(screen.queryByRole('button', { name: /lines below/ })).toBeNull()

    await pick('VAT 2', 'No VAT')
    await userEvent.click(screen.getByRole('button', { name: 'Apply the VAT of line 2 to the lines below' }))

    expect(seen.lines.map(l => l.vat_code_id)).toEqual(['v21', 'v0', 'v0'])
    expect(screen.getByRole('combobox', { name: 'VAT 3' })).toHaveTextContent('No VAT')
    expect(screen.queryByRole('button', { name: /lines below/ })).toBeNull()
  })

  it('gives a changed category to every line below, leaving their VAT', async () => {
    const seen = { lines: [] as LineDraft[] }
    render(<Harness start={[line('a'), line('b')]} seen={seen} />)

    await pick('Category 1', '4100 Transport')
    const apply = screen.getByRole('button', { name: 'Apply the category of line 1 to the lines below' })
    expect(apply).toHaveTextContent('Apply to lines below')
    await userEvent.click(apply)

    expect(seen.lines.map(l => l.ledger_account_id)).toEqual(['4100', '4100'])
    expect(seen.lines.map(l => l.vat_code_id)).toEqual(['v21', 'v21'])
  })

  it('offers nothing on the last line or a document that cannot change', async () => {
    const seen = { lines: [] as LineDraft[] }
    const { unmount } = render(<Harness start={[line('a'), line('b')]} seen={seen} />)
    await pick('VAT 2', '9% VAT')
    expect(screen.queryByRole('button', { name: /lines below/ })).toBeNull()
    unmount()

    render(<Harness start={[line('a'), line('b')]} readOnly seen={seen} />)
    expect(within(document.body).queryByRole('button', { name: /lines below/ })).toBeNull()
  })
})
