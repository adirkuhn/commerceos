import { describe, expect, it } from 'vitest'
import type { PackScan, PackingSessionDetail, PickingSessionLineItem } from '../../../scanner/types'
import { packedScans } from '../packedScans'

const line = (id: string, name: string, quantity: number) => ({ id, name, quantity }) as PickingSessionLineItem
const scan = (id: string, action_type: PackScan['action_type'], line_item_id: string | null, quantity: number, extra: Partial<PackScan> = {}) =>
  ({ id, action_type, line_item_id, quantity, sku_id: 's', session_id: 'ps', scanned_at: '', scanned_by: 'u', ...extra }) as PackScan

describe('packedScans', () => {
  it('counts the scans per line and lists the changes', () => {
    const session = {
      session: { id: 'ps' },
      line_items: [line('a', 'Gouda', 2), line('b', 'Brie', 1), line('c', 'Gone', 0)],
      scans: [
        scan('1', 'pack', 'a', 1), scan('2', 'pack', 'a', 1),
        scan('3', 'refund', 'b', 1, { reason: 'broken' }),
        scan('4', 'freebie', null, 1, { reason: 'Candy' }),
      ],
    } as unknown as PackingSessionDetail

    const got = packedScans(session)

    expect(got.lines).toEqual([
      { id: 'a', name: 'Gouda', ordered: 2, scanned: 2 },
      { id: 'b', name: 'Brie', ordered: 1, scanned: 1 },
    ])
    expect(got.changes).toEqual([
      { id: '3', action: 'refund', lineName: 'Brie', quantity: 1, reason: 'broken' },
      { id: '4', action: 'freebie', lineName: '', quantity: 1, reason: 'Candy' },
    ])
  })
})
