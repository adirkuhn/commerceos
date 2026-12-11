import type { ComponentProps } from 'react'
import { X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { Address } from '../oms/types'
import { Dialog } from '../components/common/Dialog'
import { AddressConfirmModal } from './AddressConfirmModal'
import { OriginalAddress } from './OriginalAddress'
import { InsuranceSwitch, LabelConnectionPicker } from './ShippingProviderPicker'
import type { LabelConnection } from './useLabelConnection'

type AddressStepProps = Omit<ComponentProps<typeof AddressConfirmModal>, 'providerPicker' | 'labelOptions' | 'nextDisabled' | 'showCarrier' | 'packageTypeIds'>

interface LabelAddressStepProps extends AddressStepProps {
  shipping: LabelConnection
  // Prints the shop's own label; own delivery has no preview step.
  onPrintOwn: () => void
}

// The first step of every label flow: pick the provider, then confirm what
// it needs. A carrier needs a split address, carrier and package type; own
// delivery needs nothing and prints right away.
export function LabelAddressStep({ shipping, onPrintOwn, ...address }: LabelAddressStepProps) {
  if (shipping.viaOwnDelivery) {
    return <OwnDeliveryLabelModal shipping={shipping} address={address.initialAddress} onPrint={onPrintOwn} onClose={address.onClose} />
  }
  return (
    <AddressConfirmModal
      {...address}
      providerPicker={<LabelConnectionPicker shipping={shipping} />}
      labelOptions={({ carrier, packageType }) => (
        <InsuranceSwitch insurance={shipping.insuranceFor(carrier, packageType)} onChange={shipping.setInsure} />
      )}
      nextDisabled={!shipping.ready}
      showCarrier={shipping.capabilities.hasCarrierChoice}
      packageTypeIds={shipping.capabilities.packageTypeIds}
    />
  )
}

interface OwnDeliveryLabelModalProps {
  shipping: LabelConnection
  address: Address | undefined
  onPrint: () => void
  onClose: () => void
}

function OwnDeliveryLabelModal({ shipping, address, onPrint, onClose }: OwnDeliveryLabelModalProps) {
  const { t } = useTranslation(['shipping', 'common'])
  return (
    <Dialog onClose={onClose} className="fixed inset-0 z-50 flex items-center justify-center">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={onClose} />
      <div className="relative w-full max-w-md bg-raised rounded-xl shadow-2xl border border-line p-5 max-h-[90vh] overflow-y-auto">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-sm font-semibold text-ink">{t('ownLabel.title')}</h3>
          <button type="button" onClick={onClose} aria-label={t('common:actions.close')}><X size={14} className="text-ink-4" /></button>
        </div>
        {address && <OriginalAddress address={address} />}
        <LabelConnectionPicker shipping={shipping} />
        <p className="mt-3 text-xs text-ink-3">{t('ownLabel.text')}</p>
        <button type="button" onClick={onPrint}
          className="mt-4 w-full px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover transition-colors">
          {t('preview.print')}
        </button>
      </div>
    </Dialog>
  )
}
