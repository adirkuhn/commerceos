import type { ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { AddressConfirmModal } from './AddressConfirmModal'
import { InsuranceSwitch, LabelConnectionPicker } from './ShippingProviderPicker'
import type { RecipientAddress } from './types'
import type { LabelConnection } from './useLabelConnection'

type AddressStepProps = Omit<ComponentProps<typeof AddressConfirmModal>, 'providerPicker' | 'labelOptions' | 'nextDisabled' | 'showCarrier' | 'packageTypeIds' | 'ownDelivery'>

interface LabelAddressStepProps extends AddressStepProps {
  shipping: LabelConnection
  // Prints the shop's own label to the address confirmed; own delivery has
  // no preview step.
  onPrintOwn: (recipient: RecipientAddress) => void
}

// The first step of every label flow: pick the provider, then confirm the
// address. A carrier also needs a carrier and package type; own delivery
// needs only the address and prints right away. Both are the same form, so
// switching provider keeps what staff typed.
export function LabelAddressStep({ shipping, onPrintOwn, onNext, ...address }: LabelAddressStepProps) {
  const { t } = useTranslation('shipping')
  if (shipping.viaOwnDelivery) {
    return (
      <AddressConfirmModal
        {...address}
        ownDelivery
        onNext={({ recipient }) => onPrintOwn(recipient)}
        providerPicker={<>
          <LabelConnectionPicker shipping={shipping} />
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
