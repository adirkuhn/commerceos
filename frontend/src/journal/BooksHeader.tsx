import type { ReactNode } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'

export type BooksTab = 'journal' | 'trialBalance' | 'opening' | 'periods' | 'vat' | 'reports'

const TABS: BooksTab[] = ['journal', 'trialBalance', 'opening', 'periods', 'vat', 'reports']

// The bookkeeping heading with its views; actions sit on the right.
export function BooksHeader({ tab, onTab, children }: { tab: BooksTab; onTab: (tab: BooksTab) => void; children?: ReactNode }) {
  const { t } = useTranslation('journal')
  return (
    <div className="px-5 pt-3 border-b border-line bg-sunken shrink-0">
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t('title')}</h1>
          <p className="text-xs text-ink-4">{t('intro')}</p>
        </div>
        <div className="ml-auto flex items-center gap-2">{children}</div>
      </div>
      <nav aria-label={t('tabs.label')} className="flex gap-4 mt-2 -mb-px">
        {TABS.map(id => (
          <button key={id} type="button" aria-current={id === tab ? 'page' : undefined} onClick={() => onTab(id)}
            className={clsx('pb-2 text-xs font-medium border-b-2 transition-colors',
              id === tab ? 'border-accent text-ink' : 'border-transparent text-ink-4 hover:text-ink-2')}>
            {t(`tabs.${id}`)}
          </button>
        ))}
      </nav>
    </div>
  )
}
