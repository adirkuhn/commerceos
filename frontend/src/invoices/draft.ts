import type { PickedCustomer } from '../customers/CustomerPicker'
import { formatQuantity, parseMinor, parseQuantity } from './numbers'
import type { BillTo, DraftInput, Invoice, InvoiceLanguage } from './types'

// What the editor holds: numbers as typed, so "1," can be on its way to
// "1,5" without the field fighting back.
export interface DraftLine {
  key: string
  description: string
  quantity: string
  unitPrice: string
  vatCodeId: string | null
  productId: string | null
  skuId: string | null
  // The line's category (a revenue account); null the sales account.
  ledgerAccountId: string | null
  // A line copied from a sales order: what it was loaded with and the
  // amounts it was charged. While its quantity, price and VAT code stay
  // as loaded (isCopied) it counts as charged; edited, it is worked out
  // from quantity x price again.
  copied?: CopiedLine | null
}

export interface CopiedLine {
  quantity: string
  unitPrice: string
  vatCodeId: string | null
  unitPriceMinor: number
  rate: number
  net: number
  vat: number
}

// isCopied: a line copied from an order, still as it was copied.
export function isCopied(l: DraftLine): l is DraftLine & { copied: CopiedLine } {
  const c = l.copied
  return !!c && l.quantity === c.quantity && l.unitPrice === c.unitPrice && l.vatCodeId === c.vatCodeId
}

// copiedAmount is a copied line's total as shown: with VAT when the
// prices include it.
export function copiedAmount(c: CopiedLine, pricesIncludeTax: boolean): number {
  return pricesIncludeTax ? c.net + c.vat : c.net
}

export interface DraftState {
  customer: PickedCustomer | null
  billTo: BillTo
  issueDate: string
  paymentTerm: string
  // The workflow it follows; null takes the customer's, then the default.
  workflowId: string | null
  reference: string
  language: InvoiceLanguage | ''
  pricesIncludeTax: boolean
  notes: string
  layoutId: string | null
  lines: DraftLine[]
}

