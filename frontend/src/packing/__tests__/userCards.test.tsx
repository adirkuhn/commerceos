// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import type { ReactElement } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { AsRole } from '../../test/sessionRole'
import { forgetSummaries } from '../../entities/summaries'
import { AmountVisibilityProvider } from '../../format/amountVisibility'
import { PackingOrderQueue } from '../PackingOrderQueue'
import { PackingLockBanner } from '../PackingLockBanner'
import { PackedOrdersList } from '../packed/PackedOrdersList'
import { PackedOrderPanel } from '../packed/PackedOrderPanel'
import { PickingQueueSidebar } from '../../picking/PickingQueueSidebar'
import { PickingListMode } from '../../picking/PickingListMode'
import { WHOLE_QUEUE } from '../../oms/queueView/useQueueView'
import { ReadOnlyOrderItems } from '../../picking/ReadOnlyOrderItems'
import { PickingLockBanner } from '../../picking/PickingSessionHeader'
import { TodayList } from '../../handover/TodayList'
import * as omsApi from '../../oms/api'
import type { QueueEntry, QueueLock, SalesOrder } from '../../oms/types'

vi.mock('../../team/api', () => ({ listMembers: vi.fn().mockResolvedValue([]) }))
vi.mock('../../oms/api', () => ({ getSalesOrder: vi.fn(), listPickingQueue: vi.fn(), markOrderPicked: vi.fn() }))
vi.mock('../ShippingLabelFlow', () => ({ ShippingLabelFlow: () => null }))
vi.mock('../useShippingLabel', () => ({ useShippingLabel: () => ({ openLabel: vi.fn(), createLabel: vi.fn(), clear: vi.fn(), ownDelivery: false,
  canCreateLabel: false, shippingConnection: null, createdShipmentId: null }) }))
vi.mock('../packed/usePackedSession', () => ({ usePackedSession: () => ({ scans: null, error: '' }) }))

const order = { id: 'so-1', number: '1001', currency_code: 'EUR', status: 'processing', total_minor_units: 100, source: 'woocommerce' } as SalesOrder
const lock: QueueLock = { activity: 'picking', user_id: 'u-1', since: new Date().toISOString() }
const locked: QueueEntry[] = [{ sales_order: order, lock, in_packing: false }]
const nameFor = () => 'Example Person'
const USER_PATH = '/users/u-1'

// The user cards are an owner's: they open on the users page.
const asOwner = (ui: ReactElement, path = '/') => renderAt(<AsRole role="customer_owner"><AmountVisibilityProvider>{ui}</AmountVisibilityProvider></AsRole>, path)

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
  vi.mocked(omsApi.getSalesOrder).mockResolvedValue({ sales_order: order, line_items: [] })
})

describe('user cards', () => {
  it('a lock in the packing queue shows its holder’s card', async () => {
    asOwner(<PackingOrderQueue entries={locked} loading={false} error="" activeOrderId={null} activeInProgress={false}
      currentUserId="me" isAdmin={false} nameFor={nameFor} onSelect={vi.fn()} onOpenPickList={vi.fn()} />)

    await expectHoverCard(screen.getByText(/Example Person/), USER_PATH)
  })

  it('a lock in the picking queue shows its holder’s card', async () => {
    asOwner(<PickingQueueSidebar entries={locked} loading={false} error="" activeOrderId={null} activeInProgress={false}
      viewId={null} nameFor={nameFor} onSelect={vi.fn()} />)

    await expectHoverCard(screen.getByText(/Example Person/), USER_PATH)
  })

  it('a lock in the picking list shows its holder’s card', async () => {
    vi.mocked(omsApi.listPickingQueue).mockResolvedValue({ entries: locked, total: 1 })
    asOwner(<PickingListMode token="tok" queueView={WHOLE_QUEUE} />, '/picking')

    await expectHoverCard(await screen.findByText(/^Picking · /), USER_PATH)
  })

  it('a view-only order shows the card of who holds it', async () => {
    asOwner(<ReadOnlyOrderItems token="tok" orderId="so-1" lock={lock} nameFor={nameFor} />)

    await expectHoverCard(screen.getByText(/Example Person/), USER_PATH)
  })

  it('the packing and picking lock banners show the holder’s card', async () => {
    asOwner(<>
      <PackingLockBanner holderId="u-1" holderName="Example Packer" lockedSince={null} canTakeOver={false} onTakeOver={vi.fn()} />
      <PickingLockBanner holderId="u-2" holderName="Example Picker" lockedSince={null} canTakeOver={false} onTakeOver={vi.fn()} />
    </>)

    await expectHoverCard(screen.getByText(/Example Packer/), USER_PATH)
    await expectHoverCard(screen.getByText(/Example Picker/), '/users/u-2')
  })

  it('a packed order shows the card of who packed it, in the list and its panel', async () => {
    const entry = { sales_order: order, packed_at: '2026-12-10T13:05:00Z', packed_by: 'u-1', packing_session_id: 'ps-1', label: null }
    asOwner(<>
      <PackedOrdersList packed={{ from: '2026-12-10', to: '2026-12-10', entries: [entry], total: 1 }} loading={false} error=""
        isOwnDelivery={() => false} selectedId={null} nameFor={nameFor} onSelect={vi.fn()} />
      <PackedOrderPanel token="tok" entry={entry} nameFor={() => 'Example Panel'} onError={vi.fn()} onLabelMade={vi.fn()} />
    </>, '/packing')

    expect(screen.getByText('by Example Person')).toBeInTheDocument()
    await expectHoverCard(screen.getByText('by Example Person'), USER_PATH)
    await expectHoverCard(screen.getByText(/Example Panel/), USER_PATH)
  })

  it('today’s handovers show the card of who handed each over', async () => {
    asOwner(<TodayList nameFor={nameFor} onPrint={vi.fn()} handovers={[{ id: 'h-1', handler: 'courier:k1', created_by: 'u-1',
      created_at: '2026-12-12T09:00:00Z', items: [] }]} />)

    await expectHoverCard(screen.getByText(/Example Person/), USER_PATH)
  })
})
