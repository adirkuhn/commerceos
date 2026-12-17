import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../../components/common/Dialog'
import type { BolOfferRemoval } from '../../integrations/types'

const CHOICES: BolOfferRemoval[] = ['zero_stock', 'delete', 'keep']

// Asks what happens on Bol to an offer a product lets go of: stock to 0
// (the default: off sale, can be linked again), deleted, or kept as it is.
export function BolOfferRemovalDialog({ title, message, confirmLabel, onCancel, onConfirm }: {
  title: string
  message: string
  confirmLabel: string
  onCancel: () => void
  onConfirm: (choice: BolOfferRemoval) => void
}) {
  const { t } = useTranslation(['pms', 'common'])
  const [choice, setChoice] = useState<BolOfferRemoval>('zero_stock')
  return (
    <Dialog onClose={onCancel} role="alertdialog" initialFocus="dialog">
      <div className="w-full max-w-sm rounded-xl bg-raised border border-line shadow-2xl p-5">
        <h3 className="text-sm font-semibold text-ink">{title}</h3>
        <p className="mt-1.5 text-xs text-ink-3">{message}</p>
        <fieldset className="mt-3 space-y-1.5">
          <legend className="text-2xs font-medium text-ink-2 mb-1">{t('bol.offers.onBolChoice')}</legend>
          {CHOICES.map(c => (
            <label key={c} className="flex items-start gap-2 text-xs text-ink">
              <input type="radio" name="bol-offer-removal" value={c} checked={choice === c} onChange={() => setChoice(c)} className="mt-0.5" />
              <span>{t(`bol.offers.removal.${c}`)}</span>
            </label>
          ))}
        </fieldset>
        <div className="mt-5 flex justify-end gap-2">
          <button type="button" onClick={onCancel} className="px-3 py-1.5 rounded-lg text-xs font-medium bg-fill text-ink-2 hover:bg-hover">
            {t('common:actions.cancel')}
          </button>
          <button type="button" onClick={() => onConfirm(choice)}
            className="px-3 py-1.5 rounded-lg text-xs font-medium bg-accent-solid text-white hover:bg-accent-solid-hover">
            {confirmLabel}
          </button>
        </div>
      </div>
    </Dialog>
  )
}