export const EMPTY_BILL_TO: BillTo = { name: '', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' }

let next = 0
// newLine is an empty line, with the VAT code and category it starts at.
export function newLine(start: Pick<Partial<DraftLine>, 'vatCodeId' | 'ledgerAccountId'> = {}): DraftLine {
  next += 1
  return { key: `new-${next}`, description: '', quantity: '1', unitPrice: '', vatCodeId: null, productId: null, skuId: null, ledgerAccountId: null, ...start }
}

// isBlank: nothing typed or picked on the line yet (it is not saved).
export function isBlank(l: DraftLine): boolean {
  return !l.description.trim() && !l.unitPrice.trim() && !l.productId
}

function amountText(minor: number): string {
  return (minor / 100).toFixed(2)
}

export function draftFrom(inv: Invoice | null, language: string): DraftState {
  if (!inv) {
    return { customer: null, billTo: EMPTY_BILL_TO, issueDate: '', paymentTerm: '', workflowId: null, reference: '', language: '', pricesIncludeTax: false, notes: '', layoutId: null, lines: [newLine()] }
  }
  return {
    customer: inv.customer_id ? { id: inv.customer_id, name: inv.bill_to.name, email: inv.bill_to.email } : null,
    billTo: inv.bill_to,
    issueDate: inv.issue_date ?? '',
    paymentTerm: String(inv.payment_term_days),
    workflowId: inv.workflow_id ?? null,
    reference: inv.reference,
    language: inv.language,
    pricesIncludeTax: inv.prices_include_tax,
    notes: inv.notes,
    layoutId: inv.layout_id ?? null,
    // A draft without lines still offers one to type in.
    lines: inv.lines.length === 0 ? [newLine()] : inv.lines.map(l => {
      const quantity = formatQuantity(l.quantity_milli, language)
      const copied = l.net_minor != null && l.vat_minor != null
      // A copied line shows its unit price as it comes, up to 4 decimals.
      const unitPrice = copied && l.unit_price ? l.unit_price : amountText(l.unit_price_minor)
      return {
        key: l.id, description: l.description, quantity, unitPrice, vatCodeId: l.vat_code_id, productId: l.product_id, skuId: l.sku_id,
        ledgerAccountId: l.ledger_account_id ?? null,
        copied: copied ? { quantity, unitPrice, vatCodeId: l.vat_code_id, unitPriceMinor: l.unit_price_minor, rate: l.vat_rate_basis_points, net: l.net_minor ?? 0, vat: l.vat_minor ?? 0 } : null,
      }
    }),
  }
}

export type LineField = 'quantity' | 'unitPrice'
export type DraftErrors = { paymentTerm?: true; lines: Record<string, LineField[]> }

// The draft as the API takes it, or the fields that are not numbers. Blank
// lines (no words, no price) are left out.
export function toInput(d: DraftState): { input: DraftInput | null; errors: DraftErrors } {
  const errors: DraftErrors = { lines: {} }
  const lines = d.lines.filter(l => l.description.trim() || l.unitPrice.trim()).map(l => {
    const quantity = parseQuantity(l.quantity)
    // An unchanged copied line sends its price as it came, so it keeps
    // its amounts (its shown price may have 4 decimals).
    const price = isCopied(l) ? l.copied.unitPriceMinor : l.unitPrice.trim() === '' ? 0 : parseMinor(l.unitPrice)
    const bad: LineField[] = []
    if (quantity === null || quantity === 0) bad.push('quantity')
    if (price === null) bad.push('unitPrice')
    if (bad.length) errors.lines[l.key] = bad
    // A saved line names itself (new lines have keys of their own).
    const id = l.key.startsWith('new-') ? null : l.key
    return { id, description: l.description.trim(), quantity_milli: quantity ?? 0, unit_price_minor: price ?? 0, vat_code_id: l.vatCodeId, product_id: l.productId, sku_id: l.skuId,
      ledger_account_id: l.ledgerAccountId }
  })
  let term: number | null = null
  if (d.paymentTerm.trim() !== '') {
    term = Number(d.paymentTerm)
    if (!Number.isInteger(term) || term < 0 || term > 365) errors.paymentTerm = true
  }
  if (errors.paymentTerm || Object.keys(errors.lines).length) return { input: null, errors }
  const input: DraftInput = {
    customer_id: d.customer?.id ?? null,
    reference: d.reference.trim(),
    prices_include_tax: d.pricesIncludeTax,
    issue_date: d.issueDate || null,
    payment_term_days: term,
    workflow_id: d.workflowId,
    notes: d.notes,
    layout_id: d.layoutId,
    lines,
    bill_to: d.customer ? null : d.billTo,
    language: d.language || null,
    currency: null,
  }
  return { input, errors }
}

// withPricesIncludingVAT switches the draft's prices to with or without
// VAT (#340). A copied line still as copied keeps its amounts; only the
// unit price it shows -- and sends, so the server keeps it copied -- is
// worked out the other way: its amount over its quantity, to 4 decimals.
export function withPricesIncludingVAT(d: DraftState, on: boolean): DraftState {
  const lines = d.lines.map(l => {
    if (!isCopied(l)) return l
    const qty = parseQuantity(l.copied.quantity)
    if (!qty) return l
    const amount = copiedAmount(l.copied, on)
    const unitPrice = decimalE4(roundDiv(amount * 100 * 1000, qty))
    const copied = { ...l.copied, unitPrice, unitPriceMinor: roundDiv(amount * 1000, qty) }
    return { ...l, unitPrice, copied }
  })
  return { ...d, pricesIncludeTax: on, lines }
}

// roundDiv rounds a / b half away from zero, as the server does.
function roundDiv(a: number, b: number): number {
  const q = Math.round(Math.abs(a) / Math.abs(b))
  return Math.sign(a) * Math.sign(b) < 0 ? -q : q
}

// decimalE4 writes ten-thousandths of the currency with 2 to 4 decimals,
// as the server's unit_price does (18260 is "1.826").
function decimalE4(e4: number): string {
  const sign = e4 < 0 ? '-' : ''
  const abs = Math.abs(e4)
  let frac = String(abs % 10000).padStart(4, '0').replace(/0+$/, '')
  while (frac.length < 2) frac += '0'
  return `${sign}${Math.floor(abs / 10000)}.${frac}`
}
