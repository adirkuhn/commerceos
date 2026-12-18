// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { IncomingReadingPanel } from '../IncomingReadingPanel'
import type { IncomingReading } from '../types'

vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../api', () => ({ getIncoming: vi.fn(() => new Promise(() => {})), fetchIncomingThumbnail: vi.fn(() => new Promise(() => {})) }))

const reading: IncomingReading = {
  status: 'done', source: 'ocr', error_code: '', marks: { line_categories: 'memory' }, origins: {}, line_origins: [], touched: [], supplier: {}, ai_reads: 0, ai_reads_max: 3,
  memory_document_id: 'doc-0',
}

describe('IncomingReadingPanel', () => {
  it('links the earlier document the categories came from, with its card', async () => {
    renderAt(<IncomingReadingPanel reading={reading} hasSupplier grossMinor={null} currency="EUR" draft busy={false} onMakeSupplier={vi.fn()} />, '/')

    await expectHoverCard(screen.getByRole('link', { name: 'earlier document' }), '/incoming/doc-0')
  })
})
