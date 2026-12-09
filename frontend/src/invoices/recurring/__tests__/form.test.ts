import { describe, expect, it } from 'vitest'
import { formFrom, toRecurringInput, tomorrow } from '../form'

// The shop's day, as useDateFormat().today() gives it.
const today = '2026-11-28'

describe('recurring invoice form', () => {
  it('starts tomorrow, monthly, with one line to type in', () => {
    const f = formFrom(null, 'en', today)
    expect(f.startDate).toBe('2026-11-29')
    expect(f.unit).toBe('month')
    expect(f.lines).toHaveLength(1)
    expect(tomorrow(today)).toBe('2026-11-29')
    expect(tomorrow('2026-12-31')).toBe('2027-01-01')
  })

  it('says what is missing before it can be saved', () => {
    const f = formFrom(null, 'en', today)
    expect(toRecurringInput(f, today).problem).toBe('customer')
    f.customer = { id: 'c-1', name: 'Example Shop B.V.', email: '' }
    expect(toRecurringInput(f, today).problem).toBe('lines')
    f.lines = [{ ...f.lines[0], description: 'Hosting', unitPrice: '25' }]
    expect(toRecurringInput(f, today)).toMatchObject({ problem: 'line', badLines: [f.lines[0].key] })
    f.lines[0].vatCodeId = 'v21'
    f.startDate = '2026-11-28'
    expect(toRecurringInput(f, today).problem).toBe('start')
  })

  it('makes the input the API takes', () => {
    const f = formFrom(null, 'nl', today)
    f.customer = { id: 'c-1', name: 'Example Shop B.V.', email: 'jan@example.com' }
    f.lines = [{ ...f.lines[0], description: ' Hosting ', quantity: '1,5', unitPrice: '25,00', vatCodeId: 'v21' }]
    f.every = '3'
    f.unit = 'quarter'
    f.endDate = '2027-12-31'
    f.autoSend = true
    f.workflowId = 'wf-2'

    expect(toRecurringInput(f, today).input).toEqual({
      customer_id: 'c-1', reference: '', prices_include_tax: false, notes: '', layout_id: null, every: 3, unit: 'quarter',
      language: null, payment_term_days: null, currency: null,
      start_date: '2026-11-29', end_date: '2027-12-31', auto_send: true, workflow_id: 'wf-2',
      lines: [{ description: 'Hosting', quantity_milli: 1500, unit_price_minor: 2500, vat_code_id: 'v21', ledger_account_id: null }],
    })
  })
})
