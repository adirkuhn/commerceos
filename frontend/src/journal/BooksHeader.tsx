import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { BooksPage } from './booksNav'

// The heading of a bookkeeping page, with its actions on the right; the
// side navigation (BooksNav) switches between the pages.
export function BooksHeader({ page, intro, children }: { page: BooksPage; intro?: string; children?: ReactNode }) {
  const { t } = useTranslation('journal')
  return (
    <div className="px-5 py-3 border-b border-line bg-sunken shrink-0">
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t(`nav.items.${page}`)}</h1>
          {intro && <p className="text-xs text-ink-4">{intro}</p>}
        </div>
        {children && <div className="ml-auto flex items-center gap-2">{children}</div>}
      </div>
    </div>
  )
}
