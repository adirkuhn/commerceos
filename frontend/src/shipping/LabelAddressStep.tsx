import { useState, type ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { AddressConfirmModal } from './AddressConfirmModal'
import { InsuranceSwitch, LabelConnectionPicker } from './ShippingProviderPicker'
import { MAX_OWN_LABEL_PACKAGES, type OwnLabelRequest } from './types'
import type { LabelConnection } from './useLabelConnection'

type AddressStepProps = Omit<ComponentProps<typeof AddressConfirmModal>, 'providerPicker' | 'labelOptions' | 'nextDisabled' | 'showCarrier' | 'packageTypeIds' | 'ownDelivery'>

interface LabelAddressStepProps extends AddressStepProps {
  shipping: LabelConnection
  // Prints the shop's own label to the address confirmed, one per package;
  // own delivery has no preview step.
  onPrintOwn: (label: Required<OwnLabelRequest>) => void
}

// The first step of every label flow: pick the provider, then confirm the
// address. A carrier also needs a carrier and package type; own delivery
// needs only the address and how many packages go to it, and prints right
// away. Both are the same form, so switching provider keeps what staff
// typed.
export function LabelAddressStep({ shipping, onPrintOwn, onNext, ...address }: LabelAddressStepProps) {
  const { t } = useTranslation('shipping')
  const [packages, setPackages] = useState('1')
  if (shipping.viaOwnDelivery) {
    return (
      <AddressConfirmModal
        {...address}
        ownDelivery
        onNext={({ recipient }) => onPrintOwn({ recipient, packages: packageCount(packages) })}
        providerPicker={<>
          <LabelConnectionPicker shipping={shipping} />
          <div>
            <label htmlFor="own-packages" className="block text-2xs font-medium text-ink-3 mb-1">{t('ownLabel.packages')}</label>
            <input
              id="own-packages" type="number" inputMode="numeric" min={1} max={MAX_OWN_LABEL_PACKAGES} step={1} required
              value={packages} onChange={e => setPackages(e.target.value)}
              aria-describedby="own-packages-hint"
              className="w-20 px-2.5 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink"
            />
            <p id="own-packages-hint" className="mt-1 text-2xs text-ink-3">{t('ownLabel.packagesHint')}</p>
          </div>
          <p className="text-xs text-ink-3">{t('ownLabel.text')}</p>
        </>}
      />
    )
  }
  return (
    <AddressConfirmModal
      {...address}
      onNext={onNext}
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

// packageCount is the packages typed, kept to 1..MAX_OWN_LABEL_PACKAGES (the
// field's own min/max stop the form before that in a browser).
function packageCount(typed: string): number {
  const n = Math.trunc(Number(typed))
  return Number.isFinite(n) ? Math.min(Math.max(n, 1), MAX_OWN_LABEL_PACKAGES) : 1
}
