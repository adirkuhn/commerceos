import type { PackScanActionType, PackingSessionDetail } from '../../scanner/types'
import { packedQuantityByLineItem } from '../../scanner/packingProgress'

// One order line as packing left it: how many were scanned for it.
export interface PackedLine {
  id: string
  name: string
  ordered: number
  scanned: number
}

// One change packing made to the order (anything but a plain pack scan).
export interface PackedChange {
  id: string
  action: Exclude<PackScanActionType, 'pack'>
  // The line it touched; empty for an extra item.
  lineName: string
  quantity: number
  reason: string
}

export interface PackedScans {
  lines: PackedLine[]
  changes: PackedChange[]
}

// What a finished packing session scanned, per line, and what it changed.
export function packedScans(session: PackingSessionDetail): PackedScans {
  const scans = session.scans
  const covered = packedQuantityByLineItem(scans)
  const names = new Map(session.line_items.map(li => [li.id, li.name]))
  const lines = session.line_items
    .filter(li => li.quantity > 0 || (covered.get(li.id) ?? 0) > 0)
    .map(li => ({ id: li.id, name: li.name, ordered: li.quantity, scanned: covered.get(li.id) ?? 0 }))
  const changes: PackedChange[] = []
  for (const s of scans) {
    if (s.action_type === 'pack') continue
    changes.push({
      id: s.id, action: s.action_type, quantity: s.quantity, reason: s.reason ?? '',
      lineName: s.line_item_id ? names.get(s.line_item_id) ?? '' : '',
    })
  }
  return { lines, changes }
}
