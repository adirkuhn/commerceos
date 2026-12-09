import { useId, useState } from 'react'
import clsx from 'clsx'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { BOOKS_GROUPS, groupOf, type BooksPage } from './booksNav'

// BooksNav is the bookkeeping side navigation: VAT, then reports, then
// the accountant's views under Advanced. Advanced stays folded until the
// user opens it or is on one of its pages. On a narrow screen it is a
// single "Go to" list instead of a sidebar.
export function BooksNav({ active, onSelect }: { active: BooksPage; onSelect: (page: BooksPage) => void }) {
  const { t } = useTranslation('journal')
  const advancedId = useId()
  const inAdvanced = groupOf(active) === 'advanced'
  // The user's fold choice holds while they stay on the page they made it on.
  const [fold, setFold] = useState<{ on: BooksPage; open: boolean } | null>(null)
  const advancedOpen = fold && fold.on === active ? fold.open : inAdvanced

  return (
    <>
      <div className="md:hidden px-4 py-2 border-b border-line bg-sunken shrink-0">
        <label className="flex items-center gap-2 text-xs text-ink-3">
          <span className="shrink-0">{t('nav.menu')}</span>
          <select value={active} onChange={e => onSelect(e.target.value as BooksPage)} aria-label={t('nav.label')}
            className="flex-1 min-w-0 px-2 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus">
            {BOOKS_GROUPS.map(g => (
              <optgroup key={g.id} label={t(`nav.groups.${g.id}`)}>
                {g.pages.map(p => <option key={p} value={p}>{t(`nav.items.${p}`)}</option>)}
              </optgroup>
            ))}
          </select>
        </label>
      </div>

      <div className="hidden md:flex w-56 shrink-0 border-r border-line bg-sunken flex-col overflow-hidden">
        <div className="px-4 py-3 border-b border-line">
          <p className="text-xs font-semibold text-ink">{t('title')}</p>
        </div>
        <nav aria-label={t('nav.label')} className="flex-1 py-2 px-2 overflow-y-auto">
          {BOOKS_GROUPS.map(g => {
            const advanced = g.id === 'advanced'
            const open = !advanced || advancedOpen
            return (
              <div key={g.id} role="group" aria-label={t(`nav.groups.${g.id}`)} className="mb-3 last:mb-0">
                {advanced ? (
                  <button type="button" aria-expanded={open} aria-controls={advancedId} onClick={() => setFold({ on: active, open: !open })}
                    className="w-full flex items-center gap-1 px-2.5 pt-1 pb-1 text-left text-ink-4 hover:text-ink-2">
                    {open ? <ChevronDown size={12} aria-hidden /> : <ChevronRight size={12} aria-hidden />}
                    <span className="text-2xs font-semibold uppercase tracking-wide">{t(`nav.groups.${g.id}`)}</span>
                    <span className="ml-auto text-2xs normal-case">{t('nav.advancedHint')}</span>
                  </button>
                ) : (
                  <p className="px-2.5 pt-1 pb-1 text-2xs font-semibold uppercase tracking-wide text-ink-4" aria-hidden>{t(`nav.groups.${g.id}`)}</p>
                )}
                {open && (
                  <div id={advanced ? advancedId : undefined}>
                    {g.pages.map(p => {
                      const on = p === active
                      return (
                        <button key={p} type="button" onClick={() => onSelect(p)} aria-current={on ? 'page' : undefined}
                          className={clsx('w-full flex flex-col items-start px-2.5 py-2 rounded-lg text-left mb-0.5 transition-colors',
                            on ? 'bg-accent/10 text-accent' : 'text-ink-3 hover:bg-raised')}>
                          <span className="text-xs font-medium">{t(`nav.items.${p}`)}</span>
                          {advanced && <span className="text-2xs text-ink-4">{t(`nav.hints.${p as 'journal'}`)}</span>}
                        </button>
                      )
                    })}
                  </div>
                )}
              </div>
            )
          })}
        </nav>
      </div>
    </>
  )
}
