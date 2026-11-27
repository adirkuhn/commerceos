import { ArrowLeft, CopyPlus, FilePlus2, Save } from 'lucide-react'
import { useTranslation } from 'react-i18next'

export interface QuoteSaveBarProps {
  reference: string | null
  name: string
  dirty: boolean
  saving: boolean
  error: string
  onSave: () => void
  onSaveAsNew: () => void
  onNew: () => void
  onClose: () => void
}

// The quote editor's head: back to the list, which quote this is, and
// saving. The name itself is typed on the sheet.
export function QuoteSaveBar({ reference, name, dirty, saving, error, onSave, onSaveAsNew, onNew, onClose }: QuoteSaveBarProps) {
  const { t } = useTranslation(['quotes', 'priceList'])
  const canSave = name.trim() !== '' && !saving && (dirty || reference === null)

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 sm:px-6 py-4 border-b border-line bg-sunken shrink-0">
      <div className="min-w-0">
        <button onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
          <ArrowLeft size={11} /> {t('list.back')}
        </button>
        <h1 className="text-xl font-semibold text-ink leading-tight flex flex-wrap items-center gap-2">
          {reference
            ? <span data-testid="quote-reference" className="font-mono">{reference}</span>
            : t('sheet.newTitle')}
          {dirty && <span data-testid="quote-unsaved" className="text-2xs font-normal text-warning">● {t('quote.unsaved')}</span>}
        </h1>
        {error && <p role="alert" className="mt-1 text-xs text-danger">{error}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <button onClick={onNew} className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
          <FilePlus2 size={13} /> {t('quote.newQuote')}
        </button>
        {reference && (
          <button onClick={onSaveAsNew} disabled={saving || name.trim() === ''}
            className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-40">
            <CopyPlus size={13} /> {t('quote.saveAsNew')}
          </button>
        )}
        <button onClick={onSave} disabled={!canSave} title={name.trim() === '' ? t('quote.nameNeeded') : undefined}
          className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-40">
          <Save size={13} /> {saving ? t('quote.saving') : t('quote.save')}
        </button>
      </div>
    </div>
  )
}
