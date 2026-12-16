import { describe, expect, it } from 'vitest'
import { destinationOf, groupMethods, keyOf, needsMapping, NOT_PAID, withDestination, withSuggestion } from '../grouping'
import type { PaymentAccount, PaymentMethod } from '../types'

const method = (over: Partial<PaymentMethod>): PaymentMethod => ({
  channel: 'woocommerce', code: 'x', name: '', kind: '', account_id: null, not_paid_at_checkout: false,
  title: '', order_count: 0, last_seen_at: null, saved: false, suggestion: null, ...over,
})
const account = (id: string): PaymentAccount => ({ id, name: id, kind: 'bank', provider: '', active: true, ledger_code: null })

describe('payment method grouping', () => {
  it('keys a method by channel and code in any case', () => {
    expect(keyOf({ channel: 'pos', code: 'Card' })).toBe(keyOf({ channel: 'pos', code: 'CARD' }))
    expect(keyOf({ channel: 'pos', code: 'card' })).not.toBe(keyOf({ channel: 'woocommerce', code: 'card' }))
  })

  it('splits methods to map, per account in the accounts order, and not paid at checkout', () => {
    const a = method({ code: 'a', account_id: 'fa-2' })
    const b = method({ code: 'b', account_id: 'fa-1' })
    const c = method({ code: 'c' })
    const d = method({ code: 'bacs', not_paid_at_checkout: true })
    const e = method({ code: 'e', account_id: 'fa-2' })
    const g = groupMethods([a, b, c, d, e], [account('fa-1'), account('fa-2'), account('fa-3')])
    expect(g.needsMapping).toEqual([c])
    expect(g.byAccount.map(x => [x.account.id, x.methods.map(m => m.code)])).toEqual([['fa-1', ['b']], ['fa-2', ['a', 'e']]])
    expect(g.notPaid).toEqual([d])
    expect(needsMapping(c)).toBe(true)
    expect(needsMapping(d)).toBe(false)
  })

  it('sets where the money goes as one value', () => {
    const m = method({ code: 'cod', name: 'Cash on delivery', kind: 'pay_later', account_id: 'fa-1' })
    expect(destinationOf(m)).toBe('fa-1')
    expect(withDestination(m, NOT_PAID)).toEqual({ channel: 'woocommerce', code: 'cod', name: 'Cash on delivery', kind: 'pay_later', account_id: null, not_paid_at_checkout: true })
    expect(withDestination(m, '')).toMatchObject({ account_id: null, not_paid_at_checkout: false })
    expect(withSuggestion(method({}), { account_id: 'fa-9', not_paid_at_checkout: false })).toMatchObject({ account_id: 'fa-9', not_paid_at_checkout: false })
  })
})
