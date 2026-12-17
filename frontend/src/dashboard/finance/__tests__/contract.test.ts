import { describe, expect, it } from 'vitest'
import spec from '../../../../../backend/api/statements/openapi.yaml?raw'
import type { FinancialOverview, OverviewAttention, OverviewCashAccount, OverviewOpen, OverviewOss, OverviewProfit, OverviewVat } from '../types'

// Pins the Today page's money types to the backend OpenAPI contract: a
// required field added, renamed or dropped on one side fails here.
function requiredFields(yaml: string, schema: string): string[] {
  const block = yaml.replace(/\r\n/g, '\n').split(`\n    ${schema}:\n`)[1] ?? ''
  const m = /\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)
  return m ? m[1].split(',').map(s => s.trim()) : []
}

type Required<T> = { [K in keyof T as undefined extends T[K] ? never : K]: true }

const overview: Required<FinancialOverview> = { today: true, currency: true, ledger: true, unavailable: true }
const cash: Required<OverviewCashAccount> = { ledger_account_id: true, name: true, balance_minor: true }
const open: Required<OverviewOpen> = { total_minor: true, overdue_minor: true, documents: true, overdue: true }
const vat: Required<OverviewVat> = { period_id: true, start: true, end: true, status: true, payable_minor: true, deadline: true }
const oss: Required<OverviewOss> = { start: true, end: true, over: true, vat_minor: true, deadline: true }
const profit: Required<OverviewProfit> = { from: true, to: true, compare_from: true, compare_to: true, revenue_minor: true,
  result_minor: true, compare_revenue_minor: true, compare_result_minor: true }
const attention: Required<OverviewAttention> = { posting_problems: true, open_transactions: true, draft_documents: true, rule_payment_failed: true, missing_roles: true }

describe('financial overview contract', () => {
  it.each([
    ['FinancialOverview', overview], ['OverviewCashAccount', cash], ['OverviewOpen', open], ['OverviewVat', vat],
    ['OverviewOss', oss], ['OverviewProfit', profit], ['OverviewAttention', attention],
  ])('%s has exactly the fields the spec requires', (schema, sample) => {
    expect(Object.keys(sample).sort()).toEqual(requiredFields(spec, schema).sort())
  })
})
