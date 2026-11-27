import type { ReactNode } from 'react'
import { ArrowLeft, BadgeCheck, CopyPlus, FilePlus2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

export interface QuoteSaveBarProps {
  // The quote's number; null while it is a draft.
  reference: string | null
  // The quote has been saved at least once.
  saved: boolean
  finalising: boolean
  canFinalise: boolean
  // Where the autosave stands (SaveStatus).
  status: ReactNode
  error: string
  onFinalise: () => void
  onSaveAsNew: () => void
  onNew: () => void
  onClose: () => void
}

// The quote editor's head: back to the list, which quote this is and
// whether it is saved, and making a draft final. Changes save themselves.
export function QuoteSaveBar({ reference, saved, finalising, canFinalise, status, error, onFinalise, onSaveAsNew, onNew, onClose }: QuoteSaveBarProps) {
  const { t } = useTranslation(['quotes', 'priceList', 'documents'])

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 sm:px-6 py-4 border-b border-line bg-sunken shrink-0">
      <div className="min-w-0">
        <button onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
          <ArrowLeft size={11} /> {t('list.back')}
        </button>
        <h1 className="text-xl font-semibold text-ink leading-tight flex flex-wrap items-center gap-2">
          {reference
            ? <span data-testid="quote-reference" className="font-mono">{reference}</span>
            : saved ? t('sheet.draftTitle') : t('sheet.newTitle')}
          {!reference && saved && (
            <span className="px-1.5 py-0.5 rounded bg-fill text-2xs font-semibold text-ink-3">{t('documents:draft')}</span>
          )}
          {status}
        </h1>
        {error && <p role="alert" className="mt-1 text-xs text-danger">{error}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <button onClick={onNew} className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
          <FilePlus2 size={13} /> {t('quote.newQuote')}
        </button>
        {saved && (
          <button onClick={onSaveAsNew}
            className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
            <CopyPlus size={13} /> {t('quote.saveAsNew')}
          </button>
        )}
        {!reference && (
          <button onClick={onFinalise} disabled={!canFinalise || finalising}
            className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-40">
            <BadgeCheck size={13} /> {finalising ? t('quote.finalising') : t('quote.finalise')}
          </button>
        )}
      </div>
    </div>
  )
}
