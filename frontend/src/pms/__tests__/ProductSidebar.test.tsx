// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

vi.mock('../ProductCollections', () => ({ ProductCollections: () => null }))
import { ProductSidebar } from '../ProductSidebar'

const props = { productId: null, status: 'draft' as const, onStatusChange: vi.fn(), categoryId: '', onCategoryChange: vi.fn(), categories: [] }

// #222: adding a category from the product form is a change of its own
// (pms.categories.create); without it the field is left out.
describe('ProductSidebar', () => {
  it('offers a new category only with onAddCategory', () => {
    const { unmount } = render(<ProductSidebar {...props} onAddCategory={vi.fn()} />)
    expect(screen.getByPlaceholderText('+ new category name')).toBeInTheDocument()
    unmount()

    render(<ProductSidebar {...props} />)
    expect(screen.queryByPlaceholderText('+ new category name')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Category')).toBeInTheDocument()
  })
})
