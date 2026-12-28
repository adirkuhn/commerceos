import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { Money } from '../../format/amountVisibility'
import type { PackingSettlement } from '../../scanner/types'
import type { MessageBlockAppearance } from './PackingCustomerMessageBlock'

interface Props {
  money?: PackingSettlement
  appearance: MessageBlockAppearance
}

// What the packing changes come to (#335), as finishing records it: the
// refunded items less the items added with a price -- what is paid back,
// or what the customer still owes (nothing is charged automatically).
// Hidden when nothing was refunded or added with a price.
export function PackingSettlementBlock({ money, appearance: a }: Props) {
  const { t } = useTranslation('packing')
  if (!money || (money.refunded_minor_units === 0 && money.added_minor_units === 0)) return null
  const row = (label: string, minor: number, strong = false, testId?: string) => (
    <div className="flex justify-between gap-3" data-testid={testId}>
      <dt className={strong ? a.title : a.text}>{label}</dt>
      <dd className={clsx(strong ? a.title : a.text, 'tabular-nums')}><Money minor={minor} currency={money.currency_code} /></dd>
    </div>
  )
  return (
    <section aria-label={t('settlement.title')} className={a.card}>
      <p className={a.title}>{t('settlement.title')}</p>
      <dl className="space-y-1">
        {money.refunded_minor_units > 0 && row(t('settlement.refunded'), money.refunded_minor_units)}
        {money.added_minor_units > 0 && row(t('settlement.added'), -money.added_minor_units)}
        {money.refunded_minor_units > 0 && row(t('settlement.toPayBack'), money.to_pay_back_minor_units, true, 'settlement-pay-back')}
        {money.still_to_pay_minor_units > 0 && row(t('settlement.stillToPay'), money.still_to_pay_minor_units, true, 'settlement-still-to-pay')}
      </dl>
      {money.refunded_minor_units > 0 && money.added_minor_units >= money.refunded_minor_units && <p className={a.muted}>{t('settlement.nothingBack')}</p>}
      {money.still_to_pay_minor_units > 0 && <p className={a.muted}>{t('settlement.stillToPayHint')}</p>}
    </section>
  )
}
