// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import pmsSpec from '../../../../backend/api/pms/openapi.yaml?raw'
import { renderAt } from '../../test/renderAt'
import type { DuplicatePair } from '../../dedupe/types'
import type { ProductDuplicateSummary, ProductMergePreview } from '../types'

vi.mock('../api', () => ({ listProductDuplicates: vi.fn(), previewProductMerge: vi.fn(), mergeProduct: vi.fn() }))
import * as api from '../api'
import { ProductDuplicates } from '../ProductDuplicates'

const product = (over: Partial<ProductDuplicateSummary>): ProductDuplicateSummary => ({
  id: 'p', name: 'Wildflower honey', sku_codes: ['HONEY-500'], barcodes: [], channels: [], created_at: '2026-11-01T09:00:00Z', ...over,
})
const pair: DuplicatePair<ProductDuplicateSummary> = {
  keep: product({ id: 'keep-1' }),
  drop: product({ id: 'drop-1', name: 'Honey jar', sku_codes: ['honey500'], barcodes: ['8710001000016'], channels: ['woocommerce'] }),
  reasons: ['same_sku'],
  strong: true,
}
const preview = (paired: boolean): ProductMergePreview => ({
  source: { id: 'drop-1', name: 'Honey jar', skus: [] }, target: { id: 'keep-1', name: 'Wildflower honey', skus: [] },
  sku_mapping: paired ? [{ source_sku_id: 's2', target_sku_id: 's1' }] : [],
  targets: paired ? [{ sku_id: 's1', on_hand_after: 3 }] : [],
} as unknown as ProductMergePreview)

beforeEach(() => vi.clearAllMocks())

describe('ProductDuplicates', () => {
  it('merges with the SKUs paired as the preview suggests, after the confirm', async () => {
    vi.mocked(api.listProductDuplicates).mockResolvedValue([pair])
    vi.mocked(api.previewProductMerge).mockResolvedValue(preview(true))
    vi.mocked(api.mergeProduct).mockResolvedValue({ target_product_id: 'keep-1', skus: [] })
    const onMerged = vi.fn()
    renderAt(<ProductDuplicates token="t" onMerged={onMerged} />, '/products')

    expect(await screen.findByText('Possible duplicates (1)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    const row = screen.getByTestId('duplicate-pair')
    expect(within(row).getByText('Same SKU')).toBeInTheDocument()
    expect(within(row).getByText('Sold on').closest('tr')).toHaveTextContent('woocommerce')
    await userEvent.click(within(row).getByRole('button', { name: 'Merge' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    await waitFor(() => expect(api.mergeProduct).toHaveBeenCalledWith('t', 'drop-1',
      { target_product_id: 'keep-1', sku_mapping: [{ source_sku_id: 's2', target_sku_id: 's1' }] }))
    expect(api.previewProductMerge).toHaveBeenCalledWith('t', 'drop-1', { target_product_id: 'keep-1' })
    expect(onMerged).toHaveBeenCalled()
  })

  it('sends the shop to the product page when the SKUs cannot be paired on their own', async () => {
    vi.mocked(api.listProductDuplicates).mockResolvedValue([pair])
    vi.mocked(api.previewProductMerge).mockResolvedValue(preview(false))
    renderAt(<ProductDuplicates token="t" onMerged={vi.fn()} />, '/products')
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    await userEvent.click(within(screen.getByTestId('duplicate-pair')).getByRole('button', { name: 'Merge' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('cannot be paired on their own')
    expect(api.mergeProduct).not.toHaveBeenCalled()
  })

  it('the summary type has exactly the fields the spec requires', () => {
    const fields: Record<keyof ProductDuplicateSummary, boolean> = {
      id: true, name: true, sku_codes: true, barcodes: true, channels: true, created_at: true,
    }
    const block = pmsSpec.replace(/\r\n/g, '\n').split('\n    ProductDuplicateSummary:\n')[1] ?? ''
    const required = (/\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)?.[1] ?? '').split(',').map(s => s.trim()).sort()
    expect(Object.entries(fields).filter(([, r]) => r).map(([k]) => k).sort()).toEqual(required)
  })
})
