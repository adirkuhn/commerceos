import { useTranslation } from 'react-i18next'
import { useDateFormat } from '../format/DateFormatProvider'

// BookedOnNote says, before a match is made, that the transaction's date is
// in a closed year or a filed VAT period: the payment is linked with that
// date, but booked on the first open day (#303). Nothing when it is open.
export function BookedOnNote({ bookedOn, className }: { bookedOn?: string; className?: string }) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  if (!bookedOn) return null
  return (
    <p role="note" className={`text-xs text-warning ${className ?? ''}`}>
      {t('bookedOn.note', { date: formatDate(bookedOn) })}
    </p>
  )
}
