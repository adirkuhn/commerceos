import type { PackScan, PackScanSKU, PickingSessionLineItem } from './types'

export interface LineRefund {
  scanId: string
  quantity: number
  reason: string
}

// A product that goes in the box instead of (part of) an order line.
export interface LineReplacement {
  scanId: string
  skuId: string
  // Empty when the SKU is no longer known.
  name: string
  skuCode: string
  productId: string | null
  mediaId: string | null
  // How many of the replacement go in the box...
  quantity: number
  // ...for how many of the ordered units.
  covers: number
}

// What happened to each part of one order line while packing.
export interface PackLineBreakdown {
  ordered: number
  packed: number
  refunded: number
  refunds: LineRefund[]
  // Ordered units another product replaces.
  replaced: number
  replacements: LineReplacement[]
  // Ordered units whose replacement staff shipped without (no stock):
  // nothing replaced them, so they are still missing.
  shippedWithout: number
  // Ordered units not packed, refunded or replaced yet.
  open: number
  // Nothing left to do on the line -- the same "handled" count as progress.
  done: boolean
  // Part of the line is refunded or replaced.
  changed: boolean
}

function skuIndex(skus: PackScanSKU[]): Map<string, PackScanSKU> {
  return new Map(skus.map(s => [s.sku_id, s]))
}

function replacement(s: PackScan, sku: PackScanSKU | undefined): LineReplacement {
  return {
    scanId: s.id, skuId: s.sku_id, name: sku?.product_name ?? '', skuCode: sku?.sku_code ?? '',
    productId: sku?.product_id ?? null, mediaId: sku?.featured_media_id ?? null,
    quantity: s.quantity, covers: s.original_quantity_covered ?? 0,
  }
}

function breakdownWith(li: PickingSessionLineItem, scans: PackScan[], skus: Map<string, PackScanSKU>): PackLineBreakdown {
  let packed = 0
  let refunded = 0
  let replaced = 0
  let shippedWithout = 0
  const refunds: LineRefund[] = []
  const replacements: LineReplacement[] = []
  for (const s of scans) {
    if (s.line_item_id !== li.id) continue
    switch (s.action_type) {
      case 'pack':
        packed += s.quantity
        break
      case 'refund':
        refunded += s.quantity
        refunds.push({ scanId: s.id, quantity: s.quantity, reason: s.reason ?? '' })
        break
      case 'substitute':
        if (s.shipped_without) {
          shippedWithout += s.original_quantity_covered ?? 0
        } else {
          replaced += s.original_quantity_covered ?? 0
          replacements.push(replacement(s, skus.get(s.sku_id)))
        }
        break
    }
  }
  const open = Math.max(0, li.quantity - packed - refunded - replaced)
  return {
    ordered: li.quantity, packed, refunded, refunds, replaced, replacements, shippedWithout, open,
    done: open === 0, changed: refunded > 0 || replaced > 0,
  }
}

// packLineBreakdown splits one order line into packed, refunded, replaced
// and still-open units. A replacement shipped without counts as open.
export function packLineBreakdown(li: PickingSessionLineItem, scans: PackScan[], skus: PackScanSKU[] = []): PackLineBreakdown {
  return breakdownWith(li, scans, skuIndex(skus))
}

export interface RefundedLineChange {
  lineItemId: string
  name: string
  quantity: number
  reasons: string[]
}

export interface ReplacedLineChange {
  lineItemId: string
  name: string
  ordered: number
  covers: number
  replacements: LineReplacement[]
}

export interface AddedItemChange {
  scanId: string
  kind: 'freebie' | 'new_item'
  name: string
  skuCode: string
  quantity: number
  // Per unit, VAT included as the shop prices it; 0 for a free item.
  unitPriceMinor: number
}

export interface PackingChanges {
  refunded: RefundedLineChange[]
  replaced: ReplacedLineChange[]
  added: AddedItemChange[]
  // How many entries the three lists hold together.
  count: number
}

// packingChanges is every change to the order a packing session makes:
// refunded lines, replaced lines and added items. What staff shipped
// without is not a change -- the line is missing, nothing was added.
// settlesMoney: the changes refund or charge something -- the review shows
// what is paid back or still to pay (#335).
export function settlesMoney(changes: PackingChanges): boolean {
  return changes.refunded.length > 0 || changes.added.some(a => a.unitPriceMinor > 0)
}

export function packingChanges(lineItems: PickingSessionLineItem[], scans: PackScan[], skus: PackScanSKU[] = []): PackingChanges {
  const bySKU = skuIndex(skus)
  const refunded: RefundedLineChange[] = []
  const replaced: ReplacedLineChange[] = []
  for (const li of lineItems) {
    const b = breakdownWith(li, scans, bySKU)
    if (b.refunded > 0) {
      const reasons = [...new Set(b.refunds.map(r => r.reason).filter(Boolean))]
      refunded.push({ lineItemId: li.id, name: li.name, quantity: b.refunded, reasons })
    }
    if (b.replaced > 0) replaced.push({ lineItemId: li.id, name: li.name, ordered: li.quantity, covers: b.replaced, replacements: b.replacements })
  }
  const added: AddedItemChange[] = []
  for (const s of scans) {
    if ((s.action_type !== 'freebie' && s.action_type !== 'new_item') || s.shipped_without) continue
    const sku = bySKU.get(s.sku_id)
    added.push({ scanId: s.id, kind: s.action_type, name: s.reason || sku?.product_name || '', skuCode: sku?.sku_code ?? '', quantity: s.quantity, unitPriceMinor: s.action_type === 'new_item' ? (s.price_minor_units ?? 0) : 0 })
  }
  return { refunded, replaced, added, count: refunded.length + replaced.length + added.length }
}
